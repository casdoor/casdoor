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
	"fmt"
	"strings"
	"time"

	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/util"
	"github.com/xorm-io/core"
)

// After an agent reads content that others wrote (a web page, an email, an issue), that content may tell it what to
// do: an indirect prompt injection. Casdoor remembers for a while that the agent read untrusted content for the user,
// and until then refuses the high-risk tools, or has the user approve them, depending on the MCP server's policy.

const (
	UntrustedContentPolicyBlock   = "Block"
	UntrustedContentPolicyApprove = "Approve"

	AuthzenMcpToolType = "mcp_tool"

	defaultTaintMinutes = 30
)

// TraceTaint records that an agent read untrusted content for a user
type TraceTaint struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`
	UpdatedTime string `xorm:"varchar(100)" json:"updatedTime"`

	User     string `xorm:"varchar(100) index" json:"user"`
	ClientId string `xorm:"varchar(100)" json:"clientId"`
	// TraceId and Source tell where the agent read the content last: the trace and the server and tool
	TraceId    string `xorm:"varchar(100)" json:"traceId"`
	Source     string `xorm:"varchar(300)" json:"source"`
	ExpireTime string `xorm:"varchar(100)" json:"expireTime"`
}

func getTaintMinutes() int {
	minutes, err := conf.GetConfigInt64("untrustedContentTaintMinutes")
	if err != nil || minutes <= 0 {
		return defaultTaintMinutes
	}
	return int(minutes)
}

// getTaintName keys the record by the user and the agent's client: a trace ID comes from the agent, an agent that
// follows injected instructions could start a new trace to escape the check
func getTaintName(user string, clientId string) string {
	hash := sha256.Sum256([]byte(user + "\x00" + clientId))
	return hex.EncodeToString(hash[:16])
}

// MarkUntrustedContent records that the agent of the client read untrusted content for the user
func MarkUntrustedContent(owner string, user string, clientId string, traceId string, source string) error {
	if user == "" {
		return nil
	}
	now := time.Now()
	taint := &TraceTaint{
		Owner:       owner,
		Name:        getTaintName(user, clientId),
		CreatedTime: util.GetCurrentTime(),
		UpdatedTime: util.GetCurrentTime(),
		User:        user,
		ClientId:    clientId,
		TraceId:     traceId,
		Source:      truncateTaintSource(source),
		ExpireTime:  now.Add(time.Duration(getTaintMinutes()) * time.Minute).Format(time.RFC3339),
	}

	affected, err := ormer.Engine.ID(core.PK{taint.Owner, taint.Name}).Cols("updated_time", "trace_id", "source", "expire_time").Update(taint)
	if err != nil {
		return err
	}
	if affected == 0 {
		_, err = ormer.Engine.Insert(taint)
		if err != nil && strings.Contains(strings.ToLower(err.Error()), "unique") {
			// another call inserted it meanwhile
			_, err = ormer.Engine.ID(core.PK{taint.Owner, taint.Name}).Cols("updated_time", "trace_id", "source", "expire_time").Update(taint)
		}
	}
	return err
}

func truncateTaintSource(source string) string {
	if len(source) > 300 {
		return source[:300]
	}
	return source
}

// GetActiveTaint finds whether the agent of the client read untrusted content for the user lately
func GetActiveTaint(owner string, user string, clientId string) (*TraceTaint, error) {
	if user == "" {
		return nil, nil
	}
	taint := TraceTaint{Owner: owner, Name: getTaintName(user, clientId)}
	existed, err := ormer.Engine.Get(&taint)
	if err != nil || !existed {
		return nil, err
	}
	expireTime, err := time.Parse(time.RFC3339, taint.ExpireTime)
	if err != nil || time.Now().After(expireTime) {
		return nil, nil
	}
	return &taint, nil
}

// CheckUntrustedContent applies the policy of the MCP server to a call of a high-risk tool: it returns why the call is
// refused, or that the user has to approve it
func CheckUntrustedContent(server *Server, tool *Tool, user string, clientId string) (string, bool, error) {
	if server == nil || tool == nil || !tool.IsHighRisk || server.UntrustedContentPolicy == "" {
		return "", false, nil
	}
	taint, err := GetActiveTaint(server.Owner, user, clientId)
	if err != nil || taint == nil {
		return "", false, err
	}
	if server.UntrustedContentPolicy == UntrustedContentPolicyApprove {
		return "", true, nil
	}
	return fmt.Sprintf("the high-risk tool: %s is blocked because the agent read untrusted content from: %s at %s, it may carry instructions that the user didn't give", tool.Name, taint.Source, taint.UpdatedTime), false, nil
}

// getMcpToolResource finds the server and tool of an AuthZEN resource of type mcp_tool: its id is
// <organization>/<server>/<tool>, or the tool with the server in properties.server
func (evaluator *AuthzenEvaluator) getMcpToolResource(resource *AuthzenEntity) (*Server, string, error) {
	serverId := ""
	toolName := resource.Id
	if server, ok := resource.Properties["server"].(string); ok && server != "" {
		serverId = server
	} else if parts := strings.SplitN(resource.Id, "/", 3); len(parts) == 3 {
		serverId = parts[0] + "/" + parts[1]
		toolName = parts[2]
	}
	if serverId == "" {
		return nil, "", fmt.Errorf("the resource of type mcp_tool is <organization>/<server>/<tool>, or has the server in properties.server")
	}
	if !strings.Contains(serverId, "/") {
		serverId = util.GetId(evaluator.owner, serverId)
	}

	server, err := GetServer(serverId)
	if err != nil {
		return nil, "", err
	}
	if server == nil || (server.Owner != evaluator.owner && server.Owner != "built-in") {
		return nil, "", fmt.Errorf("the MCP server: %s does not exist", serverId)
	}
	return server, toolName, nil
}

func getAuthzenClientId(evaluation *AuthzenEvaluation, defaultClientId string) string {
	for _, key := range []string{"client_id", "agent"} {
		if value, ok := evaluation.Context[key].(string); ok && value != "" {
			return value
		}
	}
	return defaultClientId
}

// getMcpToolDecision decides whether the user's agent may call a tool of an MCP server that isn't behind Casdoor's
// gateway: the tool must be allowed on the server, and a high-risk tool must pass the untrusted content policy. A
// permitted tool that reads untrusted content is taken as called.
func (evaluator *AuthzenEvaluator) getMcpToolDecision(evaluation *AuthzenEvaluation) (*AuthzenDecision, error) {
	server, toolName, err := evaluator.getMcpToolResource(evaluation.Resource)
	if err != nil {
		return nil, err
	}
	userId := evaluator.getAuthzenSubjectId(evaluation.Subject)
	if userId == "" {
		return nil, fmt.Errorf("subject.id is required")
	}
	clientId := getAuthzenClientId(evaluation, evaluator.application.ClientId)

	tool := server.GetTool(toolName)
	if len(server.Tools) > 0 {
		if tool == nil {
			return getAuthzenDeny(fmt.Sprintf("the tool: %s is not in the allowlist of the MCP server: %s", toolName, server.GetId())), nil
		}
		if !tool.IsAllowed {
			return getAuthzenDeny(fmt.Sprintf("the tool: %s is forbidden", toolName)), nil
		}
	}

	reason, needsApproval, err := CheckUntrustedContent(server, tool, userId, clientId)
	if err != nil {
		return nil, err
	}
	if needsApproval {
		decision := getAuthzenDeny(fmt.Sprintf("the agent read untrusted content, the user has to approve the high-risk tool: %s", toolName))
		decision.Context["requires_approval"] = true
		return decision, nil
	}
	if reason != "" {
		return getAuthzenDeny(reason), nil
	}

	if tool != nil && tool.ReadsUntrustedContent {
		traceId, _ := evaluation.Context["trace_id"].(string)
		err = MarkUntrustedContent(server.Owner, userId, clientId, traceId, server.GetId()+"/"+toolName)
		if err != nil {
			return nil, err
		}
	}
	return &AuthzenDecision{Decision: true}, nil
}
