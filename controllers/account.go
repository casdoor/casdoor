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
	"time"

	"github.com/beego/beego/v2/core/logs"
	"github.com/casdoor/casdoor/captcha"
	"github.com/casdoor/casdoor/ee"
	"github.com/casdoor/casdoor/form"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

const (
	ResponseTypeLogin   = "login"
	ResponseTypeCode    = "code"
	ResponseTypeToken   = "token"
	ResponseTypeIdToken = "id_token"
	ResponseTypeSaml    = "saml"
	ResponseTypeCas     = "cas"
	ResponseTypeDevice  = "device"
)

type Response struct {
	Status string      `json:"status"`
	Code   string      `json:"code,omitempty"`
	Msg    string      `json:"msg"`
	Sub    string      `json:"sub"`
	Name   string      `json:"name"`
	Data   interface{} `json:"data"`
	Data2  interface{} `json:"data2"`
	Data3  interface{} `json:"data3"`
}

type Captcha struct {
	Owner         string `json:"owner"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	AppKey        string `json:"appKey"`
	Scene         string `json:"scene"`
	CaptchaId     string `json:"captchaId"`
	CaptchaImage  []byte `json:"captchaImage"`
	ClientId      string `json:"clientId"`
	ClientSecret  string `json:"clientSecret"`
	ClientId2     string `json:"clientId2"`
	ClientSecret2 string `json:"clientSecret2"`
	SubType       string `json:"subType"`
	ChallengeUrl  string `json:"challengeUrl,omitempty"`
}

// this API is used by "Api URL" of Flarum's FoF Passport plugin
// https://github.com/FriendsOfFlarum/passport
type LaravelResponse struct {
	Id              string `json:"id"`
	Name            string `json:"name"`
	Email           string `json:"email"`
	EmailVerifiedAt string `json:"email_verified_at"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

// Signup
// @Tag Login API
// @Title Signup
// @Description sign up a new user
// @Param   body    body   form.AuthForm  true        "Signup request"
// @Success 200 {object} controllers.Response The Response object
// @router /signup [post]
func (c *ApiController) Signup() {
	var authForm form.AuthForm
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &authForm)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	application, err := object.GetApplication(fmt.Sprintf("admin/%s", authForm.Application))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if application == nil {
		c.ResponseError(fmt.Sprintf(c.T("auth:The application: %s does not exist"), authForm.Application))
		return
	}

	if !application.EnableSignUp || !application.IsSignupAllowedFor(authForm.Organization) {
		c.ResponseError(c.T("account:The application does not allow to sign up new account"))
		return
	}

	// without self signup, the signup page only takes the invitation codes an admin hands out,
	// an invalid code is refused by CheckInvitationCode below
	if !application.IsSelfSignupEnabled() && authForm.InvitationCode == "" {
		c.ResponseError(c.T("account:The application does not allow to sign up new account"))
		return
	}

	organization, err := object.GetOrganization(util.GetId("admin", authForm.Organization))
	if err != nil {
		c.ResponseError(c.T(err.Error()))
		return
	}

	if organization == nil {
		c.ResponseError(fmt.Sprintf(c.T("auth:The organization: %s does not exist"), authForm.Organization))
		return
	}

	// a value posted for a hidden signup item did not come from the signup page
	application.ClearHiddenSignupFields(&authForm)

	clientIp := util.GetClientIpFromRequest(c.Ctx.Request)
	err = object.CheckEntryIp(clientIp, nil, application, organization, c.GetAcceptLanguage())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	var enableCaptcha bool
	if enableCaptcha, err = object.CheckToEnableCaptcha(application, authForm.Organization, authForm.Username, clientIp); err != nil {
		c.ResponseError(err.Error())
		return
	} else if enableCaptcha {
		captchaProvider, err := object.GetCaptchaProviderByApplication(util.GetId(application.Owner, application.Name), "false", c.GetAcceptLanguage())
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		var isHuman bool
		isHuman, err = verifyAuthFormCaptcha(captchaProvider, &authForm)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		if !isHuman {
			c.ResponseError(c.T("verification:Turing test failed."))
			return
		}
	}

	msg := object.CheckUserSignup(application, organization, &authForm, c.GetAcceptLanguage())
	if msg != "" {
		c.ResponseError(msg)
		return
	}

	invitation, msg := object.CheckInvitationCode(application, organization, &authForm, c.GetAcceptLanguage())
	if msg != "" {
		c.ResponseError(msg)
		return
	}
	invitationName := ""
	if invitation != nil {
		invitationName = invitation.Name
	}

	userEmailVerified := false

	if application.IsSignupFieldVisible("Email") && application.GetSignupFieldRule("Email") != "No verification" && authForm.Email != "" {
		err = object.CheckVerifyCodeWithLimitAndIp(organization.Name, nil, clientIp, authForm.Email, authForm.EmailCode, c.GetAcceptLanguage())
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		userEmailVerified = true
	}

	var checkPhone string
	userPhoneVerified := false
	if application.IsSignupFieldVisible("Phone") && application.GetSignupFieldRule("Phone") != "No verification" && authForm.Phone != "" {
		checkPhone, _ = util.GetE164Number(authForm.Phone, authForm.CountryCode)

		err = object.CheckVerifyCodeWithLimitAndIp(organization.Name, nil, clientIp, checkPhone, authForm.PhoneCode, c.GetAcceptLanguage())
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		userPhoneVerified = true
	}

	id, err := object.GenerateIdForNewUser(application)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	username := authForm.Username
	if !application.IsSignupItemVisible("Username") {
		if organization.UseEmailAsUsername && application.IsSignupFieldVisible("Email") {
			username = authForm.Email
		} else {
			username = id
		}
	}

	initScore, err := organization.GetInitScore()
	if err != nil {
		c.ResponseError(fmt.Errorf(c.T("account:Get init score failed, error: %w"), err).Error())
		return
	}

	userType := "normal-user"
	if authForm.Plan != "" && authForm.Pricing != "" {
		err = object.CheckPricingAndPlan(authForm.Organization, authForm.Pricing, authForm.Plan, c.GetAcceptLanguage())
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		userType = "paid-user"
	}

	user := &object.User{
		Owner:             authForm.Organization,
		Name:              username,
		CreatedTime:       util.GetCurrentTime(),
		Id:                id,
		Type:              userType,
		Password:          authForm.Password,
		DisplayName:       authForm.Name,
		Gender:            authForm.Gender,
		Bio:               authForm.Bio,
		Tag:               authForm.Tag,
		Education:         authForm.Education,
		Avatar:            organization.DefaultAvatar,
		Email:             strings.ToLower(authForm.Email),
		Phone:             authForm.Phone,
		CountryCode:       authForm.CountryCode,
		Language:          authForm.Language,
		Address:           []string{},
		Affiliation:       authForm.Affiliation,
		IdCard:            authForm.IdCard,
		Region:            authForm.Region,
		Score:             initScore,
		IsAdmin:           false,
		IsForbidden:       false,
		IsDeleted:         false,
		SignupApplication: application.Name,
		Properties:        map[string]string{},
		Karma:             0,
		Invitation:        invitationName,
		InvitationCode:    authForm.InvitationCode,
		EmailVerified:     userEmailVerified,
		PhoneVerified:     userPhoneVerified,
		RegisterType:      "Application Signup",
		RegisterSource:    fmt.Sprintf("%s/%s", authForm.Organization, application.Name),
	}

	if user.Tag == "" && len(organization.Tags) > 0 {
		tokens := strings.Split(organization.Tags[0], "|")
		if len(tokens) > 0 {
			user.Tag = tokens[0]
		}
	}

	if application.GetSignupItemRule("Display name") == "First, last" {
		if authForm.FirstName != "" || authForm.LastName != "" {
			user.DisplayName = fmt.Sprintf("%s %s", authForm.FirstName, authForm.LastName)
			user.FirstName = authForm.FirstName
			user.LastName = authForm.LastName
		}
	}

	if invitation != nil && invitation.SignupGroup != "" {
		user.Groups = []string{invitation.SignupGroup}
	}

	if application.DefaultGroup != "" && user.Groups == nil {
		user.Groups = []string{application.DefaultGroup}
	}

	if application.DefaultTag != "" && user.Tag == "" {
		user.Tag = application.DefaultTag
	}

	application.ApplySignupApproval(user)

	if deny := object.RunSignupFlows(user, application.Name, clientIp, c.Ctx.Request, object.FlowTriggerPreSignup); deny != "" {
		c.ResponseError(deny)
		return
	}

	affected, err := object.AddUser(user, c.GetAcceptLanguage())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if !affected {
		c.ResponseError(c.T("account:Failed to add user"), util.StructToJson(user))
		return
	}
	object.RunSignupFlows(user, application.Name, clientIp, c.Ctx.Request, object.FlowTriggerPostSignup)

	err = object.AddUserToOriginalDatabase(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if invitation != nil {
		invitation.UsedCount += 1
		_, err := object.UpdateInvitation(invitation.GetId(), invitation, c.GetAcceptLanguage())
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	// no session or authorization code until an administrator approves the user
	if !user.PendingApproval {
		if user.Type == "normal-user" {
			c.renewSessionIdForUser(user.GetId())
			c.SetSessionUsername(user.GetId())

			// the session has to be recorded like a sign-in, otherwise SSO logout cannot find and end it
			sessionId := c.Ctx.Input.CruSession.SessionID(context.Background())
			_, err = object.AddSession(&object.Session{
				Owner:       user.Owner,
				Name:        user.Name,
				Application: application.Name,
				SessionId:   []string{sessionId},
				SessionInfos: []*object.SessionInfo{{
					SessionId:      sessionId,
					CreatedTime:    util.GetCurrentTime(),
					LastActiveTime: util.GetCurrentTime(),
					Ip:             clientIp,
					UserAgent:      c.Ctx.Request.UserAgent(),
				}},
			})
			if err != nil {
				c.ResponseError(err.Error())
				return
			}
		} else if user.Type == "paid-user" {
			c.SetSession("paidUsername", user.GetId())
		}
	}

	if authForm.Email != "" {
		err = object.DisableVerificationCode(organization.Name, nil, authForm.Email)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	if checkPhone != "" {
		err = object.DisableVerificationCode(organization.Name, nil, checkPhone)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	c.Ctx.Input.SetParam("recordUserId", user.GetId())
	c.Ctx.Input.SetParam("recordSignup", "true")

	userId := user.GetId()
	util.LogInfo(c.Ctx, "API: [%s] is signed up as new user", userId)

	if user.PendingApproval {
		c.ResponseOk(userId, "pending-approval")
		return
	}

	// Check if this is an OAuth flow and automatically generate code
	clientId := c.Ctx.Input.Query("clientId")
	responseType := c.Ctx.Input.Query("responseType")
	redirectUri := c.Ctx.Input.Query("redirectUri")
	scope := c.Ctx.Input.Query("scope")
	state := c.Ctx.Input.Query("state")
	nonce := c.Ctx.Input.Query("nonce")
	codeChallenge := c.Ctx.Input.Query("code_challenge")

	isSigninPending, err := object.IsSigninPending(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	// If OAuth parameters are present, generate OAuth code and return it
	if clientId != "" && responseType == ResponseTypeCode && !isSigninPending {
		consentRequired, err := object.CheckConsentRequired(user, application, scope)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		if consentRequired {
			c.ResponseOk(map[string]bool{"required": true})
			return
		}

		code, err := object.GetOAuthCode(userId, clientId, "", "password", responseType, redirectUri, scope, state, nonce, codeChallenge, "", c.Ctx.Input.CruSession.SessionID(context.Background()), time.Now().Unix(), nil, c.Ctx.Request.Host, c.GetAcceptLanguage())
		if err != nil {
			c.ResponseError(err.Error(), nil)
			return
		}

		resp := codeToResponse(code)
		c.Data["json"] = resp
		c.ServeJSON()
		return
	}

	if clientId != "" && isSigninPending {
		c.ResponseOk(userId, "signin-pending")
		return
	}

	c.ResponseOk(userId)
}

// Logout
// @Title Logout
// @Tag Login API
// @Description logout the current user
// @Param   id_token_hint   query        string  false        "id_token_hint"
// @Param   post_logout_redirect_uri    query    string  false     "post_logout_redirect_uri"
// @Param   client_id     query    string  false     "client_id"
// @Param   state     query    string  false     "state"
// @Success 200 {object} controllers.Response The Response object
// @router /logout [get,post]
func (c *ApiController) Logout() {
	// https://openid.net/specs/openid-connect-rpinitiated-1_0-final.html
	idTokenHint := c.GetString("id_token_hint")
	redirectUri := c.GetString("post_logout_redirect_uri")
	clientId := c.GetString("client_id")
	state := c.GetString("state")

	user := c.GetSessionUsername()

	var token *object.Token
	if idTokenHint != "" {
		var err error
		token, err = object.GetTokenByIdToken(idTokenHint)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		// RPs still holding a hint issued before ID tokens were split from access tokens
		if token == nil {
			token, err = object.GetTokenByAccessToken(idTokenHint)
			if err != nil {
				c.ResponseError(err.Error())
				return
			}
		}
	}

	// a hint whose token is already gone (logged out before, or deleted) still ends the current session,
	// so that logging out twice is not an error
	if token == nil {
		// "id_token_hint" is only RECOMMENDED (not REQUIRED) by the OIDC RP-Initiated Logout
		// spec, so when it is absent we log the user out based on the current session. Some
		// clients (e.g. Gitea) only send "post_logout_redirect_uri" (optionally with
		// "client_id"), see: https://github.com/casdoor/casdoor/issues/5607
		// TODO https://github.com/casdoor/casdoor/pull/1494#discussion_r1095675265
		// Retrieve application and token before clearing the session. Prefer the application
		// bound to the session, and fall back to the "client_id" hint when available.
		application := c.GetSessionApplication()
		if application == nil && clientId != "" {
			app, err := object.GetApplicationByClientId(clientId)
			if err != nil {
				c.ResponseError(err.Error())
				return
			}
			application = app
		}

		if user == "" {
			// The session is already gone (expired, or ended from another tab), so there is
			// nothing to log out of, but the user agent still has to be sent back to the RP
			// instead of being left on a JSON response. "client_id" is what lets the redirect
			// URI be validated without an "id_token_hint".
			if redirectUri != "" && application != nil {
				c.redirectToPostLogout(application, redirectUri, state)
				return
			}
			if c.redirectAfterLogout(application, "") {
				return
			}
			c.ResponseOk()
			return
		}
		sessionToken := c.GetSessionToken()

		// Capture the Beego session id before ClearUserSession(): SessionRegenerateID()
		// replaces CruSession's id, so reading it afterwards would miss the id stored in the DB.
		beegoSessionId := c.Ctx.Input.CruSession.SessionID(context.Background())

		// Sent before deleteUserSession(), which expires the tokens that SendBackchannelLogout() looks up.
		// Only the applications signed in with this session are told, the user's other devices stay signed in.
		bcOwner, bcUsername := util.GetOwnerAndNameFromIdNoCheck(user)
		object.SendBackchannelLogout(bcOwner, bcUsername, beegoSessionId, c.Ctx.Request.Host)
		object.SendSamlLogout(bcOwner, bcUsername, []string{beegoSessionId}, c.Ctx.Request.Host)

		c.ClearUserSession()
		c.ClearTokenSession()

		if err := c.deleteUserSession(user, beegoSessionId); err != nil {
			c.ResponseError(err.Error())
			return
		}

		// Propagate logout to external Custom OAuth2 providers
		object.InvokeCustomProviderLogout(application, sessionToken)

		// "post_logout_redirect_uri" has been made optional, see: https://github.com/casdoor/casdoor/issues/2151
		if redirectUri != "" {
			c.redirectToPostLogout(application, redirectUri, state)
			return
		}

		if c.redirectAfterLogout(application, bcOwner) {
			return
		}

		if application == nil || application.Name == "app-built-in" || application.HomepageUrl == "" {
			c.ResponseOk(user)
			return
		}
		c.ResponseOk(user, application.HomepageUrl)
		return
	} else {
		application, err := object.GetApplication(util.GetId(token.Owner, token.Application))
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		if application == nil {
			c.ResponseError(fmt.Sprintf(c.T("auth:The application: %s does not exist"), token.Application))
			return
		}

		if user == "" {
			user = util.GetId(token.Organization, token.User)

			// RecordMessage() captured "recordUserId" from the session before this handler ran,
			// but RP-Initiated Logout may carry no session cookie. Overwrite it with the subject
			// resolved from "id_token_hint" so the audit record and webhook are not left with an
			// empty user and organization.
			c.Ctx.Input.SetParam("recordUserId", user)
		}

		// The session the token was minted under is ended even when the RP calls from its backend
		// without the browser's cookie, so that its other tokens and the browser sign-in go too
		if token.SessionId != "" {
			err = object.LogoutSession(token.Organization, token.User, token.SessionId, c.Ctx.Request.Host)
			if err != nil {
				c.ResponseError(err.Error())
				return
			}
		}

		_, err = object.ExpireToken(token)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		// Capture the Beego session id before ClearUserSession(): SessionRegenerateID()
		// replaces CruSession's id, so reading it afterwards would miss the id stored in the DB.
		beegoSessionId := c.Ctx.Input.CruSession.SessionID(context.Background())

		if beegoSessionId != token.SessionId {
			// Sent before deleteUserSession(), which expires the tokens that SendBackchannelLogout() looks up
			cookieOwner, cookieUsername := util.GetOwnerAndNameFromIdNoCheck(user)
			object.SendBackchannelLogout(cookieOwner, cookieUsername, beegoSessionId, c.Ctx.Request.Host)
			object.SendSamlLogout(cookieOwner, cookieUsername, []string{beegoSessionId}, c.Ctx.Request.Host)
		}

		c.ClearUserSession()
		c.ClearTokenSession()

		// TODO https://github.com/casdoor/casdoor/pull/1494#discussion_r1095675265
		if err := c.deleteUserSession(user, beegoSessionId); err != nil {
			c.ResponseError(err.Error())
			return
		}

		// Propagate logout to external Custom OAuth2 providers
		object.InvokeCustomProviderLogout(application, token.AccessToken)

		// "post_logout_redirect_uri" has been made optional, see: https://github.com/casdoor/casdoor/issues/2151
		if redirectUri == "" {
			if c.redirectAfterLogout(application, token.Organization) {
				return
			}
			c.ResponseOk()
			return
		}
		c.redirectToPostLogout(application, redirectUri, state)
		return
	}
}

// isBrowserNavigation reports whether the browser itself opened the URL, as when an RP sends the user agent
// to the end_session_endpoint, rather than a page fetching it or a backend calling it
func (c *ApiController) isBrowserNavigation() bool {
	if mode := c.Ctx.Request.Header.Get("Sec-Fetch-Mode"); mode != "" {
		return mode == "navigate"
	}
	return strings.Contains(c.Ctx.Request.Header.Get("Accept"), "text/html")
}

// redirectAfterLogout sends a browser that opened the logout endpoint without "post_logout_redirect_uri" to the
// application's homepage, or to the sign-in page, instead of leaving it on a JSON response
func (c *ApiController) redirectAfterLogout(application *object.Application, organization string) bool {
	if !c.isBrowserNavigation() {
		return false
	}

	if application != nil && application.Name != "app-built-in" && application.HomepageUrl != "" {
		c.Ctx.Redirect(http.StatusFound, application.HomepageUrl)
		return true
	}

	if application != nil {
		organization = application.Organization
	}
	originFrontend, _ := object.GetOriginFromHost(c.Ctx.Request.Host)
	loginUrl := fmt.Sprintf("%s/login", originFrontend)
	if organization != "" && organization != "built-in" {
		loginUrl = fmt.Sprintf("%s/login/%s", originFrontend, url.PathEscape(organization))
	}
	c.Ctx.Redirect(http.StatusFound, loginUrl)
	return true
}

// redirectToPostLogout validates "post_logout_redirect_uri" against the application's allowed
// redirect URI list and redirects the user agent to it, appending "state" when present.
func (c *ApiController) redirectToPostLogout(application *object.Application, redirectUri string, state string) {
	if application == nil || !application.IsRedirectUriValid(redirectUri) {
		c.ResponseError(fmt.Sprintf(c.T("token:Redirect URI: %s doesn't exist in the allowed Redirect URI list"), redirectUri))
		return
	}

	redirectUrl := redirectUri
	if state != "" {
		if strings.Contains(redirectUri, "?") {
			redirectUrl = fmt.Sprintf("%s&state=%s", strings.TrimSuffix(redirectUri, "/"), url.QueryEscape(state))
		} else {
			redirectUrl = fmt.Sprintf("%s?state=%s", strings.TrimSuffix(redirectUri, "/"), url.QueryEscape(state))
		}
	}
	c.Ctx.Redirect(http.StatusFound, redirectUrl)
}

// SsoLogout
// @Title SsoLogout
// @Tag Login API
// @Description logout the current user from all applications or current session only
// @Param   logoutAll   query    string  false     "Whether to logout from all sessions. Accepted values: 'true', '1', or empty (default: true). Any other value means false."
// @Success 200 {object} controllers.Response The Response object
// @router /sso-logout [get,post]
func (c *ApiController) SsoLogout() {
	user := c.GetSessionUsername()

	if user == "" {
		c.ResponseOk()
		return
	}

	// Check if user wants to logout from all sessions or just current session
	// Default is true for backward compatibility
	logoutAll := c.Ctx.Input.Query("logoutAll")
	logoutAllSessions := logoutAll == "" || logoutAll == "true" || logoutAll == "1"

	// Retrieve application and token before clearing the session
	ssoApplication := c.GetSessionApplication()
	ssoSessionToken := c.GetSessionToken()

	// Capture the Beego session id before ClearUserSession(): SessionRegenerateID()
	// replaces CruSession's id, so reading it afterwards would miss the id stored in the DB.
	currentSessionId := c.Ctx.Input.CruSession.SessionID(context.Background())

	c.ClearUserSession()
	c.ClearTokenSession()
	owner, username, err := util.GetOwnerAndNameFromIdWithError(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	var tokens []*object.Token
	var sessionIds []string

	// Get tokens for notification (needed for both session-level and full logout)
	// This enables subsystems to identify and invalidate corresponding access tokens
	// Note: Tokens must be retrieved BEFORE expiration to include their hashes in the notification
	tokens, err = object.GetTokensByUser(owner, username)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	// The OIDC Back-Channel Logout notifications are sent BEFORE expiring tokens,
	// because SendBackchannelLogout calls GetActiveTokensByUser (expires_in > 0).
	if logoutAllSessions {
		// Logout from all sessions: expire all tokens and delete all sessions. The logout token
		// carries no "sid", which tells the applications to end every session of the user.
		object.SendBackchannelLogout(owner, username, "", c.Ctx.Request.Host)
		object.SendSamlLogout(owner, username, nil, c.Ctx.Request.Host)

		_, err = object.ExpireTokenByUser(owner, username)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		sessions, err := object.GetUserSessions(owner, username)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		// The ids are collected for the SSO logout notification below, the Beego sessions
		// themselves are destroyed by DeleteAllUserSessions()
		for _, session := range sessions {
			sessionIds = append(sessionIds, session.SessionId...)
		}

		_, err = object.DeleteAllUserSessions(owner, username)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		util.LogInfo(c.Ctx, "API: [%s] logged out from all applications", user)
	} else {
		// Logout from current session only, only the applications signed in with it are told
		sessionIds = []string{currentSessionId}
		object.SendBackchannelLogout(owner, username, currentSessionId, c.Ctx.Request.Host)
		object.SendSamlLogout(owner, username, sessionIds, c.Ctx.Request.Host)

		// Only delete the current session's Beego session
		object.DeleteBeegoSession(sessionIds)

		// The current Beego session id is stored under the application used at login, which is
		// often not "app-built-in", so it has to be removed from every Session row holding it.
		// This runs after "sessionIds" has been filled, so the SSO logout notification below
		// still carries the current session id.
		err = object.DeleteUserSessionId(owner, username, currentSessionId)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		util.LogInfo(c.Ctx, "API: [%s] logged out from current session", user)
	}

	// Send SSO logout notifications to all notification providers in the user's signup application
	// Now includes session-level information for targeted logout
	userObj, err := object.GetUser(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if userObj != nil {
		err = object.SendSsoLogoutNotifications(userObj, sessionIds, tokens)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
	}

	// Propagate logout to external Custom OAuth2 providers
	object.InvokeCustomProviderLogout(ssoApplication, ssoSessionToken)

	c.ResponseOk()
}

// LogoutUser
// @Title LogoutUser
// @Tag Login API
// @Description sign a user out of all sessions and applications, e.g. after the account is compromised, the user is kept
// @Param   body    body   object.User  true        "The owner and name of the user"
// @Success 200 {object} controllers.Response The Response object
// @router /logout-user [post]
func (c *ApiController) LogoutUser() {
	var body object.User
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &body)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	user, err := object.GetUser(util.GetId(body.Owner, body.Name))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if user == nil {
		c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), util.GetId(body.Owner, body.Name)))
		return
	}

	if !c.IsAdminOf(user) {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	err = object.TerminateUserAccess(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk()
}

// GetAccount
// @Title GetAccount
// @Tag Account API
// @Description get the details of the current account
// @Param   managedAccounts query string false "Whether to include managed accounts"
// @Success 200 {object} controllers.Response The Response object
// @router /get-account [get]
func (c *ApiController) GetAccount() {
	var err error
	err = util.AppendWebConfigCookie(c.Ctx)
	if err != nil {
		logs.Error("AppendWebConfigCookie failed in GetAccount, error: %s", err)
	}

	user, ok := c.RequireSignedInUser()
	if !ok {
		return
	}

	isSigninPending, err := object.IsSigninPending(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	// the browser extension reads the user's own managed accounts with their passwords here
	var ownManagedAccounts []object.ManagedAccount
	managedAccounts := c.Ctx.Input.Query("managedAccounts")
	if managedAccounts == "1" && !isSigninPending {
		user, err = object.ExtendManagedAccountsWithUser(user)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		ownManagedAccounts = append(ownManagedAccounts, user.ManagedAccounts...)
	}

	err = object.ExtendUserWithRolesAndPermissions(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if user != nil {
		user.Permissions = object.GetMaskedPermissions(user.Permissions)
		user.Roles = object.GetMaskedRoles(user.Roles)
		user.MultiFactorAuths = object.GetAllMfaProps(user, true)
	}

	org, orgErr := object.GetOrganizationByUser(user)
	organization, err := object.GetMaskedOrganization(c.IsGlobalAdmin(), org, orgErr)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	isAdminOrSelf := c.IsAdminOrSelf(user)
	u, err := object.GetMaskedUser(user, isAdminOrSelf)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if ownManagedAccounts != nil && u != nil {
		u.ManagedAccounts = ownManagedAccounts
	}

	if organization != nil && len(organization.CountryCodes) == 1 && u != nil && u.CountryCode == "" {
		u.CountryCode = organization.CountryCodes[0]
	}

	accessToken := ""
	if !isSigninPending {
		accessToken = c.GetSessionToken()
		if accessToken == "" {
			accessToken, err = object.GetAccessTokenByUser(user, c.Ctx.Request.Host)
			if err != nil {
				c.ResponseError(err.Error())
				return
			}
			c.SetSessionToken(accessToken)
		}
	}
	u.AccessToken = accessToken

	delegatedAdmin, err := ee.GetDelegatedAdminInfo(user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	pendingAccessReviews, err := ee.GetPendingReviewItemCount(user.Owner, user.Name)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	resp := Response{
		Status: "ok",
		Sub:    user.Id,
		Name:   user.Name,
		Data:   u,
		Data2:  organization,
		Data3:  map[string]interface{}{"delegatedAdmin": delegatedAdmin, "pendingAccessReviews": pendingAccessReviews},
	}
	c.Data["json"] = resp
	c.ServeJSON()
}

// GetUserinfo
// UserInfo
// @Title UserInfo
// @Tag Account API
// @Description return user information according to OIDC standards
// @Success 200 {object} object.Userinfo The Response object
// @router /userinfo [get,post]
func (c *ApiController) GetUserinfo() {
	if c.GetSessionUsername() == "" {
		// RFC 6750 section 3.1: a request without an access token gets a challenge without an error code
		c.Ctx.Output.Header("WWW-Authenticate", "Bearer")
		c.Ctx.Output.SetStatus(http.StatusUnauthorized)
	}

	user, ok := c.RequireSignedInUser()
	if !ok {
		return
	}

	scope, aud := c.GetSessionOidc()
	host := c.Ctx.Request.Host

	userInfo, err := object.GetUserInfo(user, scope, aud, host)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Data["json"] = userInfo
	c.ServeJSON()
}

// GetUserinfo2
// LaravelResponse
// @Title UserInfo2
// @Tag Account API
// @Description return Laravel compatible user information according to OAuth 2.0
// @Success 200 {object} controllers.LaravelResponse The Response object
// @router /user [get]
func (c *ApiController) GetUserinfo2() {
	user, ok := c.RequireSignedInUser()
	if !ok {
		return
	}

	response := LaravelResponse{
		Id:              user.Id,
		Name:            user.Name,
		Email:           user.Email,
		EmailVerifiedAt: user.CreatedTime,
		CreatedAt:       user.CreatedTime,
		UpdatedAt:       user.UpdatedTime,
	}

	c.Data["json"] = response
	c.ServeJSON()
}

// GetCaptcha ...
// @Tag Login API
// @Title GetCaptcha
// @Description Get captcha provider information for an application
// @Param   applicationId     query string true  "The application id (owner/name)"
// @Param   isCurrentProvider query string false "Whether to get the current provider"
// @router /get-captcha [get]
// @Success 200 {object} object.Userinfo The Response object
func (c *ApiController) GetCaptcha() {
	applicationId := c.Ctx.Input.Query("applicationId")
	isCurrentProvider := c.Ctx.Input.Query("isCurrentProvider")

	// When isCurrentProvider == "true", the frontend passes a provider ID instead of an application ID.
	// In that case, skip application lookup and rule evaluation, and just return the provider config.
	shouldSkipCaptcha := false

	if isCurrentProvider != "true" {
		application, err := object.GetApplication(applicationId)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		if application == nil {
			c.ResponseError(fmt.Sprintf(c.T("auth:The application: %s does not exist"), applicationId))
			return
		}

		// For Internet-Only rule, we can determine on the backend if CAPTCHA should be shown
		// For other rules (Dynamic, Always), we need to return the CAPTCHA config
		providerItem := object.GetCaptchaProviderItem(application)
		if providerItem != nil && providerItem.Rule == "Internet-Only" && !util.IsInternetIp(util.GetClientIpFromRequest(c.Ctx.Request)) {
			shouldSkipCaptcha = true
		}

		if shouldSkipCaptcha {
			c.ResponseOk(Captcha{Type: "none"})
			return
		}
	}
	captchaProvider, err := object.GetCaptchaProviderByApplication(applicationId, isCurrentProvider, c.GetAcceptLanguage())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if captchaProvider != nil {
		if captchaProvider.Type == "Default" {
			id, img, err := object.GetCaptcha()
			if err != nil {
				c.ResponseError(err.Error())
				return
			}

			c.ResponseOk(Captcha{Owner: captchaProvider.Owner, Name: captchaProvider.Name, Type: captchaProvider.Type, CaptchaId: id, CaptchaImage: img})
			return
		} else if captchaProvider.Type == "ALTCHA" {
			challengeUrl := "/api/get-altcha-challenge?id=" + url.QueryEscape(captchaProvider.GetId())
			if captchaProvider.Endpoint != "" {
				challengeUrl = captcha.GetAltchaChallengeUrl(captchaProvider.Endpoint, captchaProvider.ClientId)
			}
			c.ResponseOk(Captcha{
				Owner:        captchaProvider.Owner,
				Name:         captchaProvider.Name,
				Type:         captchaProvider.Type,
				ClientSecret: "***",
				ChallengeUrl: challengeUrl,
			})
			return
		} else if captchaProvider.Type != "" {
			c.ResponseOk(Captcha{
				Owner:         captchaProvider.Owner,
				Name:          captchaProvider.Name,
				Type:          captchaProvider.Type,
				SubType:       captchaProvider.SubType,
				ClientId:      captchaProvider.ClientId,
				ClientSecret:  "***",
				ClientId2:     captchaProvider.ClientId2,
				ClientSecret2: captchaProvider.ClientSecret2,
			})
			return
		}
	}

	c.ResponseOk(Captcha{Type: "none"})
}

// GetAltchaChallenge
// @Tag Login API
// @Title GetAltchaChallenge
// @Description Get a proof-of-work challenge of an ALTCHA captcha provider that has no external server
// @Param   id     query string true  "The id (owner/name) of the captcha provider"
// @router /get-altcha-challenge [get]
// @Success 200 {object} altcha.Challenge The Response object
func (c *ApiController) GetAltchaChallenge() {
	id := c.Ctx.Input.Query("id")

	provider, err := object.GetCaptchaProviderByOwnerName(id, c.GetAcceptLanguage())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if provider.Type != "ALTCHA" || provider.Endpoint != "" {
		c.ResponseError(c.T("verification:Invalid captcha provider."))
		return
	}

	challenge, err := captcha.CreateAltchaChallenge(provider.ClientSecret)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Ctx.Output.Header("Cache-Control", "no-store")
	c.Data["json"] = challenge
	c.ServeJSON()
}

func (c *ApiController) deleteUserSession(user string, beegoSessionId string) error {
	owner, username, err := util.GetOwnerAndNameFromIdWithError(user)
	if err != nil {
		return err
	}

	err = object.DeleteUserSessionId(owner, username, beegoSessionId)
	if err != nil {
		return err
	}

	util.LogInfo(c.Ctx, "API: [%s] logged out", user)
	return nil
}
