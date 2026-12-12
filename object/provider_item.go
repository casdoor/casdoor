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

import "strings"

type ProviderItem struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`

	CanSignUp    bool      `json:"canSignUp"`
	CanSignIn    bool      `json:"canSignIn"`
	CanUnlink    bool      `json:"canUnlink"`
	BindingRule  *[]string `json:"bindingRule"`
	CountryCodes []string  `json:"countryCodes"`
	Prompted     bool      `json:"prompted"`
	SignupGroup  string    `json:"signupGroup"`
	Rule         string    `json:"rule"`
	SkipMfa      bool      `json:"skipMfa"`
	// the verified contact that a sign-in through this provider needs before the application gets a code or token
	RequiredContact string    `json:"requiredContact"`
	Provider        *Provider `json:"provider"`
}

const (
	RequiredContactPhone         = "Phone"
	RequiredContactEmail         = "Email"
	RequiredContactPhoneOrEmail  = "Phone or Email"
	RequiredContactPhoneAndEmail = "Phone and Email"
)

// getMissingContact returns the part of the required contact the user still has to verify, "" when nothing is missing.
// The phone and email an existing user already had count as verified, so turning the requirement on doesn't stop them
func getMissingContact(requiredContact string, user *User) string {
	hasPhone := user.Phone != "" && (user.PhoneVerified || user.Phone == user.LegacyPhone)
	hasEmail := user.Email != "" && (user.EmailVerified || user.Email == user.LegacyEmail)
	switch requiredContact {
	case RequiredContactPhone:
		if !hasPhone {
			return RequiredContactPhone
		}
	case RequiredContactEmail:
		if !hasEmail {
			return RequiredContactEmail
		}
	case RequiredContactPhoneOrEmail:
		if !hasPhone && !hasEmail {
			return RequiredContactPhoneOrEmail
		}
	case RequiredContactPhoneAndEmail:
		if !hasPhone && !hasEmail {
			return RequiredContactPhoneAndEmail
		} else if !hasPhone {
			return RequiredContactPhone
		} else if !hasEmail {
			return RequiredContactEmail
		}
	}
	return ""
}

const (
	// SessionSigninProvider is "<user id>|<provider name>" of the third-party provider the session was signed in with
	SessionSigninProvider = "signinProvider"
	// SessionContactPending is the id of the user who still has to verify the contact a sign-in requires
	SessionContactPending = "contactPending"
)

func GetSessionSigninProvider(value interface{}, userId string) string {
	s, _ := value.(string)
	sessionUserId, providerName, ok := strings.Cut(s, "|")
	if !ok || sessionUserId != userId {
		return ""
	}
	return providerName
}

// GetRequiredContact returns the contact that signing in to the application through the provider still needs
func (application *Application) GetRequiredContact(providerName string, user *User) string {
	if providerName == "" || user == nil {
		return ""
	}
	providerItem := application.GetProviderItem(providerName)
	if providerItem == nil || !providerItem.IsProviderVisible() {
		return ""
	}
	return getMissingContact(providerItem.RequiredContact, user)
}

func (application *Application) GetProviderItem(providerName string) *ProviderItem {
	for _, providerItem := range application.Providers {
		if providerItem.Name == providerName {
			return providerItem
		}
	}
	return nil
}

func (application *Application) GetProviderItemByType(providerType string) *ProviderItem {
	for _, item := range application.Providers {
		if item.Provider == nil {
			continue
		}
		if item.Provider.Type == providerType {
			return item
		}
	}
	return nil
}

func (pi *ProviderItem) IsProviderVisible() bool {
	if pi.Provider == nil {
		return false
	}
	return pi.Provider.Category == "OAuth" || pi.Provider.Category == "SAML"
}

func (pi *ProviderItem) isProviderPrompted() bool {
	return pi.IsProviderVisible() && pi.Prompted
}
