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
	"errors"
	"fmt"
	"time"

	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/util"
	"github.com/xorm-io/builder"
)

const (
	// SigninMethodGuest signs a visitor in as a new guest user, without any credential
	SigninMethodGuest         = "Guest"
	GuestRegisterType         = "Guest Signup"
	defaultGuestSigninIpLimit = 10
)

// GuestLimitError is returned when an application has created as many guests as its limits allow
type GuestLimitError struct {
	Message string
}

func (e *GuestLimitError) Error() string {
	return e.Message
}

func (application *Application) GetGuestSigninIpLimit() int {
	if application.GuestSigninIpLimit == 0 {
		return defaultGuestSigninIpLimit
	}
	return application.GuestSigninIpLimit
}

func countGuestUsers(application *Application, since time.Time, clientIp string) (int64, error) {
	cond := builder.Eq{
		"register_type":      GuestRegisterType,
		"signup_application": application.Name,
	}.And(builder.Gte{"created_time": since.Format(time.RFC3339)})
	if clientIp != "" {
		cond = cond.And(builder.Eq{"created_ip": clientIp})
	}
	return ormer.Engine.Where(cond).Count(&User{Owner: application.Organization})
}

// CheckGuestSignin tells whether a guest may be created for the application now. A request that proves the
// client secret comes from the application's own backend, which creates guests for all its visitors from one
// address, so only the daily limit applies to it. Any other request is counted per client IP as well.
func CheckGuestSignin(application *Application, clientIp string, checkIp bool, lang string) error {
	if application.Organization == "built-in" {
		return errors.New(i18n.Translate(lang, "check:Guest signin is not allowed for the built-in organization"))
	}
	if !application.EnableGuestSignin {
		return errors.New(i18n.Translate(lang, "check:Guest signin is not enabled for this application"))
	}
	if !application.EnableSignUp {
		return errors.New(i18n.Translate(lang, "check:Sign up is not enabled for this application"))
	}

	now := time.Now()
	if checkIp && application.GetGuestSigninIpLimit() > 0 {
		if clientIp == "" {
			return errors.New(i18n.Translate(lang, "check:Guest signin needs the client IP address"))
		}
		count, err := countGuestUsers(application, now.Add(-time.Hour), clientIp)
		if err != nil {
			return err
		}
		if count >= int64(application.GetGuestSigninIpLimit()) {
			return &GuestLimitError{Message: i18n.Translate(lang, "check:Too many guest accounts were created from your network, please try again later or sign up")}
		}
	}

	if application.GuestSigninDailyLimit > 0 {
		count, err := countGuestUsers(application, now.Add(-24*time.Hour), "")
		if err != nil {
			return err
		}
		if count >= int64(application.GuestSigninDailyLimit) {
			return &GuestLimitError{Message: i18n.Translate(lang, "check:The application has reached its daily limit of guest accounts, please try again later or sign up")}
		}
	}

	return nil
}

// CreateGuestUser adds a guest without a username or password of its own, the caller checks CheckGuestSignin first
func CreateGuestUser(application *Application, clientIp string, lang string) (*User, error) {
	organization, err := GetOrganization(util.GetId("admin", application.Organization))
	if err != nil {
		return nil, err
	}
	if organization == nil {
		return nil, fmt.Errorf(i18n.Translate(lang, "auth:The organization: %s does not exist"), application.Organization)
	}

	initScore, err := organization.GetInitScore()
	if err != nil {
		return nil, err
	}

	newUserId, err := GenerateIdForNewUser(application)
	if err != nil {
		newUserId = util.GenerateId()
	}

	guestUsername := generateGuestUsername()
	guestUser := &User{
		Owner:             application.Organization,
		Name:              guestUsername,
		CreatedTime:       util.GetCurrentTime(),
		Id:                newUserId,
		Type:              "normal-user",
		Password:          util.GenerateId(),
		Tag:               "guest-user",
		DisplayName:       fmt.Sprintf("Guest_%s", guestUsername[len("guest_"):len("guest_")+8]),
		Address:           []string{},
		Score:             initScore,
		SignupApplication: application.Name,
		Properties:        map[string]string{},
		RegisterType:      GuestRegisterType,
		RegisterSource:    fmt.Sprintf("%s/%s", application.Organization, application.Name),
		CreatedIp:         clientIp,
	}

	affected, err := AddUser(guestUser, lang)
	if err != nil {
		return nil, err
	}
	if !affected {
		return nil, fmt.Errorf("failed to create guest user")
	}

	return guestUser, nil
}
