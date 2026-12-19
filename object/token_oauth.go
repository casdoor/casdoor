// Copyright 2024 The Casdoor Authors. All Rights Reserved.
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
	"net/url"
	"strings"
	"time"

	"github.com/casdoor/casdoor/edition"
	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/idp"
	"github.com/casdoor/casdoor/util"
	"github.com/golang-jwt/jwt/v5"
)

func GetOAuthToken(grantType string, clientId string, clientSecret string, code string, verifier string, scope string, nonce string, username string, password string, countryCode string, host string, refreshToken string, tag string, avatar string, phoneCode string, phoneRequired bool, lang string, subjectToken string, subjectTokenType string, actorToken string, actorTokenType string, requestedTokenType string, assertion string, clientAssertion string, clientAssertionType string, audience string, resource string, dpopProof string, clientIp string, connection string, taskOptions *TaskTokenOptions) (interface{}, error) {
	var (
		application *Application
		err         error
		ok          bool
	)

	if clientAssertionType == "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" {
		ok, application, err = ValidateClientAssertion(clientAssertion, clientId, host)
		if err != nil {
			return nil, err
		}

		if !ok || application == nil {
			return &TokenError{
				Error:            InvalidClient,
				ErrorDescription: "client_assertion is invalid",
			}, nil
		}

		clientSecret = application.ClientSecret
		clientId = application.ClientId
	} else {
		application, err = GetApplicationByClientId(clientId)
		if err != nil {
			return nil, err
		}
	}

	if application == nil {
		return &TokenError{
			Error:            InvalidClient,
			ErrorDescription: "client_id is invalid",
		}, nil
	}

	// Handle WeChat Mini Program flow separately — it does not use standard OAuth grant types
	if tag == "wechat_miniprogram" {
		token, tokenError, err := GetWechatMiniProgramToken(application, code, phoneCode, phoneRequired, host, username, avatar, lang)
		if err != nil {
			return nil, err
		}
		if tokenError != nil {
			return tokenError, nil
		}
		return token, nil
	}

	// Check if grantType is allowed in the current application
	if !IsGrantTypeValid(grantType, application.GrantTypes) {
		return &TokenError{
			Error:            UnsupportedGrantType,
			ErrorDescription: fmt.Sprintf("grant_type: %s is not supported in this application", grantType),
		}, nil
	}

	// RFC 9449: the DPoP proof is checked before the grant, so that a bad proof doesn't use up the authorization code
	dpopJkt := ""
	if dpopProof != "" && grantType != "refresh_token" {
		dpopJkt, err = ValidateDPoPProof(dpopProof, "POST", GetDPoPHtu(host, "/api/login/oauth/access_token"), "")
		if err != nil {
			return &TokenError{
				Error:            "invalid_dpop_proof",
				ErrorDescription: err.Error(),
			}, nil
		}
	}

	var token *Token
	var tokenError *TokenError
	switch grantType {
	case "authorization_code": // Authorization Code Grant
		token, tokenError, err = GetAuthorizationCodeToken(application, clientSecret, code, verifier, resource, lang)
	case "password": // Resource Owner Password Credentials Grant
		token, tokenError, err = GetPasswordToken(application, username, password, scope, host, clientIp, lang)
	case "client_credentials": // Client Credentials Grant
		token, tokenError, err = GetClientCredentialsToken(application, clientSecret, scope, resource, host)
	case VerificationCodeGrantType:
		token, tokenError, err = GetVerificationCodeToken(application, username, countryCode, code, scope, host, clientIp, lang)
	case MobileOneClickGrantType:
		tokenError = getEditionTokenError(edition.Commercial, edition.FeatureMobileOneClick)
		if tokenError == nil {
			token, tokenError, err = GetMobileOneClickToken(application, code, scope, host, clientIp, lang)
		}
	case "token", "id_token": // Implicit Grant
		token, tokenError, err = GetImplicitToken(application, username, password, scope, nonce, host, clientIp, lang)
	case "urn:ietf:params:oauth:grant-type:jwt-bearer":
		if IsIdJag(assertion) {
			tokenError = getEditionTokenError(edition.Commercial, edition.FeatureIdJag)
			if tokenError == nil {
				token, tokenError, err = GetIdJagGrantToken(application, clientSecret, assertion, scope, host, clientIp, lang)
			}
		} else if isDynamicClient(application) {
			tokenError = &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: "a client that registered itself can only redeem an ID-JAG with the JWT bearer grant",
			}
		} else {
			token, tokenError, err = GetJwtBearerToken(application, assertion, scope, nonce, host, clientIp, lang)
		}
	case "urn:ietf:params:oauth:grant-type:device_code":
		// The user has already authenticated via browser in the device flow,
		// so we skip password verification and mint a token directly.
		token, tokenError, err = GetDeviceCodeToken(application, username, scope, nonce, host, resource)
	case "urn:ietf:params:oauth:grant-type:token-exchange": // Token Exchange Grant (RFC 8693)
		if requestedTokenType == IdJagTokenType {
			if tokenError := getEditionTokenError(edition.Commercial, edition.FeatureIdJag); tokenError != nil {
				return tokenError, nil
			}
			idJag, tokenError, err := GetIdJagToken(application, clientSecret, subjectToken, subjectTokenType, audience, resource, scope, host)
			if err != nil {
				return nil, err
			}
			if tokenError != nil {
				return tokenError, nil
			}
			return idJag, nil
		}
		if requestedTokenType == VaultTokenType {
			return GetVaultExchangeToken(application, clientSecret, subjectToken, subjectTokenType, connection, host)
		}
		token, tokenError, err = GetTokenExchangeToken(application, clientSecret, subjectToken, subjectTokenType, actorToken, actorTokenType, audience, resource, scope, host, taskOptions)
	case "refresh_token":
		refreshToken2, err := RefreshToken(application, grantType, refreshToken, scope, clientId, clientSecret, resource, host, dpopProof, "/api/login/oauth/access_token")
		if err != nil {
			return nil, err
		}
		return refreshToken2, nil
	}

	if err != nil {
		return nil, err
	}

	if tokenError != nil {
		return tokenError, nil
	}

	if dpopJkt != "" {
		if err = bindTokenToDPoPKey(application, token, dpopJkt); err != nil {
			return nil, err
		}
	}

	token.CodeIsUsed = true

	_, err = updateUsedByCode(token)
	if err != nil {
		return nil, err
	}

	tokenWrapper := &TokenWrapper{
		AccessToken:  token.AccessToken,
		IdToken:      token.IdToken,
		RefreshToken: token.RefreshToken,
		TokenType:    token.TokenType,
		ExpiresIn:    token.ExpiresIn,
		Scope:        token.Scope,
	}
	if token.AuthorizationDetails != "" {
		tokenWrapper.AuthorizationDetails = json.RawMessage(token.AuthorizationDetails)
	}

	return tokenWrapper, nil
}

// GetAuthorizationCodeToken handles the Authorization Code Grant flow.
func GetAuthorizationCodeToken(application *Application, clientSecret string, code string, verifier string, resource string, lang string) (*Token, *TokenError, error) {
	if code == "" {
		return nil, &TokenError{
			Error:            InvalidRequest,
			ErrorDescription: "authorization code should not be empty",
		}, nil
	}

	// Handle guest user creation
	if code == "guest-user" {
		if application.Organization == "built-in" {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: "guest signin is not allowed for built-in organization",
			}, nil
		}
		if !application.EnableGuestSignin {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: "guest signin is not enabled for this application",
			}, nil
		}
		if !application.EnableSignUp {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: "sign up is not enabled for this application",
			}, nil
		}
		return createGuestUserToken(application, clientSecret, verifier, lang)
	}

	token, err := getTokenByCode(code)
	if err != nil {
		return nil, nil, err
	}

	if token == nil {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("authorization code: [%s] is invalid", code),
		}, nil
	}

	// a reused or expired code mostly comes from the callback page being reloaded or opened twice, the client app often
	// shows this description to the user, so it says what to do instead of naming the token (2026-12-14)
	if token.CodeIsUsed {
		// anti replay attacks
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: i18n.Translate(lang, "token:The sign-in has expired or was already used, please sign in again"),
		}, nil
	}

	if token.CodeChallenge != "" {
		challengeAnswer := pkceChallenge(verifier)
		if challengeAnswer != token.CodeChallenge {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: fmt.Sprintf("verifier is invalid, challengeAnswer: [%s], token.CodeChallenge: [%s]", challengeAnswer, token.CodeChallenge),
			}, nil
		}
	}

	if !application.IsClientSecretValid(clientSecret) {
		// when using PKCE, the Client Secret can be empty,
		// but if it is provided, it must be accurate.
		if token.CodeChallenge == "" {
			return nil, &TokenError{
				Error:            InvalidClient,
				ErrorDescription: fmt.Sprintf("client_secret is invalid for application: [%s], token.CodeChallenge: empty", application.GetId()),
			}, nil
		} else {
			if clientSecret != "" {
				return nil, &TokenError{
					Error:            InvalidClient,
					ErrorDescription: fmt.Sprintf("client_secret is invalid for application: [%s], token.CodeChallenge: [%s]", application.GetId(), token.CodeChallenge),
				}, nil
			}
		}
	}

	if application.Name != token.Application {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("the token is for wrong application (client_id), application.Name: [%s], token.Application: [%s]", application.Name, token.Application),
		}, nil
	}

	// RFC 8707: the client MAY repeat the resource of the authorization request; when it does, it has to match,
	// when it does not, the token keeps the resource it was authorized for
	if resource != "" && resource != token.Resource {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("resource parameter does not match authorization request, expected: [%s], got: [%s]", token.Resource, resource),
		}, nil
	}

	nowUnix := time.Now().Unix()
	if nowUnix > token.CodeExpireIn {
		// code must be used within 5 minutes
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: i18n.Translate(lang, "token:The sign-in has expired or was already used, please sign in again"),
		}, nil
	}

	claimed, err := claimAuthorizationCode(token.Code)
	if err != nil {
		return nil, nil, err
	}
	if !claimed {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: i18n.Translate(lang, "token:The sign-in has expired or was already used, please sign in again"),
		}, nil
	}

	if clientSecret != "" {
		token.GrantType = "authorization_code"
	}
	return token, nil, nil
}

// GetPasswordToken handles the Resource Owner Password Credentials Grant flow.
func GetPasswordToken(application *Application, username string, password string, scope string, host string, clientIp string, lang string) (*Token, *TokenError, error) {
	expandedScope, ok := IsScopeValidAndExpand(scope, application)
	if !ok {
		return nil, &TokenError{
			Error:            InvalidScope,
			ErrorDescription: "the requested scope is invalid or not defined in the application",
		}, nil
	}
	scope = expandedScope

	user, err := GetUserByFieldsForSharedApp(application, application.Organization, username)
	if err != nil {
		return nil, nil, err
	}
	if user == nil {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: "the user does not exist",
		}, nil
	}

	if user.Ldap != "" {
		err = CheckLdapUserPassword(user, password, lang)
	} else {
		// For OAuth users who don't have a password set, they cannot use password grant type
		if user.Password == "" {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: "OAuth users cannot use password grant type, please use authorization code flow",
			}, nil
		}
		err = CheckPassword(user, password, lang)
	}
	if err != nil {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("invalid username or password: %s", err.Error()),
		}, nil
	}

	if tokenError := getMfaUserTokenError(user); tokenError != nil {
		return nil, tokenError, nil
	}

	if tokenError := getSigninPolicyTokenError(user, lang); tokenError != nil {
		return nil, tokenError, nil
	}

	if tokenError := checkGrantUserSignin(application, user, clientIp, lang); tokenError != nil {
		return nil, tokenError, nil
	}

	return getUserGrantToken(application, user, scope, host)
}

// getUserGrantToken issues the token of a grant whose user has been authenticated by the grant itself
func getUserGrantToken(application *Application, user *User, scope string, host string) (*Token, *TokenError, error) {
	err := ExtendUserWithRolesAndPermissions(user)
	if err != nil {
		return nil, nil, err
	}

	accessToken, refreshToken, idToken, tokenName, err := generateJwtToken(application, user, "", "", "", scope, "", host)
	if err != nil {
		return nil, &TokenError{
			Error:            EndpointError,
			ErrorDescription: fmt.Sprintf("generate jwt token error: %s", err.Error()),
		}, nil
	}

	// Record the signin after the token is generated, so that the "lastSigninTime"
	// claim in the token means the previous signin instead of the current one.
	err = RecordUserSignin(user, "")
	if err != nil {
		return nil, nil, err
	}

	token := &Token{
		Owner:        application.Owner,
		Name:         tokenName,
		CreatedTime:  util.GetCurrentTime(),
		Application:  application.Name,
		Organization: user.Owner,
		User:         user.Name,
		Code:         util.GenerateAuthorizationCode(),
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		IdToken:      idToken,
		ExpiresIn:    int(application.ExpireInHours * float64(hourSeconds)),
		Scope:        scope,
		TokenType:    "Bearer",
		CodeIsUsed:   true,
	}
	_, err = AddToken(token)
	if err != nil {
		return nil, nil, err
	}

	return token, nil, nil
}

// GetClientCredentialsToken handles the Client Credentials Grant flow.
func GetClientCredentialsToken(application *Application, clientSecret string, scope string, resource string, host string) (*Token, *TokenError, error) {
	if !application.IsClientSecretValid(clientSecret) {
		return nil, &TokenError{
			Error:            InvalidClient,
			ErrorDescription: "client_secret is invalid",
		}, nil
	}
	if err := ValidateResourceURI(resource); err != nil {
		return nil, &TokenError{
			Error:            InvalidTarget,
			ErrorDescription: err.Error(),
		}, nil
	}
	if tokenError, err := checkA2aCaller(application, nil, resource); err != nil || tokenError != nil {
		return nil, tokenError, err
	}
	return getApplicationToken(application, scope, resource, host, "client_credentials")
}

// getApplicationToken mints the token of the application itself, resource is the RFC 8707 resource indicator to bind it to
func getApplicationToken(application *Application, scope string, resource string, host string, grantType string) (*Token, *TokenError, error) {
	expandedScope, ok := IsScopeValidAndExpand(scope, application)
	if !ok {
		return nil, &TokenError{
			Error:            InvalidScope,
			ErrorDescription: "the requested scope is invalid or not defined in the application",
		}, nil
	}
	scope = expandedScope
	nullUser := &User{
		Owner: application.Owner,
		Id:    application.GetId(),
		Name:  application.Name,
		Type:  "application",
	}

	accessToken, _, _, tokenName, err := generateJwtToken(application, nullUser, "", "", "", scope, resource, host)
	if err != nil {
		return nil, &TokenError{
			Error:            EndpointError,
			ErrorDescription: fmt.Sprintf("generate jwt token error: %s", err.Error()),
		}, nil
	}
	token := &Token{
		Owner:        application.Owner,
		Name:         tokenName,
		CreatedTime:  util.GetCurrentTime(),
		Application:  application.Name,
		Organization: application.Organization,
		User:         nullUser.Name,
		Code:         util.GenerateAuthorizationCode(),
		AccessToken:  accessToken,
		ExpiresIn:    int(application.ExpireInHours * float64(hourSeconds)),
		Scope:        scope,
		TokenType:    "Bearer",
		GrantType:    grantType,
		Resource:     resource,
		CodeIsUsed:   true,
	}
	_, err = AddToken(token)
	if err != nil {
		return nil, nil, err
	}

	return token, nil, nil
}

// GetImplicitToken handles the Implicit Grant flow (requires password verification).
func GetImplicitToken(application *Application, username string, password string, scope string, nonce string, host string, clientIp string, lang string) (*Token, *TokenError, error) {
	user, err := GetUserByFieldsForSharedApp(application, application.Organization, username)
	if err != nil {
		return nil, nil, err
	}
	if user == nil {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: "the user does not exist",
		}, nil
	}

	if user.Ldap != "" {
		err = CheckLdapUserPassword(user, password, lang)
	} else {
		if user.Password == "" {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: "OAuth users cannot use implicit grant type, please use authorization code flow",
			}, nil
		}
		err = CheckPassword(user, password, lang)
	}
	if err != nil {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("invalid username or password: %s", err.Error()),
		}, nil
	}

	if tokenError := getMfaUserTokenError(user); tokenError != nil {
		return nil, tokenError, nil
	}

	if tokenError := getSigninPolicyTokenError(user, lang); tokenError != nil {
		return nil, tokenError, nil
	}

	if tokenError := checkGrantUserSignin(application, user, clientIp, lang); tokenError != nil {
		return nil, tokenError, nil
	}

	return mintTokenForUser(application, user, scope, nonce, host, "")
}

func checkGrantUserSignin(application *Application, user *User, clientIp string, lang string) *TokenError {
	err := CheckApplicationSignin(application, user, clientIp, lang)
	if err != nil {
		return &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: err.Error(),
		}
	}
	return nil
}

// getMfaUserTokenError refuses a password-only grant for an MFA-enabled user, the same as
// the password in the URL of AutoSigninFilter, or the password alone would skip the second factor
func getMfaUserTokenError(user *User) *TokenError {
	if !user.IsMfaEnabled() {
		return nil
	}

	return &TokenError{
		Error:            InvalidGrant,
		ErrorDescription: "the user has MFA enabled and cannot sign in with a password grant, please use the authorization code flow",
	}
}

func getSigninPolicyTokenError(user *User, lang string) *TokenError {
	err := CheckPasswordOnlySignin(user, "", lang)
	if err == nil {
		return nil
	}

	return &TokenError{
		Error:            InvalidGrant,
		ErrorDescription: err.Error(),
	}
}

func getInactiveUserTokenError(user *User) *TokenError {
	if !user.IsForbidden && !user.IsDeleted {
		return nil
	}

	if user.PendingApproval && !user.IsDeleted {
		return &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: "the user is waiting for the administrator's approval",
		}
	}

	return &TokenError{
		Error:            InvalidGrant,
		ErrorDescription: "the user is forbidden to sign in, please contact the administrator",
	}
}

// GetJwtBearerToken handles the JWT Bearer Grant flow (RFC 7523).
func GetJwtBearerToken(application *Application, assertion string, scope string, nonce string, host string, clientIp string, lang string) (*Token, *TokenError, error) {
	credential, federatedClaims, err := validateFederatedToken(application, assertion, host)
	if err != nil {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: err.Error(),
		}, nil
	}
	if credential != nil {
		user, tokenError, err := getFederatedUser(application, credential, federatedClaims)
		if err != nil || tokenError != nil {
			return nil, tokenError, err
		}
		if user == nil {
			return getApplicationToken(application, scope, "", host, "urn:ietf:params:oauth:grant-type:jwt-bearer")
		}
		if tokenError = checkGrantUserSignin(application, user, clientIp, lang); tokenError != nil {
			return nil, tokenError, nil
		}
		return mintTokenForUser(application, user, scope, nonce, host, "")
	}

	ok, claims, err := ValidateJwtAssertion(assertion, application, host)
	if err != nil || !ok {
		if err != nil {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: err.Error(),
			}, err
		}

		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("assertion (JWT) is invalid for application: [%s]", application.GetId()),
		}, nil
	}

	// JWT assertion has already been validated above; skip password re-verification
	return mintImplicitToken(application, claims.Subject, scope, nonce, host, clientIp, lang)
}

// GetTokenByUser mints a token for the given user (Implicit flow helper).
func GetTokenByUser(application *Application, user *User, scope string, nonce string, sessionId string, host string) (*Token, error) {
	return GetTokenByUserWithAuth(application, user, scope, nonce, sessionId, host, 0, nil, false, "")
}

// GetTokenByUserWithAuth mints the tokens an implicit flow returns from the authorization endpoint:
// authTime is when the user entered credentials, amr the RFC 8176 methods they used, withAtHash is set when the access token is
// returned together with the ID token, resource is the RFC 8707 resource indicator to bind the token to
func GetTokenByUserWithAuth(application *Application, user *User, scope string, nonce string, sessionId string, host string, authTime int64, amr []string, withAtHash bool, resource string) (*Token, error) {
	err := ExtendUserWithRolesAndPermissions(user)
	if err != nil {
		return nil, err
	}

	options := jwtTokenOptions{AuthTime: authTime, Amr: amr, WithAtHash: withAtHash, SessionId: sessionId}
	accessToken, refreshToken, idToken, tokenName, err := generateJwtTokenWithOptions(application, user, "", "", nonce, scope, resource, host, options)
	if err != nil {
		return nil, err
	}

	token := &Token{
		Owner:        application.Owner,
		Name:         tokenName,
		CreatedTime:  util.GetCurrentTime(),
		Application:  application.Name,
		Organization: user.Owner,
		User:         user.Name,
		Code:         util.GenerateAuthorizationCode(),
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		IdToken:      idToken,
		ExpiresIn:    int(application.ExpireInHours * float64(hourSeconds)),
		Scope:        scope,
		TokenType:    "Bearer",
		CodeIsUsed:   true,
		Resource:     resource,
		SessionId:    sessionId,
	}
	_, err = AddToken(token)
	if err != nil {
		return nil, err
	}

	return token, nil
}

func getUserByWechatMiniProgramPhone(owner string, e164Phone string, nationalPhone string) (*User, error) {
	user, err := GetUserByPhone(owner, e164Phone)
	if err != nil || user != nil {
		return user, err
	}

	// users created before country codes were stored
	user = &User{}
	existed, err := ormer.Engine.Where("owner = ? and phone = ? and country_code = ''", owner, nationalPhone).Get(user)
	if err != nil || !existed {
		return nil, err
	}
	return user, nil
}

// GetWechatMiniProgramToken handles the WeChat Mini Program flow.
func GetWechatMiniProgramToken(application *Application, code string, phoneCode string, phoneRequired bool, host string, username string, avatar string, lang string) (*Token, *TokenError, error) {
	mpProvider := GetWechatMiniProgramProvider(application)
	if mpProvider == nil {
		return nil, &TokenError{
			Error:            InvalidClient,
			ErrorDescription: "the application does not support wechat mini program",
		}, nil
	}
	provider, err := GetProvider(util.GetId("admin", mpProvider.Name))
	if err != nil {
		return nil, nil, err
	}

	mpIdp := idp.NewWeChatMiniProgramIdProvider(provider.ClientId, provider.ClientSecret)
	session, err := mpIdp.GetSessionByCode(code)
	if err != nil {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("get wechat mini program session error: %s", err.Error()),
		}, nil
	}

	openId, unionId := session.Openid, session.Unionid
	if openId == "" && unionId == "" {
		return nil, &TokenError{
			Error:            InvalidRequest,
			ErrorDescription: "the wechat mini program session is invalid",
		}, nil
	}
	user, err := getUserByWechatId(application.Organization, openId, unionId)
	if err != nil {
		return nil, nil, err
	}
	if user == nil {
		// a member who signed in through the website or official account app of the same open platform account
		user, err = GetUserByWechatUnionId(application.Organization, unionId)
		if err != nil {
			return nil, nil, err
		}
	}

	phone, countryCode := "", ""
	if user == nil && phoneCode != "" {
		e164Phone, err := mpIdp.GetPhoneNumber(phoneCode)
		if err != nil {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: fmt.Sprintf("get wechat mini program phone number error: %s", err.Error()),
			}, nil
		}
		phone, countryCode = util.ParseE164Phone(e164Phone)

		user, err = getUserByWechatMiniProgramPhone(application.Organization, e164Phone, phone)
		if err != nil {
			return nil, nil, err
		}
		if user != nil {
			if tokenError := getInactiveUserTokenError(user); tokenError != nil {
				return nil, tokenError, nil
			}
			if user.WeChat != "" {
				return nil, &TokenError{
					Error:            InvalidGrant,
					ErrorDescription: "the phone number is already bound to another wechat account",
				}, nil
			}

			user.WeChat = openId
			if user.Properties == nil {
				user.Properties = map[string]string{}
			}
			user.Properties[UserPropertiesWechatOpenId] = openId
			if unionId != "" {
				user.Properties[UserPropertiesWechatUnionId] = unionId
			}
			_, err = UpdateUser(user.GetId(), user, []string{"wechat", "properties"}, false)
			if err != nil {
				return nil, nil, err
			}
		}
	}

	if user == nil && phone == "" && phoneRequired {
		return nil, &TokenError{
			Error:            "phone_required",
			ErrorDescription: "the wechat account is not linked yet, please authorize the phone number",
		}, nil
	}

	if user == nil {
		if !application.EnableSignUp || !application.IsSignupAllowedFor(application.Organization) {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: "the application does not allow to sign up new account",
			}, nil
		}
		// Add new user
		var name string
		if CheckUsername(username, lang) == "" {
			name = username
		} else {
			name = fmt.Sprintf("wechat-%s", openId)
		}

		// Generate a unique user ID within the confines of the application
		newUserId, idErr := GenerateIdForNewUser(application)
		if idErr != nil {
			// If we fail to generate a unique user ID, we can fallback to a random ID
			newUserId = util.GenerateId()
		}

		user = &User{
			Owner:             application.Organization,
			Id:                newUserId,
			Name:              name,
			Avatar:            avatar,
			Phone:             phone,
			CountryCode:       countryCode,
			SignupApplication: application.Name,
			WeChat:            openId,
			Type:              "normal-user",
			CreatedTime:       util.GetCurrentTime(),
			IsAdmin:           false,
			IsForbidden:       false,
			IsDeleted:         false,
			Properties: map[string]string{
				UserPropertiesWechatOpenId:  openId,
				UserPropertiesWechatUnionId: unionId,
			},
		}
		application.ApplySignupApproval(user)
		_, err = AddUser(user, lang)
		if err != nil {
			return nil, nil, err
		}
	}

	if tokenError := getInactiveUserTokenError(user); tokenError != nil {
		return nil, tokenError, nil
	}

	err = ExtendUserWithRolesAndPermissions(user)
	if err != nil {
		return nil, nil, err
	}

	accessToken, refreshToken, idToken, tokenName, err := generateJwtToken(application, user, "", "", "", "", "", host)
	if err != nil {
		return nil, &TokenError{
			Error:            EndpointError,
			ErrorDescription: fmt.Sprintf("generate jwt token error: %s", err.Error()),
		}, nil
	}

	token := &Token{
		Owner:        application.Owner,
		Name:         tokenName,
		CreatedTime:  util.GetCurrentTime(),
		Application:  application.Name,
		Organization: user.Owner,
		User:         user.Name,
		Code:         session.SessionKey, // a trick, because miniprogram does not use the code, so use the code field to save the session_key
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		IdToken:      idToken,
		ExpiresIn:    int(application.ExpireInHours * float64(hourSeconds)),
		Scope:        "",
		TokenType:    "Bearer",
		CodeIsUsed:   true,
	}
	_, err = AddToken(token)
	if err != nil {
		return nil, nil, err
	}
	return token, nil, nil
}

// GetTokenExchangeToken handles the Token Exchange Grant flow (RFC 8693).
// Exchanges a subject token for a new token with different audience or scope.
func GetTokenExchangeToken(application *Application, clientSecret string, subjectToken string, subjectTokenType string, actorToken string, actorTokenType string, audience string, resource string, scope string, host string, options *TaskTokenOptions) (*Token, *TokenError, error) {
	credential, federatedClaims, err := validateFederatedToken(application, subjectToken, host)
	if err != nil {
		return nil, &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("invalid subject_token: %s", err.Error()),
		}, nil
	}
	if credential != nil {
		return getFederatedTokenExchangeToken(application, credential, federatedClaims, audience, scope, host, options)
	}

	if !application.IsClientSecretValid(clientSecret) {
		return nil, &TokenError{
			Error:            InvalidClient,
			ErrorDescription: "client_secret is invalid",
		}, nil
	}

	if subjectToken == "" {
		return nil, &TokenError{
			Error:            InvalidRequest,
			ErrorDescription: "subject_token is required",
		}, nil
	}

	// RFC 8693 defines standard token type identifiers
	if subjectTokenType == "" {
		subjectTokenType = "urn:ietf:params:oauth:token-type:access_token" // Default to access_token
	}

	supportedTokenTypes := []string{
		"urn:ietf:params:oauth:token-type:access_token",
		"urn:ietf:params:oauth:token-type:jwt",
		"urn:ietf:params:oauth:token-type:id_token",
	}

	isValidTokenType := false
	for _, tokenType := range supportedTokenTypes {
		if subjectTokenType == tokenType {
			isValidTokenType = true
			break
		}
	}

	if !isValidTokenType {
		return nil, &TokenError{
			Error:            InvalidRequest,
			ErrorDescription: fmt.Sprintf("unsupported subject_token_type: %s", subjectTokenType),
		}, nil
	}

	user, subjectScope, tokenError, err := getSubjectTokenUser(application, subjectToken, subjectTokenType, false)
	if err != nil {
		return nil, nil, err
	}
	if tokenError != nil {
		return nil, tokenError, nil
	}

	// RFC 8693: "audience" is the target service the new token is for, by client ID or by application name
	targetAudience := ""
	var targetApplication *Application
	if audience != "" {
		targetApplication, err = GetApplicationByClientId(audience)
		if err != nil {
			return nil, nil, err
		}
		if targetApplication == nil {
			targetApplication, err = getApplication(application.Owner, audience)
			if err != nil {
				return nil, nil, err
			}
		}
		if targetApplication == nil {
			return nil, &TokenError{
				Error:            InvalidTarget,
				ErrorDescription: fmt.Sprintf("the requested audience is not a known application: %s", audience),
			}, nil
		}
		if user.Owner != targetApplication.Organization && !targetApplication.IsShared {
			return nil, &TokenError{
				Error:            InvalidTarget,
				ErrorDescription: fmt.Sprintf("the requested audience: %s does not serve the organization of the user: %s", audience, user.GetId()),
			}, nil
		}
		targetAudience = targetApplication.ClientId
	}

	// If scope is not provided, use the scope from the subject token.
	// If scope is provided, it should be a subset of the subject token's scope (downscoping).
	if scope == "" {
		scope = subjectScope
	} else {
		if subjectScope != "" {
			subjectScopes := strings.Split(subjectScope, " ")
			requestedScopes := strings.Split(scope, " ")
			for _, requestedScope := range requestedScopes {
				if requestedScope == "" {
					continue
				}
				found := false
				for _, existingScope := range subjectScopes {
					if existingScope != "" && requestedScope == existingScope {
						found = true
						break
					}
				}
				if !found {
					return nil, &TokenError{
						Error:            InvalidScope,
						ErrorDescription: fmt.Sprintf("requested scope '%s' is not in subject token's scope", requestedScope),
					}, nil
				}
			}
		}
	}

	// RFC 8707: a resource, such as an MCP server of the gateway, binds the new token to it
	if resource != "" {
		if resourceUrl, err := url.Parse(resource); err != nil || !resourceUrl.IsAbs() {
			return nil, &TokenError{
				Error:            InvalidTarget,
				ErrorDescription: fmt.Sprintf("the resource is not an absolute URI: %s", resource),
			}, nil
		}
		targetAudience = resource
	}

	actor, tokenError, err := getTokenExchangeActor(application, user, subjectToken, actorToken, actorTokenType)
	if err != nil {
		return nil, nil, err
	}
	if tokenError != nil {
		return nil, tokenError, nil
	}
	if tokenError = checkDelegationDepth(actor, application, targetApplication); tokenError != nil {
		return nil, tokenError, nil
	}
	for _, target := range []string{targetAudience, getApplicationClientId(targetApplication)} {
		tokenError, err = checkA2aCaller(application, actor, target)
		if err != nil || tokenError != nil {
			return nil, tokenError, err
		}
	}

	subjectRecord, err := getSubjectTokenRecord(subjectToken, subjectTokenType)
	if err != nil {
		return nil, nil, err
	}
	requestedDetails := ""
	if options != nil {
		requestedDetails = options.AuthorizationDetails
	}
	subjectDetails := ""
	if subjectRecord != nil {
		subjectDetails = subjectRecord.AuthorizationDetails
	}
	authorizationDetails, tokenError := getTaskAuthorizationDetails(application, subjectDetails, requestedDetails)
	if tokenError != nil {
		return nil, tokenError, nil
	}

	err = ExtendUserWithRolesAndPermissions(user)
	if err != nil {
		return nil, nil, err
	}

	// the last check, it uses up what is left of a task subject token
	task, tokenError, err := applyTaskOptions(options, subjectRecord)
	if err != nil {
		return nil, nil, err
	}
	if tokenError != nil {
		return nil, tokenError, nil
	}

	jwtOptions := jwtTokenOptions{Actor: actor, ExpiresIn: task.ExpiresIn}
	if authorizationDetails != "" {
		jwtOptions.AuthorizationDetails = json.RawMessage(authorizationDetails)
	}
	accessToken, refreshToken, idToken, tokenName, err := generateJwtTokenWithOptions(application, user, "", "", "", scope, targetAudience, host, jwtOptions)
	if err != nil {
		return nil, &TokenError{
			Error:            EndpointError,
			ErrorDescription: fmt.Sprintf("generate jwt token error: %s", err.Error()),
		}, nil
	}

	token := &Token{
		Owner:        application.Owner,
		Name:         tokenName,
		CreatedTime:  util.GetCurrentTime(),
		Application:  application.Name,
		Organization: user.Owner,
		User:         user.Name,
		Code:         util.GenerateAuthorizationCode(),
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		IdToken:      idToken,
		ExpiresIn:    int(application.ExpireInHours * float64(hourSeconds)),
		Scope:        scope,
		TokenType:    "Bearer",
		CodeIsUsed:   true,
		Resource:     targetAudience,
		GrantType:    "urn:ietf:params:oauth:grant-type:token-exchange",
		Actor:        GetActorJson(actor),

		AuthorizationDetails: authorizationDetails,
		MaxUses:              task.MaxUses,
	}
	task.applyTo(token)

	_, err = AddToken(token)
	if err != nil {
		return nil, nil, err
	}

	return token, nil, nil
}

// getSubjectTokenUser returns the user of an active subject token issued by Casdoor to the application, and the token's
// scope. consumeUse counts one use of a task token; a token exchange takes over its remaining uses instead.
func getSubjectTokenUser(application *Application, subjectToken string, subjectTokenType string, consumeUse bool) (*User, string, *TokenError, error) {
	subjectOwner, subjectName, subjectScope, tokenError, err := parseAndValidateSubjectToken(subjectToken, application.ClientId)
	if err != nil || tokenError != nil {
		return nil, "", tokenError, err
	}

	// A valid signature is not enough: the subject token must still be active, the same
	// way the refresh_token grant checks it, or a revoked token can be exchanged forever.
	var subjectTokenRecord *Token
	if subjectTokenType == "urn:ietf:params:oauth:token-type:id_token" {
		subjectTokenRecord, err = GetTokenByIdToken(subjectToken)
	} else {
		subjectTokenRecord, err = GetTokenByAccessToken(subjectToken)
	}
	if err != nil {
		return nil, "", nil, err
	}
	if subjectTokenRecord == nil || subjectTokenRecord.ExpiresIn <= 0 {
		return nil, "", &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: "subject_token is revoked or unknown",
		}, nil
	}
	if subjectTokenRecord.IsTokenUsedUp() {
		return nil, "", &TokenError{Error: InvalidGrant, ErrorDescription: "subject_token has been used up"}, nil
	}
	if consumeUse {
		ok, err := subjectTokenRecord.ConsumeUse()
		if err != nil {
			return nil, "", nil, err
		}
		if !ok {
			return nil, "", &TokenError{Error: InvalidGrant, ErrorDescription: "subject_token has been used up"}, nil
		}
	}

	user, err := getUser(subjectOwner, subjectName)
	if err != nil {
		return nil, "", nil, err
	}
	if user == nil {
		return nil, "", &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("user from subject_token does not exist: %s", util.GetId(subjectOwner, subjectName)),
		}, nil
	}

	if user.IsForbidden {
		return nil, "", &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: "the user is forbidden to sign in, please contact the administrator",
		}, nil
	}

	// the same as signing in: only a shared application serves the users of other organizations
	if user.Owner != application.Organization && !application.IsShared {
		return nil, "", &TokenError{
			Error:            InvalidGrant,
			ErrorDescription: fmt.Sprintf("user from subject_token: %s does not belong to the organization of the application: %s", user.GetId(), application.Organization),
		}, nil
	}

	return user, subjectScope, nil, nil
}

func GetAccessTokenByUser(user *User, host string) (string, error) {
	application, err := GetApplicationByUser(user)
	if err != nil {
		return "", err
	}
	if application == nil {
		return "", fmt.Errorf("the application for user %s is not found", user.Id)
	}

	token, err := GetTokenByUser(application, user, "profile", "", "", host)
	if err != nil {
		return "", err
	}

	return token.AccessToken, nil
}

// getFederatedTokenExchangeToken exchanges a token of an external issuer trusted by the application.
// The verified token is the credential, so no client secret is involved.
func getFederatedTokenExchangeToken(application *Application, credential *FederatedCredential, claims jwt.MapClaims, audience string, scope string, host string, options *TaskTokenOptions) (*Token, *TokenError, error) {
	user, tokenError, err := getFederatedUser(application, credential, claims)
	if err != nil || tokenError != nil {
		return nil, tokenError, err
	}

	expandedScope, ok := IsScopeValidAndExpand(scope, application)
	if !ok {
		return nil, &TokenError{
			Error:            InvalidScope,
			ErrorDescription: "the requested scope is invalid or not defined in the application",
		}, nil
	}
	scope = expandedScope

	organization := application.Organization
	isApplication := user == nil
	if isApplication {
		user = &User{
			Owner: application.Owner,
			Id:    application.GetId(),
			Name:  application.Name,
			Type:  "application",
		}
	} else {
		organization = user.Owner
		if user.IsForbidden {
			return nil, &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: "the user is forbidden to sign in, please contact the administrator",
			}, nil
		}
	}

	targetAudience := ""
	if audience != "" {
		targetApplication, err := GetApplicationByClientId(audience)
		if err != nil {
			return nil, nil, err
		}
		if targetApplication == nil {
			targetApplication, err = getApplication(application.Owner, audience)
			if err != nil {
				return nil, nil, err
			}
		}
		if targetApplication == nil {
			return nil, &TokenError{
				Error:            InvalidTarget,
				ErrorDescription: fmt.Sprintf("the requested audience is not a known application: %s", audience),
			}, nil
		}
		if organization != targetApplication.Organization && !targetApplication.IsShared {
			return nil, &TokenError{
				Error:            InvalidTarget,
				ErrorDescription: fmt.Sprintf("the requested audience: %s does not serve the organization: %s", audience, organization),
			}, nil
		}
		targetAudience = targetApplication.ClientId
	}

	if !isApplication {
		err = ExtendUserWithRolesAndPermissions(user)
		if err != nil {
			return nil, nil, err
		}
	}

	task := &TaskTokenOptions{}
	if options != nil {
		task = options
	}
	authorizationDetails, tokenError := parseAuthorizationDetails(task.AuthorizationDetails, application)
	if tokenError != nil {
		return nil, tokenError, nil
	}
	jwtOptions := jwtTokenOptions{ExpiresIn: task.ExpiresIn}
	if authorizationDetails != "" {
		jwtOptions.AuthorizationDetails = json.RawMessage(authorizationDetails)
	}

	accessToken, refreshToken, idToken, tokenName, err := generateJwtTokenWithOptions(application, user, "", "", "", scope, targetAudience, host, jwtOptions)
	if err != nil {
		return nil, &TokenError{
			Error:            EndpointError,
			ErrorDescription: fmt.Sprintf("generate jwt token error: %s", err.Error()),
		}, nil
	}
	if isApplication {
		refreshToken = ""
		idToken = ""
	}

	token := &Token{
		Owner:        application.Owner,
		Name:         tokenName,
		CreatedTime:  util.GetCurrentTime(),
		Application:  application.Name,
		Organization: organization,
		User:         user.Name,
		Code:         util.GenerateAuthorizationCode(),
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		IdToken:      idToken,
		ExpiresIn:    int(application.ExpireInHours * float64(hourSeconds)),
		Scope:        scope,
		TokenType:    "Bearer",
		CodeIsUsed:   true,
		Resource:     targetAudience,
		GrantType:    "urn:ietf:params:oauth:grant-type:token-exchange",

		AuthorizationDetails: authorizationDetails,
		MaxUses:              task.MaxUses,
	}
	task.applyTo(token)

	_, err = AddToken(token)
	if err != nil {
		return nil, nil, err
	}

	return token, nil, nil
}

func getEditionTokenError(required string, feature string) *TokenError {
	err := edition.Require(required, feature)
	if err != nil {
		return &TokenError{
			Error:            UnauthorizedClient,
			ErrorDescription: err.Error(),
		}
	}
	return nil
}
