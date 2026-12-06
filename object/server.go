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
	"strings"

	"github.com/casdoor/casdoor/edition"
	"github.com/casdoor/casdoor/mcp"
	"github.com/casdoor/casdoor/util"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xorm-io/core"
)

type Tool struct {
	mcpsdk.Tool
	IsAllowed       bool `json:"isAllowed"`
	RequireApproval bool `json:"requireApproval"`
	// ReadsUntrustedContent marks a tool that returns content others wrote: web pages, emails, issues, shared files
	ReadsUntrustedContent bool `json:"readsUntrustedContent"`
	// IsHighRisk marks a tool that sends data out or changes things: sending mail, writing, deleting, paying
	IsHighRisk bool `json:"isHighRisk"`
	// Scopes are the OAuth scopes the caller's token needs for the tool, a token without them gets an
	// "insufficient_scope" challenge so that the MCP client asks the user for more
	Scopes []string `json:"scopes"`

	// DefinitionHash is the hash of the definition an administrator accepted. When the MCP server later describes the
	// tool differently, the new definition waits in ChangedDefinition and the tool is held until it is accepted.
	DefinitionHash    string       `json:"definitionHash"`
	ChangedDefinition *mcpsdk.Tool `json:"changedDefinition,omitempty"`
	ChangedHash       string       `json:"changedHash,omitempty"`
	ChangedTime       string       `json:"changedTime,omitempty"`
	ChangedWarnings   []string     `json:"changedWarnings,omitempty"`
	Warnings          []string     `json:"warnings,omitempty"`
}

type Server struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`
	UpdatedTime string `xorm:"varchar(100)" json:"updatedTime"`
	DisplayName string `xorm:"varchar(100)" json:"displayName"`

	Url         string  `xorm:"varchar(500)" json:"url"`
	Token       string  `xorm:"mediumtext" json:"token"`
	TokenHeader string  `xorm:"varchar(100)" json:"tokenHeader"`
	Application string  `xorm:"varchar(100)" json:"application"`
	Tools       []*Tool `xorm:"mediumtext" json:"tools"`

	// IdentityHeader is the request header that carries the caller's identity token to the upstream MCP server
	IdentityHeader string `xorm:"varchar(100)" json:"identityHeader"`
	// EnableToolPermissions makes every tool call need an "MCP tool" permission of the user and of the agent
	EnableToolPermissions bool `json:"enableToolPermissions"`
	// UntrustedContentPolicy is what happens to a high-risk tool after the agent read untrusted content for the same
	// user: "" allows it, "Block" refuses it and "Approve" asks the user to approve it
	UntrustedContentPolicy string `xorm:"varchar(100)" json:"untrustedContentPolicy"`

	// VaultProvider makes the gateway send the user's token at this provider, kept in the token vault, to the MCP
	// server in VaultHeader ("Authorization: Bearer <token>" when empty), so that the agent never holds it
	VaultProvider string `xorm:"varchar(100)" json:"vaultProvider"`
	VaultHeader   string `xorm:"varchar(100)" json:"vaultHeader"`
	// PinToolDefinitions holds a tool whose name, description or schema changed since an administrator accepted it
	PinToolDefinitions bool `json:"pinToolDefinitions"`
}

// GetVaultHeader is the request header that carries the user's vault token to the upstream MCP server
func (server *Server) GetVaultHeader() string {
	if server.VaultHeader == "" {
		return "Authorization"
	}
	return server.VaultHeader
}

// GetToolScopes lists the scopes that the tools of the server need, for its protected resource metadata
func (server *Server) GetToolScopes() []string {
	res := []string{}
	for _, tool := range server.Tools {
		for _, scope := range tool.Scopes {
			if scope != "" && !slices.Contains(res, scope) {
				res = append(res, scope)
			}
		}
	}
	return res
}

func (server *Server) GetTool(name string) *Tool {
	for _, tool := range server.Tools {
		if tool.Name == name {
			return tool
		}
	}
	return nil
}

// getToolRiskFromAnnotations guesses the risk of a new tool from the hints the MCP server declares: a read-only tool of
// the open world reads content others wrote, a tool that writes to the open world or destroys data is high-risk
func getToolRiskFromAnnotations(tool *mcpsdk.Tool) (bool, bool) {
	annotations := tool.Annotations
	if annotations == nil {
		return false, false
	}
	isOpenWorld := annotations.OpenWorldHint != nil && *annotations.OpenWorldHint
	isDestructive := annotations.DestructiveHint != nil && *annotations.DestructiveHint
	if annotations.ReadOnlyHint {
		return isOpenWorld, false
	}
	return false, isOpenWorld || isDestructive
}

func checkServer(server *Server) error {
	if server.IdentityHeader != "" && server.Application == "" {
		return fmt.Errorf("the identity token is signed with the certificate of the application, please select an application for the MCP server: %s", server.GetId())
	}
	if server.UntrustedContentPolicy != "" && server.UntrustedContentPolicy != UntrustedContentPolicyBlock && server.UntrustedContentPolicy != UntrustedContentPolicyApprove {
		return fmt.Errorf("unknown untrusted content policy: %s", server.UntrustedContentPolicy)
	}
	if server.UntrustedContentPolicy == UntrustedContentPolicyApprove {
		if err := edition.Require(edition.Enterprise, edition.FeatureMcpApproval); err != nil {
			return err
		}
	}
	for _, tool := range server.Tools {
		if tool.RequireApproval {
			if err := edition.Require(edition.Enterprise, edition.FeatureMcpApproval); err != nil {
				return err
			}
		}
	}
	if server.VaultProvider != "" {
		provider, err := getVaultProvider(server.Owner, server.VaultProvider)
		if err != nil {
			return err
		}
		if provider == nil || !provider.EnableVault {
			return fmt.Errorf("the provider: %s does not keep tokens for agents, turn on \"Keep tokens for agents\" in the provider first", server.VaultProvider)
		}
		if strings.EqualFold(server.GetVaultHeader(), server.IdentityHeader) {
			return fmt.Errorf("the vault token and the identity token can't be sent in the same header: %s", server.IdentityHeader)
		}
	}
	return nil
}

// GetMaskedServer clears the token used to access the upstream MCP server, so that it is
// never returned to the frontend. An empty token means "keep the old one" in UpdateServer().
func GetMaskedServer(server *Server) *Server {
	if server == nil {
		return nil
	}

	server.Token = ""
	return server
}

func GetMaskedServers(servers []*Server) []*Server {
	for _, server := range servers {
		server = GetMaskedServer(server)
	}
	return servers
}

func GetServers(owner string) ([]*Server, error) {
	servers := []*Server{}
	err := ormer.Engine.Desc("created_time").Find(&servers, &Server{Owner: owner})
	if err != nil {
		return nil, err
	}

	return servers, nil
}

func getServer(owner string, name string) (*Server, error) {
	server := Server{Owner: owner, Name: name}
	existed, err := ormer.Engine.Get(&server)
	if err != nil {
		return nil, err
	}

	if existed {
		return &server, nil
	}
	return nil, nil
}

func GetServer(id string) (*Server, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)
	return getServer(owner, name)
}

func UpdateServer(id string, server *Server) (bool, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)
	oldServer, err := getServer(owner, name)
	if err != nil {
		return false, err
	}
	if oldServer == nil {
		return false, nil
	}

	if server.Token == "" {
		server.Token = oldServer.Token
	}

	server.UpdatedTime = util.GetCurrentTime()

	_ = syncServerTools(server)

	if err = checkServer(server); err != nil {
		return false, err
	}

	_, err = ormer.Engine.ID(core.PK{owner, name}).AllCols().Update(server)
	if err != nil {
		return false, err
	}

	return true, nil
}

func SyncMcpTool(id string, server *Server, isCleared bool) (bool, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)

	if isCleared {
		server.Tools = nil
		server.UpdatedTime = util.GetCurrentTime()
		_, err := ormer.Engine.ID(core.PK{owner, name}).Cols("tools", "updated_time").Update(server)
		if err != nil {
			return false, err
		}
		return true, nil
	}

	oldServer, err := getServer(owner, name)
	if err != nil {
		return false, err
	}
	if oldServer == nil {
		return false, nil
	}

	if server.Token == "" {
		server.Token = oldServer.Token
	}

	server.UpdatedTime = util.GetCurrentTime()

	err = syncServerTools(server)
	if err != nil {
		return false, err
	}

	_, err = ormer.Engine.ID(core.PK{owner, name}).AllCols().Update(server)
	if err != nil {
		return false, err
	}

	return true, nil
}

func syncServerTools(server *Server) error {
	oldTools := server.Tools
	if oldTools == nil {
		oldTools = []*Tool{}
	}

	tools, err := mcp.GetServerTools(server.Owner, server.Name, server.Url, server.Token)
	if err != nil {
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "401") || strings.Contains(message, "403") || strings.Contains(message, "unauthorized") || strings.Contains(message, "forbidden") {
			if server.Token == "" {
				return fmt.Errorf("the MCP server %s requires a token: %v. Fill in the token of the server, Casdoor sends it as the header \"Authorization: Bearer <token>\"", server.Url, err)
			}
			return fmt.Errorf("the MCP server %s refused the token: %v. Casdoor sends the token as the header \"Authorization: Bearer <token>\" when listing the tools, check that the token is valid for this server", server.Url, err)
		}
		return fmt.Errorf("failed to list the tools of the MCP server %s: %v", server.Url, err)
	}

	var newTools []*Tool
	for _, tool := range tools {
		oldToolIndex := slices.IndexFunc(oldTools, func(oldTool *Tool) bool {
			return oldTool.Name == tool.Name
		})

		var oldTool *Tool
		if oldToolIndex != -1 {
			oldTool = oldTools[oldToolIndex]
		}
		newTools = append(newTools, mergeSyncedTool(server, oldTool, tool))
	}

	server.Tools = newTools
	return nil
}

func AddServer(server *Server) (bool, error) {
	if err := checkServer(server); err != nil {
		return false, err
	}

	affected, err := ormer.Engine.Insert(server)
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func DeleteServer(server *Server) (bool, error) {
	affected, err := ormer.Engine.ID(core.PK{server.Owner, server.Name}).Delete(&Server{})
	if err != nil {
		return false, err
	}

	return affected != 0, nil
}

func (server *Server) GetId() string {
	return fmt.Sprintf("%s/%s", server.Owner, server.Name)
}

func GetServerCount(owner, field, value string) (int64, error) {
	session := GetSession(owner, -1, -1, field, value, "", "")
	return session.Count(&Server{})
}

func GetPaginationServers(owner string, offset, limit int, field, value, sortField, sortOrder string) ([]*Server, error) {
	servers := []*Server{}
	session := GetSession(owner, offset, limit, field, value, sortField, sortOrder)
	err := session.Find(&servers)
	if err != nil {
		return servers, err
	}

	return servers, nil
}

// IsServerAllowed reports whether a user of the server's organization may use an MCP server through the proxy:
// the users who may sign in to the application of the server
func IsServerAllowed(user *User, owner string, name string) (bool, error) {
	server, err := GetServer(util.GetId(owner, name))
	if err != nil || server == nil || server.Application == "" || user.Owner != owner {
		return false, err
	}

	application, err := getApplication("admin", server.Application)
	if err != nil || application == nil {
		return false, err
	}
	if application.Organization != owner && !application.IsShared {
		return false, nil
	}

	return CheckLoginPermission(user.GetId(), application)
}

// UserMcpServer is an MCP server as the agents of a user see it: only its gateway address and its allowed tools
type UserMcpServer struct {
	Owner                 string         `json:"owner"`
	Name                  string         `json:"name"`
	DisplayName           string         `json:"displayName"`
	Url                   string         `json:"url"`
	EnableToolPermissions bool           `json:"enableToolPermissions"`
	Tools                 []*UserMcpTool `json:"tools"`
}

type UserMcpTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// GetUserMcpServers lists the MCP servers of the user's organization with their gateway addresses, so an agent signed
// in as the user can connect to them, the upstream addresses and tokens stay hidden
func GetUserMcpServers(user *User, host string) ([]*UserMcpServer, error) {
	servers, err := GetServers(user.Owner)
	if err != nil {
		return nil, err
	}

	res := []*UserMcpServer{}
	for _, server := range servers {
		tools := []*UserMcpTool{}
		for _, tool := range server.Tools {
			if tool.IsAllowed {
				tools = append(tools, &UserMcpTool{Name: tool.Name, Description: tool.Description})
			}
		}
		res = append(res, &UserMcpServer{
			Owner:                 server.Owner,
			Name:                  server.Name,
			DisplayName:           server.DisplayName,
			Url:                   GetServerProxyUrl(host, server.Owner, server.Name),
			EnableToolPermissions: server.EnableToolPermissions,
			Tools:                 tools,
		})
	}
	return res, nil
}
