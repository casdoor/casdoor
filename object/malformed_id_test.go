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
	"testing"
)

// TestCheckUserPermissionMalformedUserId verifies that CheckUserPermission returns an
// error instead of panicking when the userId is malformed (it must contain exactly one "/").
// Before the fix, util.GetOwnerFromId panicked on such input, which is reachable e.g. via
// POST /api/enforce?userId=<malformed> for any logged-in user.
func TestCheckUserPermissionMalformedUserId(t *testing.T) {
	malformedIds := []string{"malformed-id", "a/b/c", ""}

	for _, userId := range malformedIds {
		_, err := CheckUserPermission("admin/admin", userId, true, "en")
		if err == nil {
			t.Fatalf("CheckUserPermission(requestUserId=\"admin/admin\", userId=%q): expected an error for malformed userId, got nil", userId)
		}
	}
}

// TestGetSingleSessionMalformedId verifies that GetSingleSession returns an error
// instead of panicking on a session id without exactly two "/" separators.
func TestGetSingleSessionMalformedId(t *testing.T) {
	malformedIds := []string{"malformed-id", "a/b", "a/b/c/d"}

	for _, id := range malformedIds {
		_, err := GetSingleSession(id)
		if err == nil {
			t.Fatalf("GetSingleSession(id=%q): expected an error for malformed id, got nil", id)
		}
	}
}

// TestUpdateSessionMalformedId verifies that UpdateSession returns an error
// instead of panicking on a malformed session id.
func TestUpdateSessionMalformedId(t *testing.T) {
	malformedIds := []string{"malformed-id", "a/b"}

	for _, id := range malformedIds {
		_, err := UpdateSession(id, &Session{})
		if err == nil {
			t.Fatalf("UpdateSession(id=%q): expected an error for malformed id, got nil", id)
		}
	}
}

// TestDeleteSessionMalformedId verifies that DeleteSession returns an error
// instead of panicking on a malformed session id.
func TestDeleteSessionMalformedId(t *testing.T) {
	malformedIds := []string{"malformed-id", "a/b"}

	for _, id := range malformedIds {
		_, err := DeleteSession(id, "")
		if err == nil {
			t.Fatalf("DeleteSession(id=%q): expected an error for malformed id, got nil", id)
		}
	}
}
