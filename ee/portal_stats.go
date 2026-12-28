// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package ee

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/casdoor/casdoor/object"
)

// PortalEntryStat is how often the users of an organization opened an entry of its portal
type PortalEntryStat struct {
	Key       string `json:"key"`
	Opens     int    `json:"opens"`
	Users     int    `json:"users"`
	LastTime  string `json:"lastTime"`
	DailyOpen []int  `json:"dailyOpen"`
}

type PortalStats struct {
	Days        int                `json:"days"`
	Opens       int                `json:"opens"`
	ActiveUsers int                `json:"activeUsers"`
	Entries     []*PortalEntryStat `json:"entries"`
}

// GetPortalStats counts the entries the users of the organization opened from the portal in the last days, from the
// records of the "open-portal-entry" calls
func GetPortalStats(owner string, days int) (*PortalStats, error) {
	now := time.Now()
	since := now.AddDate(0, 0, -days)

	records := []*object.Record{}
	err := object.GetOrmer().Engine.Cols("created_time", "user", "object", "status_code").
		Where("owner = ? and action = ? and created_time >= ?", owner, "open-portal-entry", since.Format(time.RFC3339)).
		Find(&records)
	if err != nil {
		return nil, err
	}

	stats := map[string]*PortalEntryStat{}
	entryUsers := map[string]map[string]bool{}
	allUsers := map[string]bool{}
	res := &PortalStats{Days: days, Entries: []*PortalEntryStat{}}
	for _, record := range records {
		if record.StatusCode != 0 && record.StatusCode != 200 {
			continue
		}

		var entry struct {
			Key string `json:"key"`
		}
		if json.Unmarshal([]byte(record.Object), &entry) != nil || entry.Key == "" {
			continue
		}

		createdTime, err := time.Parse(time.RFC3339, record.CreatedTime)
		if err != nil || createdTime.Before(since) {
			continue
		}

		stat, ok := stats[entry.Key]
		if !ok {
			stat = &PortalEntryStat{Key: entry.Key, DailyOpen: make([]int, days)}
			stats[entry.Key] = stat
			entryUsers[entry.Key] = map[string]bool{}
			res.Entries = append(res.Entries, stat)
		}

		stat.Opens++
		if record.CreatedTime > stat.LastTime {
			stat.LastTime = record.CreatedTime
		}
		day := days - 1 - int(now.Sub(createdTime).Hours()/24)
		if day >= 0 && day < days {
			stat.DailyOpen[day]++
		}
		entryUsers[entry.Key][record.User] = true
		allUsers[record.User] = true
		res.Opens++
	}

	for _, stat := range res.Entries {
		stat.Users = len(entryUsers[stat.Key])
	}
	res.ActiveUsers = len(allUsers)

	sort.SliceStable(res.Entries, func(i, j int) bool {
		return res.Entries[i].Opens > res.Entries[j].Opens
	})
	return res, nil
}
