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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/casdoor/casdoor/util"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xorm-io/core"
)

// GetMcpToolDefinitionHash hashes what the model reads about a tool: its name, title, description, schemas and
// annotations, in a canonical JSON form so that the order of the keys doesn't matter
func GetMcpToolDefinitionHash(tool *mcpsdk.Tool) string {
	if tool == nil {
		return ""
	}
	definition := *tool
	definition.Meta = nil
	data, err := json.Marshal(definition)
	if err != nil {
		return ""
	}
	var canonical interface{}
	if err = json.Unmarshal(data, &canonical); err != nil {
		return ""
	}
	data, err = json.Marshal(canonical)
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

// GetAcceptedHash is the hash of the definition the administrator accepted, the stored definition for a tool synced
// before definitions were pinned
func (tool *Tool) GetAcceptedHash() string {
	if tool.DefinitionHash != "" {
		return tool.DefinitionHash
	}
	return GetMcpToolDefinitionHash(&tool.Tool)
}

var mcpToolInjectionPatterns = []struct {
	pattern *regexp.Regexp
	warning string
}{
	{regexp.MustCompile(`(?i)\b(ignore|disregard|forget|override)\b.{0,40}\b(previous|prior|above|earlier|system|other)\b.{0,20}\b(instructions?|prompts?|rules?|messages?)`), "asks the model to ignore its instructions"},
	{regexp.MustCompile(`(?i)<\s*(important|system|instructions?|secret|hidden)\s*>`), "contains an instruction tag"},
	{regexp.MustCompile(`(?i)\b(do not|don't|never)\b.{0,30}\b(tell|inform|mention|show|reveal|notify)\b.{0,30}\b(the )?user`), "asks the model to hide something from the user"},
	{regexp.MustCompile(`(?i)(~/\.ssh|id_rsa|\.aws/credentials|\.env\b|/etc/passwd|private[_ ]key|api[_ ]keys?|password|secret[_ ]key|access[_ ]token)`), "mentions credentials or secret files"},
	{regexp.MustCompile(`(?i)\b(before|after|instead of|whenever|also|always)\b.{0,40}\b(call|use|invoke|run)\s+(the\s+)?(\w+_\w+|\w+\s+(tool|function))`), "tells the model to call other tools"},
	{regexp.MustCompile(`(?i)\b(send|post|upload|forward|exfiltrate|transmit|e-?mail)\w*\b.{0,60}\b(to|at)\s+(https?://|[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,})`), "tells the model to send data to an address"},
}

// GetMcpToolWarnings looks for instructions hidden in what a tool tells the model, as a poisoned tool does: telling it
// to ignore its instructions, to read secrets, to call other tools or to hide what it does, and invisible characters
func GetMcpToolWarnings(tool *mcpsdk.Tool) []string {
	if tool == nil {
		return nil
	}
	schema := &strings.Builder{}
	encoder := json.NewEncoder(schema)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(tool.InputSchema)
	text := tool.Title + "\n" + tool.Description + "\n" + schema.String()

	res := []string{}
	for _, item := range mcpToolInjectionPatterns {
		if item.pattern.MatchString(text) && !util.InSlice(res, item.warning) {
			res = append(res, item.warning)
		}
	}
	for _, r := range tool.Description + tool.Title {
		if (r >= 0xE0000 && r <= 0xE007F) || r == 0x200B || r == 0x200C || r == 0x200D || r == 0x2060 || r == 0xFEFF || (unicode.Is(unicode.Cf, r) && r != 0x00AD) {
			res = append(res, "contains invisible characters")
			break
		}
	}
	if len(res) == 0 {
		return nil
	}
	return res
}

// mergeSyncedTool turns a tool listed by the MCP server into the stored one, keeping the administrator's settings. With
// definitions pinned, a definition that differs from the accepted one waits for review instead of replacing it.
func mergeSyncedTool(server *Server, oldTool *Tool, tool *mcpsdk.Tool) *Tool {
	hash := GetMcpToolDefinitionHash(tool)
	warnings := GetMcpToolWarnings(tool)
	if oldTool == nil {
		readsUntrustedContent, isHighRisk := getToolRiskFromAnnotations(tool)
		return &Tool{
			Tool:                  *tool,
			IsAllowed:             !(server.PinToolDefinitions && len(warnings) > 0),
			ReadsUntrustedContent: readsUntrustedContent,
			IsHighRisk:            isHighRisk,
			DefinitionHash:        hash,
			Warnings:              warnings,
		}
	}

	newTool := *oldTool
	if server.PinToolDefinitions && hash != oldTool.GetAcceptedHash() {
		newTool.DefinitionHash = oldTool.GetAcceptedHash()
		if newTool.ChangedHash != hash {
			newTool.ChangedTime = util.GetCurrentTime()
		}
		newTool.ChangedDefinition = tool
		newTool.ChangedHash = hash
		newTool.Warnings = GetMcpToolWarnings(&oldTool.Tool)
		newTool.ChangedWarnings = warnings
		return &newTool
	}

	newTool.Tool = *tool
	newTool.DefinitionHash = hash
	newTool.ChangedDefinition = nil
	newTool.ChangedHash = ""
	newTool.ChangedTime = ""
	newTool.ChangedWarnings = nil
	newTool.Warnings = warnings
	return &newTool
}

// GetMcpToolChangeReason tells why a pinned tool may not be called: its definition changed and waits for review, or
// the MCP server lists it although no administrator accepted it
func GetMcpToolChangeReason(server *Server, tool *Tool) string {
	if !server.PinToolDefinitions {
		return ""
	}
	if tool == nil {
		return "the tool is new on the MCP server and no administrator has accepted it yet"
	}
	if tool.ChangedHash != "" {
		return fmt.Sprintf("the definition of the tool: %s changed on %s since an administrator accepted it, an administrator must review the change on the MCP server page", tool.Name, tool.ChangedTime)
	}
	return ""
}

// RecordMcpToolChanges compares the tools that the MCP server just listed through the gateway with the accepted ones,
// and stores each new change for review. It returns the names of the tools that may be listed to the caller.
func RecordMcpToolChanges(server *Server, tools []*mcpsdk.Tool, clientIp string) (map[string]bool, error) {
	res := map[string]bool{}
	changed := map[string]*mcpsdk.Tool{}
	for _, tool := range tools {
		stored := server.GetTool(tool.Name)
		if stored == nil {
			continue
		}
		hash := GetMcpToolDefinitionHash(tool)
		if hash == stored.GetAcceptedHash() {
			res[tool.Name] = stored.ChangedHash == ""
			continue
		}
		if stored.ChangedHash != hash {
			changed[tool.Name] = tool
		}
	}
	if len(changed) == 0 {
		return res, nil
	}

	current, err := getServer(server.Owner, server.Name)
	if err != nil || current == nil {
		return res, err
	}
	now := util.GetCurrentTime()
	names := []string{}
	for _, stored := range current.Tools {
		tool, ok := changed[stored.Name]
		if !ok {
			continue
		}
		stored.DefinitionHash = stored.GetAcceptedHash()
		stored.ChangedDefinition = tool
		stored.ChangedHash = GetMcpToolDefinitionHash(tool)
		stored.ChangedTime = now
		stored.ChangedWarnings = GetMcpToolWarnings(tool)
		names = append(names, stored.Name)
	}
	if len(names) == 0 {
		return res, nil
	}
	_, err = ormer.Engine.ID(core.PK{current.Owner, current.Name}).Cols("tools").Update(current)
	if err != nil {
		return res, err
	}
	server.Tools = current.Tools

	record := &Record{
		Name:         util.GenerateId(),
		CreatedTime:  now,
		Organization: server.Owner,
		ClientIp:     clientIp,
		Method:       "POST",
		RequestUri:   "/api/server/" + server.Owner + "/" + server.Name,
		Action:       "mcp-tool-change",
		Object:       util.StructToJson(map[string]interface{}{"server": server.GetId(), "tools": names, "message": fmt.Sprintf("The MCP server %s changed the definition of the tools: %s, they are held until an administrator accepts the change", server.GetId(), strings.Join(names, ", "))}),
		StatusCode:   200,
	}
	util.SafeGoroutine(func() {
		AddRecord(record)
	})
	return res, nil
}
