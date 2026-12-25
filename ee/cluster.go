// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package ee

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/beego/beego/v2/core/logs"
	"github.com/beego/beego/v2/server/web"
	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/edition"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
	"github.com/redis/go-redis/v9"
)

// The nodes of a cluster share the database and Redis ("redisEndpoint"). In Redis each node writes a heartbeat, the
// node holding the leader key runs the scheduled jobs, the short-lived values are kept for all the nodes, and the
// nodes tell each other through a channel what they changed in memory
const (
	clusterPrefix       = "casdoor:cluster:"
	clusterLeaderKey    = clusterPrefix + "leader"
	clusterStartupKey   = clusterPrefix + "startup"
	clusterNodesKey     = clusterPrefix + "nodes"
	clusterEventChannel = clusterPrefix + "events"

	clusterTick       = 3 * time.Second
	clusterLeaderTtl  = 15 * time.Second
	clusterNodeTtl    = 15 * time.Second
	clusterDrainTtl   = 24 * time.Hour
	clusterTimeout    = 3 * time.Second
	clusterStartupTtl = 2 * time.Minute
)

type ClusterNode struct {
	Id           string `json:"id"`
	Name         string `json:"name"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Pid          int    `json:"pid"`
	Version      string `json:"version"`
	CommitId     string `json:"commitId"`
	StartTime    string `json:"startTime"`
	LastSeenTime string `json:"lastSeenTime"`
	Goroutines   int    `json:"goroutines"`
	MemoryUsed   uint64 `json:"memoryUsed"`
	IsLeader     bool   `json:"isLeader"`
	IsDraining   bool   `json:"isDraining"`
	IsCurrent    bool   `json:"isCurrent"`
}

type ClusterStatus struct {
	// clusterMode is on in conf/app.conf
	Enabled     bool           `json:"enabled"`
	Active      bool           `json:"active"`
	Error       string         `json:"error"`
	Code        string         `json:"code"`
	NodeId      string         `json:"nodeId"`
	Leader      string         `json:"leader"`
	Redis       string         `json:"redis"`
	VersionSkew bool           `json:"versionSkew"`
	Nodes       []*ClusterNode `json:"nodes"`
}

type clusterEvent struct {
	Node string `json:"node"`
	Kind string `json:"kind"`
	Key  string `json:"key"`
}

var cluster struct {
	client redis.UniversalClient
	node   ClusterNode
	redis  string

	active       atomic.Bool
	draining     atomic.Bool
	shuttingDown atomic.Bool
	leaderUntil  atomic.Int64

	mu  sync.RWMutex
	err string
}

var takeScript = redis.NewScript(`local v = redis.call("GET", KEYS[1]) if v then redis.call("DEL", KEYS[1]) end return v`)

var renewLeaderScript = redis.NewScript(`if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("PEXPIRE", KEYS[1], ARGV[2]) end return 0`)

// deletes a key only when it still holds the token of this node
var releaseLeaderScript = redis.NewScript(`if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) end return 0`)

func clusterContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), clusterTimeout)
}

func getClusterNodeKey(id string) string {
	return clusterPrefix + "node:" + id
}

func getClusterDrainKey(id string) string {
	return clusterPrefix + "drain:" + id
}

func setClusterError(text string) {
	cluster.mu.Lock()
	defer cluster.mu.Unlock()
	if text != "" && text != cluster.err {
		logs.Error("cluster: %s", text)
	}
	cluster.err = text
}

func getClusterError() string {
	cluster.mu.RLock()
	defer cluster.mu.RUnlock()
	return cluster.err
}

func initClusterClient() bool {
	if cluster.client != nil {
		return true
	}
	if !conf.GetConfigBool("clusterMode") {
		return false
	}

	redisConfig := conf.GetRedisConfig()
	if redisConfig == nil {
		setClusterError("clusterMode needs Redis, set redisEndpoint in conf/app.conf, the node runs on its own")
		return false
	}

	cluster.redis = redisConfig.Addrs[0]
	if redisConfig.IsCluster {
		cluster.redis = fmt.Sprintf("%s (Redis Cluster, %d nodes)", redisConfig.Addrs[0], len(redisConfig.Addrs))
	}
	cluster.client = redis.NewUniversalClient(&redis.UniversalOptions{
		Addrs:    redisConfig.Addrs,
		Password: redisConfig.Password,
		DB:       redisConfig.Db,
		PoolSize: redisConfig.PoolSize,
	})
	return true
}

// LockClusterStartup makes the nodes that start at the same time create the tables and the built-in data one after
// another, two nodes doing it at once fail on each other's indexes. It returns the function that lets the next node go
func LockClusterStartup() func() {
	if !initClusterClient() {
		return func() {}
	}

	token := util.GenerateId()
	deadline := time.Now().Add(clusterStartupTtl)
	for time.Now().Before(deadline) {
		ctx, cancel := clusterContext()
		taken, err := cluster.client.SetNX(ctx, clusterStartupKey, token, clusterStartupTtl).Result()
		cancel()
		if err != nil {
			logs.Warn("cluster: the startup lock is not taken, Redis is not reachable: %s", err.Error())
			return func() {}
		}
		if taken {
			return func() {
				ctx, cancel := clusterContext()
				defer cancel()
				_ = releaseLeaderScript.Run(ctx, cluster.client, []string{clusterStartupKey}, token).Err()
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	logs.Warn("cluster: another node has been starting for %s, this node starts anyway", clusterStartupTtl)
	return func() {}
}

// InitCluster joins the cluster when clusterMode is on in conf/app.conf. It runs before the scheduled jobs start, so
// that only the leader runs them from the first time on
func InitCluster() {
	if !initClusterClient() {
		return
	}

	host, _ := os.Hostname()
	port := web.AppConfig.DefaultInt("httpport", 8000)
	name := conf.GetConfigString("clusterNodeName")
	if name == "" {
		name = fmt.Sprintf("%s:%d", host, port)
	}
	cluster.node = ClusterNode{
		Id:        util.GenerateId(),
		Name:      name,
		Host:      host,
		Port:      port,
		Pid:       os.Getpid(),
		StartTime: util.GetCurrentTime(),
	}
	if versionInfo, err := util.GetVersionInfo(); err == nil && versionInfo != nil {
		cluster.node.Version = versionInfo.Version
		cluster.node.CommitId = versionInfo.CommitId
	}

	object.IsClusterLeaderHook = isClusterLeader
	object.GetClusterStoreHook = getClusterStore
	object.PublishClusterEventHook = publishClusterEvent
	object.GetNodeHealthHook = getNodeHealth

	tickCluster()
	util.SafeGoroutine(func() {
		for range time.Tick(clusterTick) {
			tickCluster()
		}
	})
	util.SafeGoroutine(subscribeClusterEvents)
	handleClusterShutdown()
}

func tickCluster() {
	if err := edition.Require(edition.Enterprise, edition.FeatureCluster); err != nil {
		if cluster.active.Swap(false) {
			releaseClusterLeader()
		}
		setClusterError(err.Error())
		return
	}

	node := cluster.node
	node.LastSeenTime = util.GetCurrentTime()
	node.Goroutines = runtime.NumGoroutine()
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	node.MemoryUsed = memStats.Alloc

	ctx, cancel := clusterContext()
	defer cancel()

	draining, err := cluster.client.Exists(ctx, getClusterDrainKey(node.Id)).Result()
	if err != nil {
		setClusterError("Redis is not reachable: " + err.Error())
		return
	}
	node.IsDraining = draining > 0 || cluster.shuttingDown.Load()
	cluster.draining.Store(node.IsDraining)

	data, _ := json.Marshal(node)
	if err = cluster.client.Set(ctx, getClusterNodeKey(node.Id), data, clusterNodeTtl).Err(); err == nil {
		err = cluster.client.SAdd(ctx, clusterNodesKey, node.Id).Err()
	}
	if err != nil {
		setClusterError("Redis is not reachable: " + err.Error())
		return
	}

	if !cluster.active.Swap(true) {
		logs.Info("cluster: the node %s (%s) joined the cluster", node.Name, node.Id)
	}

	if node.IsDraining {
		releaseClusterLeader()
	} else if err = keepClusterLeader(ctx); err != nil {
		setClusterError("the leader is not elected: " + err.Error())
		return
	}
	setClusterError("")
}

// keepClusterLeader renews the leader key when the node holds it, or takes it when nobody does
func keepClusterLeader(ctx context.Context) error {
	id := cluster.node.Id
	if cluster.leaderUntil.Load() != 0 {
		renewed, err := renewLeaderScript.Run(ctx, cluster.client, []string{clusterLeaderKey}, id, clusterLeaderTtl.Milliseconds()).Int()
		if err != nil {
			return err
		}
		if renewed == 1 {
			cluster.leaderUntil.Store(time.Now().Add(clusterLeaderTtl - 2*clusterTick).UnixNano())
			return nil
		}
		cluster.leaderUntil.Store(0)
		logs.Info("cluster: the node %s is no longer the leader", cluster.node.Name)
	}

	taken, err := cluster.client.SetNX(ctx, clusterLeaderKey, id, clusterLeaderTtl).Result()
	if err != nil {
		return err
	}
	if taken {
		cluster.leaderUntil.Store(time.Now().Add(clusterLeaderTtl - 2*clusterTick).UnixNano())
		logs.Info("cluster: the node %s is the leader, it runs the scheduled jobs", cluster.node.Name)
	}
	return nil
}

func releaseClusterLeader() {
	if cluster.leaderUntil.Swap(0) == 0 {
		return
	}
	ctx, cancel := clusterContext()
	defer cancel()
	_ = releaseLeaderScript.Run(ctx, cluster.client, []string{clusterLeaderKey}, cluster.node.Id).Err()
}

// isClusterLeader tells whether the node runs the scheduled jobs: a node that is not in the cluster runs them all
func isClusterLeader() bool {
	if !cluster.active.Load() {
		return true
	}
	return time.Now().UnixNano() < cluster.leaderUntil.Load()
}

func getClusterStore() object.SharedStore {
	if !cluster.active.Load() {
		return nil
	}
	return redisSharedStore{}
}

func publishClusterEvent(kind string, key string) {
	if !cluster.active.Load() {
		return
	}
	data, _ := json.Marshal(clusterEvent{Node: cluster.node.Id, Kind: kind, Key: key})
	ctx, cancel := clusterContext()
	defer cancel()
	if err := cluster.client.Publish(ctx, clusterEventChannel, data).Err(); err != nil {
		logs.Error("cluster: the event %s: %s is not published: %s", kind, key, err.Error())
	}
}

func subscribeClusterEvents() {
	pubsub := cluster.client.Subscribe(context.Background(), clusterEventChannel)
	for message := range pubsub.Channel() {
		event := clusterEvent{}
		if err := json.Unmarshal([]byte(message.Payload), &event); err != nil {
			continue
		}
		if event.Node == cluster.node.Id || !cluster.active.Load() {
			continue
		}
		object.HandleClusterEvent(event.Kind, event.Key)
	}
}

func getNodeHealth() error {
	if !cluster.active.Load() {
		return nil
	}
	if cluster.draining.Load() {
		return errors.New("the node is being drained")
	}
	ctx, cancel := clusterContext()
	defer cancel()
	if err := object.GetOrmer().Engine.DB().PingContext(ctx); err != nil {
		return fmt.Errorf("the database is not reachable: %s", err.Error())
	}
	return nil
}

// handleClusterShutdown drains the node before it exits on SIGTERM: the health check fails first, so that the load
// balancer stops sending requests to it while the ones in flight finish
func handleClusterShutdown() {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, os.Interrupt)
	util.SafeGoroutine(func() {
		<-signals
		if cluster.active.Load() {
			seconds, err := conf.GetConfigInt64("clusterDrainSeconds")
			if err != nil || seconds < 0 {
				seconds = 10
			}
			logs.Info("cluster: the node %s is draining for %d seconds before it exits", cluster.node.Name, seconds)
			cluster.shuttingDown.Store(true)
			cluster.draining.Store(true)
			releaseClusterLeader()
			time.Sleep(time.Duration(seconds) * time.Second)

			ctx, cancel := clusterContext()
			_ = cluster.client.Del(ctx, getClusterNodeKey(cluster.node.Id)).Err()
			_ = cluster.client.SRem(ctx, clusterNodesKey, cluster.node.Id).Err()
			cancel()
		}
		os.Exit(0)
	})
}

func getClusterNodes(ctx context.Context) ([]*ClusterNode, string, error) {
	ids, err := cluster.client.SMembers(ctx, clusterNodesKey).Result()
	if err != nil {
		return nil, "", err
	}
	leader, err := cluster.client.Get(ctx, clusterLeaderKey).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, "", err
	}

	nodes := []*ClusterNode{}
	for _, id := range ids {
		data, err := cluster.client.Get(ctx, getClusterNodeKey(id)).Bytes()
		if errors.Is(err, redis.Nil) {
			// the node stopped sending heartbeats
			_ = cluster.client.SRem(ctx, clusterNodesKey, id).Err()
			continue
		} else if err != nil {
			return nil, "", err
		}
		node := &ClusterNode{}
		if json.Unmarshal(data, node) != nil {
			continue
		}
		draining, err := cluster.client.Exists(ctx, getClusterDrainKey(id)).Result()
		if err != nil {
			return nil, "", err
		}
		node.IsDraining = node.IsDraining || draining > 0
		node.IsLeader = node.Id == leader
		node.IsCurrent = node.Id == cluster.node.Id
		nodes = append(nodes, node)
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Name != nodes[j].Name {
			return nodes[i].Name < nodes[j].Name
		}
		return nodes[i].StartTime < nodes[j].StartTime
	})
	return nodes, leader, nil
}

func GetClusterStatus() *ClusterStatus {
	status := &ClusterStatus{
		Enabled: conf.GetConfigBool("clusterMode"),
		Active:  cluster.active.Load(),
		Error:   getClusterError(),
		NodeId:  cluster.node.Id,
		Redis:   cluster.redis,
		Nodes:   []*ClusterNode{},
	}
	if !status.Enabled || cluster.client == nil {
		return status
	}
	if !status.Active {
		// the node runs on its own, still show the other nodes that are in the cluster
		if edition.Require(edition.Enterprise, edition.FeatureCluster) != nil {
			return status
		}
	}

	ctx, cancel := clusterContext()
	defer cancel()
	nodes, leader, err := getClusterNodes(ctx)
	if err != nil {
		status.Error = "Redis is not reachable: " + err.Error()
		return status
	}
	status.Nodes = nodes
	status.Leader = leader

	versions := map[string]bool{}
	for _, node := range nodes {
		versions[node.Version+"/"+node.CommitId] = true
	}
	status.VersionSkew = len(versions) > 1
	return status
}

// SetClusterNodeDraining drains a node or takes it back: a draining node fails the health check and gives up being
// the leader, for a rolling upgrade
func SetClusterNodeDraining(id string, draining bool) error {
	if err := edition.Require(edition.Enterprise, edition.FeatureCluster); err != nil {
		return err
	}
	if !cluster.active.Load() {
		return errors.New("the node is not in a cluster")
	}

	ctx, cancel := clusterContext()
	defer cancel()
	exists, err := cluster.client.Exists(ctx, getClusterNodeKey(id)).Result()
	if err != nil {
		return err
	}
	if exists == 0 {
		return fmt.Errorf("the node %s is not in the cluster", id)
	}

	if !draining {
		return cluster.client.Del(ctx, getClusterDrainKey(id)).Err()
	}

	nodes, _, err := getClusterNodes(ctx)
	if err != nil {
		return err
	}
	serving := 0
	for _, node := range nodes {
		if !node.IsDraining && node.Id != id {
			serving++
		}
	}
	if serving == 0 {
		return errors.New("the last node that serves requests can not be drained")
	}
	return cluster.client.Set(ctx, getClusterDrainKey(id), "1", clusterDrainTtl).Err()
}

type redisSharedStore struct{}

func getSharedStoreKey(key string) string {
	return clusterPrefix + "shared:" + key
}

func (redisSharedStore) Set(key string, value []byte, ttl time.Duration) error {
	ctx, cancel := clusterContext()
	defer cancel()
	return cluster.client.Set(ctx, getSharedStoreKey(key), value, ttl).Err()
}

func (redisSharedStore) SetNX(key string, value []byte, ttl time.Duration) (bool, error) {
	ctx, cancel := clusterContext()
	defer cancel()
	return cluster.client.SetNX(ctx, getSharedStoreKey(key), value, ttl).Result()
}

func (redisSharedStore) Get(key string) ([]byte, bool, error) {
	ctx, cancel := clusterContext()
	defer cancel()
	data, err := cluster.client.Get(ctx, getSharedStoreKey(key)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// Take reads and deletes a value at once, GETDEL needs Redis 6.2 so it is a script
func (redisSharedStore) Take(key string) ([]byte, bool, error) {
	ctx, cancel := clusterContext()
	defer cancel()
	data, err := takeScript.Run(ctx, cluster.client, []string{getSharedStoreKey(key)}).Text()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	return []byte(data), true, nil
}

func (redisSharedStore) Delete(key string) error {
	ctx, cancel := clusterContext()
	defer cancel()
	return cluster.client.Del(ctx, getSharedStoreKey(key)).Err()
}
