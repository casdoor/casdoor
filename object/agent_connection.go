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
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/casdoor/casdoor/util"
)

const (
	AgentConnectionKindAgent    = "Agent"
	AgentConnectionKindAiClient = "AI client"
	AgentConnectionKindMcp      = "MCP"
	AgentConnectionKindApp      = "Application"
)

// AgentConnection is a user's grant to an application that acts for the user: an agent, an AI client that registered
// itself (Claude, ChatGPT, VS Code, Cursor), or any client whose tokens are used at an MCP server or carry an actor
type AgentConnection struct {
	Organization   string `json:"organization"`
	User           string `json:"user"`
	UserName       string `json:"userName"`
	Application    string `json:"application"`
	AppDisplayName string `json:"appDisplayName"`
	AppLogo        string `json:"appLogo"`
	ClientId       string `json:"clientId"`
	Kind           string `json:"kind"`

	Agent       string `json:"agent"`
	AgentStatus string `json:"agentStatus"`

	Scopes         []string `json:"scopes"`
	Resources      []string `json:"resources"`
	Actors         []string `json:"actors"`
	VaultProviders []string `json:"vaultProviders"`

	ActiveTokens  int    `json:"activeTokens"`
	FirstTime     string `json:"firstTime"`
	LastTime      string `json:"lastTime"`
	ToolCalls     int64  `json:"toolCalls"`
	LastToolCall  string `json:"lastToolCall"`
	ApprovalCount int    `json:"approvalCount"`
}

type agentConnectionToken struct {
	CreatedTime      string
	Application      string
	User             string
	ExpiresIn        int
	Scope            string
	Resource         string
	Actor            string
	RefreshTokenHash string
}

func isAiResource(resource string) bool {
	return strings.Contains(resource, "/api/server/") || strings.Contains(resource, "/api/mcp")
}

// isConnectionTokenActive tells whether the client can still use the grant: with its access token, or by refreshing
func isConnectionTokenActive(token *agentConnectionToken, application *Application, now time.Time) bool {
	createdTime, err := time.Parse(time.RFC3339, token.CreatedTime)
	if err != nil {
		return false
	}
	if now.Before(createdTime.Add(time.Duration(token.ExpiresIn) * time.Second)) {
		return true
	}
	if token.RefreshTokenHash == "" || application == nil {
		return false
	}
	return now.Before(createdTime.Add(time.Duration(application.RefreshExpireInHours * float64(time.Hour))))
}

// a workload exchanging its own token (federated credentials, JWT bearer) gets a token of the application itself, named
// by the application, not a user's grant
var appOwnTokenGrantTypes = []interface{}{"urn:ietf:params:oauth:grant-type:token-exchange", "urn:ietf:params:oauth:grant-type:jwt-bearer"}

func getAppOwnTokenFilter() string {
	return fmt.Sprintf("not (%s = application and grant_type in (?, ?))", quoteColumn("user"))
}

// GetAgentConnections lists the grants of the users of an organization, or of one user, to the applications acting for
// them. With all set, it lists every application the users granted, not only the ones acting for them.
func GetAgentConnections(organization string, user string, all bool) ([]*AgentConnection, error) {
	tokens := []*agentConnectionToken{}
	session := ormer.Engine.Table(&Token{}).Cols("created_time", "application", quoteColumn("user"), "expires_in", "scope", "resource", "actor", "refresh_token_hash").
		Where("organization = ? and expires_in > 0 and (grant_type is null or grant_type <> ?)", organization, "client_credentials").
		And(getAppOwnTokenFilter(), appOwnTokenGrantTypes...)
	if user != "" {
		session = session.And(fmt.Sprintf("%s = ?", quoteColumn("user")), user)
	}
	err := session.Find(&tokens)
	if err != nil {
		return nil, err
	}

	applications := map[string]*Application{}
	agents := map[string]*Agent{}
	getApplicationAndAgent := func(name string) (*Application, *Agent, error) {
		if application, ok := applications[name]; ok {
			return application, agents[name], nil
		}
		application, err := getApplication("admin", name)
		if err != nil {
			return nil, nil, err
		}
		agent, err := GetAgentByApplication(name)
		if err != nil {
			return nil, nil, err
		}
		if agent != nil {
			extendAgentStatus([]*Agent{agent})
		}
		applications[name] = application
		agents[name] = agent
		return application, agent, nil
	}

	now := time.Now()
	connections := map[string]*AgentConnection{}
	for _, token := range tokens {
		application, agent, err := getApplicationAndAgent(token.Application)
		if err != nil {
			return nil, err
		}
		if application == nil || application.Name == "app-built-in" || !isConnectionTokenActive(token, application, now) {
			continue
		}

		kind := AgentConnectionKindApp
		switch {
		case agent != nil:
			kind = AgentConnectionKindAgent
		case slices.Contains(application.Tags, "dcr") || slices.Contains(application.Tags, "cimd"):
			kind = AgentConnectionKindAiClient
		case isAiResource(token.Resource) || token.Actor != "":
			kind = AgentConnectionKindMcp
		}

		key := token.User + "\n" + token.Application
		connection, ok := connections[key]
		if !ok {
			connection = &AgentConnection{
				Organization:   organization,
				User:           util.GetId(organization, token.User),
				UserName:       token.User,
				Application:    application.Name,
				AppDisplayName: application.DisplayName,
				AppLogo:        application.Logo,
				ClientId:       application.ClientId,
				Kind:           kind,
				Scopes:         []string{},
				Resources:      []string{},
				Actors:         []string{},
				VaultProviders: []string{},
				FirstTime:      token.CreatedTime,
				LastTime:       token.CreatedTime,
			}
			if agent != nil {
				connection.Agent = agent.GetId()
				connection.AgentStatus = agent.Status
			}
			connections[key] = connection
		} else if kind != AgentConnectionKindApp && connection.Kind == AgentConnectionKindApp {
			connection.Kind = kind
		}

		connection.ActiveTokens++
		if token.CreatedTime < connection.FirstTime {
			connection.FirstTime = token.CreatedTime
		}
		if token.CreatedTime > connection.LastTime {
			connection.LastTime = token.CreatedTime
		}
		for _, scope := range strings.Fields(token.Scope) {
			if !slices.Contains(connection.Scopes, scope) {
				connection.Scopes = append(connection.Scopes, scope)
			}
		}
		if token.Resource != "" && !slices.Contains(connection.Resources, token.Resource) {
			connection.Resources = append(connection.Resources, token.Resource)
		}
		if actor := (&Token{Actor: token.Actor}).GetActor(); actor != nil {
			name := actor.Agent
			if name == "" {
				name = actor.Sub
			}
			if !slices.Contains(connection.Actors, name) {
				connection.Actors = append(connection.Actors, name)
			}
		}
	}

	res := []*AgentConnection{}
	for _, connection := range connections {
		if all || connection.Kind != AgentConnectionKindApp {
			res = append(res, connection)
		}
	}
	if len(res) == 0 {
		return res, nil
	}

	err = extendAgentConnectionUsage(organization, user, res)
	if err != nil {
		return nil, err
	}

	sort.Slice(res, func(i, j int) bool {
		return res[i].LastTime > res[j].LastTime
	})
	return res, nil
}

// extendAgentConnectionUsage adds the tool calls made through the MCP gateway, the connected accounts the user lets
// the applications use and the actions the user approved
func extendAgentConnectionUsage(organization string, user string, connections []*AgentConnection) error {
	type toolCallCount struct {
		UserName    string
		Application string
		Count       int64
		LastTime    string
	}
	counts := []*toolCallCount{}
	session := ormer.Engine.Table(&McpRecord{}).Select("user_name, application, count(*) as count, max(created_time) as last_time").
		Where("user_name like ?", organization+"/%")
	if user != "" {
		session = session.And("user_name = ?", util.GetId(organization, user))
	}
	err := session.GroupBy("user_name, application").Find(&counts)
	if err != nil {
		return err
	}
	countMap := map[string]*toolCallCount{}
	for _, count := range counts {
		countMap[count.UserName+"\n"+count.Application] = count
	}

	credentials := []*VaultCredential{}
	session = ormer.Engine.Cols("owner", quoteColumn("user"), "provider", "applications").Where("owner = ?", organization)
	if user != "" {
		session = session.And(fmt.Sprintf("%s = ?", quoteColumn("user")), user)
	}
	err = session.Find(&credentials)
	if err != nil {
		return err
	}

	requests := []*CibaRequest{}
	session = ormer.Engine.Cols("user_id", "application", "status").Where("owner = ? and status = ?", organization, CibaStatusClaimed)
	if user != "" {
		session = session.And("user_id = ?", util.GetId(organization, user))
	}
	err = session.Find(&requests)
	if err != nil {
		return err
	}

	for _, connection := range connections {
		if count, ok := countMap[connection.User+"\n"+connection.Application]; ok {
			connection.ToolCalls = count.Count
			connection.LastToolCall = count.LastTime
		}
		for _, credential := range credentials {
			if credential.User == connection.UserName && slices.Contains(credential.Applications, connection.Application) {
				connection.VaultProviders = append(connection.VaultProviders, credential.Provider)
			}
		}
		for _, request := range requests {
			if request.UserId == connection.User && request.Application == connection.Application {
				connection.ApprovalCount++
			}
		}
	}
	return nil
}

// RevokeAgentConnection ends a user's grant to an application, or the grants of all the users of the organization when
// user is empty: the tokens stop working, the consent and the use of connected accounts are withdrawn, and the systems
// that trust the tokens hear about it through SSF
func RevokeAgentConnection(organization string, user string, applicationName string) (int, error) {
	application, err := getApplication("admin", applicationName)
	if err != nil {
		return 0, err
	}
	if application == nil {
		return 0, fmt.Errorf("the application: %s does not exist", applicationName)
	}

	userNames := []string{}
	if user != "" {
		userNames = append(userNames, user)
	} else {
		session := ormer.Engine.Table(&Token{}).Distinct(quoteColumn("user")).Where("organization = ? and application = ? and expires_in > 0 and (grant_type is null or grant_type <> ?)", organization, applicationName, "client_credentials").
			And(getAppOwnTokenFilter(), appOwnTokenGrantTypes...)
		err = session.Find(&userNames)
		if err != nil {
			return 0, err
		}
	}

	for _, userName := range userNames {
		_, err = ExpireTokenByUserAndApplication(organization, userName, applicationName)
		if err != nil {
			return 0, err
		}

		userObj, err := getUser(organization, userName)
		if err != nil {
			return 0, err
		}
		if userObj == nil {
			continue
		}

		consents := []ConsentRecord{}
		for _, record := range userObj.ApplicationScopes {
			if record.Application != application.GetId() {
				consents = append(consents, record)
			}
		}
		if len(consents) != len(userObj.ApplicationScopes) {
			userObj.ApplicationScopes = consents
			_, err = updateUser(userObj.GetId(), userObj, []string{"application_scopes"})
			if err != nil {
				return 0, err
			}
		}

		credentials := []*VaultCredential{}
		err = ormer.Engine.Where(fmt.Sprintf("owner = ? and %s = ?", quoteColumn("user")), organization, userName).Find(&credentials)
		if err != nil {
			return 0, err
		}
		for _, credential := range credentials {
			if slices.Contains(credential.Applications, applicationName) {
				_, err = SetVaultCredentialApplication(organization, userName, credential.Provider, applicationName, false)
				if err != nil {
					return 0, err
				}
			}
		}

		NotifyAgentConnectionRevoked(userObj, application)
	}
	return len(userNames), nil
}

// NotifyAgentConnectionRevoked tells the receivers that the application's sessions of the user ended
func NotifyAgentConnectionRevoked(user *User, application *Application) {
	SendSsfEvent(user.Owner, SsfEventSessionRevoked, user, application.ClientId, map[string]interface{}{
		"initiating_entity": "user",
		"reason_user":       map[string]string{"en": fmt.Sprintf("the access of %s was revoked", application.Name)},
	})
}
