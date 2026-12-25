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
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

// ResponseJsonData ...
func (c *ApiController) ResponseJsonData(resp *Response, data ...interface{}) {
	switch len(data) {
	case 2:
		resp.Data2 = data[1]
		fallthrough
	case 1:
		resp.Data = data[0]
	}
	c.Data["json"] = resp
	c.Ctx.Input.SetData("responseStatus", resp.Status)
	c.ServeJSON()
}

// ResponseOk ...
func (c *ApiController) ResponseOk(data ...interface{}) {
	resp := &Response{Status: "ok"}
	c.ResponseJsonData(resp, data...)
}

// ResponseError ...
func (c *ApiController) ResponseError(error string, data ...interface{}) {
	c.ResponseErrorWithCode("", error, data...)
}

// ResponseErrorWithCode ...
func (c *ApiController) ResponseErrorWithCode(code string, error string, data ...interface{}) {
	enableErrorMask2 := conf.GetConfigBool("enableErrorMask2")
	if enableErrorMask2 {
		error = c.T("subscription:Error")

		resp := &Response{Status: "error", Msg: error}
		c.ResponseJsonData(resp, data...)
		return
	}

	if code == "" {
		code = i18n.GetErrorCode(c.GetAcceptLanguage(), error)
	}
	if code == object.SigninReasonUserNotFound && conf.GetConfigBool("enableErrorMask") {
		code = object.SigninReasonWrongPassword
	}

	resp := &Response{Status: "error", Code: code, Msg: util.GetReadableError(error)}
	c.ResponseJsonData(resp, data...)
}

func (c *ApiController) responseSigninError(err error, fallbackReason string) {
	reason := fallbackReason
	var signinErr *object.SigninError
	if errors.As(err, &signinErr) {
		reason = signinErr.Reason
	}
	if reason != "" {
		c.Ctx.Input.SetParam("recordDetail", reason)
	}
	c.ResponseErrorWithCode(reason, err.Error())
}

// mergeColumns overwrites only the listed fields of obj with the ones in the request body,
// columns may be written as JSON names (displayName) or column names (display_name)
func mergeColumns(obj interface{}, body []byte, columnsStr string) error {
	fields := map[string]json.RawMessage{}
	err := json.Unmarshal(body, &fields)
	if err != nil {
		return err
	}

	keyMap := map[string]string{}
	for key := range fields {
		keyMap[util.CamelToSnakeCase(key)] = key
	}

	selected := map[string]json.RawMessage{}
	for _, column := range strings.Split(columnsStr, ",") {
		if key, ok := keyMap[util.CamelToSnakeCase(strings.TrimSpace(column))]; ok {
			selected[key] = fields[key]
		}
	}

	data, err := json.Marshal(selected)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, obj)
}

func (c *ApiController) T(error string) string {
	return i18n.Translate(c.GetAcceptLanguage(), error)
}

// GetAcceptLanguage ...
func (c *ApiController) GetAcceptLanguage() string {
	return conf.GetAcceptLanguage(c.Ctx.Request.Header.Get("Accept-Language"))
}

// SetTokenErrorHttpStatus ...
func (c *ApiController) SetTokenErrorHttpStatus() {
	_, ok := c.Data["json"].(*object.TokenError)
	if ok {
		if c.Data["json"].(*object.TokenError).Error == object.InvalidClient {
			c.Ctx.Output.SetStatus(401)
			c.Ctx.Output.Header("WWW-Authenticate", "Basic realm=\"OAuth2\"")
		} else {
			c.Ctx.Output.SetStatus(400)
		}
	}
	_, ok = c.Data["json"].(*object.TokenWrapper)
	if ok {
		c.Ctx.Output.SetStatus(200)
	}
}

// RequireSignedIn ...
func (c *ApiController) RequireSignedIn() (string, bool) {
	userId := c.GetSessionUsername()
	if userId == "" {
		c.ResponseError(c.T("general:Please login first"), "Please login first")
		return "", false
	}
	return userId, true
}

// RequireSignedInUser ...
func (c *ApiController) RequireSignedInUser() (*object.User, bool) {
	userId, ok := c.RequireSignedIn()
	if !ok {
		return nil, false
	}

	if object.IsAppUser(userId) {
		tmpUserId := c.Ctx.Input.Query("userId")
		if tmpUserId != "" {
			// an application may only act as a user of its own organization
			appUser, err := object.GetAppUser(userId)
			if err != nil {
				c.ResponseError(err.Error())
				return nil, false
			}
			tmpUserOwner, _, err := util.GetOwnerAndNameFromIdWithError(tmpUserId)
			if err != nil {
				c.ResponseError(err.Error())
				return nil, false
			}
			if appUser == nil || (!appUser.IsGlobalAdmin() && tmpUserOwner != appUser.Owner) {
				c.ResponseError(c.T("auth:Unauthorized operation"))
				return nil, false
			}
			userId = tmpUserId
		}
	}

	user, err := object.GetUser(userId)
	if err != nil {
		c.ResponseError(err.Error())
		return nil, false
	}
	if user == nil {
		c.ClearUserSession()
		c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), userId))
		return nil, false
	}

	return user, true
}

// checkCredentialedOrigin refuses a browser request sent from a site CORS does not trust with the
// session cookie: its CORS response is unreadable, but the request itself would still run as the
// signed-in user, e.g. a cross-site form posting the attacker's own provider code to be linked.
func (c *ApiController) checkCredentialedOrigin() bool {
	origin := c.Ctx.Request.Header.Get("Origin")
	if origin == "" || util.IsCredentialedOrigin(origin, conf.GetConfigString("origin"), c.Ctx.Request.Host) {
		return true
	}

	c.ResponseError(c.T("auth:Unauthorized operation"))
	return false
}

// requireSessionUserNameOf returns the name of the signed-in user, who must belong to
// the organization, for a non-admin listing their own objects of it.
func (c *ApiController) requireSessionUserNameOf(organization string) (string, bool) {
	owner, name, err := util.GetOwnerAndNameFromIdWithError(c.GetSessionUsername())
	if err != nil {
		c.ResponseError(err.Error())
		return "", false
	}
	if owner != organization {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return "", false
	}
	return name, true
}

// RequireAdmin ...
func (c *ApiController) RequireAdmin() (string, bool) {
	user, ok := c.RequireSignedInUser()
	if !ok {
		return "", false
	}

	if user.Owner == "built-in" {
		return "", true
	}

	if !user.IsAdmin {
		c.ResponseError(c.T("general:this operation requires administrator to perform"))
		return "", false
	}

	return user.Owner, true
}

func (c *ApiController) RequireGlobalAdmin() bool {
	if !c.IsGlobalAdmin() {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return false
	}
	return true
}

func (c *ApiController) IsOrgAdmin() (bool, bool) {
	userId, ok := c.RequireSignedIn()
	if !ok {
		return false, true
	}

	user, err := object.GetUserOrAppUser(userId)
	if err != nil {
		c.ResponseError(err.Error())
		return false, false
	}
	if user == nil {
		c.ClearUserSession()
		c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), userId))
		return false, false
	}

	return user.IsAdmin, true
}

// IsMaskedEnabled ...
func (c *ApiController) IsMaskedEnabled() (bool, bool) {
	isMaskEnabled := true
	withSecret := c.Ctx.Input.Query("withSecret")
	if withSecret == "1" {
		isMaskEnabled = false

		if conf.IsDemoMode() || conf.IsDemoDatabase() {
			c.ResponseError(c.T("general:this operation is not allowed in demo mode"))
			return false, isMaskEnabled
		}

		_, ok := c.RequireAdmin()
		if !ok {
			return false, isMaskEnabled
		}
	}

	return true, isMaskEnabled
}

// checkKeyPermission prevents a privilege escalation in AddKey/UpdateKey.
//
// The authorization filter only authorizes the request against the key's
// "owner" field, but access-key authentication derives the caller identity
// from the separate Organization/User/Application fields (see
// routers.getUsernameByAccessKey). Without this check, an administrator of one
// organization could create a key with owner=<their-org> (passing authz) while
// setting organization=built-in and user=admin, producing a key that
// authenticates as the global administrator.
//
// For a non-global admin it therefore pins Owner and Organization to the
// caller's own organization and rejects any attempt to point the key's
// identity at another organization, a specific application, or (for updates) a
// key that does not already belong to the caller's organization. It writes an
// error response and returns false when the request is not allowed.
func (c *ApiController) checkKeyPermission(oldKey, key *object.Key) bool {
	if c.IsGlobalAdmin() {
		return true
	}

	user := c.GetCurrentUser()
	if user == nil {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return false
	}

	// For updates, the key being modified must belong to the caller's org.
	if oldKey != nil && oldKey.Owner != user.Owner {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return false
	}

	if !user.IsAdmin && (key.User != user.Name || oldKey != nil && oldKey.User != user.Name) {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return false
	}

	// An application-scoped key authenticates as "app/<application>", which is
	// always treated as a global admin, so a non-global admin must never mint one.
	if key.Application != "" {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return false
	}

	// The key's identity must stay within the caller's own organization.
	if (key.Owner != "" && key.Owner != user.Owner) ||
		(key.Organization != "" && key.Organization != user.Owner) {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return false
	}

	key.Owner = user.Owner
	key.Organization = user.Owner
	return true
}

func refineFullFilePath(fullFilePath string) (string, string) {
	tokens := strings.Split(fullFilePath, "/")
	if len(tokens) >= 2 && tokens[0] == "Direct" && tokens[1] != "" {
		providerName := tokens[1]
		res := strings.Join(tokens[2:], "/")
		return providerName, "/" + res
	} else {
		return "", fullFilePath
	}
}

func (c *ApiController) GetProviderFromContext(category string) (*object.Provider, error) {
	providerName := c.Ctx.Input.Query("provider")
	if providerName == "" {
		field := c.Ctx.Input.Query("field")
		value := c.Ctx.Input.Query("value")
		if field == "provider" && value != "" {
			providerName = value
		} else {
			fullFilePath := c.Ctx.Input.Query("fullFilePath")
			providerName, _ = refineFullFilePath(fullFilePath)
		}
	}

	if providerName != "" {
		provider, err := object.GetProvider(util.GetId("admin", providerName))
		if err != nil {
			return nil, err
		}

		if provider == nil {
			err = fmt.Errorf(c.T("util:The provider: %s is not found"), providerName)
			return nil, err
		}

		return provider, nil
	}

	userId, ok := c.RequireSignedIn()
	if !ok {
		return nil, errors.New(c.T("general:Please login first"))
	}

	application, err := object.GetApplicationByUserId(userId)
	if err != nil {
		return nil, err
	}

	if application == nil {
		return nil, fmt.Errorf(c.T("util:No application is found for userId: %s"), userId)
	}

	var provider *object.Provider
	if category == "Storage" {
		provider, err = application.GetStorageProvider()
	} else {
		provider, err = application.GetProviderByCategory(category)
	}
	if err != nil {
		return nil, err
	}

	if provider == nil {
		return nil, fmt.Errorf(c.T("util:No provider for category: %s is found for application: %s"), category, application.Name)
	}

	return provider, nil
}

func checkQuotaForApplication(count int) error {
	quota := conf.GetConfigQuota().Application
	if quota == -1 {
		return nil
	}
	if count >= quota {
		return fmt.Errorf("application quota is exceeded")
	}
	return nil
}

func checkQuotaForOrganization(count int) error {
	quota := conf.GetConfigQuota().Organization
	if quota == -1 {
		return nil
	}
	if count >= quota {
		return fmt.Errorf("organization quota is exceeded")
	}
	return nil
}

func checkQuotaForProvider(count int) error {
	quota := conf.GetConfigQuota().Provider
	if quota == -1 {
		return nil
	}
	if count >= quota {
		return fmt.Errorf("provider quota is exceeded")
	}
	return nil
}

func checkQuotaForUser() error {
	quota := conf.GetConfigQuota().User
	if quota == -1 {
		return nil
	}

	count, err := object.GetUserCount("", "", "", "", "")
	if err != nil {
		return err
	}

	if int(count) >= quota {
		return fmt.Errorf("user quota is exceeded")
	}
	return nil
}

func getInvalidSmsReceivers(smsForm SmsForm) []string {
	var invalidReceivers []string
	for _, receiver := range smsForm.Receivers {
		// The receiver phone format: E164 like +8613854673829 +441932567890
		if !util.IsPhoneValid(receiver, "") {
			invalidReceivers = append(invalidReceivers, receiver)
		}
	}
	return invalidReceivers
}

// responseBodyError answers a request body that is not the JSON the API takes, in words the caller can act on
// instead of the decoder's "invalid character 'o' looking for beginning of value"
func (c *ApiController) responseBodyError(err error) {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case len(strings.TrimSpace(string(c.Ctx.Input.RequestBody))) == 0:
		c.ResponseError("the request body is empty, send the fields as a JSON object with Content-Type: application/json")
	case errors.As(err, &syntaxErr):
		c.ResponseError(fmt.Sprintf("the request body is not valid JSON at byte %d (%s), send the fields as a JSON object with Content-Type: application/json, not as a form", syntaxErr.Offset, err.Error()))
	case errors.As(err, &typeErr):
		c.ResponseError(fmt.Sprintf("the field %q of the request body must be a %s, not a %s", typeErr.Field, typeErr.Type.Kind().String(), typeErr.Value))
	default:
		c.ResponseError(err.Error())
	}
}
