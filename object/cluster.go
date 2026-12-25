// Copyright 2026 The Casdoor Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package object

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/beego/beego/v2/core/logs"
)

// SharedStore keeps the short-lived values that a request on one node creates and a request on another node reads,
// e.g. a CAS ticket, for all the nodes of a cluster
type SharedStore interface {
	Set(key string, value []byte, ttl time.Duration) error
	SetNX(key string, value []byte, ttl time.Duration) (bool, error)
	Get(key string) ([]byte, bool, error)
	Take(key string) ([]byte, bool, error)
	Delete(key string) error
}

// The hooks of the cluster mode of the enterprise edition. Without them a Casdoor runs as a single node: it runs every
// scheduled job itself and keeps the short-lived values in memory
var (
	GetClusterStoreHook     func() SharedStore
	IsClusterLeaderHook     func() bool
	PublishClusterEventHook func(kind string, key string)
	GetNodeHealthHook       func() error
)

// ShouldRunScheduledJob tells whether this node runs the scheduled jobs that must run once per deployment, like
// delivering the webhook events or running the syncers: in a cluster only the leader node does
func ShouldRunScheduledJob() bool {
	return IsClusterLeaderHook == nil || IsClusterLeaderHook()
}

func getClusterStore() SharedStore {
	if GetClusterStoreHook == nil {
		return nil
	}
	return GetClusterStoreHook()
}

func GetNodeHealth() error {
	if GetNodeHealthHook == nil {
		return nil
	}
	return GetNodeHealthHook()
}

var (
	clusterEventHandlersMu sync.RWMutex
	clusterEventHandlers   = map[string]func(key string){}
)

// RegisterClusterEvent registers what a node does when another node changed something it keeps in memory, e.g. a cache
func RegisterClusterEvent(kind string, handler func(key string)) {
	clusterEventHandlersMu.Lock()
	defer clusterEventHandlersMu.Unlock()
	clusterEventHandlers[kind] = handler
}

// HandleClusterEvent handles an event that another node of the cluster published
func HandleClusterEvent(kind string, key string) {
	clusterEventHandlersMu.RLock()
	handler, ok := clusterEventHandlers[kind]
	clusterEventHandlersMu.RUnlock()
	if !ok {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			logs.Error("the cluster event %s: %s failed: %v", kind, key, r)
		}
	}()
	handler(key)
}

// NotifyCluster tells the other nodes of the cluster to handle the event as this node just did
func NotifyCluster(kind string, key string) {
	if PublishClusterEventHook != nil {
		PublishClusterEventHook(kind, key)
	}
}

type sharedEntry[V any] struct {
	value      V
	expireTime time.Time
}

// sharedMap keeps short-lived values by key, in memory, or in the shared store when the node is in a cluster
type sharedMap[V any] struct {
	kind  string
	mu    sync.Mutex
	items map[string]*sharedEntry[V]
}

var (
	sharedMapsMu      sync.Mutex
	sharedMaps        []interface{ removeExpired() }
	sharedMapsCleanup sync.Once
)

func newSharedMap[V any](kind string) *sharedMap[V] {
	m := &sharedMap[V]{kind: kind, items: map[string]*sharedEntry[V]{}}

	sharedMapsMu.Lock()
	sharedMaps = append(sharedMaps, m)
	sharedMapsMu.Unlock()

	sharedMapsCleanup.Do(func() {
		go func() {
			for range time.Tick(time.Minute) {
				sharedMapsMu.Lock()
				maps := append([]interface{ removeExpired() }{}, sharedMaps...)
				sharedMapsMu.Unlock()
				for _, item := range maps {
					item.removeExpired()
				}
			}
		}()
	})
	return m
}

func (m *sharedMap[V]) storeKey(key string) string {
	return m.kind + ":" + key
}

func (m *sharedMap[V]) decode(data []byte) (V, bool) {
	var value V
	if err := json.Unmarshal(data, &value); err != nil {
		logs.Error("the shared %s is malformed: %s", m.kind, err.Error())
		return value, false
	}
	return value, true
}

func (m *sharedMap[V]) removeExpired() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for key, entry := range m.items {
		if now.After(entry.expireTime) {
			delete(m.items, key)
		}
	}
}

func (m *sharedMap[V]) isExpired(entry *sharedEntry[V]) bool {
	return time.Now().After(entry.expireTime)
}

func (m *sharedMap[V]) Store(key string, value V, ttl time.Duration) {
	if store := getClusterStore(); store != nil {
		data, err := json.Marshal(value)
		if err == nil {
			err = store.Set(m.storeKey(key), data, ttl)
		}
		if err != nil {
			logs.Error("the shared %s is not stored: %s", m.kind, err.Error())
		}
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[key] = &sharedEntry[V]{value: value, expireTime: time.Now().Add(ttl)}
}

// StoreIfAbsent stores the value unless the key is already there, and tells whether it did
func (m *sharedMap[V]) StoreIfAbsent(key string, value V, ttl time.Duration) bool {
	if store := getClusterStore(); store != nil {
		data, err := json.Marshal(value)
		if err != nil {
			return false
		}
		ok, err := store.SetNX(m.storeKey(key), data, ttl)
		if err != nil {
			logs.Error("the shared %s is not stored: %s", m.kind, err.Error())
			return false
		}
		return ok
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if entry, ok := m.items[key]; ok && !m.isExpired(entry) {
		return false
	}
	m.items[key] = &sharedEntry[V]{value: value, expireTime: time.Now().Add(ttl)}
	return true
}

func (m *sharedMap[V]) Load(key string) (V, bool) {
	if store := getClusterStore(); store != nil {
		data, ok, err := store.Get(m.storeKey(key))
		if err != nil {
			logs.Error("the shared %s is not read: %s", m.kind, err.Error())
		}
		if !ok {
			var zero V
			return zero, false
		}
		return m.decode(data)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.items[key]
	if !ok || m.isExpired(entry) {
		var zero V
		return zero, false
	}
	return entry.value, true
}

// LoadAndDelete reads a value and removes it, so that only one request, on any node, gets it
func (m *sharedMap[V]) LoadAndDelete(key string) (V, bool) {
	if store := getClusterStore(); store != nil {
		data, ok, err := store.Take(m.storeKey(key))
		if err != nil {
			logs.Error("the shared %s is not read: %s", m.kind, err.Error())
		}
		if !ok {
			var zero V
			return zero, false
		}
		return m.decode(data)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.items[key]
	delete(m.items, key)
	if !ok || m.isExpired(entry) {
		var zero V
		return zero, false
	}
	return entry.value, true
}

func (m *sharedMap[V]) Delete(key string) {
	if store := getClusterStore(); store != nil {
		if err := store.Delete(m.storeKey(key)); err != nil {
			logs.Error("the shared %s is not deleted: %s", m.kind, err.Error())
		}
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, key)
}
