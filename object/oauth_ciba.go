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
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/casdoor/casdoor/util"
)

const (
	CibaGrantType          = "urn:openid:params:grant-type:ciba"
	CibaDefaultExpiresIn   = 300
	CibaMaxExpiresIn       = 1800
	CibaInterval           = 5
	cibaMaxBindingMessage  = 100
	CibaStatusPending      = "Pending"
	CibaStatusApproved     = "Approved"
	CibaStatusDenied       = "Denied"
	CibaStatusExpired      = "Expired"
	CibaStatusClaimed      = "Claimed"
	cibaErrorUnknownUserId = "unknown_user_id"

	// the token of an approved action can't be refreshed and lives at most this long
	cibaActionTokenExpiresIn     = 600
	maxAuthorizationDetailsBytes = 8192
)

type CibaResponse struct {
	AuthReqId string `json:"auth_req_id"`
	ExpiresIn int    `json:"expires_in"`
	Interval  int    `json:"interval"`
}

// CibaRequest is a backchannel authentication request: an application, often an AI agent, asks the user to sign in or
// to approve one action, described by RFC 9396 authorization details, and the user answers on their own device
type CibaRequest struct {
	Owner string `xorm:"varchar(100) notnull pk" json:"organization"`
	// Name is the id in the link sent to the user, which is not the auth_req_id that the client polls with
	Name        string `xorm:"varchar(100) notnull pk" json:"id"`
	CreatedTime string `xorm:"varchar(100) index" json:"createdTime"`

	AuthReqId      string `xorm:"varchar(100) index" json:"-"`
	ClientId       string `xorm:"varchar(100)" json:"clientId"`
	Application    string `xorm:"varchar(100)" json:"application"`
	AppDisplayName string `xorm:"varchar(200)" json:"appDisplayName"`
	AppLogo        string `xorm:"varchar(500)" json:"appLogo"`
	// the agent that asks, when the client is one
	Agent            string `xorm:"varchar(200)" json:"agent"`
	AgentDisplayName string `xorm:"varchar(200)" json:"agentDisplayName"`

	UserId               string `xorm:"varchar(200) index" json:"userId"`
	Scope                string `xorm:"varchar(500)" json:"scope"`
	BindingMessage       string `xorm:"varchar(500)" json:"bindingMessage"`
	AuthorizationDetails string `xorm:"mediumtext" json:"authorizationDetails"`
	ClientIp             string `xorm:"varchar(100)" json:"clientIp"`

	Status       string `xorm:"varchar(20) index" json:"status"`
	ExpireTime   string `xorm:"varchar(100)" json:"expireTime"`
	AnsweredTime string `xorm:"varchar(100)" json:"answeredTime"`
	// ApprovalMethod is "Passkey" when the user signed the approval with a passkey, whose assertion over the action is
	// kept in ApprovalEvidence so that anyone with the user's public key can check it later
	ApprovalMethod   string `xorm:"varchar(100)" json:"approvalMethod"`
	ApprovalEvidence string `xorm:"mediumtext" json:"approvalEvidence"`
	RequirePasskey   bool   `xorm:"-" json:"requirePasskey"`
	Interval         int    `json:"-"`
	LastPollTime     string `xorm:"varchar(100)" json:"-"`
}

func (request *CibaRequest) isExpired(now time.Time) bool {
	expireTime, err := time.Parse(time.RFC3339, request.ExpireTime)
	return err != nil || now.After(expireTime)
}

// getDisplayStatus shows a pending request whose time is up as expired
func (request *CibaRequest) getDisplayStatus() string {
	if request.Status == CibaStatusPending && request.isExpired(time.Now()) {
		return CibaStatusExpired
	}
	if request.Status == CibaStatusClaimed {
		return CibaStatusApproved
	}
	return request.Status
}

// parseAuthorizationDetails checks RFC 9396 authorization details: a JSON array of objects, each with a type that the
// application lists
func parseAuthorizationDetails(authorizationDetails string, application *Application) (string, *TokenError) {
	authorizationDetails = strings.TrimSpace(authorizationDetails)
	if authorizationDetails == "" {
		return "", nil
	}
	if len(authorizationDetails) > maxAuthorizationDetailsBytes {
		return "", &TokenError{Error: "invalid_authorization_details", ErrorDescription: fmt.Sprintf("authorization_details can have at most %d bytes", maxAuthorizationDetailsBytes)}
	}

	details := []map[string]interface{}{}
	if err := json.Unmarshal([]byte(authorizationDetails), &details); err != nil || len(details) == 0 {
		return "", &TokenError{Error: "invalid_authorization_details", ErrorDescription: "authorization_details must be a JSON array of objects"}
	}
	for _, detail := range details {
		detailType, _ := detail["type"].(string)
		if detailType == "" {
			return "", &TokenError{Error: "invalid_authorization_details", ErrorDescription: "every authorization detail needs a type"}
		}
		if !slices.Contains(application.AuthorizationDetailsTypes, detailType) {
			return "", &TokenError{Error: "invalid_authorization_details", ErrorDescription: fmt.Sprintf("the application: %s does not accept the authorization details type: %s", application.Name, detailType)}
		}
	}

	data, _ := json.Marshal(details)
	return string(data), nil
}

// StartCibaRequest handles a backchannel authentication request (OpenID Connect CIBA Core 1.0, poll mode): it finds
// the user from the hint and asks the user to approve it on their own device
func StartCibaRequest(application *Application, scope string, loginHint string, idTokenHint string, loginHintToken string, bindingMessage string, requestedExpiry string, authorizationDetails string, clientIp string, host string) (*CibaResponse, *TokenError, error) {
	if !IsGrantTypeValid(CibaGrantType, application.GrantTypes) {
		return nil, &TokenError{Error: UnauthorizedClient, ErrorDescription: fmt.Sprintf("grant_type: %s is not enabled for this application", CibaGrantType)}, nil
	}

	if !util.InSlice(strings.Fields(scope), "openid") {
		return nil, &TokenError{Error: InvalidScope, ErrorDescription: "the scope must contain openid"}, nil
	}
	if !IsScopeValid(scope, application) {
		return nil, &TokenError{Error: InvalidScope, ErrorDescription: "the requested scope is invalid or not defined in the application"}, nil
	}

	hintCount := 0
	for _, hint := range []string{loginHint, idTokenHint, loginHintToken} {
		if hint != "" {
			hintCount++
		}
	}
	if hintCount != 1 {
		return nil, &TokenError{Error: InvalidRequest, ErrorDescription: "exactly one of login_hint, id_token_hint and login_hint_token is required"}, nil
	}
	if loginHintToken != "" {
		return nil, &TokenError{Error: InvalidRequest, ErrorDescription: "login_hint_token is not supported, use login_hint or id_token_hint"}, nil
	}

	if utf8.RuneCountInString(bindingMessage) > cibaMaxBindingMessage {
		return nil, &TokenError{Error: "invalid_binding_message", ErrorDescription: fmt.Sprintf("binding_message can have at most %d characters", cibaMaxBindingMessage)}, nil
	}

	authorizationDetails, tokenError := parseAuthorizationDetails(authorizationDetails, application)
	if tokenError != nil {
		return nil, tokenError, nil
	}

	expiresIn := CibaDefaultExpiresIn
	if requestedExpiry != "" {
		value, err := strconv.Atoi(requestedExpiry)
		if err != nil || value <= 0 {
			return nil, &TokenError{Error: InvalidRequest, ErrorDescription: "requested_expiry must be a positive integer"}, nil
		}
		expiresIn = min(value, CibaMaxExpiresIn)
	}

	agent, err := GetAgentByApplication(application.Name)
	if err != nil {
		return nil, nil, err
	}
	if reason := agent.GetInactiveReason(); reason != "" {
		return nil, &TokenError{Error: UnauthorizedClient, ErrorDescription: reason}, nil
	}

	user, tokenError, err := getCibaUser(application, loginHint, idTokenHint)
	if err != nil || tokenError != nil {
		return nil, tokenError, err
	}

	msg, err := checkOAuthCodeUser(user, application, "en")
	if err != nil {
		return nil, nil, err
	}
	if msg != "" || user.IsForbidden {
		return nil, &TokenError{Error: AccessDenied, ErrorDescription: "the user can't sign in to this application"}, nil
	}

	now := time.Now()
	request := &CibaRequest{
		Owner:                user.Owner,
		Name:                 util.GenerateClientSecret(),
		CreatedTime:          now.UTC().Format(time.RFC3339),
		AuthReqId:            util.GenerateAuthorizationCode(),
		ClientId:             application.ClientId,
		Application:          application.Name,
		AppDisplayName:       application.DisplayName,
		AppLogo:              application.Logo,
		UserId:               user.GetId(),
		Scope:                scope,
		BindingMessage:       bindingMessage,
		AuthorizationDetails: authorizationDetails,
		ClientIp:             clientIp,
		Status:               CibaStatusPending,
		ExpireTime:           now.Add(time.Duration(expiresIn) * time.Second).UTC().Format(time.RFC3339),
		Interval:             CibaInterval,
	}
	if agent != nil {
		request.Agent = agent.GetId()
		request.AgentDisplayName = agent.DisplayName
	}

	link := getCibaLink(host, request)
	tokenError, err = sendCibaNotification(application, user, request, link)
	if err != nil || tokenError != nil {
		return nil, tokenError, err
	}

	_, err = ormer.Engine.Insert(request)
	if err != nil {
		return nil, nil, err
	}

	triggerCibaWebhook(request, user, link)

	return &CibaResponse{AuthReqId: request.AuthReqId, ExpiresIn: expiresIn, Interval: CibaInterval}, nil, nil
}

func getCibaLink(host string, request *CibaRequest) string {
	originFrontend, _ := GetOriginFromHost(host)
	return fmt.Sprintf("%s/ciba/%s/%s", originFrontend, url.PathEscape(request.Owner), request.Name)
}

// triggerCibaWebhook sends the "ciba-request" event, so that an organization can also push the request to the user
// by SMS or by its messaging platform with a webhook, using ${link} and ${message} in the content
func triggerCibaWebhook(request *CibaRequest, user *User, link string) {
	object := map[string]interface{}{
		"id":                   request.Name,
		"application":          request.Application,
		"appDisplayName":       request.AppDisplayName,
		"agent":                request.Agent,
		"agentDisplayName":     request.AgentDisplayName,
		"scope":                request.Scope,
		"message":              getCibaSummary(request),
		"bindingMessage":       request.BindingMessage,
		"authorizationDetails": request.AuthorizationDetails,
		"expireTime":           request.ExpireTime,
		"link":                 link,
	}
	record := &Record{
		Name:         util.GenerateId(),
		CreatedTime:  util.GetCurrentTime(),
		Organization: user.Owner,
		User:         user.Name,
		ClientIp:     request.ClientIp,
		Method:       "POST",
		RequestUri:   "/api/ciba-request",
		Action:       "ciba-request",
		Object:       util.StructToJson(object),
		StatusCode:   200,
	}
	util.SafeGoroutine(func() {
		AddRecord(record)
	})
}

// getCibaSummary describes what the user is asked to approve in one line
func getCibaSummary(request *CibaRequest) string {
	parts := []string{}
	if request.BindingMessage != "" {
		parts = append(parts, request.BindingMessage)
	}
	details := []map[string]interface{}{}
	if request.AuthorizationDetails != "" && json.Unmarshal([]byte(request.AuthorizationDetails), &details) == nil {
		for _, detail := range details {
			fields := []string{}
			for key, value := range detail {
				if key == "type" {
					continue
				}
				text, ok := value.(string)
				if !ok {
					data, _ := json.Marshal(value)
					text = string(data)
				}
				fields = append(fields, fmt.Sprintf("%s=%s", key, text))
			}
			slices.Sort(fields)
			parts = append(parts, fmt.Sprintf("%v: %s", detail["type"], strings.Join(fields, ", ")))
		}
	}
	return strings.Join(parts, "; ")
}

func getCibaUser(application *Application, loginHint string, idTokenHint string) (*User, *TokenError, error) {
	if idTokenHint != "" {
		claims, err := ParseJwtTokenByApplication(idTokenHint, application)
		if err != nil || claims == nil || claims.User == nil {
			return nil, &TokenError{Error: cibaErrorUnknownUserId, ErrorDescription: "id_token_hint is invalid"}, nil
		}

		user, err := GetUser(util.GetId(claims.User.Owner, claims.User.Name))
		if err != nil {
			return nil, nil, err
		}
		if user == nil || user.IsDeleted {
			return nil, &TokenError{Error: cibaErrorUnknownUserId, ErrorDescription: "the user of id_token_hint does not exist"}, nil
		}
		return user, nil, nil
	}

	user, err := GetUserByFields(application.Organization, loginHint)
	if err != nil {
		return nil, nil, err
	}
	if user == nil || user.IsDeleted {
		return nil, &TokenError{Error: cibaErrorUnknownUserId, ErrorDescription: "no user matches login_hint"}, nil
	}
	return user, nil, nil
}

// hasCibaWebhook tells whether an enabled webhook pushes the "ciba-request" event of the organization to its users
func hasCibaWebhook(organization string) (bool, error) {
	webhooks, err := getWebhooksByOrganization("")
	if err != nil {
		return false, err
	}
	return len(getFilteredWebhooks(webhooks, organization, "ciba-request")) > 0, nil
}

// sendCibaNotification emails the request to the user, unless a webhook of the organization pushes it instead
func sendCibaNotification(application *Application, user *User, request *CibaRequest, link string) (*TokenError, error) {
	provider, err := application.GetEmailProvider("All")
	if err != nil {
		return nil, err
	}
	if provider == nil || user.Email == "" {
		hasWebhook, err := hasCibaWebhook(user.Owner)
		if err != nil {
			return nil, err
		}
		if hasWebhook {
			return nil, nil
		}
		if provider == nil {
			return &TokenError{Error: UnauthorizedClient, ErrorDescription: "the application has no Email provider, and the organization has no webhook of the ciba-request event, to notify the user"}, nil
		}
		return &TokenError{Error: AccessDenied, ErrorDescription: "the user has no email address to receive the authentication request"}, nil
	}

	appName := application.DisplayName
	if appName == "" {
		appName = application.Name
	}
	requester := appName
	if request.Agent != "" {
		agentName := request.AgentDisplayName
		if agentName == "" {
			agentName = request.Agent
		}
		requester = fmt.Sprintf("The agent %s (%s)", agentName, appName)
	}

	createdTime, _ := time.Parse(time.RFC3339, request.CreatedTime)
	expireTime, _ := time.Parse(time.RFC3339, request.ExpireTime)
	minutes := max(1, int(expireTime.Sub(createdTime).Minutes()))

	isAction := request.AuthorizationDetails != ""
	title := fmt.Sprintf("Approve the sign-in to %s", appName)
	content := fmt.Sprintf("<p>%s is asking you to sign in as %s.</p>", html.EscapeString(requester), html.EscapeString(user.Name))
	if isAction {
		title = fmt.Sprintf("Approve an action of %s", appName)
		content = fmt.Sprintf("<p>%s is asking you, %s, to approve this action:</p><p><b>%s</b></p>", html.EscapeString(requester), html.EscapeString(user.Name), html.EscapeString(getCibaSummary(request)))
	} else if request.BindingMessage != "" {
		content += fmt.Sprintf("<p>Message: <b>%s</b></p>", html.EscapeString(request.BindingMessage))
	}
	expiry := fmt.Sprintf("%d minutes", minutes)
	if minutes == 1 {
		expiry = "1 minute"
	}
	content += fmt.Sprintf("<p>If you asked for it, open the link and approve it within %s. Otherwise ignore this email.</p><p><a href=\"%s\">%s</a></p>", expiry, link, link)

	organizationName := user.Owner
	organization, err := GetOrganization(util.GetId("admin", user.Owner))
	if err == nil && organization != nil && organization.DisplayName != "" {
		organizationName = organization.DisplayName
	}

	err = SendEmail(provider, title, content, []string{user.Email}, organizationName)
	if err != nil {
		return nil, err
	}
	return nil, nil
}

func getCibaRequestById(owner string, id string) (*CibaRequest, error) {
	request := CibaRequest{Owner: owner, Name: id}
	existed, err := ormer.Engine.Get(&request)
	if err != nil || !existed {
		return nil, err
	}
	return &request, nil
}

// GetCibaRequest returns a backchannel authentication request for the approval page of its user
func GetCibaRequest(id string, userId string) (*CibaRequest, error) {
	owner, _ := util.GetOwnerAndNameFromIdNoCheck(userId)
	request, err := getCibaRequestById(owner, id)
	if err != nil {
		return nil, err
	}
	if request == nil || request.UserId != userId {
		return nil, fmt.Errorf("the request does not exist or has expired")
	}

	request.Status = request.getDisplayStatus()
	request.RequirePasskey, err = isCibaPasskeyRequired(request)
	return request, err
}

// GetUserCibaRequests lists the requests that applications and agents sent to the user, newest first
func GetUserCibaRequests(userId string, limit int) ([]*CibaRequest, error) {
	requests := []*CibaRequest{}
	err := ormer.Engine.Where("user_id = ?", userId).Desc("created_time").Limit(limit).Find(&requests)
	if err != nil {
		return nil, err
	}
	for _, request := range requests {
		request.Status = request.getDisplayStatus()
	}
	return requests, nil
}

// AnswerCibaRequest records the user's answer to a backchannel authentication request
func AnswerCibaRequest(id string, userId string, approve bool) (string, error) {
	return answerCibaRequest(id, userId, approve, "", "")
}

func answerCibaRequest(id string, userId string, approve bool, method string, evidence string) (string, error) {
	owner, _ := util.GetOwnerAndNameFromIdNoCheck(userId)
	request, err := getCibaRequestById(owner, id)
	if err != nil {
		return "", err
	}
	if request == nil || request.UserId != userId {
		return "", fmt.Errorf("the request does not exist or has expired")
	}
	if request.isExpired(time.Now()) {
		return CibaStatusExpired, fmt.Errorf("the request has expired")
	}
	if request.Status != CibaStatusPending {
		return request.getDisplayStatus(), nil
	}

	status := CibaStatusDenied
	if approve {
		status = CibaStatusApproved
		isRequired, err := isCibaPasskeyRequired(request)
		if err != nil {
			return "", err
		}
		if isRequired && method != CibaApprovalMethodPasskey {
			return "", fmt.Errorf("the application requires a passkey to approve the request")
		}
	}
	affected, err := ormer.Engine.Where("owner = ? and name = ? and status = ?", request.Owner, request.Name, CibaStatusPending).
		Cols("status", "answered_time", "approval_method", "approval_evidence").
		Update(&CibaRequest{Status: status, AnsweredTime: util.GetCurrentTime(), ApprovalMethod: method, ApprovalEvidence: evidence})
	if err != nil {
		return "", err
	}
	if affected == 0 {
		request, err = getCibaRequestById(owner, id)
		if err != nil || request == nil {
			return "", err
		}
		return request.getDisplayStatus(), nil
	}
	return status, nil
}

// GetCibaToken handles the token request of a client that polls with an auth_req_id
func GetCibaToken(clientId string, clientSecret string, clientAssertion string, clientAssertionType string, authReqId string, host string) (interface{}, error) {
	application, tokenError, err := AuthenticateOAuthClient(clientId, clientSecret, clientAssertion, clientAssertionType, host, false)
	if err != nil {
		return nil, err
	}
	if tokenError != nil {
		return tokenError, nil
	}

	if !IsGrantTypeValid(CibaGrantType, application.GrantTypes) {
		return &TokenError{Error: UnauthorizedClient, ErrorDescription: fmt.Sprintf("grant_type: %s is not enabled for this application", CibaGrantType)}, nil
	}
	if authReqId == "" {
		return &TokenError{Error: InvalidRequest, ErrorDescription: "auth_req_id is required"}, nil
	}

	request, tokenError, err := claimCibaRequest(application.ClientId, authReqId)
	if err != nil {
		return nil, err
	}
	if tokenError != nil {
		return tokenError, nil
	}

	user, err := GetUser(request.UserId)
	if err != nil {
		return nil, err
	}

	token, tokenError, err := mintCibaToken(application, user, request, host)
	if err != nil {
		return nil, err
	}
	if tokenError != nil {
		return tokenError, nil
	}

	res := &TokenWrapper{
		AccessToken:  token.AccessToken,
		IdToken:      token.IdToken,
		RefreshToken: token.RefreshToken,
		TokenType:    token.TokenType,
		ExpiresIn:    token.ExpiresIn,
		Scope:        token.Scope,
	}
	if request.AuthorizationDetails != "" {
		res.AuthorizationDetails = json.RawMessage(request.AuthorizationDetails)
	}
	return res, nil
}

// mintCibaToken issues the tokens of an approved request. The tokens of an agent say that it acts for the user, and
// the token of an approved action carries the action's authorization details, lives at most ten minutes and can't
// be refreshed, so that it is good for that action only.
func mintCibaToken(application *Application, user *User, request *CibaRequest, host string) (*Token, *TokenError, error) {
	var actor *ActClaim
	if request.Agent != "" {
		var tokenError *TokenError
		var err error
		actor, tokenError, err = getActorClaim(application)
		if err != nil || tokenError != nil {
			return nil, tokenError, err
		}
	}

	if actor == nil && request.AuthorizationDetails == "" {
		token, tokenError, err := mintTokenForUser(application, user, request.Scope, "", host, "")
		if err != nil || tokenError != nil {
			return nil, tokenError, err
		}
		token.CodeIsUsed = true
		token.GrantType = CibaGrantType
		_, err = updateUsedByCode(token)
		return token, nil, err
	}

	if user == nil || user.IsForbidden {
		return nil, &TokenError{Error: InvalidGrant, ErrorDescription: "the user is forbidden to sign in, please contact the administrator"}, nil
	}
	scope, ok := IsScopeValidAndExpand(request.Scope, application)
	if !ok {
		return nil, &TokenError{Error: InvalidScope, ErrorDescription: "the requested scope is invalid or not defined in the application"}, nil
	}
	err := ExtendUserWithRolesAndPermissions(user)
	if err != nil {
		return nil, nil, err
	}

	signingApplication := application
	expiresIn := int(application.ExpireInHours * float64(hourSeconds))
	if request.AuthorizationDetails != "" && (expiresIn <= 0 || expiresIn > cibaActionTokenExpiresIn) {
		applicationCopy := *application
		applicationCopy.ExpireInHours = float64(cibaActionTokenExpiresIn) / float64(hourSeconds)
		signingApplication = &applicationCopy
		expiresIn = cibaActionTokenExpiresIn
	}

	options := jwtTokenOptions{Actor: actor, AuthorizationDetails: json.RawMessage(request.AuthorizationDetails)}
	if request.AuthorizationDetails == "" {
		options.AuthorizationDetails = nil
	}
	accessToken, refreshToken, idToken, tokenName, err := generateJwtTokenWithOptions(signingApplication, user, "", "", "", scope, "", host, options)
	if err != nil {
		return nil, &TokenError{Error: EndpointError, ErrorDescription: fmt.Sprintf("generate jwt token error: %s", err.Error())}, nil
	}
	if request.AuthorizationDetails != "" {
		refreshToken = ""
	}

	token := &Token{
		Owner:                application.Owner,
		Name:                 tokenName,
		CreatedTime:          util.GetCurrentTime(),
		Application:          application.Name,
		Organization:         user.Owner,
		User:                 user.Name,
		Code:                 util.GenerateAuthorizationCode(),
		AccessToken:          accessToken,
		RefreshToken:         refreshToken,
		IdToken:              idToken,
		ExpiresIn:            expiresIn,
		Scope:                scope,
		TokenType:            "Bearer",
		CodeIsUsed:           true,
		GrantType:            CibaGrantType,
		Actor:                GetActorJson(actor),
		AuthorizationDetails: request.AuthorizationDetails,
	}
	_, err = AddToken(token)
	if err != nil {
		return nil, nil, err
	}
	return token, nil, nil
}

// claimCibaRequest answers a poll with the state of the request, and hands an approved request out once
func claimCibaRequest(clientId string, authReqId string) (*CibaRequest, *TokenError, error) {
	request := &CibaRequest{}
	existed, err := ormer.Engine.Where("auth_req_id = ?", authReqId).Get(request)
	if err != nil {
		return nil, nil, err
	}
	if !existed || request.ClientId != clientId || request.Status == CibaStatusClaimed {
		return nil, &TokenError{Error: InvalidGrant, ErrorDescription: "auth_req_id is invalid"}, nil
	}

	now := time.Now()
	if request.isExpired(now) && request.Status == CibaStatusPending {
		return nil, &TokenError{Error: "expired_token", ErrorDescription: "the authentication request has expired"}, nil
	}

	switch request.Status {
	case CibaStatusApproved:
		affected, err := ormer.Engine.Where("owner = ? and name = ? and status = ?", request.Owner, request.Name, CibaStatusApproved).
			Cols("status").Update(&CibaRequest{Status: CibaStatusClaimed})
		if err != nil {
			return nil, nil, err
		}
		if affected == 0 {
			return nil, &TokenError{Error: InvalidGrant, ErrorDescription: "auth_req_id is invalid"}, nil
		}
		return request, nil, nil
	case CibaStatusDenied:
		return nil, &TokenError{Error: AccessDenied, ErrorDescription: "the user denied the authentication request"}, nil
	}

	interval := max(request.Interval, CibaInterval)
	lastPollTime, err := time.Parse(time.RFC3339Nano, request.LastPollTime)
	if err == nil && now.Sub(lastPollTime) < time.Duration(interval)*time.Second {
		request.Interval = interval + CibaInterval
		request.LastPollTime = now.UTC().Format(time.RFC3339Nano)
		_, err = ormer.Engine.ID([]interface{}{request.Owner, request.Name}).Cols("interval", "last_poll_time").Update(request)
		if err != nil {
			return nil, nil, err
		}
		return nil, &TokenError{Error: "slow_down", ErrorDescription: fmt.Sprintf("poll at most once every %d seconds", request.Interval)}, nil
	}
	request.LastPollTime = now.UTC().Format(time.RFC3339Nano)
	_, err = ormer.Engine.ID([]interface{}{request.Owner, request.Name}).Cols("last_poll_time").Update(request)
	if err != nil {
		return nil, nil, err
	}
	return nil, &TokenError{Error: "authorization_pending", ErrorDescription: "the user hasn't approved the authentication request yet"}, nil
}
