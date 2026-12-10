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

package controllers

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// the reason a sign-in failed after the provider code was redeemed, shown again when the same code is posted again
const providerCodeFailureTtl = 10 * time.Minute

type providerCodeFailure struct {
	code      string
	msg       string
	expiredAt time.Time
}

var (
	providerCodeFailures     = map[string]providerCodeFailure{}
	providerCodeFailuresLock sync.Mutex
)

func getProviderCodeKey(providerId string, code string) string {
	sum := sha256.Sum256([]byte(providerId + "\x00" + code))
	return hex.EncodeToString(sum[:])
}

func (c *ApiController) rememberProviderCodeFailure(key string) {
	resp, ok := c.Data["json"].(*Response)
	if !ok || resp == nil || resp.Status != "error" || resp.Msg == "" {
		return
	}

	now := time.Now()
	providerCodeFailuresLock.Lock()
	defer providerCodeFailuresLock.Unlock()
	for k, v := range providerCodeFailures {
		if now.After(v.expiredAt) {
			delete(providerCodeFailures, k)
		}
	}
	providerCodeFailures[key] = providerCodeFailure{code: resp.Code, msg: resp.Msg, expiredAt: now.Add(providerCodeFailureTtl)}
}

func getProviderCodeFailure(key string) (providerCodeFailure, bool) {
	providerCodeFailuresLock.Lock()
	defer providerCodeFailuresLock.Unlock()
	failure, ok := providerCodeFailures[key]
	if !ok || time.Now().After(failure.expiredAt) {
		return providerCodeFailure{}, false
	}
	return failure, true
}
