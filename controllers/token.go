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
	"fmt"
	"net/http"
	"net/url"

	"github.com/beego/beego/v2/core/utils/pagination"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

// GetTokens
// @Title GetTokens
// @Tag Token API
// @Description get tokens
// @Param   owner     query    string  true        "The organization name (e.g., built-in)"
// @Param   pageSize     query    string  true        "The size of each page"
// @Param   p     query    string  true        "The number of the page"
// @Success 200 {array} object.Token The Response object
// @router /get-tokens [get]
func (c *ApiController) GetTokens() {
	owner := c.Ctx.Input.Query("owner")
	limit := c.Ctx.Input.Query("pageSize")
	page := c.Ctx.Input.Query("p")
	field := c.Ctx.Input.Query("field")
	value := c.Ctx.Input.Query("value")
	sortField := c.Ctx.Input.Query("sortField")
	sortOrder := c.Ctx.Input.Query("sortOrder")
	organization := c.Ctx.Input.Query("organization")
	if limit == "" || page == "" {
		token, err := object.GetTokens(owner, organization)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.ResponseOk(token)
	} else {
		limit := util.ParseInt(limit)
		count, err := object.GetTokenCount(owner, organization, field, value)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		paginator := pagination.NewPaginator(c.Ctx.Request, limit, count)
		tokens, err := object.GetPaginationTokens(owner, organization, paginator.Offset(), limit, field, value, sortField, sortOrder)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.ResponseOk(tokens, paginator.Nums())
	}
}

// GetToken
// @Title GetToken
// @Tag Token API
// @Description get token
// @Param   id     query    string  true        "The token ID in format: organization/token-name (e.g., built-in/token-123456)"
// @Success 200 {object} object.Token The Response object
// @router /get-token [get]
func (c *ApiController) GetToken() {
	id := c.Ctx.Input.Query("id")
	organization := c.Ctx.Input.Query("organization")
	token, err := object.GetToken(id)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if token == nil {
		c.ResponseError(fmt.Sprintf(c.T("general:The token: %s does not exist"), id))
		return
	}

	isGlobalAdmin, _ := c.isGlobalAdmin()
	if token.Organization != organization && !isGlobalAdmin {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	c.ResponseOk(token)
}

// UpdateToken
// @Title UpdateToken
// @Tag Token API
// @Description update token
// @Param   id     query    string  true        "The token ID in format: organization/token-name (e.g., built-in/token-123456)"
// @Param   body    body   object.Token  true        "Details of the token"
// @Success 200 {object} controllers.Response The Response object
// @router /update-token [post]
func (c *ApiController) UpdateToken() {
	id := c.Ctx.Input.Query("id")

	var token object.Token
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &token)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if !c.requireTokenPermission(&token, true) {
		return
	}

	c.Data["json"] = WrapActionResponse(object.UpdateToken(id, &token, c.IsGlobalAdmin()))
	c.ServeJSON()
}

// AddToken
// @Title AddToken
// @Tag Token API
// @Description add token
// @Param   body    body   object.Token  true        "Details of the token"
// @Success 200 {object} controllers.Response The Response object
// @router /add-token [post]
func (c *ApiController) AddToken() {
	var token object.Token
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &token)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if !c.requireTokenPermission(&token, true) {
		return
	}

	c.Data["json"] = WrapActionResponse(object.AddToken(&token))
	c.ServeJSON()
}

// DeleteToken
// @Tag Token API
// @Title DeleteToken
// @Description delete token
// @Param   body    body   object.Token  true        "Details of the token"
// @Success 200 {object} controllers.Response The Response object
// @router /delete-token [post]
func (c *ApiController) DeleteToken() {
	var token object.Token
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &token)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if !c.requireTokenPermission(&token, false) {
		return
	}

	c.Data["json"] = WrapActionResponse(object.DeleteToken(&token))
	c.ServeJSON()
}

func (c *ApiController) requireTokenPermission(token *object.Token, checkApplication bool) bool {
	isGlobalAdmin, user := c.isGlobalAdmin()
	if isGlobalAdmin {
		return true
	}

	if user == nil || !user.IsAdmin || user.Owner != token.Organization {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return false
	}

	if !checkApplication {
		return true
	}

	application, err := object.GetApplication(util.GetId("admin", token.Application))
	if err != nil {
		c.ResponseError(err.Error())
		return false
	}
	if application == nil || application.Organization != token.Organization {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return false
	}

	return true
}

// GetOAuthToken
// @Title GetOAuthToken
// @Tag Token API
// @Description get OAuth access token
// @Param   grant_type     query    string  true        "OAuth grant type"
// @Param   client_id     query    string  true        "OAuth client id"
// @Param   client_secret     query    string  true        "OAuth client secret"
// @Param   code     query    string  true        "OAuth code"
// @Param   tag     query    string  false        "set to wechat_miniprogram for WeChat Mini Program login, code is then the wx.login code"
// @Param   phone_code     query    string  false        "WeChat Mini Program only: code from the getPhoneNumber button, used to link or create the user by phone number"
// @Param   phone_required     query    bool  false        "WeChat Mini Program only: return phone_required instead of creating a user without a phone number"
// @Success 200 {object} object.TokenWrapper The Response object
// @Success 400 {object} object.TokenError The Response object
// @Success 401 {object} object.TokenError The Response object
// @router /login/oauth/access_token [post]
func (c *ApiController) GetOAuthToken() {
	c.Ctx.Output.Header("Cache-Control", "no-store")
	c.Ctx.Output.Header("Pragma", "no-cache")

	clientId := c.Ctx.Input.Query("client_id")
	clientSecret := c.Ctx.Input.Query("client_secret")
	assertion := c.Ctx.Input.Query("assertion")
	clientAssertion := c.Ctx.Input.Query("client_assertion")
	clientAssertionType := c.Ctx.Input.Query("client_assertion_type")
	grantType := c.Ctx.Input.Query("grant_type")
	code := c.Ctx.Input.Query("code")
	verifier := c.Ctx.Input.Query("code_verifier")
	scope := c.Ctx.Input.Query("scope")
	nonce := c.Ctx.Input.Query("nonce")
	username := c.Ctx.Input.Query("username")
	password := c.Ctx.Input.Query("password")
	countryCode := c.Ctx.Input.Query("country_code")
	tag := c.Ctx.Input.Query("tag")
	avatar := c.Ctx.Input.Query("avatar")
	phoneCode := c.Ctx.Input.Query("phone_code")
	phoneRequired := c.Ctx.Input.Query("phone_required") == "true"
	refreshToken := c.Ctx.Input.Query("refresh_token")
	deviceCode := c.Ctx.Input.Query("device_code")
	subjectToken := c.Ctx.Input.Query("subject_token")
	subjectTokenType := c.Ctx.Input.Query("subject_token_type")
	actorToken := c.Ctx.Input.Query("actor_token")
	actorTokenType := c.Ctx.Input.Query("actor_token_type")
	requestedTokenType := c.Ctx.Input.Query("requested_token_type")
	connection := c.Ctx.Input.Query("connection")
	audience := c.Ctx.Input.Query("audience")
	resource := c.Ctx.Input.Query("resource")
	authorizationDetails := c.Ctx.Input.Query("authorization_details")
	expiresIn := c.Ctx.Input.Query("expires_in")
	maxUses := c.Ctx.Input.Query("max_uses")

	if clientId == "" && clientSecret == "" {
		clientId, clientSecret, _ = c.getClientBasicAuth()
	}

	if len(c.Ctx.Input.RequestBody) != 0 && grantType != "urn:ietf:params:oauth:grant-type:device_code" {
		// If clientId is empty, try to read data from RequestBody
		var tokenRequest TokenRequest
		err := json.Unmarshal(c.Ctx.Input.RequestBody, &tokenRequest)
		if err == nil {
			if clientId == "" {
				clientId = tokenRequest.ClientId
			}
			if clientSecret == "" {
				clientSecret = tokenRequest.ClientSecret
			}
			if clientAssertion == "" {
				clientAssertion = tokenRequest.ClientAssertion
			}
			if clientAssertionType == "" {
				clientAssertionType = tokenRequest.ClientAssertionType
			}
			if grantType == "" {
				grantType = tokenRequest.GrantType
			}
			if code == "" {
				code = tokenRequest.Code
			}
			if verifier == "" {
				verifier = tokenRequest.Verifier
			}
			if scope == "" {
				scope = tokenRequest.Scope
			}
			if nonce == "" {
				nonce = tokenRequest.Nonce
			}
			if username == "" {
				username = tokenRequest.Username
			}
			if password == "" {
				password = tokenRequest.Password
			}
			if countryCode == "" {
				countryCode = tokenRequest.CountryCode
			}
			if tag == "" {
				tag = tokenRequest.Tag
			}
			if avatar == "" {
				avatar = tokenRequest.Avatar
			}
			if phoneCode == "" {
				phoneCode = tokenRequest.PhoneCode
			}
			if !phoneRequired {
				phoneRequired = tokenRequest.PhoneRequired
			}
			if refreshToken == "" {
				refreshToken = tokenRequest.RefreshToken
			}
			if subjectToken == "" {
				subjectToken = tokenRequest.SubjectToken
			}
			if subjectTokenType == "" {
				subjectTokenType = tokenRequest.SubjectTokenType
			}
			if actorToken == "" {
				actorToken = tokenRequest.ActorToken
			}
			if actorTokenType == "" {
				actorTokenType = tokenRequest.ActorTokenType
			}
			if requestedTokenType == "" {
				requestedTokenType = tokenRequest.RequestedTokenType
			}
			if connection == "" {
				connection = tokenRequest.Connection
			}
			if audience == "" {
				audience = tokenRequest.Audience
			}
			if resource == "" {
				resource = tokenRequest.Resource
			}
			if assertion == "" {
				assertion = tokenRequest.Assertion
			}
			if authorizationDetails == "" && len(tokenRequest.AuthorizationDetails) > 0 {
				authorizationDetails = getJsonStringOrRaw(tokenRequest.AuthorizationDetails)
			}
			if expiresIn == "" && tokenRequest.ExpiresIn != nil {
				expiresIn = fmt.Sprint(tokenRequest.ExpiresIn)
			}
			if maxUses == "" && tokenRequest.MaxUses != nil {
				maxUses = fmt.Sprint(tokenRequest.MaxUses)
			}
		}
	}

	// Extract DPoP proof header (RFC 9449). Empty string when DPoP is not used.
	dpopProof := c.Ctx.Request.Header.Get("DPoP")

	host := c.Ctx.Request.Host

	if grantType == object.CibaGrantType {
		token, err := object.GetCibaToken(clientId, clientSecret, clientAssertion, clientAssertionType, c.Ctx.Input.Query("auth_req_id"), host)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.Data["json"] = token
		c.SetTokenErrorHttpStatus()
		c.ServeJSON()
		return
	}

	var pendingDeviceCode string
	var pendingDeviceAuthCache object.DeviceAuthCache

	if deviceCode != "" {
		deviceAuthCache, ok := object.DeviceAuthMap.Load(deviceCode)
		if !ok {
			c.Data["json"] = &object.TokenError{
				Error:            "expired_token",
				ErrorDescription: "token is expired",
			}
			c.SetTokenErrorHttpStatus()
			c.ServeJSON()
			return
		}

		deviceAuthCacheCast := deviceAuthCache.(object.DeviceAuthCache)

		if deviceAuthCacheCast.IsExpired() {
			object.DeviceAuthMap.Delete(deviceCode)
			c.Data["json"] = &object.TokenError{
				Error:            "expired_token",
				ErrorDescription: "token is expired",
			}
			c.SetTokenErrorHttpStatus()
			c.ServeJSON()
			return
		}

		if deviceAuthCacheCast.Status == object.DeviceAuthStatusDenied {
			c.Data["json"] = &object.TokenError{
				Error:            "access_denied",
				ErrorDescription: "device login was denied",
			}
			c.SetTokenErrorHttpStatus()
			c.ServeJSON()
			return
		}

		if deviceAuthCacheCast.Status == object.DeviceAuthStatusTokenIssued {
			c.Data["json"] = &object.TokenError{
				Error:            "access_denied",
				ErrorDescription: "device_code has already been used",
			}
			c.SetTokenErrorHttpStatus()
			c.ServeJSON()
			return
		}

		if !deviceAuthCacheCast.UserSignIn {
			c.Data["json"] = &object.TokenError{
				Error:            "authorization_pending",
				ErrorDescription: "authorization pending",
			}
			c.SetTokenErrorHttpStatus()
			c.ServeJSON()
			return
		}
		// Bind client_id to the application from the original device auth request.
		if deviceAuthCacheCast.ClientId != "" && deviceAuthCacheCast.ClientId != clientId {
			c.Data["json"] = &object.TokenError{
				Error:            object.InvalidClient,
				ErrorDescription: "client_id does not match the device authorization request",
			}
			c.SetTokenErrorHttpStatus()
			c.ServeJSON()
			return
		}

		// RFC 8707: the token request must keep the resource the device authorization was approved for
		if resource != deviceAuthCacheCast.Resource {
			c.Data["json"] = &object.TokenError{
				Error:            object.InvalidTarget,
				ErrorDescription: fmt.Sprintf("resource parameter does not match the device authorization request, expected: [%s], got: [%s]", deviceAuthCacheCast.Resource, resource),
			}
			c.SetTokenErrorHttpStatus()
			c.ServeJSON()
			return
		}

		username = deviceAuthCacheCast.UserName
		scope = deviceAuthCacheCast.Scope
		resource = deviceAuthCacheCast.Resource

		// Atomically claim the device code: a device code is single-use (RFC 8628), and a plain
		// Load followed by a Store after token generation lets concurrent requests all pass the
		// status check and receive tokens.
		claimed, ok := object.DeviceAuthMap.LoadAndDelete(deviceCode)
		if !ok {
			c.Data["json"] = &object.TokenError{
				Error:            "access_denied",
				ErrorDescription: "device_code has already been used",
			}
			c.SetTokenErrorHttpStatus()
			c.ServeJSON()
			return
		}
		pendingDeviceCode = deviceCode
		pendingDeviceAuthCache = claimed.(object.DeviceAuthCache)
	} else if grantType == "urn:ietf:params:oauth:grant-type:device_code" {
		c.Data["json"] = &object.TokenError{
			Error:            "invalid_request",
			ErrorDescription: "device_code parameter is required for this grant type",
		}
		c.SetTokenErrorHttpStatus()
		c.ServeJSON()
		return
	}

	var taskOptions *object.TaskTokenOptions
	if grantType == "urn:ietf:params:oauth:grant-type:token-exchange" {
		var tokenError *object.TokenError
		taskOptions, tokenError = object.ParseTaskTokenOptions(authorizationDetails, expiresIn, maxUses)
		if tokenError != nil {
			c.Data["json"] = tokenError
			c.SetTokenErrorHttpStatus()
			c.ServeJSON()
			return
		}
	}

	token, err := object.GetOAuthToken(grantType, clientId, clientSecret, code, verifier, scope, nonce, username, password, countryCode, host, refreshToken, tag, avatar, phoneCode, phoneRequired, c.GetAcceptLanguage(), subjectToken, subjectTokenType, actorToken, actorTokenType, requestedTokenType, assertion, clientAssertion, clientAssertionType, audience, resource, dpopProof, util.GetClientIpFromRequest(c.Ctx.Request), connection, taskOptions)
	if err != nil {
		if pendingDeviceCode != "" {
			object.DeviceAuthMap.Store(pendingDeviceCode, pendingDeviceAuthCache)
		}
		c.ResponseError(err.Error())
		return
	}

	if pendingDeviceCode != "" {
		if _, isTokenError := token.(*object.TokenError); isTokenError {
			// Give the device code back so the client can retry a failed exchange
			object.DeviceAuthMap.Store(pendingDeviceCode, pendingDeviceAuthCache)
		} else {
			pendingDeviceAuthCache.Status = object.DeviceAuthStatusTokenIssued
			object.DeviceAuthMap.Store(pendingDeviceCode, pendingDeviceAuthCache)
		}
	}

	c.Data["json"] = token
	c.SetTokenErrorHttpStatus()
	c.ServeJSON()
}

// RefreshToken
// @Title RefreshToken
// @Tag Token API
// @Description refresh OAuth access token
// @Param   grant_type     query    string  true        "OAuth grant type"
// @Param	refresh_token	query	string	true		"OAuth refresh token"
// @Param   scope     query    string  true        "OAuth scope"
// @Param   client_id     query    string  true        "OAuth client id"
// @Param   client_secret     query    string  false        "OAuth client secret"
// @Success 200 {object} object.TokenWrapper The Response object
// @Success 400 {object} object.TokenError The Response object
// @Success 401 {object} object.TokenError The Response object
// @router /login/oauth/refresh_token [post]
func (c *ApiController) RefreshToken() {
	c.Ctx.Output.Header("Cache-Control", "no-store")
	c.Ctx.Output.Header("Pragma", "no-cache")

	grantType := c.Ctx.Input.Query("grant_type")
	refreshToken := c.Ctx.Input.Query("refresh_token")
	scope := c.Ctx.Input.Query("scope")
	clientId := c.Ctx.Input.Query("client_id")
	clientSecret := c.Ctx.Input.Query("client_secret")
	resource := c.Ctx.Input.Query("resource")
	host := c.Ctx.Request.Host

	if clientId == "" {
		// If clientID is empty, try to read data from RequestBody
		var tokenRequest TokenRequest
		if err := json.Unmarshal(c.Ctx.Input.RequestBody, &tokenRequest); err == nil {
			clientId = tokenRequest.ClientId
			clientSecret = tokenRequest.ClientSecret
			grantType = tokenRequest.GrantType
			scope = tokenRequest.Scope
			refreshToken = tokenRequest.RefreshToken
			if resource == "" {
				resource = tokenRequest.Resource
			}
		}
	}

	ok, application, clientId, clientSecret, err := c.ValidateOAuth(true)
	if err != nil || !ok {
		return
	}

	dpopProof := c.Ctx.Request.Header.Get("DPoP")
	refreshToken2, err := object.RefreshToken(application, grantType, refreshToken, scope, clientId, clientSecret, resource, host, dpopProof, "/api/login/oauth/refresh_token")
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Data["json"] = refreshToken2
	c.SetTokenErrorHttpStatus()
	c.ServeJSON()
}

// RevokeToken
// @Title RevokeToken
// @Tag Login API
// @Description revoke an OAuth access token or refresh token (RFC 7009), revoking a refresh token also revokes its access tokens
// @Param   token     formData    string  true        "access_token's value or refresh_token's value"
// @Param   token_type_hint     formData    string  false        "the token type access_token or refresh_token"
// @Param   client_id     formData    string  false        "OAuth client id"
// @Param   client_secret     formData    string  false        "OAuth client secret"
// @Success 200 The token has been revoked or is unknown
// @Success 400 {object} object.TokenError The Response object
// @Success 401 {object} object.TokenError The Response object
// @router /login/oauth/revoke [post]
func (c *ApiController) RevokeToken() {
	c.Ctx.Output.Header("Cache-Control", "no-store")
	c.Ctx.Output.Header("Pragma", "no-cache")

	tokenValue := c.Ctx.Input.Query("token")
	tokenTypeHint := c.Ctx.Input.Query("token_type_hint")
	clientId := c.Ctx.Input.Query("client_id")
	clientSecret := c.Ctx.Input.Query("client_secret")
	if clientId == "" && clientSecret == "" {
		clientId, clientSecret, _ = c.getClientBasicAuth()
	}

	if clientId == "" {
		c.ResponseTokenError(object.InvalidClient, "client_id is required")
		return
	}

	application, err := object.GetApplicationByClientId(clientId)
	if err != nil {
		c.ResponseTokenError(object.InvalidClient, err.Error())
		return
	}
	if application == nil || (clientSecret != "" && !application.IsClientSecretValid(clientSecret)) {
		c.ResponseTokenError(object.InvalidClient, c.T("token:Invalid application or wrong clientSecret"))
		return
	}

	if tokenValue == "" {
		c.ResponseTokenError(object.InvalidRequest, "token is required")
		return
	}

	tokenError, err := object.RevokeToken(application, clientSecret, tokenValue, tokenTypeHint)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if tokenError != nil {
		c.ResponseTokenError(tokenError.Error, tokenError.ErrorDescription)
		return
	}

	c.Ctx.Output.SetStatus(http.StatusOK)
	c.Ctx.Output.Body([]byte{})
}

func (c *ApiController) ResponseTokenError(errorMsg string, errorDescription string) {
	c.Data["json"] = &object.TokenError{
		Error:            errorMsg,
		ErrorDescription: errorDescription,
	}
	c.SetTokenErrorHttpStatus()
	c.ServeJSON()
}

func (c *ApiController) ValidateOAuth(ignoreValidSecret bool) (ok bool, application *object.Application, clientId, clientSecret string, err error) {
	reqClientId := c.Ctx.Input.Query("client_id")
	reqClientSecret := c.Ctx.Input.Query("client_secret")
	clientAssertion := c.Ctx.Input.Query("client_assertion")
	clientAssertionType := c.Ctx.Input.Query("client_assertion_type")

	if reqClientId == "" && clientAssertionType == "" {
		var tokenRequest TokenRequest
		if err := json.Unmarshal(c.Ctx.Input.RequestBody, &tokenRequest); err == nil {
			reqClientId = tokenRequest.ClientId
			reqClientSecret = tokenRequest.ClientSecret
			clientAssertion = tokenRequest.ClientAssertion
			clientAssertionType = tokenRequest.ClientAssertionType
		}
	}

	if clientAssertionType == "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" {
		ok, application, err = object.ValidateClientAssertion(clientAssertion, reqClientId, c.Ctx.Request.Host)
		if err != nil {
			c.ResponseTokenError(object.InvalidClient, err.Error())
			return
		}

		if !ok || application == nil {
			c.ResponseTokenError(object.InvalidClient, "client_assertion is invalid")
			return
		}

		clientSecret = application.ClientSecret
		clientId = application.ClientId
		ok = true
		return
	}

	if reqClientId == "" && reqClientSecret == "" {
		clientId, clientSecret, ok = c.getClientBasicAuth()
		if !ok {
			clientId = c.Ctx.Input.Query("client_id")
			clientSecret = c.Ctx.Input.Query("client_secret")
			if clientId == "" || clientSecret == "" {
				c.ResponseTokenError(object.InvalidRequest, "")
				return
			}
		}
	} else {
		clientId = reqClientId
		clientSecret = reqClientSecret
	}

	application, err = object.GetApplicationByClientId(clientId)
	if err != nil {
		c.ResponseTokenError(object.InvalidClient, err.Error())
		return
	}

	if application == nil || (!application.IsClientSecretValid(clientSecret) && !ignoreValidSecret) {
		c.ResponseTokenError(object.InvalidClient, c.T("token:Invalid application or wrong clientSecret"))
		return
	}

	ok = true
	return
}

// IntrospectToken
// @Title IntrospectToken
// @Tag Login API
// @Description The introspection endpoint is an OAuth 2.0 endpoint that takes a
// parameter representing an OAuth 2.0 token and returns a JSON document
// representing the meta information surrounding the
// token, including whether this token is currently active.
// This endpoint support Basic Authorization and authorization defined in RFC 7523.
//
// @Param token formData string true "access_token's value or refresh_token's value"
// @Param token_type_hint formData string true "the token type access_token or refresh_token"
// @Success 200 {object} object.IntrospectionResponse The Response object
// @Success 400 {object} object.TokenError The Response object
// @Success 401 {object} object.TokenError The Response object
// @router /login/oauth/introspect [post]
func (c *ApiController) IntrospectToken() {
	tokenValue := c.Ctx.Input.Query("token")

	ok, application, _, _, err := c.ValidateOAuth(false)
	if err != nil || !ok {
		return
	}

	respondWithInactiveToken := func() {
		c.Data["json"] = &object.IntrospectionResponse{Active: false}
		c.ServeJSON()
	}

	tokenTypeHint := c.Ctx.Input.Query("token_type_hint")
	var token *object.Token
	if tokenTypeHint != "" {
		token, err = object.GetTokenByTokenValue(tokenValue, tokenTypeHint)
		if err != nil {
			c.ResponseTokenError(object.InvalidRequest, err.Error())
			return
		}
		if token == nil || token.ExpiresIn <= 0 {
			respondWithInactiveToken()
			return
		}
	}

	var introspectionResponse object.IntrospectionResponse

	if application.TokenFormat == "JWT-Standard" {
		jwtToken, err := object.ParseStandardJwtTokenByApplication(tokenValue, application)
		if err != nil {
			respondWithInactiveToken()
			return
		}

		introspectionResponse = object.IntrospectionResponse{
			Active:    true,
			Scope:     jwtToken.Scope,
			Username:  jwtToken.Name,
			TokenType: jwtToken.TokenType,
			Exp:       jwtToken.ExpiresAt.Unix(),
			Iat:       jwtToken.IssuedAt.Unix(),
			Nbf:       jwtToken.NotBefore.Unix(),
			Sub:       jwtToken.Subject,
			Aud:       jwtToken.Audience,
			Iss:       jwtToken.Issuer,
			Jti:       jwtToken.ID,
		}
	} else {
		jwtToken, err := object.ParseJwtTokenByApplication(tokenValue, application)
		if err != nil {
			respondWithInactiveToken()
			return
		}

		introspectionResponse = object.IntrospectionResponse{
			Active: true,
			Exp:    jwtToken.ExpiresAt.Unix(),
			Iat:    jwtToken.IssuedAt.Unix(),
			Nbf:    jwtToken.NotBefore.Unix(),
			Sub:    jwtToken.Subject,
			Aud:    jwtToken.Audience,
			Iss:    jwtToken.Issuer,
			Jti:    jwtToken.ID,
		}

		if jwtToken.Scope != "" {
			introspectionResponse.Scope = jwtToken.Scope
		}
		if jwtToken.Name != "" {
			introspectionResponse.Username = jwtToken.Name
		}
		if jwtToken.TokenType != "" {
			introspectionResponse.TokenType = jwtToken.TokenType
		}
	}

	if tokenTypeHint == "" {
		token, err = object.GetTokenByTokenValue(tokenValue, introspectionResponse.TokenType)
		if err != nil {
			c.ResponseTokenError(object.InvalidRequest, err.Error())
			return
		}
		if token == nil || token.ExpiresIn <= 0 {
			respondWithInactiveToken()
			return
		}
	}

	if token != nil {
		// The token's user may have been forbidden or deleted after the token was issued
		isUserActive, err := token.IsUserActive()
		if err != nil {
			c.ResponseTokenError(object.InvalidRequest, err.Error())
			return
		}
		if !isUserActive {
			respondWithInactiveToken()
			return
		}
		isActorActive, err := token.IsActorActive()
		if err != nil {
			c.ResponseTokenError(object.InvalidRequest, err.Error())
			return
		}
		if !isActorActive {
			respondWithInactiveToken()
			return
		}
		// a resource server checking a task token uses it once
		hasUse, err := token.ConsumeUse()
		if err != nil {
			c.ResponseTokenError(object.InvalidRequest, err.Error())
			return
		}
		if !hasUse {
			respondWithInactiveToken()
			return
		}

		application, err = object.GetApplication(fmt.Sprintf("%s/%s", token.Owner, token.Application))
		if err != nil {
			c.ResponseTokenError(object.InvalidClient, err.Error())
			return
		}
		if application == nil {
			c.ResponseError(fmt.Sprintf(c.T("auth:The application: %s does not exist"), token.Application))
			return
		}

		introspectionResponse.TokenType = token.TokenType
		introspectionResponse.ClientId = application.ClientId

		introspectionResponse.Act = token.GetActor()
		if token.AuthorizationDetails != "" {
			introspectionResponse.AuthorizationDetails = json.RawMessage(token.AuthorizationDetails)
		}

		// Expose DPoP key binding in the introspection response (RFC 9449 §8).
		if token.DPoPJkt != "" {
			introspectionResponse.Cnf = &object.DPoPConfirmation{JKT: token.DPoPJkt}
		}
	}

	c.Data["json"] = introspectionResponse
	c.ServeJSON()
}

// getClientBasicAuth reads client_secret_basic credentials. RFC 6749 2.3.1
// form-urlencodes the client id and secret before they are put in the header;
// a client that sends them unencoded keeps working.
func (c *ApiController) getClientBasicAuth() (string, string, bool) {
	clientId, clientSecret, ok := c.Ctx.Request.BasicAuth()
	if !ok {
		return "", "", false
	}

	decodedId, errId := url.QueryUnescape(clientId)
	decodedSecret, errSecret := url.QueryUnescape(clientSecret)
	if errId != nil || errSecret != nil || (decodedId == clientId && decodedSecret == clientSecret) {
		return clientId, clientSecret, true
	}

	application, err := object.GetApplicationByClientId(clientId)
	if err == nil && application != nil && application.IsClientSecretValid(clientSecret) {
		return clientId, clientSecret, true
	}
	return decodedId, decodedSecret, true
}

// getJsonStringOrRaw reads a JSON value that is either a string holding JSON or the JSON itself
func getJsonStringOrRaw(data json.RawMessage) string {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		return text
	}
	return string(data)
}
