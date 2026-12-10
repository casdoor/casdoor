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

package mcpself

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/beego/beego/v2/server/web"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

// SupportedProtocolVersions are the MCP revisions the server speaks, newest first
var SupportedProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// MCP JSON-RPC 2.0 structures
type McpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type McpResponse struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      interface{} `json:"id"`
	Result  interface{} `json:"result,omitempty"`
	Error   *McpError   `json:"error,omitempty"`
}

type McpError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

type McpInitializeParams struct {
	ProtocolVersion string                 `json:"protocolVersion"`
	Capabilities    map[string]interface{} `json:"capabilities"`
	ClientInfo      McpImplementation      `json:"clientInfo"`
}

type McpImplementation struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type McpInitializeResult struct {
	ProtocolVersion string                `json:"protocolVersion"`
	Capabilities    McpServerCapabilities `json:"capabilities"`
	ServerInfo      McpImplementation     `json:"serverInfo"`
}

type McpServerCapabilities struct {
	Tools map[string]interface{} `json:"tools,omitempty"`
}

type McpListToolsResult struct {
	Tools []McpTool `json:"tools"`
}

type McpTool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
}

type McpCallToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// Tool-specific argument structs
type GetApplicationsArgs struct {
	Owner string `json:"owner"`
}

type GetApplicationArgs struct {
	Id string `json:"id"`
}

type AddApplicationArgs struct {
	Application object.Application `json:"application"`
}

type UpdateApplicationArgs struct {
	Id          string             `json:"id"`
	Application object.Application `json:"application"`
}

type DeleteApplicationArgs struct {
	Id          string             `json:"id"`
	Owner       string             `json:"owner"`
	Name        string             `json:"name"`
	Application object.Application `json:"application"`
}

// GetId is the application to delete: its ID, its owner and name, or the application object
func (args DeleteApplicationArgs) GetId() string {
	if args.Id != "" {
		return args.Id
	}
	owner, name := args.Owner, args.Name
	if name == "" {
		owner, name = args.Application.Owner, args.Application.Name
	}
	if owner == "" {
		owner = "admin"
	}
	return util.GetId(owner, name)
}

type GetUsersArgs struct {
	Owner string `json:"owner"`
}

type GetUserArgs struct {
	Id    string `json:"id"`
	Owner string `json:"owner"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

type AddUserArgs struct {
	User object.User `json:"user"`
}

// the user's fields may also be given directly instead of inside "user"
func (args *AddUserArgs) UnmarshalJSON(data []byte) error {
	var wrapped struct {
		User *object.User `json:"user"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return err
	}
	if wrapped.User != nil {
		args.User = *wrapped.User
		return nil
	}
	return json.Unmarshal(data, &args.User)
}

type UpdateUserArgs struct {
	Id   string      `json:"id"`
	User object.User `json:"user"`
}

type DeleteUserArgs struct {
	Id    string      `json:"id"`
	Owner string      `json:"owner"`
	Name  string      `json:"name"`
	User  object.User `json:"user"`
}

// GetId is the user to delete: its ID, or its owner and name
func (args DeleteUserArgs) GetId() string {
	if args.Id != "" {
		return args.Id
	}
	return util.GetId(args.Owner, args.Name)
}

type McpCallToolResult struct {
	Content []TextContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

type TextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// MCPController handles MCP protocol requests
type McpController struct {
	web.Controller
}

func (c *McpController) Prepare() {
	c.EnableRender = false
}

func (c *McpController) McpResponseOk(id interface{}, result interface{}) {
	resp := BuildMcpResponse(id, result, nil)
	c.Ctx.Output.Header("Content-Type", "application/json")
	c.Data["json"] = resp
	c.ServeJSON()
}

func (c *McpController) McpResponseError(id interface{}, code int, message string, data interface{}) {
	resp := BuildMcpResponse(id, nil, &McpError{
		Code:    code,
		Message: message,
		Data:    data,
	})
	c.Ctx.Output.Header("Content-Type", "application/json")
	c.Data["json"] = resp
	c.ServeJSON()
}

// BuildMcpResponse returns a McpResponse object
func BuildMcpResponse(id interface{}, result interface{}, err *McpError) McpResponse {
	resp := McpResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
		Error:   err,
	}
	return resp
}

// sendInvalidParamsError sends an invalid params error
func (c *McpController) sendInvalidParamsError(id interface{}, details string) {
	c.McpResponseError(id, -32602, "Invalid params: "+util.GetReadableError(details), details)
}

// SendToolResult sends a successful tool execution result
func (c *McpController) SendToolResult(id interface{}, text string) {
	result := McpCallToolResult{
		Content: []TextContent{
			{
				Type: "text",
				Text: text,
			},
		},
	}
	c.McpResponseOk(id, result)
}

// SendToolErrorResult sends a tool execution error result
func (c *McpController) SendToolErrorResult(id interface{}, errorMsg string) {
	result := McpCallToolResult{
		Content: []TextContent{
			{
				Type: "text",
				Text: util.GetReadableError(errorMsg),
			},
		},
		IsError: true,
	}
	c.McpResponseOk(id, result)
}

// FormatOperationResult formats the result of CRUD operations in a clear, descriptive way
func FormatOperationResult(operation, resourceType string, affected bool) string {
	if affected {
		// Map operation to past tense
		pastTense := operation + "d"
		if operation == "add" {
			pastTense = "added"
		} else if operation == "update" {
			pastTense = "updated"
		} else if operation == "delete" {
			pastTense = "deleted"
		}
		return fmt.Sprintf("Successfully %s %s", pastTense, resourceType)
	}
	return fmt.Sprintf("No changes were made to %s (may already exist or not found)", resourceType)
}

// HandleMcp handles MCP protocol requests
// @Title HandleMcp
// @Tag MCP API
// @Description handle MCP (Model Context Protocol) requests
// @Success 200 {object} McpResponse The Response object
// @router /mcp [post]
func (c *McpController) HandleMcp() {
	var req McpRequest
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &req)
	if err != nil {
		c.McpResponseError(nil, -32700, "Parse error", err.Error())
		return
	}

	// a notification gets no response, only 202 Accepted
	if req.ID == nil {
		c.Ctx.Output.SetStatus(http.StatusAccepted)
		c.Ctx.Output.Body([]byte{})
		return
	}

	// Handle different MCP methods
	switch req.Method {
	case "initialize":
		c.handleInitialize(req)
	case "ping":
		c.handlePing(req)
	case "tools/list":
		c.handleToolsList(req)
	case "tools/call":
		c.handleToolsCall(req)
	default:
		c.McpResponseError(req.ID, -32601, "Method not found", fmt.Sprintf("Method '%s' not found", req.Method))
	}
}

func (c *McpController) handleInitialize(req McpRequest) {
	var params McpInitializeParams
	if req.Params != nil {
		err := json.Unmarshal(req.Params, &params)
		if err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
	}

	// answer with the client's version when the server supports it, otherwise with the latest one
	protocolVersion := SupportedProtocolVersions[0]
	for _, version := range SupportedProtocolVersions {
		if version == params.ProtocolVersion {
			protocolVersion = version
			break
		}
	}

	result := McpInitializeResult{
		ProtocolVersion: protocolVersion,
		Capabilities: McpServerCapabilities{
			Tools: map[string]interface{}{
				"listChanged": false,
			},
		},
		ServerInfo: McpImplementation{
			Name:    "Casdoor MCP Server",
			Version: "1.0.0",
		},
	}

	c.McpResponseOk(req.ID, result)
}

func (c *McpController) handlePing(req McpRequest) {
	// ping method is used to check if the server is alive and responsive
	// Return an empty object as result to indicate server is active
	c.McpResponseOk(req.ID, map[string]interface{}{})
}

func (c *McpController) handleToolsList(req McpRequest) {
	allTools := c.getAllTools()
	if McpExtension != nil {
		allTools = McpExtension.ListTools(allTools)
	}

	grantedScopes, isScoped := c.GetGrantedScopes()
	if !isScoped {
		// A session signed in interactively (not via an access token) sees all tools
		result := McpListToolsResult{
			Tools: allTools,
		}
		c.McpResponseOk(req.ID, result)
		return
	}

	allowedTools := GetToolsForScopes(grantedScopes, getScopeRegistry())

	// Filter tools based on allowed scopes
	filteredTools := []McpTool{}
	for _, tool := range allTools {
		if allowedTools[tool.Name] {
			filteredTools = append(filteredTools, tool)
		}
	}

	result := McpListToolsResult{
		Tools: filteredTools,
	}

	c.McpResponseOk(req.ID, result)
}

func (c *McpController) handleToolsCall(req McpRequest) {
	var params McpCallToolParams
	err := json.Unmarshal(req.Params, &params)
	if err != nil {
		c.sendInvalidParamsError(req.ID, err.Error())
		return
	}

	// Check scope-tool permission
	if !c.checkToolPermission(req.ID, params.Name) {
		return // Error already sent by checkToolPermission
	}

	if McpExtension != nil {
		McpExtension.CallTool(c, req.ID, params.Name, params.Arguments, func() {
			c.callTool(req.ID, params)
		})
		return
	}
	c.callTool(req.ID, params)
}

// callTool runs one of the server's own tools
func (c *McpController) callTool(id interface{}, params McpCallToolParams) {
	req := McpRequest{ID: id}
	// Route to the appropriate tool handler
	switch params.Name {
	case "get_applications":
		var args GetApplicationsArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.handleGetApplicationsTool(req.ID, args)
	case "get_application":
		var args GetApplicationArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.handleGetApplicationTool(req.ID, args)
	case "add_application":
		var args AddApplicationArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.handleAddApplicationTool(req.ID, args)
	case "update_application":
		var args UpdateApplicationArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.handleUpdateApplicationTool(req.ID, args)
	case "delete_application":
		var args DeleteApplicationArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.handleDeleteApplicationTool(req.ID, args)
	case "get_users":
		var args GetUsersArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.handleGetUsersTool(req.ID, args)
	case "get_user":
		var args GetUserArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.handleGetUserTool(req.ID, args)
	case "add_user":
		var args AddUserArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.handleAddUserTool(req.ID, args)
	case "update_user":
		var args UpdateUserArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.handleUpdateUserTool(req.ID, args)
	case "delete_user":
		var args DeleteUserArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.handleDeleteUserTool(req.ID, args)
	case "get_migrations", "get_migration", "plan_migration", "apply_migration", "undo_migration":
		var args MigrationArgs
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			c.sendInvalidParamsError(req.ID, err.Error())
			return
		}
		c.callMigrationTool(req.ID, params.Name, args)
	default:
		c.McpResponseError(req.ID, -32602, "Invalid tool name", fmt.Sprintf("Tool '%s' not found", params.Name))
	}
}

// checkToolPermission validates that the current token has the required scope for the tool
// Returns false and sends an error response if permission is denied
func (c *McpController) checkToolPermission(id interface{}, toolName string) bool {
	grantedScopes, isScoped := c.GetGrantedScopes()
	if !isScoped {
		// A session signed in interactively (not via an access token) keeps full access
		if c.GetSessionUsername() != "" {
			return true
		}

		// No authentication present - deny access
		c.sendInsufficientScopeError(id, toolName, []string{})
		return false
	}

	// Get allowed tools for the granted scopes
	allowedTools := GetToolsForScopes(grantedScopes, getScopeRegistry())

	// Check if the requested tool is allowed
	if !allowedTools[toolName] {
		c.sendInsufficientScopeError(id, toolName, grantedScopes)
		return false
	}

	return true
}

// sendInsufficientScopeError answers 403 with an "insufficient_scope" challenge (RFC 6750 section 3.1), whose
// scope keeps the granted scopes and adds the required one, so that the MCP client can ask the user for it
func (c *McpController) sendInsufficientScopeError(id interface{}, toolName string, grantedScopes []string) {
	// Find required scope for this tool
	requiredScope := GetRequiredScopeForTool(toolName, getScopeRegistry())

	challengeScopes := append([]string{}, grantedScopes...)
	if requiredScope != "" && !util.InSlice(challengeScopes, requiredScope) {
		challengeScopes = append(challengeScopes, requiredScope)
	}
	c.Ctx.Output.Header("WWW-Authenticate", fmt.Sprintf("Bearer error=\"insufficient_scope\", scope=\"%s\", resource_metadata=\"%s\", error_description=\"The tool %s requires the scope %s\"",
		strings.Join(challengeScopes, " "), GetResourceMetadataUrl(c.Ctx.Request), toolName, requiredScope))
	c.Ctx.Output.SetStatus(http.StatusForbidden)

	errorData := map[string]interface{}{
		"tool":           toolName,
		"granted_scopes": grantedScopes,
	}
	if requiredScope != "" {
		errorData["required_scope"] = requiredScope
	}

	c.McpResponseError(id, -32001, "insufficient_scope", errorData)
}

// getAllTools returns all available MCP tools
func (c *McpController) getAllTools() []McpTool {
	tools := []McpTool{
		{
			Name:        "get_applications",
			Description: "Get all applications for a specific owner",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"owner": map[string]interface{}{
						"type":        "string",
						"description": "The owner of applications",
					},
				},
				"required": []string{"owner"},
			},
		},
		{
			Name:        "get_application",
			Description: "Get the detail of a specific application",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"id": map[string]interface{}{
						"type":        "string",
						"description": "The id (owner/name) of the application",
					},
				},
				"required": []string{"id"},
			},
		},
		{
			Name:        "add_application",
			Description: "Add a new application",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"application": map[string]interface{}{
						"type":        "object",
						"description": "The application object to add",
					},
				},
				"required": []string{"application"},
			},
		},
		{
			Name:        "update_application",
			Description: "Update an existing application",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"id": map[string]interface{}{
						"type":        "string",
						"description": "The id (owner/name) of the application",
					},
					"application": map[string]interface{}{
						"type":        "object",
						"description": "The updated application object",
					},
				},
				"required": []string{"id", "application"},
			},
		},
		{
			Name:        "delete_application",
			Description: "Delete an application, given by its ID or by the application object",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"id": map[string]interface{}{
						"type":        "string",
						"description": "The ID of the application in the format of owner/name (e.g., admin/app-example)",
					},
					"owner": map[string]interface{}{
						"type":        "string",
						"description": "The owner of the application, admin by default, used with name when no ID is given",
					},
					"name": map[string]interface{}{
						"type":        "string",
						"description": "The name of the application, used with owner when no ID is given",
					},
					"application": map[string]interface{}{
						"type":        "object",
						"description": "The application object to delete, used when no ID is given",
					},
				},
			},
		},
		{
			Name:        "get_users",
			Description: "Get all users for a specific owner (organization)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"owner": map[string]interface{}{
						"type":        "string",
						"description": "The owner (organization name) of users",
					},
				},
				"required": []string{"owner"},
			},
		},
		{
			Name:        "get_user",
			Description: "Get the detail of a specific user by id, or by owner+name, owner+email or owner+phone",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"id": map[string]interface{}{
						"type":        "string",
						"description": "The id (owner/name) of the user",
					},
					"owner": map[string]interface{}{
						"type":        "string",
						"description": "The owner (organization name) — used together with name, email or phone",
					},
					"name": map[string]interface{}{
						"type":        "string",
						"description": "Look up user by name (requires owner)",
					},
					"email": map[string]interface{}{
						"type":        "string",
						"description": "Look up user by email (requires owner)",
					},
					"phone": map[string]interface{}{
						"type":        "string",
						"description": "Look up user by phone (requires owner)",
					},
				},
			},
		},
		{
			Name:        "add_user",
			Description: "Add a new user",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"user": map[string]interface{}{
						"type":        "object",
						"description": "The user object to add, with at least owner and name",
					},
				},
				"required": []string{"user"},
			},
		},
		{
			Name:        "update_user",
			Description: "Update an existing user",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"id": map[string]interface{}{
						"type":        "string",
						"description": "The id (owner/name) of the user to update",
					},
					"user": map[string]interface{}{
						"type":        "object",
						"description": "The updated user object",
					},
				},
				"required": []string{"id", "user"},
			},
		},
		{
			Name:        "delete_user",
			Description: "Delete a user, given by its ID or by the user object",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"id": map[string]interface{}{
						"type":        "string",
						"description": "The ID of the user in the format of owner/name (e.g., built-in/alice)",
					},
					"owner": map[string]interface{}{
						"type":        "string",
						"description": "The organization of the user, used with name when no ID is given",
					},
					"name": map[string]interface{}{
						"type":        "string",
						"description": "The name of the user, used with owner when no ID is given",
					},
					"user": map[string]interface{}{
						"type":        "object",
						"description": "The user object to delete, used when no ID is given",
					},
				},
			},
		},
	}
	return append(tools, getMigrationTools()...)
}
