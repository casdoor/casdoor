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
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/casdoor/casdoor/ee"
	"github.com/casdoor/casdoor/mcpself"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpToolItem struct {
	raw  json.RawMessage
	tool *mcpsdk.Tool
}

// filterMcpToolItems keeps the tools of a tools/list result that the caller may see. With definitions pinned, a tool
// whose definition differs from the accepted one is stored for review and left out.
func filterMcpToolItems(server *object.Server, filter *ee.McpToolFilter, items []*mcpToolItem, clientIp string) []*mcpToolItem {
	accepted := map[string]bool{}
	if server.PinToolDefinitions {
		tools := []*mcpsdk.Tool{}
		for _, item := range items {
			tools = append(tools, item.tool)
		}
		var err error
		accepted, err = object.RecordMcpToolChanges(server, tools, clientIp)
		if err != nil {
			return []*mcpToolItem{}
		}
	}

	res := []*mcpToolItem{}
	for _, item := range items {
		isAccepted := !server.PinToolDefinitions || accepted[item.tool.Name]
		if filter.IsVisible(item.tool.Name, isAccepted) {
			res = append(res, item)
		}
	}
	return res
}

// rewriteMcpToolsList filters the tools of a JSON-RPC response to tools/list, other messages are returned unchanged
func rewriteMcpToolsList(message []byte, fn func([]*mcpToolItem) []*mcpToolItem) ([]byte, bool) {
	envelope := map[string]json.RawMessage{}
	if json.Unmarshal(message, &envelope) != nil || envelope["result"] == nil {
		return message, false
	}
	result := map[string]json.RawMessage{}
	if json.Unmarshal(envelope["result"], &result) != nil || result["tools"] == nil {
		return message, false
	}
	raws := []json.RawMessage{}
	if json.Unmarshal(result["tools"], &raws) != nil {
		return message, false
	}

	items := []*mcpToolItem{}
	for _, raw := range raws {
		tool := &mcpsdk.Tool{}
		if json.Unmarshal(raw, tool) != nil || tool.Name == "" {
			continue
		}
		items = append(items, &mcpToolItem{raw: raw, tool: tool})
	}
	kept := []json.RawMessage{}
	for _, item := range fn(items) {
		kept = append(kept, item.raw)
	}

	var err error
	if result["tools"], err = json.Marshal(kept); err != nil {
		return message, false
	}
	if envelope["result"], err = json.Marshal(result); err != nil {
		return message, false
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		return message, false
	}
	return data, true
}

// filterMcpToolsListResponse filters the tools in the upstream answer to tools/list, a JSON body or an event stream.
// The events after the answer pass through as they come, so a stream that stays open isn't waited for.
func filterMcpToolsListResponse(response *http.Response, id interface{}, fn func([]*mcpToolItem) []*mcpToolItem) error {
	if response.StatusCode != http.StatusOK || response.Body == nil {
		return nil
	}

	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "application/json") {
		body, err := io.ReadAll(io.LimitReader(response.Body, 32<<20))
		_ = response.Body.Close()
		if err != nil {
			return err
		}
		body, _ = rewriteMcpToolsList(body, fn)
		response.Body = io.NopCloser(bytes.NewReader(body))
		response.ContentLength = int64(len(body))
		response.Header.Set("Content-Length", strconv.Itoa(len(body)))
		return nil
	}
	if !strings.HasPrefix(contentType, "text/event-stream") {
		return nil
	}

	idJson, _ := json.Marshal(id)
	reader := bufio.NewReader(response.Body)
	head := &bytes.Buffer{}
	for {
		event, err := readSseEvent(reader)
		if len(event) > 0 {
			rewritten, isAnswer := rewriteSseEvent(event, idJson, fn)
			head.Write(rewritten)
			if isAnswer {
				break
			}
		}
		if err != nil {
			break
		}
	}

	body := response.Body
	response.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head.Bytes()), reader), body}
	response.ContentLength = -1
	response.Header.Del("Content-Length")
	return nil
}

func readSseEvent(reader *bufio.Reader) ([]byte, error) {
	event := &bytes.Buffer{}
	for {
		line, err := reader.ReadBytes('\n')
		event.Write(line)
		if err != nil {
			return event.Bytes(), err
		}
		if len(bytes.TrimRight(line, "\r\n")) == 0 && event.Len() > len(line) {
			return event.Bytes(), nil
		}
	}
}

// rewriteSseEvent filters the tools in an event that carries the answer to the request, keeping the other fields
func rewriteSseEvent(event []byte, idJson []byte, fn func([]*mcpToolItem) []*mcpToolItem) ([]byte, bool) {
	lines := strings.Split(strings.ReplaceAll(string(event), "\r\n", "\n"), "\n")
	data := []string{}
	others := []string{}
	for _, line := range lines {
		if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		} else if line != "" {
			others = append(others, line)
		}
	}
	if len(data) == 0 {
		return event, false
	}

	message := []byte(strings.Join(data, "\n"))
	envelope := struct {
		Id json.RawMessage `json:"id"`
	}{}
	if json.Unmarshal(message, &envelope) != nil || !bytes.Equal(bytes.TrimSpace(envelope.Id), idJson) {
		return event, false
	}

	rewritten, _ := rewriteMcpToolsList(message, fn)
	res := &strings.Builder{}
	for _, line := range others {
		res.WriteString(line + "\n")
	}
	res.WriteString("data: " + string(rewritten) + "\n\n")
	return []byte(res.String()), true
}

// getMissingMcpToolScopes lists the scopes of a tool that the caller's access token lacks. Sessions and access keys
// have no scopes and are not checked.
func getMissingMcpToolScopes(tool *object.Tool, caller *ee.McpCaller) []string {
	if tool == nil || caller.AuthMethod != "Access token" {
		return nil
	}
	res := []string{}
	for _, scope := range tool.Scopes {
		if scope != "" && !util.InSlice(caller.Scopes, scope) {
			res = append(res, scope)
		}
	}
	return res
}

// denyMcpToolScope answers 403 with an "insufficient_scope" challenge (RFC 6750 section 3.1) whose scope keeps the
// granted scopes and adds the missing ones, so that the MCP client asks the user for them (step-up authorization)
func (c *ApiController) denyMcpToolScope(mcpReq *mcpself.McpRequest, call *mcpCall, missing []string) {
	scopes := append([]string{}, call.caller.Scopes...)
	scopes = append(scopes, missing...)
	reason := fmt.Sprintf("the tool %s requires the scope: %s", call.params.Name, strings.Join(missing, " "))

	c.setMcpAuditRecord(call, "Blocked", reason)
	if object.IsMcpToolCallRecorded(call.server.Owner) {
		record := c.newMcpRecord(call)
		record.Result = "Blocked"
		record.Response = reason
		object.AddMcpRecord(record)
	}

	c.Ctx.Output.Header("WWW-Authenticate", fmt.Sprintf("Bearer error=\"insufficient_scope\", scope=\"%s\", resource_metadata=\"%s\", error_description=%q",
		strings.Join(scopes, " "), mcpself.GetResourceMetadataUrl(c.Ctx.Request), reason))
	c.Ctx.Output.SetStatus(http.StatusForbidden)
	c.McpResponseError(mcpReq.ID, -32001, "insufficient_scope", map[string]interface{}{
		"tool":            call.params.Name,
		"required_scopes": missing,
		"granted_scopes":  call.caller.Scopes,
		"traceId":         call.traceId,
	})
}

// answerMcpVaultProblem tells the agent that the user must connect their account first. A tool call gets a tool result,
// so that the agent passes the link on to the user, other requests a JSON-RPC error.
func (c *ApiController) answerMcpVaultProblem(mcpReq *mcpself.McpRequest, call *mcpCall, problem *ee.McpVaultProblem) {
	text := problem.Message
	if problem.ConnectUrl != "" && !strings.Contains(text, problem.ConnectUrl) {
		text += ". The user can connect it at: " + problem.ConnectUrl
	}

	c.setMcpAuditRecord(call, "Needs connection", text)
	if call.params.Name != "" && object.IsMcpToolCallRecorded(call.server.Owner) {
		record := c.newMcpRecord(call)
		record.Result = "Needs connection"
		record.Response = text
		object.AddMcpRecord(record)
	}

	if mcpReq.Method != "tools/call" {
		c.McpResponseError(mcpReq.ID, -32001, text, map[string]string{"connectUrl": problem.ConnectUrl, "traceId": call.traceId})
		return
	}
	result := mcpself.McpCallToolResult{
		Content: []mcpself.TextContent{{Type: "text", Text: text}},
		IsError: true,
	}
	c.Ctx.Output.Header("Content-Type", "application/json")
	c.Data["json"] = mcpself.BuildMcpResponse(mcpReq.ID, result, nil)
	c.ServeJSON()
}
