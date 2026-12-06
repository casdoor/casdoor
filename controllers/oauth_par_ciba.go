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

package controllers

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

func (c *ApiController) getOAuthClientCredentials() (string, string, string, string) {
	clientId := c.Ctx.Input.Query("client_id")
	clientSecret := c.Ctx.Input.Query("client_secret")
	if clientId == "" && clientSecret == "" {
		clientId, clientSecret, _ = c.getClientBasicAuth()
	}
	return clientId, clientSecret, c.Ctx.Input.Query("client_assertion"), c.Ctx.Input.Query("client_assertion_type")
}

func (c *ApiController) responseOAuthJson(status int, data interface{}) {
	c.Ctx.Output.Header("Cache-Control", "no-store")
	c.Ctx.Output.Header("Pragma", "no-cache")
	if tokenError, ok := data.(*object.TokenError); ok {
		if tokenError.Error == object.InvalidClient {
			status = http.StatusUnauthorized
		} else {
			status = http.StatusBadRequest
		}
	}
	c.Ctx.Output.SetStatus(status)
	c.Data["json"] = data
	c.ServeJSON()
}

// PushAuthorizationRequest
// @Title PushAuthorizationRequest
// @Tag Token API
// @Description push an authorization request and get the request_uri for the authorization endpoint (RFC 9126)
// @Param   client_id     formData    string  true        "OAuth client id"
// @Param   client_secret     formData    string  false        "OAuth client secret, can be empty for a public client that uses PKCE"
// @Param   response_type     formData    string  true        "the parameters of the authorization request"
// @Success 201 {object} object.ParResponse The Response object
// @Success 400 {object} object.TokenError The Response object
// @Success 401 {object} object.TokenError The Response object
// @router /login/oauth/par [post]
func (c *ApiController) PushAuthorizationRequest() {
	clientId, clientSecret, clientAssertion, clientAssertionType := c.getOAuthClientCredentials()
	isPublicClient := clientSecret == "" && clientAssertion == ""

	application, tokenError, err := object.AuthenticateOAuthClient(clientId, clientSecret, clientAssertion, clientAssertionType, c.Ctx.Request.Host, true)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if tokenError != nil {
		c.responseOAuthJson(http.StatusBadRequest, tokenError)
		return
	}

	res, tokenError, err := object.PushAuthorizationRequest(application, c.Ctx.Request.Form, isPublicClient, c.GetAcceptLanguage())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if tokenError != nil {
		c.responseOAuthJson(http.StatusBadRequest, tokenError)
		return
	}

	c.responseOAuthJson(http.StatusCreated, res)
}

// BackchannelAuthenticate
// @Title BackchannelAuthenticate
// @Tag Token API
// @Description start a client-initiated backchannel authentication (OpenID Connect CIBA, poll mode), the user approves it on their own device
// @Param   client_id     formData    string  true        "OAuth client id"
// @Param   client_secret     formData    string  true        "OAuth client secret"
// @Param   scope     formData    string  true        "must contain openid"
// @Param   login_hint     formData    string  false        "the username, email or phone of the user"
// @Param   id_token_hint     formData    string  false        "an ID token previously issued to the client for the user"
// @Param   binding_message     formData    string  false        "a short message shown to the user on both devices"
// @Param   requested_expiry     formData    int  false        "seconds the request stays valid, at most 1800"
// @Param   authorization_details     formData    string  false        "the action to approve (RFC 9396), a JSON array of objects whose type the application allows"
// @Success 200 {object} object.CibaResponse The Response object
// @Success 400 {object} object.TokenError The Response object
// @Success 401 {object} object.TokenError The Response object
// @router /login/oauth/bc-authorize [post]
func (c *ApiController) BackchannelAuthenticate() {
	clientId, clientSecret, clientAssertion, clientAssertionType := c.getOAuthClientCredentials()

	application, tokenError, err := object.AuthenticateOAuthClient(clientId, clientSecret, clientAssertion, clientAssertionType, c.Ctx.Request.Host, false)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if tokenError != nil {
		c.responseOAuthJson(http.StatusBadRequest, tokenError)
		return
	}

	res, tokenError, err := object.StartCibaRequest(application,
		c.Ctx.Input.Query("scope"),
		c.Ctx.Input.Query("login_hint"),
		c.Ctx.Input.Query("id_token_hint"),
		c.Ctx.Input.Query("login_hint_token"),
		c.Ctx.Input.Query("binding_message"),
		c.Ctx.Input.Query("requested_expiry"),
		c.Ctx.Input.Query("authorization_details"),
		util.GetClientIpFromRequest(c.Ctx.Request),
		c.Ctx.Request.Host)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if tokenError != nil {
		c.responseOAuthJson(http.StatusBadRequest, tokenError)
		return
	}

	c.responseOAuthJson(http.StatusOK, res)
}

// GetCibaRequest
// @Title GetCibaRequest
// @Tag Token API
// @Description get a backchannel authentication request of the signed-in user, for the approval page
// @Param   requestId     query    string  true        "the id in the link sent to the user"
// @Success 200 {object} object.CibaRequest The Response object
// @router /login/oauth/ciba-request [get]
func (c *ApiController) GetCibaRequest() {
	user, ok := c.requireBrowserUser()
	if !ok {
		return
	}
	userId := user.GetId()

	request, err := object.GetCibaRequest(c.Ctx.Input.Query("requestId"), userId)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(request)
}

// AnswerCibaRequest
// @Title AnswerCibaRequest
// @Tag Token API
// @Description approve or deny a backchannel authentication request of the signed-in user
// @Param   requestId     query    string  true        "the id in the link sent to the user"
// @Param   approve     query    bool  true        "true to approve, false to deny"
// @Success 200 {object} controllers.Response The Response object
// @router /login/oauth/ciba-answer [post]
func (c *ApiController) AnswerCibaRequest() {
	user, ok := c.requireBrowserUser()
	if !ok {
		return
	}
	userId := user.GetId()

	requestId := c.Ctx.Input.Query("requestId")
	approve := c.Ctx.Input.Query("approve") == "true"
	var status string
	var err error
	if approve && len(c.Ctx.Input.RequestBody) > 0 {
		status, err = c.approveCibaRequestWithPasskey(user, requestId)
	} else {
		status, err = object.AnswerCibaRequest(requestId, userId, approve)
	}
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(status)
}

type cibaPasskeySession struct {
	RequestId   string               `json:"requestId"`
	Nonce       string               `json:"nonce"`
	SessionData webauthn.SessionData `json:"sessionData"`
}

// BeginCibaPasskey
// @Title BeginCibaPasskey
// @Tag Token API
// @Description start signing the approval of a backchannel authentication request with a passkey, the challenge covers the action
// @Param   requestId     query    string  true        "the id in the link sent to the user"
// @Success 200 {object} protocol.CredentialAssertion The CredentialAssertion object
// @router /login/oauth/ciba-passkey-begin [get]
func (c *ApiController) BeginCibaPasskey() {
	user, ok := c.requireBrowserUser()
	if !ok {
		return
	}
	requestId := c.Ctx.Input.Query("requestId")
	request, err := object.GetCibaRequest(requestId, user.GetId())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if request.Status != object.CibaStatusPending {
		c.ResponseError(fmt.Sprintf("the request is %s", strings.ToLower(request.Status)))
		return
	}
	if len(user.WebauthnCredentials) == 0 {
		c.ResponseError(c.T("webauthn:Found no credentials for this user"))
		return
	}

	webauthnObj, err := object.GetWebAuthnObject(c.Ctx.Request.Host)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	options, sessionData, err := webauthnObj.BeginLogin(user, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	nonce := util.GenerateId()
	challenge := object.GetCibaPasskeyChallenge(request, nonce)
	options.Response.Challenge = challenge
	sessionData.Challenge = base64.RawURLEncoding.EncodeToString(challenge)
	data, err := json.Marshal(&cibaPasskeySession{RequestId: requestId, Nonce: nonce, SessionData: *sessionData})
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.SetSession("cibaPasskey", string(data))
	c.Data["json"] = options
	c.ServeJSON()
}

// approveCibaRequestWithPasskey verifies the passkey assertion in the request body against the challenge of the action
// and records it as the evidence of the approval
func (c *ApiController) approveCibaRequestWithPasskey(user *object.User, requestId string) (string, error) {
	value, _ := c.GetSession("cibaPasskey").(string)
	c.DelSession("cibaPasskey")
	session := &cibaPasskeySession{}
	if value == "" || json.Unmarshal([]byte(value), session) != nil || session.RequestId != requestId {
		return "", fmt.Errorf("please start signing the approval with the passkey first")
	}

	webauthnObj, err := object.GetWebAuthnObject(c.Ctx.Request.Host)
	if err != nil {
		return "", err
	}
	c.Ctx.Request.Body = io.NopCloser(bytes.NewBuffer(c.Ctx.Input.RequestBody))
	credential, err := webauthnObj.FinishLogin(user, session.SessionData, c.Ctx.Request)
	if err != nil {
		return "", err
	}
	if !credential.Flags.UserVerified {
		return "", fmt.Errorf("the passkey did not verify the user")
	}

	challenge, err := base64.RawURLEncoding.DecodeString(session.SessionData.Challenge)
	if err != nil {
		return "", err
	}
	return object.ApproveCibaRequestWithPasskey(requestId, user.GetId(), session.Nonce, challenge, credential.ID, credential.Flags.UserVerified, c.Ctx.Input.RequestBody)
}
