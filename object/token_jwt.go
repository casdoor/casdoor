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
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"hash"
	"reflect"
	"strings"
	"time"

	"github.com/casdoor/casdoor/ee/gm"
	"github.com/casdoor/casdoor/util"
	"github.com/emmansun/gmsm/sm3"
	"github.com/golang-jwt/jwt/v5"
)

// OidcIdTokenClaims are the ID token claims that depend on how the user signed in and on the
// authorization response, see https://openid.net/specs/openid-connect-core-1_0.html#IDToken
type OidcIdTokenClaims struct {
	AuthTime *jwt.NumericDate `json:"auth_time,omitempty"`
	AtHash   string           `json:"at_hash,omitempty"`
	CHash    string           `json:"c_hash,omitempty"`
	// the hashed Casdoor session id, the same "sid" as in the Back-Channel Logout token
	Sid string `json:"sid,omitempty"`
	// the RFC 8176 methods the user authenticated with at auth_time, see https://www.rfc-editor.org/rfc/rfc8176
	Amr []string `json:"amr,omitempty"`
}

// ActClaim is the RFC 8693 "act" claim: the party (such as an AI agent) acting for the token's subject, with the
// party it acts for in turn nested in its own "act"
type ActClaim struct {
	Sub      string    `json:"sub"`
	ClientId string    `json:"client_id,omitempty"`
	Agent    string    `json:"agent,omitempty"`
	Act      *ActClaim `json:"act,omitempty"`
}

type Claims struct {
	*User
	TokenType string `json:"tokenType,omitempty"`
	Nonce     string `json:"nonce,omitempty"`
	Tag       string `json:"tag"`
	Scope     string `json:"scope,omitempty"`
	// the `azp` (Authorized Party) claim. Optional. See https://openid.net/specs/openid-connect-core-1_0.html#IDToken
	Azp      string    `json:"azp,omitempty"`
	Provider string    `json:"provider,omitempty"`
	Act      *ActClaim `json:"act,omitempty"`
	// the RFC 9449 "cnf" claim of an access token bound to a DPoP key
	Cnf *DPoPConfirmation `json:"cnf,omitempty"`
	// the RFC 9396 authorization details that the user approved
	AuthorizationDetails json.RawMessage `json:"authorization_details,omitempty"`

	SigninMethod string `json:"signinMethod,omitempty"`
	OidcIdTokenClaims
	jwt.RegisteredClaims
}

// casdoorClaimNames are the claims Casdoor puts into tokens itself, a custom claim of another type under one of these names
// still makes the token invalid
var casdoorClaimNames = map[string]bool{
	"iss": true, "sub": true, "aud": true, "exp": true, "nbf": true, "iat": true, "jti": true,
	"tokenType": true, "nonce": true, "tag": true, "scope": true, "azp": true, "provider": true, "act": true, "cnf": true, "authorization_details": true,
	"signinMethod": true, "auth_time": true, "amr": true, "at_hash": true, "c_hash": true, "sid": true,
}

// UnmarshalJSON accepts JWT-Custom tokens whose custom claims use the name of a user field with another type, such as
// "roles" and "permissions" as lists of names: those become roles and permissions with only the name, other such claims
// are left out of the parsed user
func (c *Claims) UnmarshalJSON(data []byte) error {
	type plainClaims Claims
	err := json.Unmarshal(data, (*plainClaims)(c))
	var typeErr *json.UnmarshalTypeError
	if !errors.As(err, &typeErr) {
		return err
	}

	raw := map[string]json.RawMessage{}
	if json.Unmarshal(data, &raw) != nil {
		return err
	}

	for _, name := range []string{"roles", "permissions"} {
		var names []string
		if json.Unmarshal(raw[name], &names) != nil {
			continue
		}

		objects := []map[string]string{}
		for _, n := range names {
			objects = append(objects, map[string]string{"name": n})
		}
		raw[name], _ = json.Marshal(objects)
	}

	for range len(raw) + 1 {
		data, err = json.Marshal(raw)
		if err != nil {
			return err
		}

		*c = Claims{}
		err = json.Unmarshal(data, (*plainClaims)(c))
		if !errors.As(err, &typeErr) {
			return err
		}

		name, _, _ := strings.Cut(typeErr.Field, ".")
		if casdoorClaimNames[name] || raw[name] == nil {
			return err
		}
		delete(raw, name)
	}

	return err
}

type UserShort struct {
	Owner string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name  string `xorm:"varchar(100) notnull pk" json:"name"`

	Id            string `xorm:"varchar(100) index" json:"id"`
	DisplayName   string `xorm:"varchar(100)" json:"displayName"`
	Avatar        string `xorm:"varchar(500)" json:"avatar"`
	Email         string `xorm:"varchar(100) index" json:"email"`
	EmailVerified bool   `json:"email_verified,omitempty"`
	Phone         string `xorm:"varchar(100) index" json:"phone"`
}

type UserStandard struct {
	Owner string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name  string `xorm:"varchar(100) notnull pk" json:"preferred_username,omitempty"`

	Id            string `xorm:"varchar(100) index" json:"id"`
	DisplayName   string `xorm:"varchar(100)" json:"name,omitempty"`
	Avatar        string `xorm:"varchar(500)" json:"picture,omitempty"`
	Email         string `xorm:"varchar(100) index" json:"email,omitempty"`
	EmailVerified bool   `json:"email_verified,omitempty"`
	Phone         string `xorm:"varchar(100) index" json:"phone,omitempty"`
}

type UserWithoutThirdIdp struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100) index" json:"createdTime"`
	UpdatedTime string `xorm:"varchar(100)" json:"updatedTime"`
	DeletedTime string `xorm:"varchar(100)" json:"deletedTime"`

	Id                string   `xorm:"varchar(100) index" json:"id"`
	Type              string   `xorm:"varchar(100)" json:"type"`
	DisplayName       string   `xorm:"varchar(100)" json:"displayName"`
	FirstName         string   `xorm:"varchar(100)" json:"firstName"`
	LastName          string   `xorm:"varchar(100)" json:"lastName"`
	Avatar            string   `xorm:"varchar(500)" json:"avatar"`
	AvatarType        string   `xorm:"varchar(100)" json:"avatarType"`
	PermanentAvatar   string   `xorm:"varchar(500)" json:"permanentAvatar"`
	Email             string   `xorm:"varchar(100) index" json:"email"`
	EmailVerified     bool     `json:"email_verified"`
	Phone             string   `xorm:"varchar(100) index" json:"phone"`
	CountryCode       string   `xorm:"varchar(6)" json:"countryCode"`
	Region            string   `xorm:"varchar(100)" json:"region"`
	Location          string   `xorm:"varchar(100)" json:"location"`
	Address           []string `json:"address,omitempty"`
	Affiliation       string   `xorm:"varchar(100)" json:"affiliation"`
	Title             string   `xorm:"varchar(100)" json:"title"`
	IdCardType        string   `xorm:"varchar(100)" json:"idCardType"`
	IdCard            string   `xorm:"varchar(100) index" json:"idCard"`
	Homepage          string   `xorm:"varchar(100)" json:"homepage"`
	Bio               string   `xorm:"varchar(100)" json:"bio"`
	Tag               string   `xorm:"varchar(100)" json:"tag"`
	Language          string   `xorm:"varchar(100)" json:"language"`
	Gender            string   `xorm:"varchar(100)" json:"gender"`
	Birthday          string   `xorm:"varchar(100)" json:"birthday"`
	Education         string   `xorm:"varchar(100)" json:"education"`
	Score             int      `json:"score"`
	Karma             int      `json:"karma"`
	Ranking           int      `json:"ranking"`
	IsDefaultAvatar   bool     `json:"isDefaultAvatar"`
	IsOnline          bool     `json:"isOnline"`
	IsAdmin           bool     `json:"isAdmin"`
	IsForbidden       bool     `json:"isForbidden"`
	IsDeleted         bool     `json:"isDeleted"`
	SignupApplication string   `xorm:"varchar(100)" json:"signupApplication"`
	RegisterType      string   `xorm:"varchar(100)" json:"registerType"`
	RegisterSource    string   `xorm:"varchar(100)" json:"registerSource"`

	GitHub   string `xorm:"github varchar(100)" json:"github"`
	Google   string `xorm:"varchar(100)" json:"google"`
	QQ       string `xorm:"qq varchar(100)" json:"qq"`
	WeChat   string `xorm:"wechat varchar(100)" json:"wechat"`
	Facebook string `xorm:"facebook varchar(100)" json:"facebook"`
	DingTalk string `xorm:"dingtalk varchar(100)" json:"dingtalk"`
	Weibo    string `xorm:"weibo varchar(100)" json:"weibo"`
	Gitee    string `xorm:"gitee varchar(100)" json:"gitee"`
	LinkedIn string `xorm:"linkedin varchar(100)" json:"linkedin"`
	Wecom    string `xorm:"wecom varchar(100)" json:"wecom"`
	Lark     string `xorm:"lark varchar(100)" json:"lark"`
	Gitlab   string `xorm:"gitlab varchar(100)" json:"gitlab"`

	CreatedIp      string `xorm:"varchar(100)" json:"createdIp"`
	LastSigninTime string `xorm:"varchar(100)" json:"lastSigninTime"`
	LastSigninIp   string `xorm:"varchar(100)" json:"lastSigninIp"`

	// WebauthnCredentials []webauthn.Credential `xorm:"webauthnCredentials blob" json:"webauthnCredentials"`
	PreferredMfaType string `xorm:"varchar(100)" json:"preferredMfaType"`
	MfaPhoneEnabled  bool   `json:"mfaPhoneEnabled"`
	MfaEmailEnabled  bool   `json:"mfaEmailEnabled"`
	// MultiFactorAuths    []*MfaProps           `xorm:"-" json:"multiFactorAuths,omitempty"`

	Ldap       string            `xorm:"ldap varchar(100)" json:"ldap"`
	Properties map[string]string `json:"properties"`

	Roles       []*Role       `json:"roles"`
	Permissions []*Permission `json:"permissions"`
	Groups      []string      `xorm:"groups varchar(1000)" json:"groups"`

	LastSigninWrongTime string `xorm:"varchar(100)" json:"lastSigninWrongTime"`
	SigninWrongTimes    int    `json:"signinWrongTimes"`
}

type ClaimsShort struct {
	*UserShort
	TokenType string            `json:"tokenType,omitempty"`
	Nonce     string            `json:"nonce,omitempty"`
	Scope     string            `json:"scope,omitempty"`
	Azp       string            `json:"azp,omitempty"`
	Provider  string            `json:"provider,omitempty"`
	Act       *ActClaim         `json:"act,omitempty"`
	Cnf       *DPoPConfirmation `json:"cnf,omitempty"`

	AuthorizationDetails json.RawMessage `json:"authorization_details,omitempty"`

	SigninMethod string `json:"signinMethod,omitempty"`
	OidcIdTokenClaims
	jwt.RegisteredClaims
}

type OIDCAddress struct {
	Formatted     string `json:"formatted,omitempty"`
	StreetAddress string `json:"street_address,omitempty"`
	Locality      string `json:"locality,omitempty"`
	Region        string `json:"region,omitempty"`
	PostalCode    string `json:"postal_code,omitempty"`
	Country       string `json:"country,omitempty"`
}

type ClaimsWithoutThirdIdp struct {
	*UserWithoutThirdIdp
	TokenType string            `json:"tokenType,omitempty"`
	Nonce     string            `json:"nonce,omitempty"`
	Tag       string            `json:"tag"`
	Scope     string            `json:"scope,omitempty"`
	Azp       string            `json:"azp,omitempty"`
	Provider  string            `json:"provider,omitempty"`
	Act       *ActClaim         `json:"act,omitempty"`
	Cnf       *DPoPConfirmation `json:"cnf,omitempty"`

	AuthorizationDetails json.RawMessage `json:"authorization_details,omitempty"`

	SigninMethod string `json:"signinMethod,omitempty"`
	OidcIdTokenClaims
	jwt.RegisteredClaims
}

func getShortUser(user *User) *UserShort {
	res := &UserShort{
		Owner: user.Owner,
		Name:  user.Name,

		Id:            user.Id,
		DisplayName:   user.DisplayName,
		Avatar:        user.Avatar,
		Email:         user.Email,
		EmailVerified: user.EmailVerified,
		Phone:         user.Phone,
	}
	return res
}

func getStandardUser(user *User) *UserStandard {
	res := &UserStandard{
		Owner: user.Owner,
		Name:  user.Name,

		Id:            user.Id,
		DisplayName:   user.DisplayName,
		Avatar:        user.Avatar,
		Email:         user.Email,
		EmailVerified: user.EmailVerified,
		Phone:         user.Phone,
	}
	return res
}

func getNonEmptyAddress(address []string) []string {
	for _, line := range address {
		if strings.TrimSpace(line) != "" {
			return address
		}
	}
	return nil
}

func getUserWithoutThirdIdp(user *User) *UserWithoutThirdIdp {
	res := &UserWithoutThirdIdp{
		Owner:       user.Owner,
		Name:        user.Name,
		CreatedTime: user.CreatedTime,
		UpdatedTime: user.UpdatedTime,
		DeletedTime: user.DeletedTime,

		Id:                user.Id,
		Type:              user.Type,
		DisplayName:       user.DisplayName,
		FirstName:         user.FirstName,
		LastName:          user.LastName,
		Avatar:            user.Avatar,
		AvatarType:        user.AvatarType,
		PermanentAvatar:   user.PermanentAvatar,
		Email:             user.Email,
		EmailVerified:     user.EmailVerified,
		Phone:             user.Phone,
		CountryCode:       user.CountryCode,
		Region:            user.Region,
		Location:          user.Location,
		Address:           getNonEmptyAddress(user.Address),
		Affiliation:       user.Affiliation,
		Title:             user.Title,
		IdCardType:        user.IdCardType,
		IdCard:            user.IdCard,
		Homepage:          user.Homepage,
		Bio:               user.Bio,
		Tag:               user.Tag,
		Language:          user.Language,
		Gender:            user.Gender,
		Birthday:          user.Birthday,
		Education:         user.Education,
		Score:             user.Score,
		Karma:             user.Karma,
		Ranking:           user.Ranking,
		IsDefaultAvatar:   user.IsDefaultAvatar,
		IsOnline:          user.IsOnline,
		IsAdmin:           user.IsAdmin,
		IsForbidden:       user.IsForbidden,
		IsDeleted:         user.IsDeleted,
		SignupApplication: user.SignupApplication,
		RegisterType:      user.RegisterType,
		RegisterSource:    user.RegisterSource,

		GitHub:   user.GitHub,
		Google:   user.Google,
		QQ:       user.QQ,
		WeChat:   user.WeChat,
		Facebook: user.Facebook,
		DingTalk: user.DingTalk,
		Weibo:    user.Weibo,
		Gitee:    user.Gitee,
		LinkedIn: user.LinkedIn,
		Wecom:    user.Wecom,
		Lark:     user.Lark,
		Gitlab:   user.Gitlab,

		CreatedIp:      user.CreatedIp,
		LastSigninTime: user.LastSigninTime,
		LastSigninIp:   user.LastSigninIp,

		PreferredMfaType: user.PreferredMfaType,
		MfaPhoneEnabled:  user.MfaPhoneEnabled,
		MfaEmailEnabled:  user.MfaEmailEnabled,

		Ldap:       user.Ldap,
		Properties: getTokenProperties(user.Properties),

		Roles:       user.Roles,
		Permissions: user.Permissions,
		Groups:      user.Groups,

		LastSigninWrongTime: user.LastSigninWrongTime,
		SigninWrongTimes:    user.SigninWrongTimes,
	}

	return res
}

func isOAuthTokenProperty(key string) bool {
	return strings.HasPrefix(key, "oauth_") && (strings.HasSuffix(key, "_accessToken") || strings.HasSuffix(key, "_refreshToken"))
}

func getTokenProperties(properties map[string]string) map[string]string {
	if properties == nil {
		return nil
	}

	res := make(map[string]string, len(properties))
	for key, value := range properties {
		if isOAuthTokenProperty(key) {
			continue
		}
		res[key] = value
	}
	return res
}

func getShortClaims(claims Claims) ClaimsShort {
	res := ClaimsShort{
		UserShort:         getShortUser(claims.User),
		TokenType:         claims.TokenType,
		Nonce:             claims.Nonce,
		Scope:             claims.Scope,
		RegisteredClaims:  claims.RegisteredClaims,
		Azp:               claims.Azp,
		SigninMethod:      claims.SigninMethod,
		Provider:          claims.Provider,
		Act:               claims.Act,
		Cnf:               claims.Cnf,
		OidcIdTokenClaims: claims.OidcIdTokenClaims,

		AuthorizationDetails: claims.AuthorizationDetails,
	}
	return res
}

func getClaimsWithoutThirdIdp(claims Claims) ClaimsWithoutThirdIdp {
	res := ClaimsWithoutThirdIdp{
		UserWithoutThirdIdp: getUserWithoutThirdIdp(claims.User),
		TokenType:           claims.TokenType,
		Nonce:               claims.Nonce,
		Tag:                 claims.Tag,
		Scope:               claims.Scope,
		RegisteredClaims:    claims.RegisteredClaims,
		Azp:                 claims.Azp,
		SigninMethod:        claims.SigninMethod,
		Provider:            claims.Provider,
		Act:                 claims.Act,
		Cnf:                 claims.Cnf,
		OidcIdTokenClaims:   claims.OidcIdTokenClaims,

		AuthorizationDetails: claims.AuthorizationDetails,
	}
	return res
}

// getUserFieldValue gets the value of a user field by name, handling special cases like Roles and Permissions
func getUserFieldValue(user *User, fieldName string) (interface{}, bool) {
	if user == nil {
		return nil, false
	}

	// Handle special fields that need conversion
	switch fieldName {
	case "Roles":
		return getUserRoleNames(user), true
	case "Permissions":
		return getUserPermissionNames(user), true
	case "permissionNames":
		permissionNames := []string{}
		for _, val := range user.Permissions {
			permissionNames = append(permissionNames, val.Name)
		}
		return permissionNames, true
	}

	// Handle Properties fields (e.g., Properties.my_field)
	if strings.HasPrefix(fieldName, "Properties.") {
		parts := strings.Split(fieldName, ".")
		if len(parts) == 2 {
			propName := parts[1]
			if user.Properties != nil {
				if value, exists := user.Properties[propName]; exists {
					return value, true
				}
			}
		}
		return nil, false
	}

	// Use reflection to get the field value
	userValue := reflect.ValueOf(user).Elem()
	userField := userValue.FieldByName(fieldName)
	if userField.IsValid() {
		return userField.Interface(), true
	}

	return nil, false
}

func getRefreshClaimsCustom(claims Claims, tokenField []string, tokenAttributes []*JwtItem, refreshExpireTime time.Time) jwt.MapClaims {
	res := getClaimsCustom(claims, tokenField, tokenAttributes)
	res["exp"] = jwt.NewNumericDate(refreshExpireTime)
	// overwrite the "access-token" set by getClaimsCustom(), so that the refresh token
	// can't be used as an access token
	res["tokenType"] = "refresh-token"
	return res
}

func getClaimsCustom(claims Claims, tokenField []string, tokenAttributes []*JwtItem) jwt.MapClaims {
	res := make(jwt.MapClaims)

	userValue := reflect.ValueOf(claims.User).Elem()

	// Always include standard JWT registered claims
	res["iss"] = claims.RegisteredClaims.Issuer
	res["sub"] = claims.RegisteredClaims.Subject
	res["aud"] = claims.RegisteredClaims.Audience
	res["exp"] = claims.RegisteredClaims.ExpiresAt
	res["nbf"] = claims.RegisteredClaims.NotBefore
	res["iat"] = claims.RegisteredClaims.IssuedAt
	res["jti"] = claims.RegisteredClaims.ID

	// Always include tokenType (essential metadata)
	res["tokenType"] = claims.TokenType

	if claims.AuthTime != nil {
		res["auth_time"] = claims.AuthTime
	}
	if claims.AtHash != "" {
		res["at_hash"] = claims.AtHash
	}
	if claims.CHash != "" {
		res["c_hash"] = claims.CHash
	}
	if claims.Sid != "" {
		res["sid"] = claims.Sid
	}

	// Always include azp if present (authorized party)
	if claims.Azp != "" {
		res["azp"] = claims.Azp
	}
	if claims.Act != nil {
		res["act"] = claims.Act
	}
	if claims.Cnf != nil {
		res["cnf"] = claims.Cnf
	}
	if len(claims.AuthorizationDetails) != 0 {
		res["authorization_details"] = claims.AuthorizationDetails
	}

	// a refreshed ID token has no nonce, and OIDC clients reject an empty "nonce"
	if claims.Nonce != "" {
		res["nonce"] = claims.Nonce
	}
	res["scope"] = claims.Scope

	// Create a map for quick lookup of selected token fields
	selectedFields := make(map[string]bool)
	for _, field := range tokenField {
		selectedFields[field] = true
	}

	// Only include signinMethod and provider if they are explicitly selected in tokenFields
	if selectedFields["signinMethod"] {
		res["signinMethod"] = claims.SigninMethod
	}
	if selectedFields["provider"] {
		res["provider"] = claims.Provider
	}

	for _, field := range tokenField {
		if strings.HasPrefix(field, "Properties.") {
			/*
				Use selected properties fields as custom claims.
				Converts `Properties.my_field` to custom claim with name `my_field`.
			*/
			parts := strings.Split(field, ".")
			if len(parts) != 2 || parts[0] != "Properties" { // Either too many segments, or not properly scoped to `Properties`, so skip.
				continue
			}
			base, fieldName := parts[0], parts[1]
			mField := userValue.FieldByName(base)
			if !mField.IsValid() { // Can't find `Properties` field, so skip.
				continue
			}
			finalField := mField.MapIndex(reflect.ValueOf(fieldName))
			if finalField.IsValid() { // // Provided field within `Properties` exists, add claim.
				res[fieldName] = finalField.Interface()
			}

		} else if field == "permissionNames" {
			permissionNames := []string{}
			for _, val := range claims.User.Permissions {
				permissionNames = append(permissionNames, val.Name)
			}
			res[util.SnakeToCamel(util.CamelToSnakeCase(field))] = permissionNames
		} else { // Use selected user field as claims.
			userField := userValue.FieldByName(field)
			if userField.IsValid() {
				newfield := util.SnakeToCamel(util.CamelToSnakeCase(field))
				res[newfield] = userField.Interface()
			}
		}
	}

	for name, value := range getTokenAttributeClaims(claims.User, tokenAttributes) {
		res[name] = value
	}

	// how and when the user authenticated comes from the sign-in, no configured claim replaces it
	delete(res, "auth_time")
	delete(res, "amr")
	if claims.AuthTime != nil {
		res["auth_time"] = claims.AuthTime
	}
	if len(claims.Amr) != 0 {
		res["amr"] = claims.Amr
	}

	return res
}

func getTokenAttributeClaims(user *User, tokenAttributes []*JwtItem) map[string]interface{} {
	res := map[string]interface{}{}
	for _, item := range tokenAttributes {
		var value interface{}

		// If Category is "Existing Field", get the actual field value from the user
		if item.Category == "Existing Field" {
			fieldValue, found := getUserFieldValue(user, item.Value)
			if !found {
				continue
			}
			value = fieldValue
		} else {
			// Default behavior: use replaceAttributeValue for "Static Value" or empty category
			valueList := replaceAttributeValue(user, item.Value)
			if len(valueList) == 0 {
				continue
			}

			if item.Type == "String" {
				value = valueList[0]
			} else {
				value = valueList
			}
		}

		res[item.Name] = value
	}

	return res
}

func clearUserSecrets(user *User) {
	user.Password = ""
	user.PasswordSalt = ""
	user.Hash = ""
	user.PreHash = ""
	user.TotpSecret = ""
	user.RecoveryCodes = nil
	user.FaceIds = nil

	if user.ManagedAccounts != nil {
		managedAccounts := make([]ManagedAccount, len(user.ManagedAccounts))
		for i, account := range user.ManagedAccounts {
			account.Password = ""
			managedAccounts[i] = account
		}
		user.ManagedAccounts = managedAccounts
	}

	if user.MfaAccounts != nil {
		mfaAccounts := make([]MfaAccount, len(user.MfaAccounts))
		for i, account := range user.MfaAccounts {
			account.SecretKey = ""
			mfaAccounts[i] = account
		}
		user.MfaAccounts = mfaAccounts
	}
}

func refineUser(user *User) *User {
	clearUserSecrets(user)

	if user.Address == nil {
		user.Address = []string{}
	}
	if user.Properties == nil {
		user.Properties = map[string]string{}
	}
	if user.Roles == nil {
		user.Roles = []*Role{}
	}
	if user.Permissions == nil {
		user.Permissions = []*Permission{}
	}
	if user.Groups == nil {
		user.Groups = []string{}
	}

	return user
}

// getTokenUser shapes the claims from a copy, so that refineUser() does not clear the
// password of the user object the caller keeps using
func getTokenUser(application *Application, user *User) (*User, error) {
	userCopy := *user
	groups, err := userCopy.GetGroupsForToken(application)
	if err != nil {
		return nil, err
	}
	userCopy.Groups = groups
	return refineUser(&userCopy), nil
}

// jwtTokenOptions carries what the ID token has to say about the authorization request
type jwtTokenOptions struct {
	// AuthTime is when the user last entered credentials, 0 if unknown
	AuthTime int64
	// Amr is the RFC 8176 methods the user authenticated with at AuthTime, empty if unknown
	Amr []string
	// Code is the authorization code returned together with the ID token, for its c_hash
	Code string
	// WithAtHash adds the at_hash of the access token issued together with the ID token
	WithAtHash bool
	// RefreshScope is the scope of the grant when a refresh asks for a narrower access token
	RefreshScope string
	// SessionId is the Beego session id the tokens are minted under, its hash is the "sid" of the ID token
	SessionId string
	// Actor is the RFC 8693 "act" claim of the access and refresh tokens
	Actor *ActClaim
	// DPoPJkt is the thumbprint of the DPoP key the access token is bound to, its RFC 9449 "cnf" claim
	DPoPJkt string
	// AuthorizationDetails is the RFC 9396 claim of the access token, what the user approved
	AuthorizationDetails json.RawMessage
	// ExpiresIn shortens the lifetime of the access token to this many seconds, 0 for the lifetime of the application
	ExpiresIn int
}

// getNumericDateUnix returns the Unix time of a claim, 0 if it is absent
func getNumericDateUnix(date *jwt.NumericDate) int64 {
	if date == nil {
		return 0
	}
	return date.Unix()
}

// getOidcHash returns the left-most half of the hash of value, base64url encoded, using the hash
// algorithm of the JWS signing algorithm, as required for at_hash and c_hash
func getOidcHash(value string, method jwt.SigningMethod) string {
	var h hash.Hash
	switch method.Alg() {
	case "RS384", "ES384", "PS384", "HS384":
		h = sha512.New384()
	case "RS512", "ES512", "PS512", "HS512":
		h = sha512.New()
	case gm.Alg:
		h = sm3.New()
	default:
		if IsPqcAlgorithm(method.Alg()) {
			h = getPqcOidcHash(method.Alg())
			break
		}
		h = sha256.New()
	}
	h.Write([]byte(value))
	sum := h.Sum(nil)
	return base64.RawURLEncoding.EncodeToString(sum[:len(sum)/2])
}

func generateJwtToken(application *Application, user *User, provider string, signinMethod string, nonce string, scope string, resource string, host string) (string, string, string, string, error) {
	return generateJwtTokenWithOptions(application, user, provider, signinMethod, nonce, scope, resource, host, jwtTokenOptions{})
}

func generateJwtTokenWithOptions(application *Application, user *User, provider string, signinMethod string, nonce string, scope string, resource string, host string, options jwtTokenOptions) (string, string, string, string, error) {
	nowTime := time.Now()
	expireTime := nowTime.Add(time.Duration(application.ExpireInHours * float64(time.Hour)))
	refreshExpireTime := nowTime.Add(time.Duration(application.RefreshExpireInHours * float64(time.Hour)))
	if application.RefreshExpireInHours == 0 {
		refreshExpireTime = expireTime
	}
	if options.ExpiresIn > 0 && nowTime.Add(time.Duration(options.ExpiresIn)*time.Second).Before(expireTime) {
		expireTime = nowTime.Add(time.Duration(options.ExpiresIn) * time.Second)
		refreshExpireTime = expireTime
	}

	user, err := getTokenUser(application, user)
	if err != nil {
		return "", "", "", "", err
	}

	issuer, err := GetOidcIssuerByApplication(host, application)
	if err != nil {
		return "", "", "", "", err
	}

	name := util.GenerateId()
	jti := util.GetId(application.Owner, name)

	claims := Claims{
		User:      user,
		TokenType: "access-token",
		Nonce:     nonce,
		// FIXME: A workaround for custom claim by reusing `tag` in user info
		Tag:          user.Tag,
		Scope:        scope,
		Azp:          application.ClientId,
		Provider:     provider,
		SigninMethod: signinMethod,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Subject:   user.Id,
			Audience:  []string{application.ClientId},
			ExpiresAt: jwt.NewNumericDate(expireTime),
			NotBefore: jwt.NewNumericDate(nowTime),
			IssuedAt:  jwt.NewNumericDate(nowTime),
			ID:        jti,
		},
	}

	if options.AuthTime > 0 {
		claims.AuthTime = jwt.NewNumericDate(time.Unix(options.AuthTime, 0))
	}
	claims.Amr = options.Amr

	// a URL client_id is kept as it is, the client checks it
	if application.IsShared && !IsClientIdMetadataUrl(application.ClientId) {
		claims.Audience = []string{application.ClientId + "-org-" + user.Owner}
	}

	// the ID token is its own JWT so that it can't be replayed as the access token (RFC 8725 3.12),
	// and its audience stays the client even when an RFC 8707 resource retargets the access token
	idClaims := claims
	idClaims.TokenType = "id-token"
	idClaims.ID = util.GetId(application.Owner, util.GenerateId())
	if options.SessionId != "" {
		idClaims.Sid = GetSessionIdHash(options.SessionId)
	}

	// RFC 8707: Use resource as audience when provided
	if resource != "" {
		claims.Audience = []string{resource}
	}

	// RFC 8693: only the access token and the refresh token say who acts for the user, the ID token is about the user
	claims.Act = options.Actor
	claims.AuthorizationDetails = options.AuthorizationDetails

	// RFC 6749 section 6: the refresh token keeps the scope of the grant
	refreshClaims := claims
	refreshClaims.TokenType = "refresh-token"
	refreshClaims.ExpiresAt = jwt.NewNumericDate(refreshExpireTime)
	if options.RefreshScope != "" {
		refreshClaims.Scope = options.RefreshScope
	}

	if options.DPoPJkt != "" {
		claims.Cnf = &DPoPConfirmation{JKT: options.DPoPJkt}
	}

	var token *jwt.Token
	var refreshToken *jwt.Token
	// the ID token is created once the access token is signed, its at_hash depends on it
	var newIdToken func() *jwt.Token

	if application.TokenFormat == "" {
		application.TokenFormat = "JWT"
	}

	signingApplication := getSigningApplication(application, user.Owner)
	jwtMethod := getAppTokenSigningMethod(application, signingApplication)

	// the JWT token length in "JWT-Empty" mode will be very short, as User object only has two properties: owner and name
	if application.TokenFormat == "JWT" {
		token = jwt.NewWithClaims(jwtMethod, getClaimsWithoutThirdIdp(claims))
		newIdToken = func() *jwt.Token { return jwt.NewWithClaims(jwtMethod, getClaimsWithoutThirdIdp(idClaims)) }
		refreshToken = jwt.NewWithClaims(jwtMethod, getClaimsWithoutThirdIdp(refreshClaims))
	} else if application.TokenFormat == "JWT-Empty" {
		token = jwt.NewWithClaims(jwtMethod, getShortClaims(claims))
		newIdToken = func() *jwt.Token { return jwt.NewWithClaims(jwtMethod, getShortClaims(idClaims)) }
		refreshToken = jwt.NewWithClaims(jwtMethod, getShortClaims(refreshClaims))
	} else if application.TokenFormat == "JWT-Custom" {
		token = jwt.NewWithClaims(jwtMethod, getClaimsCustom(claims, application.TokenFields, application.TokenAttributes))
		newIdToken = func() *jwt.Token {
			return jwt.NewWithClaims(jwtMethod, getClaimsCustom(idClaims, application.TokenFields, application.TokenAttributes))
		}
		refreshToken = jwt.NewWithClaims(jwtMethod, getRefreshClaimsCustom(refreshClaims, application.TokenFields, application.TokenAttributes, refreshExpireTime))
	} else if application.TokenFormat == "JWT-Standard" {
		token = jwt.NewWithClaims(jwtMethod, getStandardClaims(claims))
		newIdToken = func() *jwt.Token { return jwt.NewWithClaims(jwtMethod, getStandardClaims(idClaims)) }
		refreshToken = jwt.NewWithClaims(jwtMethod, getStandardClaims(refreshClaims))
	} else {
		return "", "", "", "", fmt.Errorf("unknown application TokenFormat: %s", application.TokenFormat)
	}

	flowClaims, err := getFlowTokenClaims(application, user, scope)
	if err != nil {
		return "", "", "", "", err
	}
	if len(flowClaims) > 0 {
		token.Claims = mergeFlowClaims(token.Claims, flowClaims)
		newIdTokenWithoutFlows := newIdToken
		newIdToken = func() *jwt.Token {
			idToken := newIdTokenWithoutFlows()
			idToken.Claims = mergeFlowClaims(idToken.Claims, flowClaims)
			return idToken
		}
	}

	cert, err := GetCertByApplication(signingApplication)
	if err != nil {
		return "", "", "", "", err
	}

	if cert == nil {
		if signingApplication.Cert == "" {
			return "", "", "", "", fmt.Errorf("The cert field of the application \"%s\" should not be empty", application.GetId())
		} else {
			return "", "", "", "", fmt.Errorf("The cert \"%s\" does not exist", signingApplication.Cert)
		}
	}

	var (
		tokenString        string
		refreshTokenString string
		idTokenString      string
		key                interface{}
	)

	key, err = getAppTokenSigningKey(jwtMethod, application, cert)
	if err != nil {
		return "", "", "", "", err
	}

	setAppTokenKeyId(token, cert)
	tokenString, err = signJwtToken(token, key)
	if err != nil {
		return "", "", "", "", err
	}
	refreshTokenString, err = signJwtToken(refreshToken, key)
	if err != nil {
		return "", "", "", "", err
	}

	if options.Code != "" {
		idClaims.CHash = getOidcHash(options.Code, jwtMethod)
	}
	if options.WithAtHash {
		idClaims.AtHash = getOidcHash(tokenString, jwtMethod)
	}
	idToken := newIdToken()
	setAppTokenKeyId(idToken, cert)
	idTokenString, err = signJwtToken(idToken, key)

	return tokenString, refreshTokenString, idTokenString, name, err
}

func GetJwtSigningMethod(application *Application) jwt.SigningMethod {
	switch application.TokenSigningMethod {
	case "RS512":
		return jwt.SigningMethodRS512
	case "ES256":
		return jwt.SigningMethodES256
	case "ES384":
		return jwt.SigningMethodES384
	case "ES512":
		return jwt.SigningMethodES512
	case gm.Alg:
		return gm.SigningMethodSm2
	}
	if method, ok := pqcSigningMethods[application.TokenSigningMethod]; ok {
		return method
	}
	return jwt.SigningMethodRS256
}

func ParseJwtTokenWithoutValidation(token string) (*jwt.Token, error) {
	t, _, err := jwt.NewParser().ParseUnverified(token, &Claims{})
	if err != nil {
		return nil, err
	}

	return t, nil
}

func ParseJwtToken(token string, cert *Cert) (*Claims, error) {
	t, err := jwt.ParseWithClaims(token, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		var (
			certificate interface{}
			err         error
		)

		if cert.Certificate == "" {
			return nil, fmt.Errorf("the certificate field should not be empty for the cert: %v", cert)
		}

		kid, _ := token.Header["kid"].(string)
		publicKey := cert.getCertificateByKeyId(kid)
		certificate, err = getJwtVerifyKey(token, publicKey)
		if err != nil {
			return nil, err
		}

		return certificate, nil
	})

	if t != nil {
		if claims, ok := t.Claims.(*Claims); ok && t.Valid {
			// the embedded *User is nil when the token carries no user claims,
			// e.g. the JWT-Custom format with no tokenFields selected
			if claims.User == nil {
				claims.User = &User{}
			}
			return claims, nil
		}
	}

	return nil, err
}

func ParseJwtTokenByApplication(token string, application *Application) (*Claims, error) {
	cert, err := getCertByApplicationOfToken(application, token)
	if err != nil {
		return nil, err
	}

	return parseJwtTokenOfApplication(token, application, cert)
}

// parseJwtTokenOfApplication verifies a token an application uses itself, with its client secret when it is signed with HMAC
func parseJwtTokenOfApplication(token string, application *Application, cert *Cert) (*Claims, error) {
	if !isHmacJwtToken(token) {
		return ParseJwtToken(token, cert)
	}

	t, err := parseHmacJwtToken(token, application, &Claims{})
	if err != nil {
		return nil, err
	}
	claims := t.Claims.(*Claims)
	if claims.User == nil {
		claims.User = &User{}
	}
	return claims, nil
}

// ParseJwtSigningKey parses the private key of a cert for the signing method of a token
func ParseJwtSigningKey(method jwt.SigningMethod, cert *Cert) (interface{}, error) {
	privateKey := cert.PrivateKey
	switch method.(type) {
	case *jwt.SigningMethodECDSA:
		return jwt.ParseECPrivateKeyFromPEM([]byte(privateKey))
	case *jwt.SigningMethodEd25519:
		return jwt.ParseEdPrivateKeyFromPEM([]byte(privateKey))
	case *jwt.SigningMethodRSA, *jwt.SigningMethodRSAPSS:
		return jwt.ParseRSAPrivateKeyFromPEM([]byte(privateKey))
	case *signingMethodPqc:
		key, err := ParsePqcPrivateKey(privateKey)
		if err != nil {
			return nil, err
		}
		if key.Alg != method.Alg() {
			return nil, fmt.Errorf("the cert has a %s key, not %s", key.Alg, method.Alg())
		}
		return key, nil
	}
	return nil, fmt.Errorf("unexpected signing method: %s", method.Alg())
}

// ParseJwtVerifyKey parses the certificate of a cert for the signing method of a token being verified
func ParseJwtVerifyKey(token *jwt.Token, certificate string) (interface{}, error) {
	switch token.Method.(type) {
	case *jwt.SigningMethodRSA, *jwt.SigningMethodRSAPSS:
		return jwt.ParseRSAPublicKeyFromPEM([]byte(certificate))
	case *jwt.SigningMethodECDSA:
		return jwt.ParseECPublicKeyFromPEM([]byte(certificate))
	case *jwt.SigningMethodEd25519:
		return parseEdPublicKeyFromPem(certificate)
	case *signingMethodPqc:
		return ParsePqcPublicKey(certificate)
	}
	return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
}

// parseEdPublicKeyFromPem takes the Ed25519 public key from a certificate, or from a PEM public key
func parseEdPublicKeyFromPem(certificate string) (interface{}, error) {
	block, _ := pem.Decode([]byte(certificate))
	if block == nil || block.Type != "CERTIFICATE" {
		return jwt.ParseEdPublicKeyFromPEM([]byte(certificate))
	}

	parsedCertificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, err
	}
	publicKey, ok := parsedCertificate.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("the certificate has no Ed25519 public key")
	}
	return publicKey, nil
}

// mergeFlowClaims adds the claims of the pre-token flows to the claims of a token, the claims Casdoor sets win
func mergeFlowClaims(claims jwt.Claims, extra map[string]interface{}) jwt.Claims {
	data, err := json.Marshal(claims)
	if err != nil {
		return claims
	}
	res := jwt.MapClaims{}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err = decoder.Decode(&res); err != nil {
		return claims
	}
	for key, value := range extra {
		if _, ok := res[key]; !ok {
			res[key] = value
		}
	}
	return res
}
