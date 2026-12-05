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
	"context"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/casdoor/casdoor/idp"
	"github.com/casdoor/casdoor/proxy"
	"github.com/casdoor/casdoor/util"
	"golang.org/x/oauth2"
)

// VaultTokenType is the requested_token_type with which an agent exchanges the user's Casdoor token for the user's
// access token at a connected third-party provider, such as GitHub or Google
const VaultTokenType = "urn:casdoor:params:oauth:token-type:federated-access-token"

// VaultCredential is a user's token at a third-party provider, kept by Casdoor so that the applications and agents
// the user allows can call the provider's API for the user without ever seeing the refresh token
type VaultCredential struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	User        string `xorm:"varchar(100) notnull pk" json:"user"`
	Provider    string `xorm:"varchar(100) notnull pk" json:"provider"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`
	UpdatedTime string `xorm:"varchar(100)" json:"updatedTime"`

	ProviderType string `xorm:"varchar(100)" json:"providerType"`
	AccessToken  string `xorm:"mediumtext" json:"accessToken"`
	RefreshToken string `xorm:"mediumtext" json:"refreshToken"`
	TokenType    string `xorm:"varchar(100)" json:"tokenType"`
	ExpireTime   string `xorm:"varchar(100)" json:"expireTime"`
	Scope        string `xorm:"varchar(1000)" json:"scope"`

	// the applications (agents) that the user lets use the credential
	Applications []string `xorm:"mediumtext" json:"applications"`
	LastUsedTime string   `xorm:"varchar(100)" json:"lastUsedTime"`
	LastUsedBy   string   `xorm:"varchar(100)" json:"lastUsedBy"`

	HasRefreshToken bool `xorm:"-" json:"hasRefreshToken"`
}

func GetMaskedVaultCredential(credential *VaultCredential) *VaultCredential {
	if credential == nil {
		return nil
	}
	res := *credential
	res.HasRefreshToken = res.RefreshToken != ""
	res.AccessToken = ""
	res.RefreshToken = ""
	return &res
}

func GetVaultCredentials(owner string, user string) ([]*VaultCredential, error) {
	credentials := []*VaultCredential{}
	err := ormer.Engine.Where("owner = ? and user = ?", owner, user).Asc("created_time").Find(&credentials)
	if err != nil {
		return nil, err
	}
	for i, credential := range credentials {
		credentials[i] = GetMaskedVaultCredential(credential)
	}
	return credentials, nil
}

func getVaultCredential(owner string, user string, provider string) (*VaultCredential, error) {
	credential := VaultCredential{Owner: owner, User: user, Provider: provider}
	existed, err := ormer.Engine.Get(&credential)
	if err != nil {
		return nil, err
	}
	if !existed {
		return nil, nil
	}
	return &credential, nil
}

// SaveVaultCredential keeps the tokens that a user got when signing in with or linking a provider whose tokens are kept
// for agents, the applications the user allowed stay allowed
func SaveVaultCredential(user *User, provider *Provider, token *oauth2.Token) error {
	if user == nil || provider == nil || token == nil || !provider.EnableVault || token.AccessToken == "" {
		return nil
	}

	credential, err := getVaultCredential(user.Owner, user.Name, provider.Name)
	if err != nil {
		return err
	}

	now := util.GetCurrentTime()
	isNew := credential == nil
	if isNew {
		credential = &VaultCredential{Owner: user.Owner, User: user.Name, Provider: provider.Name, CreatedTime: now, Applications: []string{}}
	}

	credential.UpdatedTime = now
	credential.ProviderType = provider.Type
	credential.AccessToken = token.AccessToken
	if token.RefreshToken != "" {
		credential.RefreshToken = token.RefreshToken
	}
	credential.TokenType = token.TokenType
	credential.ExpireTime = ""
	if !token.Expiry.IsZero() {
		credential.ExpireTime = token.Expiry.UTC().Format(time.RFC3339)
	}
	if scope, ok := token.Extra("scope").(string); ok && scope != "" {
		credential.Scope = scope
	}

	if isNew {
		_, err = ormer.Engine.Insert(credential)
	} else {
		_, err = ormer.Engine.ID([]interface{}{credential.Owner, credential.User, credential.Provider}).AllCols().Update(credential)
	}
	return err
}

// SetVaultCredentialApplication lets an application use a user's credential, or stops it
func SetVaultCredentialApplication(owner string, user string, provider string, application string, isAllowed bool) (bool, error) {
	credential, err := getVaultCredential(owner, user, provider)
	if err != nil {
		return false, err
	}
	if credential == nil {
		return false, fmt.Errorf("the account of the provider: %s is not connected", provider)
	}

	applications := []string{}
	for _, name := range credential.Applications {
		if name != application {
			applications = append(applications, name)
		}
	}
	if isAllowed {
		applications = append(applications, application)
	}
	credential.Applications = applications
	credential.UpdatedTime = util.GetCurrentTime()

	affected, err := ormer.Engine.ID([]interface{}{owner, user, provider}).Cols("applications", "updated_time").Update(credential)
	return affected != 0, err
}

func DeleteVaultCredential(owner string, user string, provider string) (bool, error) {
	affected, err := ormer.Engine.ID([]interface{}{owner, user, provider}).Delete(&VaultCredential{})
	return affected != 0, err
}

func DeleteVaultCredentialsByUser(owner string, user string) error {
	_, err := ormer.Engine.Where("owner = ? and user = ?", owner, user).Delete(&VaultCredential{})
	return err
}

func getVaultProvider(owner string, name string) (*Provider, error) {
	providers, err := GetProviders(owner)
	if err != nil {
		return nil, err
	}
	for _, provider := range providers {
		if provider.Name == name {
			return provider, nil
		}
	}
	return nil, nil
}

// GetVaultConnectUrl is the page where the user connects the account of a provider and lets the application use it
func GetVaultConnectUrl(host string, owner string, application string, provider string) string {
	originFrontend, _ := GetOriginFromHost(host)
	return fmt.Sprintf("%s/vault-connect/%s/%s/%s", originFrontend, url.PathEscape(owner), url.PathEscape(application), url.PathEscape(provider))
}

// getVaultOAuthConfig returns the OAuth 2.0 configuration with the token endpoint of a provider, for refreshing tokens
func getVaultOAuthConfig(provider *Provider) (*oauth2.Config, error) {
	if IsCustomOAuthProvider(provider.Type) && provider.CustomTokenUrl != "" {
		return &oauth2.Config{
			ClientID:     provider.ClientId,
			ClientSecret: provider.ClientSecret,
			Endpoint:     oauth2.Endpoint{TokenURL: provider.CustomTokenUrl},
		}, nil
	}

	providerInfo, err := FromProviderToIdpInfo(nil, provider)
	if err != nil {
		return nil, err
	}
	idProvider, err := idp.GetIdProvider(providerInfo, "")
	if err != nil {
		return nil, err
	}

	// the identity providers keep their OAuth 2.0 configuration in a field named Config
	value := reflect.ValueOf(idProvider)
	for value.Kind() == reflect.Ptr || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return nil, fmt.Errorf("the provider type: %s does not support refreshing tokens", provider.Type)
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		field := value.FieldByName("Config")
		if field.IsValid() && field.CanInterface() {
			if config, ok := field.Interface().(*oauth2.Config); ok && config != nil && config.Endpoint.TokenURL != "" {
				res := *config
				return &res, nil
			}
		}
	}
	return nil, fmt.Errorf("the provider type: %s does not support refreshing tokens", provider.Type)
}

func refreshVaultCredential(credential *VaultCredential) error {
	if credential.RefreshToken == "" {
		return fmt.Errorf("the token has expired and there is no refresh token")
	}

	provider, err := getVaultProvider(credential.Owner, credential.Provider)
	if err != nil {
		return err
	}
	if provider == nil {
		return fmt.Errorf("the provider: %s does not exist", credential.Provider)
	}

	config, err := getVaultOAuthConfig(provider)
	if err != nil {
		return err
	}

	client := proxy.DefaultHttpClient
	if provider.EnableProxy {
		client = proxy.ProxyHttpClient
	}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, client)
	token, err := config.TokenSource(ctx, &oauth2.Token{RefreshToken: credential.RefreshToken, Expiry: time.Unix(1, 0)}).Token()
	if err != nil {
		return err
	}

	credential.AccessToken = token.AccessToken
	if token.RefreshToken != "" {
		credential.RefreshToken = token.RefreshToken
	}
	if token.TokenType != "" {
		credential.TokenType = token.TokenType
	}
	credential.ExpireTime = ""
	if !token.Expiry.IsZero() {
		credential.ExpireTime = token.Expiry.UTC().Format(time.RFC3339)
	}
	if scope, ok := token.Extra("scope").(string); ok && scope != "" {
		credential.Scope = scope
	}
	return nil
}

func (credential *VaultCredential) isExpiring() bool {
	if credential.ExpireTime == "" {
		return false
	}
	expireTime, err := time.Parse(time.RFC3339, credential.ExpireTime)
	if err != nil {
		return false
	}
	return time.Now().Add(time.Minute).After(expireTime)
}

// GetVaultAccessToken returns the user's current access token at a provider for an application, which the
// administrator lets use the provider and the user lets use the user's account, refreshing it when it expires
func GetVaultAccessToken(user *User, providerName string, application *Application, host string) (*VaultCredential, *TokenError, error) {
	if providerName == "" {
		return nil, &TokenError{Error: InvalidRequest, ErrorDescription: "connection is required: the name of the provider whose token is requested"}, nil
	}
	if !slices.Contains(application.VaultProviders, providerName) {
		return nil, &TokenError{Error: UnauthorizedClient, ErrorDescription: fmt.Sprintf("the application: %s may not use the accounts of the provider: %s", application.Name, providerName)}, nil
	}

	agent, err := GetAgentByApplication(application.Name)
	if err != nil {
		return nil, nil, err
	}
	if reason := agent.GetInactiveReason(); reason != "" {
		return nil, &TokenError{Error: UnauthorizedClient, ErrorDescription: reason}, nil
	}

	connectUrl := GetVaultConnectUrl(host, user.Owner, application.Name, providerName)
	credential, err := getVaultCredential(user.Owner, user.Name, providerName)
	if err != nil {
		return nil, nil, err
	}
	if credential == nil {
		return nil, &TokenError{Error: ConsentRequired, ErrorDescription: fmt.Sprintf("the user has not connected the account of the provider: %s, ask the user to connect it at: %s", providerName, connectUrl)}, nil
	}
	if !slices.Contains(credential.Applications, application.Name) {
		return nil, &TokenError{Error: ConsentRequired, ErrorDescription: fmt.Sprintf("the user has not let the application: %s use the account of the provider: %s, ask the user to allow it at: %s", application.Name, providerName, connectUrl)}, nil
	}

	columns := []string{"last_used_time", "last_used_by"}
	if credential.isExpiring() {
		err = refreshVaultCredential(credential)
		if err != nil {
			return nil, &TokenError{Error: InvalidGrant, ErrorDescription: fmt.Sprintf("failed to refresh the token of the provider: %s (%s), ask the user to connect the account again at: %s", providerName, err.Error(), connectUrl)}, nil
		}
		credential.UpdatedTime = util.GetCurrentTime()
		columns = append(columns, "access_token", "refresh_token", "token_type", "expire_time", "scope", "updated_time")
	}

	credential.LastUsedTime = util.GetCurrentTime()
	credential.LastUsedBy = application.Name
	_, err = ormer.Engine.ID([]interface{}{credential.Owner, credential.User, credential.Provider}).Cols(columns...).Update(credential)
	if err != nil {
		return nil, nil, err
	}
	return credential, nil, nil
}

// VaultTokenResponse is the RFC 8693 response that carries the user's access token at the provider
type VaultTokenResponse struct {
	AccessToken     string `json:"access_token"`
	IssuedTokenType string `json:"issued_token_type"`
	TokenType       string `json:"token_type"`
	ExpiresIn       int    `json:"expires_in,omitempty"`
	Scope           string `json:"scope,omitempty"`
}

// GetVaultExchangeToken exchanges a user's Casdoor access token, held by an application or agent, for the user's access
// token at a connected provider (RFC 8693 with requested_token_type VaultTokenType and the provider in "connection")
func GetVaultExchangeToken(application *Application, clientSecret string, subjectToken string, subjectTokenType string, connection string, host string) (interface{}, error) {
	if !application.IsClientSecretValid(clientSecret) {
		return &TokenError{Error: InvalidClient, ErrorDescription: "client_secret is invalid"}, nil
	}
	if subjectToken == "" {
		return &TokenError{Error: InvalidRequest, ErrorDescription: "subject_token is required"}, nil
	}
	if subjectTokenType == "" {
		subjectTokenType = "urn:ietf:params:oauth:token-type:access_token"
	}
	if subjectTokenType != "urn:ietf:params:oauth:token-type:access_token" && subjectTokenType != "urn:ietf:params:oauth:token-type:jwt" {
		return &TokenError{Error: InvalidRequest, ErrorDescription: fmt.Sprintf("unsupported subject_token_type: %s, use an access token of the user", subjectTokenType)}, nil
	}

	user, _, tokenError, err := getSubjectTokenUser(application, subjectToken, subjectTokenType, true)
	if err != nil || tokenError != nil {
		return tokenError, err
	}

	credential, tokenError, err := GetVaultAccessToken(user, strings.TrimSpace(connection), application, host)
	if err != nil || tokenError != nil {
		return tokenError, err
	}

	res := &VaultTokenResponse{
		AccessToken:     credential.AccessToken,
		IssuedTokenType: "urn:ietf:params:oauth:token-type:access_token",
		TokenType:       "Bearer",
		Scope:           credential.Scope,
	}
	if credential.ExpireTime != "" {
		if expireTime, err := time.Parse(time.RFC3339, credential.ExpireTime); err == nil {
			res.ExpiresIn = max(0, int(time.Until(expireTime).Seconds()))
		}
	}
	return res, nil
}
