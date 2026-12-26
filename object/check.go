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
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/casdoor/casdoor/cred"
	"github.com/casdoor/casdoor/form"
	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/util"
	goldap "github.com/go-ldap/ldap/v3"
)

const (
	DefaultFailedSigninLimit      = 5
	DefaultFailedSigninFrozenTime = 15
)

func CheckUserSignup(application *Application, organization *Organization, authForm *form.AuthForm, lang string) string {
	if organization == nil {
		return i18n.Translate(lang, "check:Organization does not exist")
	}

	// Normalize the phone number before the duplication checks below
	if authForm.Phone != "" {
		normalizedPhone, normalizedCountryCode, ok := util.GetNormalizedPhone(authForm.Phone, authForm.CountryCode)
		if !ok {
			return i18n.Translate(lang, "check:Phone number is invalid")
		}

		authForm.Phone = normalizedPhone
		authForm.CountryCode = normalizedCountryCode
	}

	if application.IsSignupItemVisible("Username") {
		if len(authForm.Username) <= 1 {
			return i18n.Translate(lang, "check:Username must have at least 2 characters")
		}
		if unicode.IsDigit(rune(authForm.Username[0])) {
			return i18n.Translate(lang, "check:Username cannot start with a digit")
		}
		if util.IsEmailValid(authForm.Username) {
			return i18n.Translate(lang, "check:Username cannot be an email address")
		}
		if util.ReWhiteSpace.MatchString(authForm.Username) {
			return i18n.Translate(lang, "check:Username cannot contain white spaces")
		}

		if msg := CheckUsername(authForm.Username, lang); msg != "" {
			return msg
		}

		if HasUserByField(organization.Name, "name", authForm.Username) {
			return i18n.Translate(lang, "check:Username already exists")
		}
		if authForm.Email != "" {
			normalizedEmail := strings.ToLower(authForm.Email)
			if HasUserByField(organization.Name, "email", normalizedEmail) {
				return i18n.Translate(lang, "check:Email already exists")
			}
		}
		if HasUserByPhoneAndCountryCode(organization.Name, authForm.Phone, authForm.CountryCode) {
			return i18n.Translate(lang, "check:Phone already exists")
		}
	}

	if application.IsSignupItemVisible("Password") {
		msg := CheckPasswordComplexityByOrg(organization, authForm.Password, lang, authForm.Username)
		if msg != "" {
			return msg
		}
	}

	if application.IsSignupFieldVisible("Email") {
		if authForm.Email == "" {
			if application.IsSignupItemRequired("Email") {
				return i18n.Translate(lang, "check:Email cannot be empty")
			}
		} else {
			normalizedEmail := strings.ToLower(authForm.Email)
			if HasUserByField(organization.Name, "email", normalizedEmail) {
				return i18n.Translate(lang, "check:Email already exists")
			} else if !util.IsEmailValid(authForm.Email) {
				return i18n.Translate(lang, "check:Email is invalid")
			}
		}
	}

	if msg := CheckSignupEmailDomain(organization, authForm.Email, lang); msg != "" {
		return msg
	}

	if application.IsSignupFieldVisible("Phone") {
		if authForm.Phone == "" {
			if application.IsSignupItemRequired("Phone") {
				return i18n.Translate(lang, "check:Phone cannot be empty")
			}
		} else {
			if HasUserByPhoneAndCountryCode(organization.Name, authForm.Phone, authForm.CountryCode) {
				return i18n.Translate(lang, "check:Phone already exists")
			} else if !util.IsPhoneAllowInRegin(authForm.CountryCode, organization.CountryCodes) {
				return i18n.Translate(lang, "check:Your region is not allow to signup by phone")
			} else if !util.IsPhoneValid(authForm.Phone, authForm.CountryCode) {
				return i18n.Translate(lang, "check:Phone number is invalid")
			}
		}
	}

	if application.IsSignupItemVisible("Display name") {
		if application.GetSignupItemRule("Display name") == "First, last" && (authForm.FirstName != "" || authForm.LastName != "") {
			if authForm.FirstName == "" {
				return i18n.Translate(lang, "check:FirstName cannot be blank")
			} else if authForm.LastName == "" {
				return i18n.Translate(lang, "check:LastName cannot be blank")
			}
		} else {
			if authForm.Name == "" {
				return i18n.Translate(lang, "check:DisplayName cannot be blank")
			} else if application.GetSignupItemRule("Display name") == "Real name" {
				// if !isValidRealName(authForm.Name) {
				//	return i18n.Translate(lang, "check:DisplayName is not valid real name")
				// }
			}
		}
	}

	if application.IsSignupItemVisible("Affiliation") {
		if authForm.Affiliation == "" {
			return i18n.Translate(lang, "check:Affiliation cannot be blank")
		}
	}

	if msg := checkSignupTag(application, authForm.Tag, lang); msg != "" {
		return msg
	}

	for _, signupItem := range application.SignupItems {
		if signupItem.Regex == "" {
			continue
		}

		isString, value := form.GetAuthFormFieldValue(authForm, signupItem.Name)
		if !isString {
			continue
		}

		regexSignupItem, err := regexp.Compile(signupItem.Regex)
		if err != nil {
			return err.Error()
		}

		matched := regexSignupItem.MatchString(value)
		if !matched {
			return fmt.Sprintf(i18n.Translate(lang, "check:The value \"%s\" for signup field \"%s\" doesn't match the signup item regex of the application \"%s\""), value, signupItem.Name, application.Name)
		}
	}

	return ""
}

func CheckSignupEmailDomain(organization *Organization, email string, lang string) string {
	if organization == nil || email == "" {
		return ""
	}

	domain := util.GetEmailDomain(email)
	if domain == "" {
		return ""
	}

	if util.IsEmailDomainInList(domain, organization.BlockedEmailDomains) || (organization.BlockDisposableEmails && util.IsDisposableEmailDomain(domain)) {
		return fmt.Sprintf(i18n.Translate(lang, "check:The email domain: %s is not allowed to sign up"), domain)
	}
	return ""
}

func checkSignupTag(application *Application, tag string, lang string) string {
	signupItem := application.getSignupItem("Tag")
	if tag == "" || signupItem == nil {
		return ""
	}

	options := signupItem.Options
	if len(options) == 0 {
		options = application.Tags
	}
	if !util.InSlice(options, tag) {
		return fmt.Sprintf(i18n.Translate(lang, "auth:User's tag: %s is not listed in the application's tags"), tag)
	}
	return ""
}

func CheckInvitationCode(application *Application, organization *Organization, authForm *form.AuthForm, lang string) (*Invitation, string) {
	if authForm.InvitationCode == "" {
		if application.IsSignupItemRequired("Invitation code") {
			return nil, i18n.Translate(lang, "check:Invitation code cannot be blank")
		} else {
			return nil, ""
		}
	}

	invitations, err := GetInvitations(organization.Name)
	if err != nil {
		return nil, err.Error()
	}
	errMsg := ""
	for _, invitation := range invitations {
		if invitation.Application != application.Name && invitation.Application != "All" {
			continue
		}
		if isValid, msg := invitation.IsInvitationCodeValid(application, authForm.InvitationCode, authForm.Username, authForm.Email, authForm.Phone, lang); isValid {
			return invitation, msg
		} else if msg != "" && errMsg == "" {
			errMsg = msg
		}
	}

	if errMsg != "" {
		return nil, errMsg
	} else {
		return nil, i18n.Translate(lang, "check:Invitation code is invalid")
	}
}

func CheckInvitationDefaultCode(code string, defaultCode string, lang string) error {
	if matched, err := util.IsInvitationCodeMatch(code, defaultCode); err != nil {
		return err
	} else if !matched {
		return errors.New(i18n.Translate(lang, "check:Default code does not match the code's matching rules"))
	}
	return nil
}

func checkSigninErrorTimes(user *User, lang string) error {
	failedSigninLimit, failedSigninFrozenTime, err := GetFailedSigninConfigByUser(user)
	if err != nil {
		return err
	}

	if user.SigninWrongTimes >= failedSigninLimit {
		lastSignWrongTime, _ := time.Parse(time.RFC3339, user.LastSigninWrongTime)
		passedTime := time.Now().UTC().Sub(lastSignWrongTime)
		minutes := failedSigninFrozenTime - int(passedTime.Minutes())

		// deny the login if the error times is greater than the limit and the last login time is less than the duration
		if minutes > 0 {
			return NewSigninError(SigninReasonAccountFrozen, fmt.Sprintf(i18n.Translate(lang, "check:You have entered the wrong password or code too many times, please wait for %d minutes and try again"), minutes))
		}

		// reset the error times
		user.SigninWrongTimes = 0

		_, err := UpdateUser(user.GetId(), user, []string{"signin_wrong_times"}, false)
		return err
	}

	return nil
}

func CheckPassword(user *User, password string, lang string, options ...bool) error {
	if password == "" {
		return errors.New(i18n.Translate(lang, "check:Password cannot be empty"))
	}

	enableCaptcha := false
	if len(options) > 0 {
		enableCaptcha = options[0]
	}

	// check the login error times
	if !enableCaptcha {
		err := checkSigninErrorTimes(user, lang)
		if err != nil {
			return err
		}
	}

	organization, err := GetOrganizationByUser(user)
	if err != nil {
		return err
	}
	if organization == nil {
		return errors.New(i18n.Translate(lang, "check:Organization does not exist"))
	}

	passwordType := user.PasswordType
	if passwordType == "" {
		passwordType = organization.PasswordType
	}
	// an organization without a password type stores the passwords as they are
	if passwordType == "" {
		passwordType = "plain"
	}

	// the hash of a user imported from another identity system may be one that only the import action can check
	isPluginPassword := isPluginPasswordType(passwordType)
	credPasswordType := passwordType
	if isPluginPassword {
		credPasswordType = organization.PasswordType
		if credPasswordType == "" {
			credPasswordType = "plain"
		}
	}

	credManager := cred.GetCredManager(credPasswordType)
	if credManager == nil {
		return fmt.Errorf(i18n.Translate(lang, "check:unsupported password type: %s"), passwordType)
	}

	if organization.MasterPassword != "" {
		if password == organization.MasterPassword || credManager.IsPasswordCorrect(password, organization.MasterPassword, organization.PasswordSalt) {
			return ResetUserSigninErrorTimes(user)
		}
	}

	if isPluginPassword {
		if !isImportedPasswordCorrect(user, passwordType, password) {
			return recordSigninErrorInfo(user, lang, enableCaptcha)
		}
	} else if !credManager.IsPasswordCorrect(password, user.Password, organization.PasswordSalt) && !credManager.IsPasswordCorrect(password, user.Password, user.PasswordSalt) {
		return recordSigninErrorInfo(user, lang, enableCaptcha)
	}

	isOutdated := isPluginPassword || (organization.PasswordType != "" && passwordType != organization.PasswordType)
	if isOutdated {
		user.Password = password
		user.UpdateUserPassword(organization)
		_, err = UpdateUser(user.GetId(), user, []string{"password", "password_type", "password_salt"}, true)
		if err != nil {
			return err
		}
	}

	return ResetUserSigninErrorTimes(user)
}

func CheckPasswordComplexityByOrg(organization *Organization, password string, lang string, username ...string) string {
	errorMsg := checkPasswordComplexity(password, organization.PasswordOptions, lang)
	if errorMsg != "" {
		return errorMsg
	}

	name := ""
	if len(username) > 0 {
		name = username[0]
	}
	return checkPasswordSecurityPolicy(organization, password, name, lang)
}

func CheckPasswordComplexity(user *User, password string, lang string) string {
	organization, _ := GetOrganizationByUser(user)
	return CheckPasswordComplexityByOrg(organization, password, lang, user.Name)
}

func CheckLdapUserPassword(user *User, password string, lang string, options ...bool) error {
	enableCaptcha := false
	if len(options) > 0 {
		enableCaptcha = options[0]
	}

	// check the login error times
	if !enableCaptcha {
		err := checkSigninErrorTimes(user, lang)
		if err != nil {
			return err
		}
	}

	ldaps, err := GetLdaps(user.Owner)
	if err != nil {
		return err
	}

	ldapLoginSuccess := false
	hit := false

	for _, ldapServer := range ldaps {
		conn, err := ldapServer.GetLdapConn()
		if err != nil {
			continue
		}

		searchReq := goldap.NewSearchRequest(ldapServer.BaseDn, goldap.ScopeWholeSubtree, goldap.NeverDerefAliases,
			0, 0, false, ldapServer.buildAuthFilterString(user), []string{}, nil)

		searchResult, err := conn.Conn.Search(searchReq)
		if err != nil {
			conn.Close()
			return err
		}

		if len(searchResult.Entries) == 0 {
			conn.Close()
			continue
		}
		if len(searchResult.Entries) > 1 {
			conn.Close()
			return errors.New(i18n.Translate(lang, "check:Multiple accounts with same uid, please check your ldap server"))
		}

		hit = true
		dn := searchResult.Entries[0].DN
		if err = conn.Conn.Bind(dn, password); err == nil {
			ldapLoginSuccess = true
			conn.Close()
			break
		}

		conn.Close()
	}

	if !ldapLoginSuccess {
		if !hit {
			return fmt.Errorf("user not exist")
		}
		return recordSigninErrorInfo(user, lang, enableCaptcha)
	}
	return ResetUserSigninErrorTimes(user)
}

func CheckUserPassword(organization string, username string, password string, lang string, options ...bool) (*User, error) {
	enableCaptcha := false
	isSigninViaLdap := false
	isPasswordWithLdapEnabled := false
	if len(options) > 0 {
		enableCaptcha = options[0]
		isSigninViaLdap = options[1]
		isPasswordWithLdapEnabled = options[2]
	}
	user, err := GetUserByFields(organization, username)
	if err != nil {
		return nil, err
	}

	if user == nil || user.IsDeleted {
		return nil, NewSigninError(SigninReasonUserNotFound, fmt.Sprintf(i18n.Translate(lang, "general:The user: %s doesn't exist"), util.GetId(organization, username)))
	}

	if user.IsForbidden {
		return nil, NewSigninError(SigninReasonAccountDisabled, GetUserForbiddenMessage(user, lang))
	}

	// Prevent direct login for guest users without upgrading
	if user.Tag == "guest-user" {
		return nil, NewSigninError(SigninReasonAccountDisabled, i18n.Translate(lang, "check:Guest users must upgrade their account by setting a username and password before they can sign in directly"))
	}

	if isSigninViaLdap {
		if user.Ldap == "" {
			return nil, fmt.Errorf(i18n.Translate(lang, "check:The user: %s doesn't exist in LDAP server"), username)
		}
	}

	if user.Ldap != "" {
		if !isSigninViaLdap && !isPasswordWithLdapEnabled {
			return nil, errors.New(i18n.Translate(lang, "check:password or code is incorrect"))
		}

		// only for LDAP users
		err = CheckLdapUserPassword(user, password, lang, enableCaptcha)
		if err != nil {
			if err.Error() == "user not exist" {
				return nil, fmt.Errorf(i18n.Translate(lang, "check:The user: %s doesn't exist in LDAP server"), username)
			}

			return nil, err
		}
	} else {
		err = CheckPassword(user, password, lang, enableCaptcha)
		if err != nil {
			return nil, err
		}

		err = checkPasswordExpired(user, lang)
		if err != nil {
			return nil, err
		}
	}

	return user, nil
}

func CheckUserPermission(requestUserId, userId string, strict bool, lang string) (bool, error) {
	if requestUserId == "" {
		return false, errors.New(i18n.Translate(lang, "general:Please login first"))
	}

	userOwner := util.GetOwnerFromId(userId)

	if userId != "" {
		targetUser, err := GetUser(userId)
		if err != nil {
			return false, err
		}

		if targetUser == nil {
			if strings.HasPrefix(requestUserId, "built-in/") {
				return true, nil
			}

			return false, fmt.Errorf(i18n.Translate(lang, "general:The user: %s doesn't exist"), userId)
		}

		userOwner = targetUser.Owner
	}

	requestUser, err := GetUserOrAppUser(requestUserId)
	if err != nil {
		return false, err
	}

	if requestUser == nil {
		return false, errors.New(i18n.Translate(lang, "check:Session outdated, please login again"))
	}

	hasPermission := false
	if requestUser.IsGlobalAdmin() {
		hasPermission = true
	} else if requestUserId == userId {
		hasPermission = true
	} else if userOwner == requestUser.Owner {
		if strict {
			hasPermission = requestUser.IsAdmin
		} else {
			hasPermission = true
		}
	}

	return hasPermission, errors.New(i18n.Translate(lang, "auth:Unauthorized operation"))
}

// CheckApiPermission tells whether an "API" permission allows the request. A resource
// is an API path like "batch-enforce", or an API path with query params the request
// must carry, like "batch-enforce?modelId=org/model", which scopes the API to one object.
func CheckApiPermission(userId string, organization string, path string, method string, getQuery func(string) string) (bool, error) {
	if organization == "" {
		return false, nil
	}

	permissions, err := GetPermissions(organization)
	if err != nil {
		return false, err
	}

	path = strings.TrimPrefix(path, "/api/")

	allowPermissionCount := 0
	denyPermissionCount := 0
	allowCount := 0
	denyCount := 0
	for _, permission := range permissions {
		if !permission.IsEnabled || permission.State != "Approved" || permission.ResourceType != "API" {
			continue
		}
		resource, ok := permission.getApiResourceHit(path, getQuery)
		if !ok {
			continue
		}

		userHit := permission.IsUserHit(userId)
		groupHit := permission.isGroupHit(userId)
		roleHit := permission.isRoleHit(userId)

		if !userHit && !groupHit && !roleHit {
			if permission.Effect == "Allow" {
				allowPermissionCount += 1
			} else {
				denyPermissionCount += 1
			}
			continue
		}

		enforcer, err := getEnforcingPermissionEnforcer(permission)
		if err != nil {
			return false, err
		}

		var isAllowed bool

		if userHit {
			isAllowed, err = enforcer.Enforce(userId, resource, method)
			if err != nil {
				return false, err
			}

			if isAllowed {
				if permission.Effect == "Allow" {
					allowCount += 1
				}
			} else {
				if permission.Effect == "Deny" {
					denyCount += 1
				}
			}
		}
		if groupHit {
			isAllowed, err = enforcer.Enforce(userId, resource, method)
			if err != nil {
				return false, err
			}

			if isAllowed {
				if permission.Effect == "Allow" {
					allowCount += 1
				}
			} else {
				if permission.Effect == "Deny" {
					denyCount += 1
				}
			}
		}
		if roleHit {
			targetRoles, err := GetRolesByUser(userId)
			if err != nil {
				return false, err
			}

			var checkRoleList []*Role

			for _, role := range permission.Roles {
				if role == "*" {
					checkRoleList = targetRoles
					break
				}

				for _, targetRole := range targetRoles {
					if role == targetRole.GetId() {
						checkRoleList = append(checkRoleList, targetRole)
					}
				}
			}

			for _, role := range checkRoleList {
				isAllowed, err = enforcer.Enforce(role.GetId(), resource, method)

				if isAllowed {
					if permission.Effect == "Allow" {
						allowCount += 1
					}
				} else {
					if permission.Effect == "Deny" {
						denyCount += 1
					}
				}
			}
		}
	}

	// Deny-override, if one deny is found, then deny
	if denyCount > 0 {
		return false, nil
	} else if allowCount > 0 {
		return true, nil
	}

	// For no-allow and no-deny condition
	// If only allow permissions exist, we suppose it's Deny-by-default, aka no-allow means deny
	// Otherwise, it's Allow-by-default, aka no-deny means allow
	if allowPermissionCount > 0 && denyPermissionCount == 0 {
		return false, nil
	}
	return false, nil
}

func IsUserOfApplication(user *User, application *Application) (bool, error) {
	if user.IsGlobalAdmin() || user.Owner == application.Organization || application.IsShared || application.IsExternalUser(user) {
		return true, nil
	}

	organization, err := getOrganization("admin", user.Owner)
	if err != nil {
		return false, err
	}
	return organization != nil && organization.DefaultApplication == application.Name && application.Organization == "built-in", nil
}

func CheckPasswordOnlySignin(user *User, clientIp string, lang string) error {
	organization, err := GetOrganizationByUser(user)
	if err != nil {
		return err
	}
	if organization != nil && organization.DisableSignin {
		return fmt.Errorf(i18n.Translate(lang, "auth:The organization: %s has disabled users to signin"), organization.Name)
	}

	if clientIp != "" {
		err = CheckEntryIp(clientIp, user, nil, organization, lang)
		if err != nil {
			return err
		}
	}

	if user.NeedUpdatePassword || IsNeedPromptMfa(organization, user) {
		return fmt.Errorf("the user: %s must update the password or set up MFA on the login page first", user.GetId())
	}
	return nil
}

func CheckApplicationSignin(application *Application, user *User, clientIp string, lang string) error {
	if user.IsForbidden {
		return errors.New(GetUserForbiddenMessage(user, lang))
	}

	if user.IsDeleted {
		return errors.New(i18n.Translate(lang, "check:The user has been deleted and cannot be used to sign in, please contact the administrator"))
	}

	err := CheckEntryIp(clientIp, user, application, application.OrganizationObj, lang)
	if err != nil {
		return err
	}

	if application.DisableSignin {
		return fmt.Errorf(i18n.Translate(lang, "auth:The application: %s has disabled users to signin"), application.Name)
	}

	if application.OrganizationObj != nil && application.OrganizationObj.DisableSignin {
		return fmt.Errorf(i18n.Translate(lang, "auth:The organization: %s has disabled users to signin"), application.Organization)
	}

	err = checkUserOrganizationSignin(application, user, clientIp, lang)
	if err != nil {
		return err
	}

	allowed, err := CheckLoginPermission(user.GetId(), application)
	if err != nil {
		return err
	}
	if !allowed {
		return fmt.Errorf(i18n.Translate(lang, "auth:The user: %s is not allowed to sign in to the application: %s by the permissions of the organization: %s"), user.GetId(), application.Name, getLoginPermissionOrganization(user.Owner, application))
	}

	// "dcr" and "cimd" tell how a client registered, they don't limit who may sign in
	accessTags := []string{}
	for _, tag := range application.Tags {
		if tag != "dcr" && tag != cimdTag {
			accessTags = append(accessTags, tag)
		}
	}
	if !user.IsGlobalAdmin() && !user.IsAdmin && len(accessTags) > 0 && !util.HasTagInSlice(accessTags, user.Tag) {
		return fmt.Errorf(i18n.Translate(lang, "auth:User's tag: %s is not listed in the application's tags"), user.Tag)
	}

	return nil
}

func checkUserOrganizationSignin(application *Application, user *User, clientIp string, lang string) error {
	if application.OrganizationObj != nil && application.OrganizationObj.Name == user.Owner {
		return nil
	}

	organization, err := GetOrganizationByUser(user)
	if err != nil {
		return err
	}
	if organization == nil {
		return nil
	}

	if organization.DisableSignin {
		return fmt.Errorf(i18n.Translate(lang, "auth:The organization: %s has disabled users to signin"), organization.Name)
	}
	return CheckEntryIp(clientIp, nil, nil, organization, lang)
}

func getLoginPermissionOrganization(userOwner string, application *Application) string {
	if application.IsShared {
		return userOwner
	}
	return application.Organization
}

func CheckLoginPermission(userId string, application *Application) (bool, error) {
	owner, _, err := util.GetOwnerAndNameFromIdWithError(userId)
	if err != nil {
		return false, err
	}
	if owner == "built-in" {
		return true, nil
	}

	user, err := GetUser(userId)
	if err != nil {
		return false, err
	}
	if user != nil && user.IsAdmin {
		return true, nil
	}

	permissions, err := GetPermissions(getLoginPermissionOrganization(owner, application))
	if err != nil {
		return false, err
	}

	allowPermissionCount := 0
	denyPermissionCount := 0
	allowCount := 0
	denyCount := 0
	for _, permission := range permissions {
		if !permission.IsEnabled || permission.State != "Approved" || permission.ResourceType != "Application" || !permission.isResourceHit(application.Name) {
			continue
		}

		userHit := permission.IsUserHit(userId)
		groupHit := permission.isGroupHit(userId)
		roleHit := permission.isRoleHit(userId)

		if !userHit && !groupHit && !roleHit {
			if permission.Effect == "Allow" {
				allowPermissionCount += 1
			} else {
				denyPermissionCount += 1
			}
			continue
		}

		enforcer, err := getEnforcingPermissionEnforcer(permission)
		if err != nil {
			return false, err
		}

		var isAllowed bool

		if userHit {
			isAllowed, err = enforcer.Enforce(userId, application.Name, "Read")
			if err != nil {
				return false, err
			}

			if isAllowed {
				if permission.Effect == "Allow" {
					allowCount += 1
				}
			} else {
				if permission.Effect == "Deny" {
					denyCount += 1
				}
			}
		}
		if groupHit {
			isAllowed, err = enforcer.Enforce(userId, application.Name, "Read")
			if err != nil {
				return false, err
			}

			if isAllowed {
				if permission.Effect == "Allow" {
					allowCount += 1
				}
			} else {
				if permission.Effect == "Deny" {
					denyCount += 1
				}
			}
		}
		if roleHit {
			targetRoles, err := GetRolesByUser(userId)
			if err != nil {
				return false, err
			}

			var checkRoleList []*Role

			for _, role := range permission.Roles {
				if role == "*" {
					checkRoleList = targetRoles
					break
				}

				for _, targetRole := range targetRoles {
					if role == targetRole.GetId() {
						checkRoleList = append(checkRoleList, targetRole)
					}
				}
			}

			for _, role := range checkRoleList {
				isAllowed, err = enforcer.Enforce(role.GetId(), application.Name, "Read")

				if isAllowed {
					if permission.Effect == "Allow" {
						allowCount += 1
					}
				} else {
					if permission.Effect == "Deny" {
						denyCount += 1
					}
				}
			}
		}
	}

	// Deny-override, if one deny is found, then deny
	if denyCount > 0 {
		return false, nil
	} else if allowCount > 0 {
		return true, nil
	}

	// For no-allow and no-deny condition
	// If only allow permissions exist, we suppose it's Deny-by-default, aka no-allow means deny
	// Otherwise, it's Allow-by-default, aka no-deny means allow
	if allowPermissionCount > 0 && denyPermissionCount == 0 {
		return false, nil
	}
	return true, nil
}

func CheckUsername(username string, lang string) string {
	if username == "" {
		return i18n.Translate(lang, "check:Empty username.")
	} else if len(username) > 255 {
		return i18n.Translate(lang, "check:Username is too long (maximum is 255 characters).")
	}

	// https://stackoverflow.com/questions/58726546/github-username-convention-using-regex

	if !util.ReUserName.MatchString(username) {
		return i18n.Translate(lang, "check:The username may only contain alphanumeric characters, underlines or hyphens, cannot have consecutive hyphens or underlines, and cannot begin or end with a hyphen or underline.")
	}

	return ""
}

func CheckUsernameWithEmail(username string, lang string) string {
	if username == "" {
		return i18n.Translate(lang, "check:Empty username.")
	} else if len(username) > 255 {
		return i18n.Translate(lang, "check:Username is too long (maximum is 255 characters).")
	}

	// https://stackoverflow.com/questions/58726546/github-username-convention-using-regex

	if !util.ReUserNameWithEmail.MatchString(username) {
		return i18n.Translate(lang, "check:Username supports email format. Also The username may only contain alphanumeric characters, underlines or hyphens, cannot have consecutive hyphens or underlines, and cannot begin or end with a hyphen or underline. Also pay attention to the email format.")
	}
	return ""
}

func CheckUpdateUser(oldUser, user *User, lang string) string {
	if oldUser.Name != user.Name {
		organizationName := oldUser.Owner
		if organizationName == "" {
			organizationName = user.Owner
		}

		organization, err := getOrganization("admin", organizationName)
		if err != nil {
			return err.Error()
		}
		if organization == nil {
			return fmt.Sprintf(i18n.Translate(lang, "auth:The organization: %s does not exist"), organizationName)
		}

		if organization.UseEmailAsUsername {
			if msg := CheckUsernameWithEmail(user.Name, lang); msg != "" {
				return msg
			}
		} else {
			if msg := CheckUsername(user.Name, lang); msg != "" {
				return msg
			}
		}

		if HasUserByField(user.Owner, "name", user.Name) {
			return i18n.Translate(lang, "check:Username already exists")
		}
	}
	if oldUser.Email != user.Email {
		if HasUserByField(user.Owner, "email", user.Email) {
			return i18n.Translate(lang, "check:Email already exists")
		}
	}
	if oldUser.Phone != user.Phone || oldUser.CountryCode != user.CountryCode {
		if user.Phone != "" {
			normalizedPhone, normalizedCountryCode, ok := util.GetNormalizedPhone(user.Phone, user.GetCountryCode(""))
			if !ok {
				return i18n.Translate(lang, "check:Phone number is invalid")
			}

			user.Phone = normalizedPhone
			user.CountryCode = normalizedCountryCode
		}

		// The normalization may have turned the new phone number into the old one
		if oldUser.Phone != user.Phone || oldUser.CountryCode != user.CountryCode {
			if HasUserByPhoneAndCountryCode(user.Owner, user.Phone, user.CountryCode) {
				return i18n.Translate(lang, "check:Phone already exists")
			}
		}
	}
	if oldUser.IpWhitelist != user.IpWhitelist {
		if err := CheckIpWhitelist(user.IpWhitelist, lang); err != nil {
			return err.Error()
		}
	}
	if msg := checkUserGroups(oldUser, user, lang); msg != "" {
		return msg
	}

	return ""
}

// checkUserGroups keeps a user out of the groups of other organizations: a group grants the
// roles and permissions of the organization owning it
func checkUserGroups(oldUser, user *User, lang string) string {
	for _, group := range user.Groups {
		if !util.InSlice(oldUser.Groups, group) && !strings.HasPrefix(group, user.Owner+"/") {
			return i18n.Translate(lang, "auth:Unauthorized operation")
		}
	}
	return ""
}

func getOrganizationGroups(owner string, groups []string) []string {
	if len(groups) == 0 {
		return groups
	}

	res := []string{}
	for _, group := range groups {
		if strings.HasPrefix(group, owner+"/") {
			res = append(res, group)
		}
	}
	return res
}

// GetCaptchaProviderItem returns the captcha provider the login page shows: the first one with the rule
// "Always", then "Dynamic", then "Internet-Only"
func GetCaptchaProviderItem(application *Application) *ProviderItem {
	for _, rule := range []string{"Always", "Dynamic", "Internet-Only"} {
		for _, providerItem := range application.Providers {
			if providerItem.Provider != nil && providerItem.Provider.Category == "Captcha" && providerItem.Rule == rule {
				return providerItem
			}
		}
	}
	return nil
}

func CheckToEnableCaptcha(application *Application, organization, username string, clientIp string) (bool, error) {
	providerItem := GetCaptchaProviderItem(application)
	if providerItem == nil {
		return false, nil
	}

	switch providerItem.Rule {
	case "Always":
		return true, nil
	case "Internet-Only":
		return util.IsInternetIp(clientIp), nil
	}

	user, err := GetUserByFields(organization, username)
	if err != nil {
		return false, err
	}
	if user == nil {
		return false, nil
	}

	failedSigninLimit, _, err := GetFailedSigninConfigByUser(user)
	if err != nil {
		return false, err
	}

	return user.SigninWrongTimes >= failedSigninLimit, nil
}
