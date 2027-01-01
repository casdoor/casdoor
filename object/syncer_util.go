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
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/casdoor/casdoor/util"
)

type Credential struct {
	Value string `json:"value"`
	Salt  string `json:"salt"`
}

func (syncer *Syncer) getHttpClient() *http.Client {
	if !IsIntranetTrusted(syncer.Organization) {
		return util.NewInternetOnlyHttpClient(30 * time.Second)
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// Helper function to unmarshal JSON string into a target interface
func unmarshalJSON(value string, target interface{}) error {
	if value == "" {
		return nil
	}
	return json.Unmarshal([]byte(value), target)
}

// Helper function to marshal data to JSON string
func marshalToJSONString(data interface{}) string {
	if data == nil {
		return ""
	}

	v := reflect.ValueOf(data)
	// Check if the value is valid and can be nil
	if !v.IsValid() {
		return ""
	}

	// Check if it's a nillable type (pointer, slice, map, channel, function, interface) and is nil
	switch v.Kind() {
	case reflect.Ptr, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func, reflect.Interface:
		if v.IsNil() {
			return ""
		}
	}

	// Check if it's a slice and if so, check if it's empty
	// Return empty string for empty slices to indicate "no data" for syncer purposes
	if v.Kind() == reflect.Slice && v.Len() == 0 {
		return ""
	}

	if jsonData, err := json.Marshal(data); err == nil {
		return string(jsonData)
	}
	return ""
}

func (syncer *Syncer) getFullAvatarUrl(avatar string) string {
	if syncer.AvatarBaseUrl == "" {
		return avatar
	}

	if !strings.HasPrefix(avatar, "http") {
		return fmt.Sprintf("%s%s", syncer.AvatarBaseUrl, avatar)
	}
	return avatar
}

func (syncer *Syncer) getPartialAvatarUrl(avatar string) string {
	if strings.HasPrefix(avatar, syncer.AvatarBaseUrl) {
		return avatar[len(syncer.AvatarBaseUrl):]
	}
	return avatar
}

func (syncer *Syncer) createUserFromOriginalUser(originalUser *OriginalUser, affiliationMap map[int]string) *User {
	user := *originalUser
	user.Owner = syncer.Organization

	if user.Name == "" {
		user.Name = originalUser.Id
	}

	if user.CreatedTime == "" {
		user.CreatedTime = util.GetCurrentTime()
	}

	if user.Type == "" {
		user.Type = "normal-user"
	}

	user.Avatar = syncer.getFullAvatarUrl(user.Avatar)

	if affiliationMap != nil {
		if originalUser.Score != 0 {
			affiliation, ok := affiliationMap[originalUser.Score]
			if !ok {
				panic(fmt.Sprintf("Affiliation not found: %d", originalUser.Score))
			}
			user.Affiliation = affiliation
		}
	}

	if user.Properties == nil {
		user.Properties = map[string]string{}
	}

	if user.RegisterType == "" {
		user.RegisterType = "Add Users"
		user.RegisterSource = fmt.Sprintf("%s/%s", syncer.Organization, syncer.Name)
	}

	return &user
}

func (syncer *Syncer) createOriginalUserFromUser(user *User) *OriginalUser {
	originalUser := *user
	originalUser.Avatar = syncer.getPartialAvatarUrl(user.Avatar)
	return &originalUser
}

func (syncer *Syncer) setUserByKeyValue(user *User, key string, value string) {
	switch key {
	case "Name":
		user.Name = value
	case "CreatedTime":
		user.CreatedTime = value
	case "UpdatedTime":
		user.UpdatedTime = value
	case "DeletedTime":
		user.DeletedTime = value
	case "Id":
		user.Id = value
	case "Type":
		user.Type = value
	case "Password":
		user.Password = value
	case "PasswordSalt":
		user.PasswordSalt = value
	case "DisplayName":
		user.DisplayName = value
	case "FirstName":
		user.FirstName = value
	case "LastName":
		user.LastName = value
	case "Avatar":
		user.Avatar = syncer.getPartialAvatarUrl(value)
	case "PermanentAvatar":
		user.PermanentAvatar = value
	case "Email":
		user.Email = value
	case "EmailVerified":
		user.EmailVerified = util.ParseBool(value)
	case "Phone":
		user.Phone = value
	case "Location":
		user.Location = value
	case "Address":
		user.Address = []string{value}
	case "Affiliation":
		user.Affiliation = value
	case "Title":
		user.Title = value
	case "IdCardType":
		user.IdCardType = value
	case "IdCard":
		user.IdCard = value
	case "Homepage":
		user.Homepage = value
	case "Bio":
		user.Bio = value
	case "Tag":
		user.Tag = value
	case "Region":
		user.Region = value
	case "Language":
		user.Language = value
	case "Gender":
		user.Gender = value
	case "Birthday":
		user.Birthday = value
	case "Education":
		user.Education = value
	case "UidNumber":
		user.UidNumber = util.ParseInt(value)
	case "Score":
		user.Score = util.ParseInt(value)
	case "Ranking":
		user.Ranking = util.ParseInt(value)
	case "IsDefaultAvatar":
		user.IsDefaultAvatar = util.ParseBool(value)
	case "IsOnline":
		user.IsOnline = util.ParseBool(value)
	case "IsAdmin":
		user.IsAdmin = util.ParseBool(value)
	case "IsForbidden":
		user.IsForbidden = util.ParseBool(value)
	case "IsDeleted":
		user.IsDeleted = util.ParseBool(value)
	case "CreatedIp":
		user.CreatedIp = value
	case "PreferredMfaType":
		user.PreferredMfaType = value
	case "TotpSecret":
		user.TotpSecret = value
	case "SignupApplication":
		user.SignupApplication = value
	case "MfaPhoneEnabled":
		user.MfaPhoneEnabled = util.ParseBool(value)
	case "MfaEmailEnabled":
		user.MfaEmailEnabled = util.ParseBool(value)
	case "RecoveryCodes":
		user.RecoveryCodes = strings.Split(value, ",")
	case "ExternalId":
		user.ExternalId = value
	case "PasswordType":
		user.PasswordType = value
	case "AvatarType":
		user.AvatarType = value
	case "CountryCode":
		user.CountryCode = value
	case "RealName":
		user.RealName = value
	case "IsVerified":
		user.IsVerified = util.ParseBool(value)
	case "MfaRadiusEnabled":
		user.MfaRadiusEnabled = util.ParseBool(value)
	case "MfaRadiusUsername":
		user.MfaRadiusUsername = value
	case "MfaRadiusProvider":
		user.MfaRadiusProvider = value
	case "MfaPushEnabled":
		user.MfaPushEnabled = util.ParseBool(value)
	case "MfaPushReceiver":
		user.MfaPushReceiver = value
	case "MfaPushProvider":
		user.MfaPushProvider = value
	case "Invitation":
		user.Invitation = value
	case "InvitationCode":
		user.InvitationCode = value
	case "Ldap":
		user.Ldap = value
	case "LastSigninTime":
		user.LastSigninTime = value
	case "LastSigninIp":
		user.LastSigninIp = value
	case "LastChangePasswordTime":
		user.LastChangePasswordTime = value
	case "LastSigninWrongTime":
		user.LastSigninWrongTime = value
	case "SigninWrongTimes":
		user.SigninWrongTimes = util.ParseInt(value)
	case "NeedUpdatePassword":
		user.NeedUpdatePassword = util.ParseBool(value)
	case "IpWhitelist":
		user.IpWhitelist = value
	case "MfaRememberDeadline":
		user.MfaRememberDeadline = value
	case "WebauthnCredentials":
		_ = unmarshalJSON(value, &user.WebauthnCredentials)
	case "FaceIds":
		_ = unmarshalJSON(value, &user.FaceIds)
	case "ManagedAccounts":
		_ = unmarshalJSON(value, &user.ManagedAccounts)
	case "MfaAccounts":
		_ = unmarshalJSON(value, &user.MfaAccounts)
	case "MfaItems":
		_ = unmarshalJSON(value, &user.MfaItems)
	case "Addresses":
		_ = unmarshalJSON(value, &user.Addresses)
	case "Groups":
		user.Groups = []string{}
		for _, group := range strings.Split(value, ",") {
			if group = strings.TrimSpace(group); group != "" {
				user.Groups = append(user.Groups, group)
			}
		}
	}
}

var (
	userJsonFieldIndexes     map[string]int
	userJsonFieldIndexesOnce sync.Once
)

func getUserJsonFieldIndex(name string) (int, bool) {
	userJsonFieldIndexesOnce.Do(func() {
		userJsonFieldIndexes = map[string]int{}
		userType := reflect.TypeOf(User{})
		for i := 0; i < userType.NumField(); i++ {
			field := userType.Field(i)
			tag := field.Tag.Get("json")
			if tag == "-" || !field.IsExported() {
				continue
			}

			jsonName := strings.Split(tag, ",")[0]
			if jsonName == "" {
				jsonName = field.Name
			}
			userJsonFieldIndexes[jsonName] = i
		}
	})

	index, ok := userJsonFieldIndexes[name]
	return index, ok
}

func (syncer *Syncer) getUserValue(user *User, key string) string {
	index, ok := getUserJsonFieldIndex(util.SnakeToCamel(key))
	if !ok {
		return user.Id
	}

	value := reflect.ValueOf(user).Elem().Field(index)
	switch value.Kind() {
	case reflect.String:
		return value.String()
	case reflect.Bool:
		return strconv.FormatBool(value.Bool())
	default:
		return user.Id
	}
}

func (syncer *Syncer) getOriginalUsersFromMap(results []map[string]sql.NullString) []*OriginalUser {
	users := []*OriginalUser{}
	for _, result := range results {
		originalUser := &OriginalUser{
			Address:    []string{},
			Properties: map[string]string{},
			Groups:     []string{},
		}

		for _, tableColumn := range syncer.TableColumns {
			tableColumnName := tableColumn.Name
			if syncer.Type == "Keycloak" && syncer.DatabaseType == "postgres" {
				tableColumnName = strings.ToLower(tableColumnName)
			}

			value := ""
			if strings.Contains(tableColumnName, "+") {
				names := strings.Split(tableColumnName, "+")
				var values []string
				for _, name := range names {
					values = append(values, result[strings.Trim(name, " ")].String)
				}
				value = strings.Join(values, " ")
			} else {
				value = result[tableColumnName].String
			}
			syncer.setUserByKeyValue(originalUser, tableColumn.CasdoorName, value)
		}

		if syncer.Type == "Keycloak" {
			// query and set password and password salt from credential table
			credentialResult, err := syncer.Ormer.Engine.QueryString("select * from credential where type = 'password' and user_id = ?", originalUser.Id)
			if err == nil && len(credentialResult) > 0 {
				credential := Credential{}
				if err := json.Unmarshal([]byte(credentialResult[0]["SECRET_DATA"]), &credential); err == nil {
					originalUser.Password = credential.Value
					originalUser.PasswordSalt = credential.Salt
				}
			}
			// query and set signup application from user group table
			groupResult, err := syncer.Ormer.Engine.QueryString("select name from keycloak_group where id = "+
				"(select group_id as gid from user_group_membership where user_id = ?)", originalUser.Id)
			if err == nil && len(groupResult) > 0 {
				originalUser.SignupApplication = groupResult[0]["name"]
			}
			// create time
			if i, err := strconv.ParseInt(originalUser.CreatedTime, 10, 64); err == nil {
				tm := time.Unix(i/int64(1000), 0)
				originalUser.CreatedTime = tm.Format("2006-01-02T15:04:05+08:00")
			}
			// enable
			value, ok := result["ENABLED"]
			if ok {
				originalUser.IsForbidden = !util.ParseBool(value.String)
			} else {
				originalUser.IsForbidden = !util.ParseBool(result["enabled"].String)
			}
		}

		users = append(users, originalUser)
	}
	return users
}

func (syncer *Syncer) GetMapFromOriginalUser(user *OriginalUser) map[string]string {
	m := map[string]string{}
	m["Name"] = user.Name
	m["CreatedTime"] = user.CreatedTime
	m["UpdatedTime"] = user.UpdatedTime
	m["DeletedTime"] = user.DeletedTime
	m["Id"] = user.Id
	m["Type"] = user.Type
	m["Password"] = user.Password
	m["PasswordSalt"] = user.PasswordSalt
	m["DisplayName"] = user.DisplayName
	m["FirstName"] = user.FirstName
	m["LastName"] = user.LastName
	m["Avatar"] = syncer.getFullAvatarUrl(user.Avatar)
	m["PermanentAvatar"] = user.PermanentAvatar
	m["Email"] = user.Email
	m["EmailVerified"] = util.BoolToString(user.EmailVerified)
	m["Phone"] = user.Phone
	m["Location"] = user.Location
	m["Address"] = strings.Join(user.Address, "|")
	m["Affiliation"] = user.Affiliation
	m["Title"] = user.Title
	m["IdCardType"] = user.IdCardType
	m["IdCard"] = user.IdCard
	m["Homepage"] = user.Homepage
	m["Bio"] = user.Bio
	m["Tag"] = user.Tag
	m["Region"] = user.Region
	m["Language"] = user.Language
	m["Gender"] = user.Gender
	m["Birthday"] = user.Birthday
	m["Education"] = user.Education
	m["UidNumber"] = strconv.Itoa(user.UidNumber)
	m["Score"] = strconv.Itoa(user.Score)
	m["Ranking"] = strconv.Itoa(user.Ranking)
	m["IsDefaultAvatar"] = util.BoolToString(user.IsDefaultAvatar)
	m["IsOnline"] = util.BoolToString(user.IsOnline)
	m["IsAdmin"] = util.BoolToString(user.IsAdmin)
	m["IsForbidden"] = util.BoolToString(user.IsForbidden)
	m["IsDeleted"] = util.BoolToString(user.IsDeleted)
	m["CreatedIp"] = user.CreatedIp
	m["PreferredMfaType"] = user.PreferredMfaType
	m["TotpSecret"] = user.TotpSecret
	m["SignupApplication"] = user.SignupApplication
	m["MfaPhoneEnabled"] = util.BoolToString(user.MfaPhoneEnabled)
	m["MfaEmailEnabled"] = util.BoolToString(user.MfaEmailEnabled)
	m["RecoveryCodes"] = strings.Join(user.RecoveryCodes, ",")
	m["ExternalId"] = user.ExternalId
	m["PasswordType"] = user.PasswordType
	m["AvatarType"] = user.AvatarType
	m["CountryCode"] = user.CountryCode
	m["RealName"] = user.RealName
	m["IsVerified"] = util.BoolToString(user.IsVerified)
	m["MfaRadiusEnabled"] = util.BoolToString(user.MfaRadiusEnabled)
	m["MfaRadiusUsername"] = user.MfaRadiusUsername
	m["MfaRadiusProvider"] = user.MfaRadiusProvider
	m["MfaPushEnabled"] = util.BoolToString(user.MfaPushEnabled)
	m["MfaPushReceiver"] = user.MfaPushReceiver
	m["MfaPushProvider"] = user.MfaPushProvider
	m["Invitation"] = user.Invitation
	m["InvitationCode"] = user.InvitationCode
	m["Ldap"] = user.Ldap
	m["LastSigninTime"] = user.LastSigninTime
	m["LastSigninIp"] = user.LastSigninIp
	m["LastChangePasswordTime"] = user.LastChangePasswordTime
	m["LastSigninWrongTime"] = user.LastSigninWrongTime
	m["SigninWrongTimes"] = strconv.Itoa(user.SigninWrongTimes)
	m["NeedUpdatePassword"] = util.BoolToString(user.NeedUpdatePassword)
	m["IpWhitelist"] = user.IpWhitelist
	m["MfaRememberDeadline"] = user.MfaRememberDeadline
	m["WebauthnCredentials"] = marshalToJSONString(user.WebauthnCredentials)
	m["FaceIds"] = marshalToJSONString(user.FaceIds)
	m["ManagedAccounts"] = marshalToJSONString(user.ManagedAccounts)
	m["MfaAccounts"] = marshalToJSONString(user.MfaAccounts)
	m["MfaItems"] = marshalToJSONString(user.MfaItems)
	m["Addresses"] = marshalToJSONString(user.Addresses)

	// Sorted so that only a change of the membership changes the hash
	groups := append([]string{}, user.Groups...)
	sort.Strings(groups)
	m["Groups"] = strings.Join(groups, ",")

	m2 := map[string]string{}
	for _, tableColumn := range syncer.TableColumns {
		m2[tableColumn.Name] = m[tableColumn.CasdoorName]
	}

	return m2
}

func (syncer *Syncer) getSqlSetStringFromMap(m map[string]string) string {
	typeMap := syncer.getTableColumnsTypeMap()

	tokens := []string{}
	for k, v := range m {
		token := fmt.Sprintf("%s = %s", k, v)
		if typeMap[k] == "string" {
			token = fmt.Sprintf("%s = '%s'", k, v)
		}

		tokens = append(tokens, token)
	}
	return strings.Join(tokens, ", ")
}
