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
	"strings"

	"github.com/casdoor/casdoor/idp"
	"golang.org/x/oauth2"
)

func (p *Provider) IsWeComInternal() bool {
	return p.Category == "OAuth" && p.Type == "WeCom" && p.SubType == "Internal"
}

func (p *Provider) SetWeComOAuthProperties(organization *Organization, user *User, info *idp.UserInfo, token *oauth2.Token) (bool, error) {
	profile := &idp.UserInfo{Id: info.Id, Username: info.Username, DisplayName: info.DisplayName}
	if user.Avatar == "" {
		profile.AvatarUrl = info.AvatarUrl
	}

	// Email and phone are MFA destinations; syncing a profile must not change an enrolled factor.
	email := strings.ToLower(info.Email)
	if user.Email == email {
		profile.Email = email
	} else if user.Email == "" && !user.MfaEmailEnabled {
		existing, err := GetUserByFieldIgnoreCase(user.Owner, "email", email)
		if err != nil {
			return false, err
		}
		if existing == nil || existing.GetId() == user.GetId() {
			profile.Email = email
			user.EmailVerified = false
		}
	}

	countryCode := info.CountryCode
	if user.CountryCode != "" && countryCode == "" {
		countryCode = user.CountryCode
	}
	if user.Phone == "" && info.Phone != "" && !user.MfaPhoneEnabled && (user.CountryCode == "" || user.CountryCode == countryCode) {
		existing, err := GetUserByPhoneAndCountryCode(user.Owner, info.Phone, countryCode)
		if err != nil {
			return false, err
		}
		if existing == nil || existing.GetId() == user.GetId() {
			user.Phone, user.CountryCode = info.Phone, countryCode
		}
	}

	if gender := info.Extra["gender"]; user.Gender == "" && gender != "" {
		user.Gender = gender
	}
	if address := info.Extra["address"]; address != "" && strings.TrimSpace(strings.Join(user.Address, "\n")) == "" {
		user.Address = []string{address}
	}
	return SetUserOAuthProperties(organization, user, p.Type, profile, token)
}
