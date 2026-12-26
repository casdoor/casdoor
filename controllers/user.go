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

package controllers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/beego/beego/v2/core/utils/pagination"
	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/ee"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
	"github.com/xorm-io/builder"
)

// GetGlobalUsers
// @Title GetGlobalUsers
// @Tag User API
// @Description get global users
// @Param   status    query    string  false       "enabled for the users who can sign in, disabled for the forbidden or deleted ones, empty for all"
// @Success 200 {array} object.User The Response object
// @router /get-global-users [get]
func (c *ApiController) GetGlobalUsers() {
	if !c.RequireGlobalAdmin() {
		return
	}

	limit := c.Ctx.Input.Query("pageSize")
	page := c.Ctx.Input.Query("p")
	field := c.Ctx.Input.Query("field")
	value := c.Ctx.Input.Query("value")
	sortField := c.Ctx.Input.Query("sortField")
	sortOrder := c.Ctx.Input.Query("sortOrder")
	status := c.Ctx.Input.Query("status")

	if limit == "" || page == "" {
		users, err := object.GetMaskedUsers(object.GetGlobalUsers())
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.maskPersonalInfo(users...)
		c.ResponseOk(users)
	} else {
		limit := util.ParseInt(limit)
		count, err := object.GetGlobalUserCount(field, value, status)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		paginator := pagination.NewPaginator(c.Ctx.Request, limit, count)
		users, err := object.GetPaginationGlobalUsers(paginator.Offset(), limit, field, value, sortField, sortOrder, status)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		users, err = object.GetMaskedUsers(users)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.maskPersonalInfo(users...)
		c.ResponseOk(users, paginator.Nums())
	}
}

// GetUsers
// @Title GetUsers
// @Tag User API
// @Description
// @Param   owner     query    string  true        "The owner of users"
// @Param   status    query    string  false       "enabled for the users who can sign in, disabled for the forbidden or deleted ones, empty for all"
// @Success 200 {array} object.User The Response object
// @router /get-users [get]
func (c *ApiController) GetUsers() {
	if scope := c.getDelegatedScope(); scope != nil {
		c.getDelegatedUsers(scope)
		return
	}

	owner := c.Ctx.Input.Query("owner")
	groupName := c.Ctx.Input.Query("groupName")
	limit := c.Ctx.Input.Query("pageSize")
	page := c.Ctx.Input.Query("p")
	field := c.Ctx.Input.Query("field")
	value := c.Ctx.Input.Query("value")
	sortField := c.Ctx.Input.Query("sortField")
	sortOrder := c.Ctx.Input.Query("sortOrder")
	status := c.Ctx.Input.Query("status")

	if limit == "" || page == "" {
		if groupName != "" {
			users, err := object.GetMaskedUsers(object.GetGroupUsers(util.GetId(owner, groupName)))
			if err != nil {
				c.ResponseError(err.Error())
				return
			}
			c.maskPersonalInfo(users...)
			c.ResponseOk(users)
			return
		}

		users, err := object.GetMaskedUsers(object.GetUsers(owner))
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.maskPersonalInfo(users...)
		c.ResponseOk(users)
	} else {
		limit := util.ParseInt(limit)
		count, err := object.GetUserCount(owner, field, value, groupName, status)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		paginator := pagination.NewPaginator(c.Ctx.Request, limit, count)
		users, err := object.GetPaginationUsers(owner, paginator.Offset(), limit, field, value, sortField, sortOrder, groupName, status)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		users, err = object.GetMaskedUsers(users)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.maskPersonalInfo(users...)
		c.ResponseOk(users, paginator.Nums())
	}
}

// GetUser
// @Title GetUser
// @Tag User API
// @Description get user
// @Param   id     query    string  false        "The id ( owner/name ) of the user"
// @Param   owner  query    string  false        "The owner of the user"
// @Param   email  query    string  false 	     "The email of the user"
// @Param   phone  query    string  false 	     "The phone of the user"
// @Param   userId query    string  false 	     "The userId of the user"
// @Success 200 {object} object.User The Response object
// @router /get-user [get]
func (c *ApiController) GetUser() {
	id := c.Ctx.Input.Query("id")
	email := c.Ctx.Input.Query("email")
	phone := c.Ctx.Input.Query("phone")
	userId := c.Ctx.Input.Query("userId")
	owner := c.Ctx.Input.Query("owner")
	var err error
	var userFromUserId *object.User
	if userId != "" && owner != "" {
		userFromUserId, err = object.GetUserByUserId(owner, userId)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		if userFromUserId == nil {
			c.ResponseOk(nil)
			return
		}

		id = util.GetId(userFromUserId.Owner, userFromUserId.Name)
	}

	var user *object.User
	if id == "" && owner == "" {
		switch {
		case email != "":
			user, err = object.GetUserByEmailOnly(email)
		case phone != "":
			user, err = object.GetUserByPhoneOnly(phone)
		case userId != "":
			user, err = object.GetUserByUserIdOnly(userId)
		}
	} else {
		if owner == "" {
			owner, _, err = util.GetOwnerAndNameFromIdWithError(id)
			if err != nil {
				c.ResponseError(err.Error())
				return
			}
		}

		switch {
		case email != "":
			user, err = object.GetUserByEmail(owner, email)
		case phone != "":
			user, err = object.GetUserByPhone(owner, phone)
		case userId != "":
			user = userFromUserId
		default:
			user, err = object.GetUser(id)
		}
	}

	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	isDelegatedAdmin := c.getDelegatedScope().CanManageUser(user)
	var organization *object.Organization
	if user != nil {
		organization, err = object.GetOrganizationByUser(user)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		if organization == nil {
			c.ResponseError(fmt.Sprintf(c.T("auth:The organization: %s does not exist"), owner))
			return
		}

		if !organization.IsProfilePublic && !isDelegatedAdmin {
			requestUserId := c.GetSessionUsername()
			var hasPermission bool
			hasPermission, err = object.CheckUserPermission(requestUserId, user.GetId(), true, c.GetAcceptLanguage())
			if !hasPermission {
				c.ResponseError(err.Error())
				return
			}
		}
	}

	if user != nil {
		user.MultiFactorAuths = object.GetAllMfaProps(user, true)
	}

	err = object.ExtendUserWithRolesAndPermissions(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	isAdmin := c.IsAdminOf(user) || isDelegatedAdmin
	isAdminOrSelf := c.IsAdminOrSelf(user) || isDelegatedAdmin
	user, err = object.GetMaskedUser(user, isAdminOrSelf)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if organization != nil && user != nil {
		user, err = object.GetFilteredUser(user, isAdmin, isAdminOrSelf, organization.AccountItems)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	c.maskPersonalInfo(user)
	c.ResponseOk(user)
}

// UpdateUser
// @Title UpdateUser
// @Tag User API
// @Description update user
// @Param   id     query    string  false        "The id ( owner/name ) of the user"
// @Param   userId query    string  false        "The userId (UUID) of the user"
// @Param   owner  query    string  false        "The owner of the user (required when using userId)"
// @Param   body    body   object.User  true        "The details of the user"
// @Success 200 {object} controllers.Response The Response object
// @router /update-user [post]
func (c *ApiController) UpdateUser() {
	id := c.Ctx.Input.Query("id")
	userId := c.Ctx.Input.Query("userId")
	owner := c.Ctx.Input.Query("owner")
	columnsStr := c.Ctx.Input.Query("columns")

	var user object.User
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if id == "" && userId == "" {
		id = c.GetSessionUsername()
		if id == "" {
			c.ResponseError(c.T("general:Missing parameter"))
			return
		}
	}

	var userFromUserId *object.User
	if userId != "" && owner != "" {
		userFromUserId, err = object.GetUserByUserId(owner, userId)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		if userFromUserId == nil {
			c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), userId))
			return
		}

		if !c.IsAdminOrSelf(userFromUserId) {
			c.ResponseError(c.T("auth:Unauthorized operation"))
			return
		}

		id = util.GetId(userFromUserId.Owner, userFromUserId.Name)
	}

	var oldUser *object.User
	if userId != "" {
		oldUser = userFromUserId
	} else {
		oldUser, err = object.GetUser(id)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	if oldUser == nil {
		c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), id))
		return
	}

	if columnsStr != "" {
		mergedUser := *oldUser
		if err = json.Unmarshal(c.Ctx.Input.RequestBody, &mergedUser); err != nil {
			c.ResponseError(err.Error())
			return
		}
		user = mergedUser
	}

	// a console form showing the masked phone, email and ID card sends them back unchanged
	ee.RestoreMaskedPersonalInfo(&user, oldUser)

	isDelegatedAdmin := false
	if scope := c.getDelegatedScope(); scope != nil {
		if c.isSessionUser(oldUser) {
			// a delegated admin changes their own account like any user, the body must describe that account
			if user.Owner != oldUser.Owner || user.Name != oldUser.Name {
				c.ResponseError(c.T("auth:Unauthorized operation"))
				return
			}
		} else {
			if err = c.checkDelegatedUserUpdate(scope, oldUser, &user, columnsStr); err != nil {
				c.ResponseError(err.Error())
				return
			}
			isDelegatedAdmin = true
		}
	}

	if oldUser.Owner == "built-in" && oldUser.Name == "admin" && (user.Owner != "built-in" || user.Name != "admin") {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	if !c.IsGlobalAdmin() && user.Owner != oldUser.Owner {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	if user.MfaEmailEnabled && user.Email == "" {
		c.ResponseError(c.T("user:MFA email is enabled but email is empty"))
		return
	}

	if user.MfaPhoneEnabled && user.Phone == "" {
		c.ResponseError(c.T("user:MFA phone is enabled but phone number is empty"))
		return
	}

	if err = ee.CheckUserSod(oldUser, &user, c.GetAcceptLanguage()); err != nil {
		c.ResponseError(err.Error())
		return
	}

	if msg := object.CheckUpdateUser(oldUser, &user, c.GetAcceptLanguage()); msg != "" {
		c.ResponseError(msg)
		return
	}

	isUsernameLowered := conf.GetConfigBool("isUsernameLowered")
	if isUsernameLowered {
		user.Name = strings.ToLower(user.Name)
	}

	isAdmin := c.IsAdmin() || isDelegatedAdmin
	allowDisplayNameEmpty := c.Ctx.Input.Query("allowEmpty") != ""
	if pass, err := object.CheckPermissionForUpdateUser(oldUser, &user, isAdmin, allowDisplayNameEmpty, c.GetAcceptLanguage()); !pass {
		c.ResponseError(err)
		return
	}

	columns := []string{}
	if columnsStr != "" {
		for _, col := range strings.Split(columnsStr, ",") {
			columns = append(columns, util.CamelToSnakeCase(col))
		}
		if !isAdmin {
			columns = object.FilterUserSelfColumns(columns)
			if len(columns) == 0 {
				c.ResponseError(c.T("auth:Unauthorized operation"))
				return
			}
		}
	}

	isPasswordChanged := false
	// a password_type column means the caller writes an already hashed password as it is
	if user.Password != "" && user.Password != "***" && user.Password != oldUser.Password && !util.InSlice(columns, "password_type") {
		if (!isAdmin && oldUser.Tag != "guest-user") || oldUser.Ldap != "" {
			c.ResponseError(c.T("user:Please use the set-password API to change the password"))
			return
		}

		if strings.Contains(user.Password, " ") {
			c.ResponseError(c.T("user:New password cannot contain blank space."))
			return
		}

		organization, err := object.GetOrganizationByUser(oldUser)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		if organization == nil {
			c.ResponseError(fmt.Sprintf(c.T("auth:the organization: %s is not found"), oldUser.Owner))
			return
		}

		if msg := object.CheckPasswordComplexityByOrg(organization, user.Password, c.GetAcceptLanguage(), user.Name); msg != "" {
			c.ResponseError(msg)
			return
		}

		msg, err := object.CheckPasswordReuse(oldUser, user.Password, organization, c.GetAcceptLanguage())
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		if msg != "" {
			c.ResponseError(msg)
			return
		}

		err = oldUser.AddPasswordHistory(organization)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		user.UpdateUserPassword(organization)
		user.LastChangePasswordTime = util.GetCurrentTime()
		user.NeedUpdatePassword = isAdmin && user.NeedUpdatePassword && (util.InSlice(columns, "need_update_password") || !oldUser.NeedUpdatePassword)
		if len(columns) == 0 {
			columns = object.GetDefaultUserUpdateColumns(isAdmin)
		}
		columns = append(columns, "password", "password_salt", "password_type", "last_change_password_time", "need_update_password")
		isPasswordChanged = true
	}

	// a delegated admin writes the admin columns but, unlike an admin, can't list the accounts merged into the user
	if isDelegatedAdmin && len(columns) == 0 {
		columns = object.GetDefaultUserUpdateColumns(true)
	}
	affected, err := object.UpdateUser(id, &user, columns, isAdmin && !isDelegatedAdmin)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if affected && isPasswordChanged && oldUser.Tag != "guest-user" {
		_, err = object.ExpireTokenByUser(oldUser.Owner, oldUser.Name)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		err = object.DeleteOtherUserSessions(oldUser.Owner, oldUser.Name, c.getKeptSessionId(oldUser))
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	if affected {
		err = object.UpdateUserToOriginalDatabase(&user)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	c.Data["json"] = WrapActionResponse(affected)
	c.ServeJSON()
}

// AddUser
// @Title AddUser
// @Tag User API
// @Description add user
// @Param   body    body   object.User  true        "The details of the user"
// @Success 200 {object} controllers.Response The Response object
// @router /add-user [post]
func (c *ApiController) AddUser() {
	var user object.User
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if err := checkQuotaForUser(); err != nil {
		c.ResponseError(err.Error())
		return
	}

	if scope := c.getDelegatedScope(); scope != nil {
		if err = c.checkDelegatedUserAdd(scope, &user); err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	emptyUser := object.User{}
	msg := object.CheckUpdateUser(&emptyUser, &user, c.GetAcceptLanguage())
	if msg != "" {
		c.ResponseError(msg)
		return
	}

	// Set RegisterSource based on the current user if not already set
	if user.RegisterType == "" {
		user.RegisterType = "Add User"
	}
	if user.RegisterSource == "" {
		currentUser := c.GetCurrentUser()
		if currentUser != nil {
			user.RegisterSource = currentUser.GetId()
		}
	}

	c.Data["json"] = WrapActionResponse(object.AddUser(&user, c.GetAcceptLanguage()))
	c.ServeJSON()
}

// DeleteUser
// @Title DeleteUser
// @Tag User API
// @Description delete user
// @Param   body    body   object.User  true        "The details of the user"
// @Success 200 {object} controllers.Response The Response object
// @router /delete-user [post]
func (c *ApiController) DeleteUser() {
	var user object.User
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if user.Owner == "built-in" && user.Name == "admin" {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	if scope := c.getDelegatedScope(); scope != nil {
		storedUser, err := object.GetUser(util.GetId(user.Owner, user.Name))
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		if !scope.CanManageUser(storedUser) {
			c.ResponseError(c.T("auth:Unauthorized operation"))
			return
		}
		user = *storedUser
	}

	c.Data["json"] = WrapActionResponse(object.DeleteUser(&user))
	c.ServeJSON()
}

// GetEmailAndPhone
// @Title GetEmailAndPhone
// @Tag User API
// @Description get email and phone by username
// @Param   username    formData   string  true        "The username of the user"
// @Param   organization    formData   string  true        "The organization of the user"
// @Success 200 {object} controllers.Response The Response object
// @router /get-email-and-phone [get]
func (c *ApiController) GetEmailAndPhone() {
	organization := c.Ctx.Request.Form.Get("organization")
	// object.GetUserByFields() looks the user up after trimming the input, lowering
	// the email and converting an E.164 phone to its national number, so the same
	// normalization is needed below. Otherwise an input like "Abc@abc.com" finds the
	// user but matches none of the cases, and the response carries neither a content
	// type nor a destination to send the verification code to.
	username := strings.TrimSpace(c.Ctx.Request.Form.Get("username"))

	enableErrorMask2 := conf.GetConfigBool("enableErrorMask2")
	if enableErrorMask2 {
		c.ResponseError("Error")
		return
	}

	if username == "" {
		c.ResponseError(c.T("check:Empty username."))
		return
	}

	user, err := object.GetUserByFields(organization, username)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if user == nil {
		c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), util.GetId(organization, username)))
		return
	}

	err = object.CheckLdapPasswordForget(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	respUser := object.User{Name: user.Name}
	var contentType string
	nationalPhone, _ := util.ParseE164Phone(username)
	switch {
	case user.Email != "" && strings.EqualFold(username, user.Email):
		contentType = "email"
		respUser.Email = user.Email
	case user.Phone != "" && nationalPhone == user.Phone:
		contentType = "phone"
		respUser.Phone = user.Phone
	case strings.EqualFold(username, user.Name):
		contentType = "username"
		respUser.Email = util.GetMaskedEmail(user.Email)
		respUser.Phone = util.GetMaskedPhone(user.Phone)
	}

	c.ResponseOk(respUser, contentType)
}

// SetPassword
// @Title SetPassword
// @Tag Account API
// @Description set password
// @Param   userOwner   formData    string  true        "The owner of the user"
// @Param   userName   formData    string  true        "The name of the user"
// @Param   oldPassword   formData    string  true        "The old password of the user"
// @Param   newPassword   formData    string  true        "The new password of the user"
// @Success 200 {object} controllers.Response The Response object
// @router /set-password [post]
func (c *ApiController) SetPassword() {
	userOwner := c.Ctx.Request.Form.Get("userOwner")
	userName := c.Ctx.Request.Form.Get("userName")
	oldPassword := c.Ctx.Request.Form.Get("oldPassword")
	newPassword := c.Ctx.Request.Form.Get("newPassword")
	code := c.Ctx.Request.Form.Get("code")

	// if userOwner == "built-in" && userName == "admin" {
	//	c.ResponseError(c.T("auth:Unauthorized operation"))
	//	return
	// }

	userId := util.GetId(userOwner, userName)

	user, err := object.GetUser(userId)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if user == nil {
		c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), userId))
		return
	}

	// Get organization to check for password obfuscation settings
	organization, err := object.GetOrganizationByUser(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if organization == nil {
		c.ResponseError(fmt.Sprintf(c.T("auth:the organization: %s is not found"), user.Owner))
		return
	}

	// Deobfuscate passwords if organization has password obfuscator configured
	// Note: Deobfuscation is optional - if it fails, we treat the password as plain text
	// This allows SDKs and raw HTTP API calls to work without obfuscation support
	if organization.PasswordObfuscatorType != "" && organization.PasswordObfuscatorType != "Plain" {
		if oldPassword != "" {
			deobfuscatedOldPassword, deobfuscateErr := util.GetUnobfuscatedPassword(organization.PasswordObfuscatorType, organization.PasswordObfuscatorKey, oldPassword)
			if deobfuscateErr == nil {
				oldPassword = deobfuscatedOldPassword
			}
		}

		if newPassword != "" {
			deobfuscatedNewPassword, deobfuscateErr := util.GetUnobfuscatedPassword(organization.PasswordObfuscatorType, organization.PasswordObfuscatorKey, newPassword)
			if deobfuscateErr == nil {
				newPassword = deobfuscatedNewPassword
			}
		}
	}

	if strings.Contains(newPassword, " ") {
		c.ResponseError(c.T("user:New password cannot contain blank space."))
		return
	}

	scope := c.getDelegatedScope()
	isDelegatedAdmin := code == "" && scope.CanManageUser(user) && scope.Can(ee.DelegatedActionPasswords)
	requestUserId := c.GetSessionUsername()
	if requestUserId == "" && code == "" {
		c.ResponseError(c.T("general:Please login first"), "Please login first")
		return
	} else if code == "" {
		if !isDelegatedAdmin {
			hasPermission, err := object.CheckUserPermission(requestUserId, userId, true, c.GetAcceptLanguage())
			if !hasPermission {
				c.ResponseError(err.Error())
				return
			}
		}
	} else {
		if code != c.GetSession("verifiedCode") {
			// the same form sent again after the code was used, e.g. a retry on a flaky network,
			// has already set this password, so answer it the same way as the first time
			if c.GetSession("passwordResetDigest") == util.GetHmacSha256(code, userId+"/"+newPassword) {
				c.ResponseOk()
				return
			}
			c.ResponseError(c.T("general:The verification code has expired or has already been used, please get a new code"))
			return
		}
		if userId != c.GetSession("verifiedUserId") {
			c.ResponseError(c.T("general:Wrong userId"))
			return
		}
	}

	targetUser, err := object.GetUser(userId)
	if targetUser == nil {
		c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), userId))
		return
	}
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	// code != "" means the request comes from the forgot-password flow
	if code != "" {
		err = object.CheckLdapPasswordForget(targetUser)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	isAdmin := c.IsAdmin() || isDelegatedAdmin
	if isAdmin {
		if oldPassword != "" && requestUserId == userId {
			err = object.CheckPassword(targetUser, oldPassword, c.GetAcceptLanguage())
			if err != nil {
				c.ResponseError(err.Error())
				return
			}
		}
	} else if code == "" {
		if targetUser.Password != "" || user.Ldap != "" {
			if user.Ldap == "" {
				err = object.CheckPassword(targetUser, oldPassword, c.GetAcceptLanguage())
			} else {
				err = object.CheckLdapUserPassword(targetUser, oldPassword, c.GetAcceptLanguage())
			}
			if err != nil {
				c.ResponseError(err.Error())
				return
			}
		}
	}

	msg := object.CheckPasswordComplexity(targetUser, newPassword, c.GetAcceptLanguage())
	if msg != "" {
		c.ResponseError(msg)
		return
	}

	msg, err = object.CheckPasswordReuse(targetUser, newPassword, organization, c.GetAcceptLanguage())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if msg != "" {
		c.ResponseError(msg)
		return
	}

	application, err := object.GetApplicationByUser(targetUser)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if application == nil {
		c.ResponseError(fmt.Sprintf(c.T("auth:the application for user %s is not found"), userId))
		return
	}

	clientIp := util.GetClientIpFromRequest(c.Ctx.Request)
	err = object.CheckEntryIp(clientIp, targetUser, application, organization, c.GetAcceptLanguage())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if code != "" {
		c.SetSession("verifiedCode", "")
		c.SetSession("verifiedUserId", "")
	}

	if user.Ldap == "" {
		err = targetUser.AddPasswordHistory(organization)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	targetUser.Password = newPassword
	targetUser.UpdateUserPassword(organization)
	targetUser.NeedUpdatePassword = false
	targetUser.LastChangePasswordTime = util.GetCurrentTime()

	if user.Ldap == "" {
		_, err = object.UpdateUser(userId, targetUser, []string{"password", "password_salt", "need_update_password", "password_type", "last_change_password_time"}, false)
	} else {
		if isAdmin {
			err = object.ResetLdapPassword(targetUser, "", newPassword, c.GetAcceptLanguage())
		} else {
			err = object.ResetLdapPassword(targetUser, oldPassword, newPassword, c.GetAcceptLanguage())
		}
	}

	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	_, err = object.ExpireTokenByUser(targetUser.Owner, targetUser.Name)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	err = object.DeleteOtherUserSessions(targetUser.Owner, targetUser.Name, c.getKeptSessionId(targetUser))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if code != "" {
		c.SetSession("passwordResetDigest", util.GetHmacSha256(code, userId+"/"+newPassword))
	}

	c.ResponseOk()
}

// getKeptSessionId returns the current session id when users change their own password, so that
// only that session survives the change, an admin changing someone else's password ends all of them
func (c *ApiController) getKeptSessionId(user *object.User) string {
	if c.GetSessionUsername() != user.GetId() {
		return ""
	}

	return c.Ctx.Input.CruSession.SessionID(context.Background())
}

// GetInitAdminStatus
// @Title GetInitAdminStatus
// @Tag Account API
// @Description whether built-in/admin is waiting for its first password on the welcome page
// @Success 200 {object} controllers.Response The Response object
// @router /get-init-admin-status [get]
func (c *ApiController) GetInitAdminStatus() {
	isPending, err := object.IsInitAdminPending()
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(isPending)
}

// InitAdminPassword
// @Title InitAdminPassword
// @Tag Account API
// @Description set the first password of built-in/admin on the welcome page
// @Param   password     formData    string  true        "The password"
// @Success 200 {object} controllers.Response The Response object
// @router /init-admin-password [post]
func (c *ApiController) InitAdminPassword() {
	password := c.Ctx.Request.Form.Get("password")

	organization, err := object.GetOrganization(util.GetId("admin", "built-in"))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if organization != nil && organization.PasswordObfuscatorType != "" && organization.PasswordObfuscatorType != "Plain" {
		deobfuscatedPassword, deobfuscateErr := util.GetUnobfuscatedPassword(organization.PasswordObfuscatorType, organization.PasswordObfuscatorKey, password)
		if deobfuscateErr == nil {
			password = deobfuscatedPassword
		}
	}

	isSet, err := object.SetInitAdminPassword(password, c.GetAcceptLanguage())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if !isSet {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	c.ResponseOk()
}

// CheckUserPassword
// @Title CheckUserPassword
// @Description Check if user password is correct
// @Param   body body object.User true "User object with password to check"
// @router /check-user-password [post]
// @Tag User API
// @Success 200 {object} object.Userinfo The Response object
func (c *ApiController) CheckUserPassword() {
	var user object.User
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	/*
	 * Verified password with user as subject, if field ldap not empty,
	 * then `isPasswordWithLdapEnabled` is true
	 */
	_, err = object.CheckUserPassword(user.Owner, user.Name, user.Password, c.GetAcceptLanguage(), false, false, user.Ldap != "")
	if err != nil {
		c.ResponseError(err.Error())
	} else {
		c.ResponseOk()
	}
}

// GetSortedUsers
// @Title GetSortedUsers
// @Tag User API
// @Description
// @Param   owner     query    string  true        "The owner of users"
// @Param   sorter     query    string  true        "The DB column name to sort by, e.g., created_time"
// @Param   limit     query    string  true        "The count of users to return, e.g., 25"
// @Success 200 {array} object.User The Response object
// @router /get-sorted-users [get]
func (c *ApiController) GetSortedUsers() {
	owner := c.Ctx.Input.Query("owner")
	sorter := c.Ctx.Input.Query("sorter")
	limit := util.ParseInt(c.Ctx.Input.Query("limit"))

	var users []*object.User
	var err error
	if scope := c.getDelegatedScope(); scope != nil {
		if !util.FilterSQLIdentifier(sorter) {
			c.ResponseError(fmt.Sprintf("invalid sorter field: %s", sorter))
			return
		}
		users, err = object.GetMaskedUsers(scope.GetScopedUsers(0, limit, "", "", sorter, "descend", "", nil))
	} else {
		users, err = object.GetMaskedUsers(object.GetSortedUsers(owner, sorter, limit))
	}
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.maskPersonalInfo(users...)
	c.ResponseOk(users)
}

// GetUserCount
// @Title GetUserCount
// @Tag User API
// @Description
// @Param   owner     query    string  true        "The owner of users"
// @Param   isOnline     query    string  true        "The filter for query, 1 for online, 0 for offline, empty string for all users"
// @Success 200 {int} int The count of filtered users for an organization
// @router /get-user-count [get]
func (c *ApiController) GetUserCount() {
	owner := c.Ctx.Input.Query("owner")
	isOnline := c.Ctx.Input.Query("isOnline")

	var count int64
	var err error
	if scope := c.getDelegatedScope(); scope != nil {
		var cond builder.Cond
		if isOnline != "" {
			cond = builder.Eq{"is_online": util.ParseInt(isOnline)}
		}
		count, err = scope.GetScopedUserCount("", "", "", cond)
	} else if isOnline == "" {
		count, err = object.GetUserCount(owner, "", "", "", "")
	} else {
		count, err = object.GetOnlineUserCount(owner, util.ParseInt(isOnline))
	}
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(count)
}

func (c *ApiController) RemoveUserFromGroup() {
	owner := c.Ctx.Request.Form.Get("owner")
	name := c.Ctx.Request.Form.Get("name")
	groupName := c.Ctx.Request.Form.Get("groupName")

	organization, err := object.GetOrganization(util.GetId("admin", owner))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if organization == nil {
		c.ResponseError(fmt.Sprintf(c.T("auth:The organization: %s does not exist"), owner))
		return
	}
	isDelegatedAdmin := false
	if scope := c.getDelegatedScope(); scope != nil {
		user, err := object.GetUser(util.GetId(owner, name))
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		groupId := util.GetId(owner, groupName)
		if !scope.CanManageUser(user) || !scope.HasGroup(groupId) || !scope.CheckGroupChange(user.Groups, util.DeleteVal(append([]string{}, user.Groups...), groupId)) {
			c.ResponseError(c.T("enterprise:A delegated admin can only put users in the groups they administer"))
			return
		}
		isDelegatedAdmin = true
	}

	item := object.GetAccountItemForUpdate("Groups", organization)
	res, msg := object.CheckAccountItemModifyRule(item, c.IsAdmin() || isDelegatedAdmin, c.GetAcceptLanguage())
	if !res {
		c.ResponseError(msg)
		return
	}

	affected, err := object.DeleteGroupForUser(util.GetId(owner, name), util.GetId(owner, groupName))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(affected)
}

// ImpersonateUser
// @Title ImpersonateUser
// @Tag User API
// @Description set impersonation user for current admin session
// @Param   username    formData   string  true        "The username to impersonate (owner/name)"
// @Success 200 {object} controllers.Response The Response object
// @router /impersonation-user [post]
func (c *ApiController) ImpersonateUser() {
	org, ok := c.RequireAdmin()
	if !ok {
		return
	}

	owner := c.Ctx.Request.Form.Get("owner")
	name := c.Ctx.Request.Form.Get("name")
	if owner == "" || name == "" {
		c.ResponseError(c.T("general:Missing parameter"))
		return
	}
	username := util.GetId(owner, name)

	if !(owner == org || org == "") {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	targetUser, err := object.GetUser(username)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if targetUser == nil {
		c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), username))
		return
	}

	err = c.SetSession("impersonateUser", username)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.Ctx.SetCookie("impersonateUser", url.QueryEscape(username), 0, "/")
	c.ResponseOk()
}

// ExitImpersonateUser
// @Title ExitImpersonateUser
// @Tag User API
// @Description clear impersonation info for current session
// @Success 200 {object} controllers.Response The Response object
// @router /exit-impersonation-user [post]
func (c *ApiController) ExitImpersonateUser() {
	_, ok := c.Ctx.Input.GetData("impersonating").(bool)
	if !ok {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	err := c.SetSession("impersonateUser", "")
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.Ctx.SetCookie("impersonateUser", "", -1, "/")
	c.ResponseOk()
}

// VerifyIdentification
// @Title VerifyIdentification
// @Tag User API
// @Description verify user's real identity using ID Verification provider
// @Param   owner     query    string  false  "The owner of the user (optional, defaults to logged-in user)"
// @Param   name      query    string  false  "The name of the user (optional, defaults to logged-in user)"
// @Param   provider  query    string  false  "The name of the ID Verification provider (optional, auto-selected if not provided)"
// @Param   returnUrl query    string  false  "Where a check on the service's own page sends the user back to, on this site"
// @Success 200 {object} controllers.Response The Response object
// @router /verify-identification [post]
func (c *ApiController) VerifyIdentification() {
	owner := c.Ctx.Input.Query("owner")
	name := c.Ctx.Input.Query("name")
	providerName := c.Ctx.Input.Query("provider")

	// If user not specified, use logged-in user
	if owner == "" || name == "" {
		loggedInUser := c.GetSessionUsername()
		if loggedInUser == "" {
			c.ResponseError(c.T("general:Please login first"))
			return
		}
		var err error
		owner, name, err = util.GetOwnerAndNameFromIdWithError(loggedInUser)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	user, err := object.GetUser(util.GetId(owner, name))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	// only the user and the admins of the user's organization can verify the user
	if c.GetSessionUsername() != util.GetId(owner, name) && (user == nil || !c.IsAdminOf(user)) {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	if user == nil {
		c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), util.GetId(owner, name)))
		return
	}

	if user.IdCard == "" || user.IdCardType == "" || user.RealName == "" {
		c.ResponseError(c.T("user:ID card information and real name are required"))
		return
	}

	if user.IsVerified {
		c.ResponseError(c.T("user:User is already verified"))
		return
	}

	returnUrl := c.Ctx.Input.Query("returnUrl")
	if returnUrl != "" && !isSameSiteUrl(returnUrl, c.Ctx.Request) {
		c.ResponseError(c.T("user:The return URL must be on this site"))
		return
	}

	var provider *object.Provider
	var application *object.Application
	// If provider not specified, find suitable IDV provider from user's application
	if providerName == "" {
		application, err = object.GetApplicationByUser(user)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		if application == nil {
			c.ResponseError(c.T("user:No application found for user"))
			return
		}

		provider, err = object.GetApplicationIdvProvider(application, user)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		// install the plugin for the user's ID and have the administrators fill in its keys
		if provider == nil {
			var installed bool
			provider, installed, err = object.InstallIdvProvider(application, user, c.Ctx.Request.Host, c.GetAcceptLanguage())
			unavailable := &object.IdvUnavailableError{IntegrationId: object.GetSuggestedIdvIntegration(user), Installed: installed}
			if err != nil {
				unavailable.Cause = err.Error()
			} else {
				unavailable.Provider = provider.GetId()
				unavailable.Cause = "the provider has no keys yet"
			}
			c.responseIdvUnavailable(application, user, unavailable, c.T("user:ID verification is not set up yet, the administrators have been notified"))
			return
		}
	} else {
		provider, err = object.GetProvider(providerName)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		if provider == nil {
			c.ResponseError(fmt.Sprintf(c.T("auth:The provider: %s does not exist"), providerName))
			return
		}

		if provider.Category != "ID Verification" {
			c.ResponseError(c.T("provider:Provider is not an ID Verification provider"))
			return
		}

		if !isProviderVisibleToUser(provider, user) {
			c.ResponseError(c.T("auth:Unauthorized operation"))
			return
		}
	}

	var verified bool
	if provider.Type == object.ProviderTypePlugin {
		var outcome *object.IdvOutcome
		var reason string
		if provider.ClientSecret == "" {
			err = fmt.Errorf("the provider has no keys yet")
		} else {
			outcome, reason, err = object.VerifyUserIdentityWithPlugin(user, provider, returnUrl)
		}
		if err != nil {
			unavailable := &object.IdvUnavailableError{Provider: provider.GetId(), IntegrationId: provider.SubType, Cause: err.Error()}
			c.responseIdvUnavailable(application, user, unavailable, c.T("user:ID verification is not available now, the administrators have been notified"))
			return
		}
		if outcome == nil {
			if reason != "" {
				c.ResponseError(c.T("user:Identity verification failed") + ": " + reason)
			} else {
				c.ResponseError(c.T("user:Identity verification failed"))
			}
			return
		}
		if outcome.Status != "verified" {
			c.ResponseOk("", outcome)
			return
		}
		verified = true
	} else {
		idvProvider := object.GetIdvProviderFromProvider(provider)
		if idvProvider == nil {
			c.ResponseError(c.T("provider:Failed to initialize ID Verification provider"))
			return
		}

		verified, err = idvProvider.VerifyIdentity(user.IdCardType, user.IdCard, user.RealName)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	if !verified {
		c.ResponseError(c.T("user:Identity verification failed"))
		return
	}

	// Set IsVerified to true upon successful verification
	user.IsVerified = true
	_, err = object.UpdateUser(user.GetId(), user, []string{"is_verified"}, false)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(user.RealName, &object.IdvOutcome{Status: "verified"})
}

const idvUnavailableCode = "idv-unavailable"

// responseIdvUnavailable tells the administrators by email, and an administrator who is verifying right away, which
// provider to finish
func (c *ApiController) responseIdvUnavailable(application *object.Application, user *object.User, unavailable *object.IdvUnavailableError, msg string) {
	organization := user.Owner
	if application != nil {
		organization = application.Organization
	}
	object.NotifyIdvAdmins(organization, user, unavailable, c.Ctx.Request.Host, c.GetAcceptLanguage())
	if !c.IsAdminOf(user) {
		unavailable = &object.IdvUnavailableError{IntegrationId: unavailable.IntegrationId, Installed: unavailable.Installed}
	}
	c.ResponseErrorWithCode(idvUnavailableCode, msg, unavailable)
}

func isSameSiteUrl(rawUrl string, request *http.Request) bool {
	u, err := url.Parse(rawUrl)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return false
	}
	host := request.Host
	if origin := request.Header.Get("Origin"); origin != "" {
		originUrl, err := url.Parse(origin)
		if err != nil {
			return false
		}
		host = originUrl.Host
	}
	return strings.EqualFold(u.Host, host)
}
