// Copyright 2021 The Casdoor Authors. All Rights Reserved.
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
	"fmt"
	"strings"
	"time"

	"github.com/casdoor/casdoor/util"
)

type OriginalUser = User

func (syncer *Syncer) getOriginalUsers() ([]*OriginalUser, error) {
	provider := GetSyncerProvider(syncer)
	return provider.GetOriginalUsers()
}

func (syncer *Syncer) addUser(user *OriginalUser) (bool, error) {
	provider := GetSyncerProvider(syncer)
	return provider.AddUser(user)
}

func (syncer *Syncer) getCasdoorColumns() []string {
	res := []string{}
	for _, tableColumn := range syncer.TableColumns {
		if tableColumn.CasdoorName != "Id" {
			v := util.CamelToSnakeCase(tableColumn.CasdoorName)
			// CasdoorName is org-admin controlled and these values become column names in
			// an UPDATE SET clause, so drop anything that is not a plain SQL identifier.
			if !util.FilterSQLIdentifier(v) {
				continue
			}
			res = append(res, v)
		}
	}
	return res
}

// managesForbidden reports whether the syncer reads the account status from the upstream directory into IsForbidden
func (syncer *Syncer) managesForbidden() bool {
	switch syncer.Type {
	case "WeCom", "DingTalk", "Lark", "Okta", "SCIM", "Azure AD", "Google Workspace", "Active Directory", "AWS IAM", "Keycloak":
		return true
	default:
		return false
	}
}

func (syncer *Syncer) updateUser(user *OriginalUser) (bool, error) {
	provider := GetSyncerProvider(syncer)
	return provider.UpdateUser(user)
}

func (syncer *Syncer) updateUserForOriginalFields(user *User, key string) (bool, error) {
	var err error
	oldUser := User{}

	// key is the snake_cased CasdoorName of the syncer's key column, which an org admin
	// controls, and it is concatenated into the WHERE clause below, so reject any value
	// that is not a plain SQL identifier to keep it from injecting SQL into Casdoor's DB.
	if !util.FilterSQLIdentifier(key) {
		return false, fmt.Errorf("object.updateUserForOriginalFields() error: invalid key field: %s", key)
	}

	existed, err := ormer.Engine.Where(key+" = ? and owner = ?", syncer.getUserValue(user, key), user.Owner).Get(&oldUser)
	if err != nil {
		return false, err
	}
	if !existed {
		return false, nil
	}

	if user.Avatar != oldUser.Avatar && user.Avatar != "" {
		user.PermanentAvatar, err = getPermanentAvatarUrl(user.Owner, user.Name, user.Avatar, true)
		if err != nil {
			return false, err
		}
	}

	columns := syncer.getCasdoorColumns()
	columns = append(columns, "affiliation", "hash", "pre_hash")

	// Skip password-related columns when the incoming user has no password data.
	// API-based syncers (DingTalk, WeCom, Lark, etc.) do not provide passwords,
	// so updating these columns would wipe out locally set passwords.
	if user.Password == "" {
		filtered := make([]string, 0, len(columns))
		for _, col := range columns {
			if col != "password" && col != "password_salt" && col != "password_type" {
				filtered = append(filtered, col)
			}
		}
		columns = filtered
	}

	// Add provider-specific field for API-based syncers to enable login binding
	// This allows synced users to login via their provider accounts
	switch syncer.Type {
	case "WeCom":
		columns = append(columns, "wecom")
	case "DingTalk":
		columns = append(columns, "dingtalk")
	case "Lark":
		columns = append(columns, "lark")
	}

	if syncer.managesForbidden() && !util.InSlice(columns, "is_forbidden") {
		columns = append(columns, "is_forbidden")
	}

	// syncUserGroups() updates the groups of these syncers, keeping the groups assigned in Casdoor
	if syncer.syncsUserGroups() {
		columns = util.DeleteVal(columns, "groups")
	}

	affected, err := ormer.Engine.Where(key+" = ? and owner = ?", syncer.getUserValue(&oldUser, key), oldUser.Owner).Cols(columns...).Update(user)
	if err != nil {
		return false, err
	}

	if affected != 0 {
		if util.InSlice(columns, "groups") {
			_, err = userEnforcer.UpdateGroupsForUser(user.GetId(), user.Groups)
			if err != nil {
				return true, err
			}
		}

		triggerUserForbiddenWebhook(&oldUser, user, columns)
		triggerUserDeletedWebhook(&oldUser, user, columns)

		// A user disabled in the upstream directory is forced offline like one forbidden by an admin
		if isUserAccessRevoked(&oldUser, user, columns) {
			err = TerminateUserAccess(&oldUser)
			if err != nil {
				return true, err
			}
		}
	}

	return affected != 0, nil
}

func (syncer *Syncer) calculateHash(user *OriginalUser) string {
	values := []string{}
	m := syncer.GetMapFromOriginalUser(user)
	for _, tableColumn := range syncer.TableColumns {
		if tableColumn.IsHashed {
			values = append(values, m[tableColumn.Name])
		}
	}
	if syncer.managesForbidden() {
		values = append(values, m["IsForbidden"])
	}

	s := strings.Join(values, "|")
	return util.GetMd5Hash(s)
}

func (syncer *Syncer) initAdapter() error {
	provider := GetSyncerProvider(syncer)
	return provider.InitAdapter()
}

func RunSyncUsersJob() {
	syncers, err := GetSyncers("admin")
	if err != nil {
		fmt.Printf("RunSyncUsersJob() error: %s\n", err.Error())
		return
	}

	// A failing syncer must not stop the others; its error is already in its error text
	for _, syncer := range syncers {
		if ShouldRunScheduledJob() {
			err = addSyncerJob(syncer)
		} else {
			err = scheduleSyncerJob(syncer)
		}
		if err != nil {
			fmt.Printf("RunSyncUsersJob() failed to start syncer [%s]: %s\n", syncer.GetId(), err.Error())
		}
	}

	time.Sleep(time.Duration(1<<63 - 1))
}
