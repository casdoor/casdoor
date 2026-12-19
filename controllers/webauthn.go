// Copyright 2022 The Casdoor Authors. All Rights Reserved.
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
	"bytes"
	"encoding/base64"
	"fmt"
	"io"

	"github.com/casdoor/casdoor/form"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// WebAuthnSignupBegin
// @Title WebAuthnSignupBegin
// @Tag User API
// @Description WebAuthn Registration Flow 1st stage
// @Success 200 {object} protocol.CredentialCreation The CredentialCreationOptions object
// @router /webauthn/signup/begin [get]
func (c *ApiController) WebAuthnSignupBegin() {
	webauthnObj, err := object.GetWebAuthnObject(c.Ctx.Request.Host)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	user := c.GetCurrentUser()
	if user == nil {
		c.ResponseError(c.T("general:Please login first"))
		return
	}

	registerOptions := func(credCreationOpts *protocol.PublicKeyCredentialCreationOptions) {
		credCreationOpts.CredentialExcludeList = user.CredentialExcludeList()
		credCreationOpts.AuthenticatorSelection.ResidentKey = "preferred"
		credCreationOpts.Attestation = "none"

		ext := map[string]interface{}{
			"credProps": true,
		}
		credCreationOpts.Extensions = ext
	}
	options, sessionData, err := webauthnObj.BeginRegistration(
		user,
		registerOptions,
	)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.SetSession("registration", *sessionData)
	c.Data["json"] = options
	c.ServeJSON()
}

// WebAuthnSignupFinish
// @Title WebAuthnSignupFinish
// @Tag User API
// @Description WebAuthn Registration Flow 2nd stage
// @Param   body    body   protocol.CredentialCreationResponse  true        "authenticator attestation Response"
// @Success 200 {object} controllers.Response "The Response object"
// @router /webauthn/signup/finish [post]
func (c *ApiController) WebAuthnSignupFinish() {
	webauthnObj, err := object.GetWebAuthnObject(c.Ctx.Request.Host)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	user := c.GetCurrentUser()
	if user == nil {
		c.ResponseError(c.T("general:Please login first"))
		return
	}
	sessionObj := c.GetSession("registration")
	sessionData, ok := sessionObj.(webauthn.SessionData)
	if !ok {
		c.ResponseError(c.T("webauthn:Please call WebAuthnSigninBegin first"))
		return
	}
	c.DelSession("registration")
	c.Ctx.Request.Body = io.NopCloser(bytes.NewBuffer(c.Ctx.Input.RequestBody))

	credential, err := webauthnObj.FinishRegistration(user, sessionData, c.Ctx.Request)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	isGlobalAdmin := c.IsGlobalAdmin()
	_, err = user.AddCredentials(*credential, isGlobalAdmin)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk()
}

// WebAuthnSigninBegin
// @Title WebAuthnSigninBegin
// @Tag Login API
// @Description WebAuthn Login Flow 1st stage
// @Param   owner     query    string  true        "owner"
// @Param   name     query    string  true        "name"
// @Success 200 {object} protocol.CredentialAssertion The CredentialAssertion object
// @router /webauthn/signin/begin [get]
func (c *ApiController) WebAuthnSigninBegin() {
	webauthnObj, err := object.GetWebAuthnObject(c.Ctx.Request.Host)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	userOwner := c.Ctx.Input.Query("owner")
	userName := c.Ctx.Input.Query("name")

	var options *protocol.CredentialAssertion
	var sessionData *webauthn.SessionData

	if userName == "" {
		options, sessionData, err = webauthnObj.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	} else {
		var user *object.User
		user, err = object.GetUserByFields(userOwner, userName)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		if user == nil {
			c.ResponseError(fmt.Sprintf(c.T("general:The user: %s doesn't exist"), util.GetId(userOwner, userName)))
			return
		}
		if len(user.WebauthnCredentials) == 0 {
			c.ResponseError(c.T("webauthn:Found no credentials for this user"))
			return
		}

		options, sessionData, err = webauthnObj.BeginLogin(user, webauthn.WithUserVerification(protocol.VerificationRequired))
	}

	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.SetSession("authentication", *sessionData)
	c.Data["json"] = options
	c.ServeJSON()
}

// WebAuthnSigninFinish
// @Title WebAuthnSigninFinish
// @Tag Login API
// @Description WebAuthn Login Flow 2nd stage
// @Param   body    body   protocol.CredentialAssertionResponse  true        "authenticator assertion Response"
// @Success 200 {object} controllers.Response "The Response object"
// @router /webauthn/signin/finish [post]
func (c *ApiController) WebAuthnSigninFinish() {
	responseType := c.Ctx.Input.Query("responseType")
	clientId := c.Ctx.Input.Query("clientId")
	webauthnObj, err := object.GetWebAuthnObject(c.Ctx.Request.Host)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	sessionObj := c.GetSession("authentication")
	sessionData, ok := sessionObj.(webauthn.SessionData)
	if !ok {
		c.ResponseError(c.T("webauthn:Please call WebAuthnSigninBegin first"))
		return
	}
	c.DelSession("authentication")
	c.Ctx.Request.Body = io.NopCloser(bytes.NewBuffer(c.Ctx.Input.RequestBody))

	var user *object.User
	var credential *webauthn.Credential
	if sessionData.UserID != nil {
		userId := string(sessionData.UserID)
		user, err = object.GetUser(userId)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		credential, err = webauthnObj.FinishLogin(user, sessionData, c.Ctx.Request)
	} else {
		handler := func(rawID, userHandle []byte) (webauthn.User, error) {
			user, err = object.GetUserByWebauthID(base64.StdEncoding.EncodeToString(rawID))
			if err != nil {
				return nil, err
			}
			return user, nil
		}

		credential, err = webauthnObj.FinishDiscoverableLogin(handler, sessionData, c.Ctx.Request)
	}

	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	application, err := getWebAuthnSigninApplication(clientId, responseType, c.Ctx.Input.Query("application"), user)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if application == nil {
		c.ResponseError(c.T("check:Application does not exist"))
		return
	}
	if !application.IsWebAuthnEnabled() {
		c.ResponseError(c.T("auth:The login method: login with WebAuthn is not enabled for the application"))
		return
	}

	c.addAuthMethods("hwk")
	if credential.Flags.UserVerified {
		// the authenticator verified the user (PIN or biometrics) on top of possessing the key
		c.addAuthMethods("mfa")
	}
	if !credential.Flags.UserVerified && c.checkWebAuthnSigninMfa(user) {
		return
	}

	var authForm form.AuthForm
	authForm.Type = responseType
	if responseType == ResponseTypeSaml {
		authForm.SamlRequest = c.Ctx.Input.Query("samlRequest")
	}
	resp := c.HandleLoggedIn(application, user, &authForm)
	if resp == nil {
		return
	}
	if resp.Status == "ok" {
		c.SetSessionUsername(user.GetId())
		util.LogInfo(c.Ctx, "API: [%s] signed in", user.GetId())
	}
	c.Data["json"] = resp
	c.ServeJSON()
}

func getWebAuthnSigninApplication(clientId string, responseType string, applicationName string, user *object.User) (*object.Application, error) {
	if clientId != "" && responseType == ResponseTypeCode {
		application, err := object.GetApplicationByClientId(clientId)
		if err != nil {
			return nil, err
		}
		// the shared application of a URL client_id checks the sign-in methods of the organization the user signs in to
		return object.GetSigninApplicationOfOrganization(application, object.GetCimdOrganization(clientId, user))
	}
	if applicationName != "" {
		return object.GetApplication(util.GetId("admin", applicationName))
	}
	return object.GetApplicationByUser(user)
}

func (c *ApiController) checkWebAuthnSigninMfa(user *object.User) bool {
	organization, err := object.GetOrganizationByUser(user)
	if err != nil {
		c.ResponseError(err.Error())
		return true
	}

	return checkMfaEnable(c, user, organization, "")
}
