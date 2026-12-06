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
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/casdoor/casdoor/util"
)

// The A2A (Agent2Agent) protocol: an agent describes itself with an agent card, and other agents call it with tokens
// of the authorization server that the card names. Casdoor builds and signs the card of an agent, decides which agents
// may get tokens for it, and lists who called it.

const (
	a2aProtocolVersion            = "1.0"
	a2aOidcSchemeName             = "casdoor"
	a2aClientCredentialSchemeName = "casdoor-client-credentials"
)

var a2aProtocolBindings = []string{"JSONRPC", "HTTP+JSON", "GRPC"}

type AgentSkill struct {
	Id          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Examples    []string `json:"examples"`
}

// AgentCall is a token that an agent or an application got to call an agent
type AgentCall struct {
	CreatedTime string   `json:"createdTime"`
	Caller      string   `json:"caller"`
	Application string   `json:"application"`
	User        string   `json:"user"`
	Chain       []string `json:"chain"`
	GrantType   string   `json:"grantType"`
	Scope       string   `json:"scope"`
	IsActive    bool     `json:"isActive"`
}

func checkAgentA2a(agent *Agent) error {
	if agent.ProtocolBinding != "" && !util.InSlice(a2aProtocolBindings, agent.ProtocolBinding) {
		return fmt.Errorf("unknown protocol binding: %s, it must be one of: %s", agent.ProtocolBinding, strings.Join(a2aProtocolBindings, ", "))
	}
	ids := map[string]bool{}
	for _, skill := range agent.Skills {
		if skill == nil || strings.TrimSpace(skill.Id) == "" || strings.TrimSpace(skill.Name) == "" {
			return fmt.Errorf("every skill of the agent needs an ID and a name")
		}
		if ids[skill.Id] {
			return fmt.Errorf("the skill ID: %s is used twice", skill.Id)
		}
		ids[skill.Id] = true
	}
	if agent.IsCardPublic && agent.Url == "" {
		return fmt.Errorf("the agent card needs the listening URL of the agent")
	}
	return nil
}

// GetAgentCard builds the A2A agent card of the agent, signed with the certificate of its application
func GetAgentCard(agent *Agent, host string) (map[string]interface{}, error) {
	_, originBackend := GetOriginFromHost(host)

	name := agent.DisplayName
	if name == "" {
		name = agent.Name
	}
	description := agent.Description
	if description == "" {
		description = name
	}
	binding := agent.ProtocolBinding
	if binding == "" {
		binding = "JSONRPC"
	}
	version := agent.Version
	if version == "" {
		version = "1.0.0"
	}
	inputModes := agent.InputModes
	if len(inputModes) == 0 {
		inputModes = []string{"text/plain"}
	}
	outputModes := agent.OutputModes
	if len(outputModes) == 0 {
		outputModes = []string{"text/plain"}
	}

	skills := []interface{}{}
	for _, skill := range agent.Skills {
		item := map[string]interface{}{
			"id":          skill.Id,
			"name":        skill.Name,
			"description": skill.Description,
			"tags":        nonNilStrings(skill.Tags),
		}
		if item["description"] == "" {
			item["description"] = skill.Name
		}
		if len(skill.Examples) > 0 {
			item["examples"] = skill.Examples
		}
		skills = append(skills, item)
	}

	scopes := map[string]interface{}{"openid": "Sign in with Casdoor"}
	card := map[string]interface{}{
		"name":        name,
		"description": description,
		"supportedInterfaces": []interface{}{
			map[string]interface{}{"url": agent.Url, "protocolBinding": binding, "protocolVersion": a2aProtocolVersion},
		},
		"version": version,
		"capabilities": map[string]interface{}{
			"streaming":         agent.Streaming,
			"pushNotifications": agent.PushNotifications,
		},
		"securitySchemes": map[string]interface{}{
			a2aOidcSchemeName: map[string]interface{}{
				"openIdConnectSecurityScheme": map[string]interface{}{
					"description":      "Tokens of the user, from Casdoor",
					"openIdConnectUrl": fmt.Sprintf("%s/.well-known/openid-configuration", originBackend),
				},
			},
			a2aClientCredentialSchemeName: map[string]interface{}{
				"oauth2SecurityScheme": map[string]interface{}{
					"description": fmt.Sprintf("Tokens of the calling agent, from Casdoor, with resource=%s", agent.Url),
					"flows": map[string]interface{}{
						"clientCredentials": map[string]interface{}{
							"tokenUrl": fmt.Sprintf("%s/api/login/oauth/access_token", originBackend),
							"scopes":   scopes,
						},
					},
					"oauth2MetadataUrl": fmt.Sprintf("%s/.well-known/oauth-authorization-server", originBackend),
				},
			},
		},
		"securityRequirements": []interface{}{
			map[string]interface{}{"schemes": map[string]interface{}{a2aOidcSchemeName: map[string]interface{}{"list": []interface{}{"openid"}}}},
			map[string]interface{}{"schemes": map[string]interface{}{a2aClientCredentialSchemeName: map[string]interface{}{"list": []interface{}{"openid"}}}},
		},
		"defaultInputModes":  toInterfaces(inputModes),
		"defaultOutputModes": toInterfaces(outputModes),
		"skills":             skills,
	}

	organization, err := getOrganization("admin", agent.Owner)
	if err != nil {
		return nil, err
	}
	if organization != nil {
		providerName := organization.DisplayName
		if providerName == "" {
			providerName = organization.Name
		}
		providerUrl := organization.WebsiteUrl
		if providerUrl == "" {
			providerUrl = originBackend
		}
		card["provider"] = map[string]interface{}{"organization": providerName, "url": providerUrl}
	}

	application, err := getApplication("admin", agent.Application)
	if err != nil {
		return nil, err
	}
	if application == nil {
		return card, nil
	}
	if application.Logo != "" {
		card["iconUrl"] = application.Logo
	}

	signature, err := signAgentCard(card, application, originBackend)
	if err != nil {
		return nil, err
	}
	if signature != nil {
		card["signatures"] = []interface{}{signature}
	}
	return card, nil
}

func nonNilStrings(values []string) []interface{} {
	if values == nil {
		return []interface{}{}
	}
	return toInterfaces(values)
}

func toInterfaces(values []string) []interface{} {
	res := []interface{}{}
	for _, value := range values {
		res = append(res, value)
	}
	return res
}

// signAgentCard computes the JWS of the card over its JSON Canonicalization Scheme (RFC 8785) form, with the
// certificate that signs the tokens of the agent's application
func signAgentCard(card map[string]interface{}, application *Application, originBackend string) (map[string]interface{}, error) {
	cert, err := GetCertByApplication(application)
	if err != nil {
		return nil, err
	}
	if cert == nil {
		return nil, nil
	}

	payload, err := getJcs(card)
	if err != nil {
		return nil, err
	}

	method := GetJwtSigningMethod(application)
	key, err := getJwtSigningKey(method, cert)
	if err != nil {
		return nil, err
	}

	header, err := json.Marshal(map[string]string{
		"alg": method.Alg(),
		"typ": "JOSE",
		"kid": cert.GetKeyId(),
		"jku": fmt.Sprintf("%s/.well-known/%s/jwks", originBackend, application.Name),
	})
	if err != nil {
		return nil, err
	}
	protected := base64.RawURLEncoding.EncodeToString(header)
	signingInput := protected + "." + base64.RawURLEncoding.EncodeToString([]byte(payload))
	signature, err := method.Sign(signingInput, key)
	if err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"protected": protected,
		"signature": base64.RawURLEncoding.EncodeToString(signature),
	}, nil
}

// getJcs serializes a JSON value with the JSON Canonicalization Scheme of RFC 8785
func getJcs(value interface{}) (string, error) {
	var sb strings.Builder
	err := writeJcs(&sb, value)
	return sb.String(), err
}

func writeJcs(sb *strings.Builder, value interface{}) error {
	switch v := value.(type) {
	case nil:
		sb.WriteString("null")
	case bool:
		sb.WriteString(strconv.FormatBool(v))
	case string:
		writeJcsString(sb, v)
	case int:
		sb.WriteString(strconv.Itoa(v))
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("JSON can't have the number: %v", v)
		}
		if v == math.Trunc(v) && math.Abs(v) < 1e21 {
			sb.WriteString(strconv.FormatFloat(v, 'f', -1, 64))
		} else {
			sb.WriteString(strconv.FormatFloat(v, 'g', -1, 64))
		}
	case []string:
		return writeJcs(sb, toInterfaces(v))
	case []interface{}:
		sb.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				sb.WriteByte(',')
			}
			if err := writeJcs(sb, item); err != nil {
				return err
			}
		}
		sb.WriteByte(']')
	case map[string]interface{}:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		// RFC 8785 orders the members by the UTF-16 code units of their names
		sort.Slice(keys, func(i, j int) bool {
			a, b := utf16.Encode([]rune(keys[i])), utf16.Encode([]rune(keys[j]))
			for k := 0; k < len(a) && k < len(b); k++ {
				if a[k] != b[k] {
					return a[k] < b[k]
				}
			}
			return len(a) < len(b)
		})
		sb.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				sb.WriteByte(',')
			}
			writeJcsString(sb, key)
			sb.WriteByte(':')
			if err := writeJcs(sb, v[key]); err != nil {
				return err
			}
		}
		sb.WriteByte('}')
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		var generic interface{}
		if err = json.Unmarshal(data, &generic); err != nil {
			return err
		}
		return writeJcs(sb, generic)
	}
	return nil
}

func writeJcsString(sb *strings.Builder, s string) {
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\b':
			sb.WriteString(`\b`)
		case '\f':
			sb.WriteString(`\f`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			if r < 0x20 {
				sb.WriteString(fmt.Sprintf(`\u%04x`, r))
			} else {
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
}

// GetPublicAgents returns the agents of the organization whose cards are published, for a registry of agent cards
func GetPublicAgents(owner string) ([]*Agent, error) {
	agents := []*Agent{}
	err := ormer.Engine.Where("owner = ? and is_card_public = ?", owner, true).Asc("name").Find(&agents)
	if err != nil {
		return nil, err
	}
	res := []*Agent{}
	for _, agent := range agents {
		if agent.GetInactiveReason() == "" {
			res = append(res, agent)
		}
	}
	return res, nil
}

func getA2aTargets(target string) []string {
	trimmed := strings.TrimSuffix(target, "/")
	return []string{trimmed, trimmed + "/"}
}

// getTargetAgent finds the agent that a token is for: by the client ID of its application (an audience) or by its
// listening URL (a resource)
func getTargetAgent(target string) (*Agent, error) {
	if target == "" {
		return nil, nil
	}
	application, err := GetApplicationByClientId(target)
	if err != nil {
		return nil, err
	}
	if application != nil {
		return GetAgentByApplication(application.Name)
	}
	if !strings.Contains(target, "://") {
		return nil, nil
	}

	agents := []*Agent{}
	targets := getA2aTargets(target)
	err = ormer.Engine.Where("url = ? or url = ?", targets[0], targets[1]).Asc("created_time").Limit(1).Find(&agents)
	if err != nil || len(agents) == 0 {
		return nil, err
	}
	return agents[0], nil
}

// getCallerAgentId tells which agent asks for the token: the agent that acts in it, or the agent whose application
// is the client
func getCallerAgentId(application *Application, actor *ActClaim) (string, error) {
	if actor != nil && actor.Agent != "" {
		return actor.Agent, nil
	}
	if application == nil {
		return "", nil
	}
	agent, err := GetAgentByApplication(application.Name)
	if err != nil || agent == nil {
		return "", err
	}
	return agent.GetId(), nil
}

// checkA2aCaller refuses a token for an agent that is disabled, or that the calling agent isn't allowed to call
func checkA2aCaller(application *Application, actor *ActClaim, target string) (*TokenError, error) {
	agent, err := getTargetAgent(target)
	if err != nil || agent == nil {
		return nil, err
	}
	if reason := agent.GetInactiveReason(); reason != "" {
		return &TokenError{Error: InvalidTarget, ErrorDescription: reason}, nil
	}
	if len(agent.AllowedCallers) == 0 {
		return nil, nil
	}

	caller, err := getCallerAgentId(application, actor)
	if err != nil {
		return nil, err
	}
	if caller == agent.GetId() {
		return nil, nil
	}
	for _, allowed := range agent.AllowedCallers {
		if !strings.Contains(allowed, "/") {
			allowed = util.GetId(agent.Owner, allowed)
		}
		if caller != "" && allowed == caller {
			return nil, nil
		}
	}

	if caller == "" {
		caller = fmt.Sprintf("the application: %s", application.Name)
	} else {
		caller = fmt.Sprintf("the agent: %s", caller)
	}
	return &TokenError{
		Error:            InvalidTarget,
		ErrorDescription: fmt.Sprintf("%s may not call the agent: %s, it isn't in the allowed callers", caller, agent.GetId()),
	}, nil
}

// GetAgentCalls lists the latest tokens issued to call the agent
func GetAgentCalls(agent *Agent) ([]*AgentCall, error) {
	targets := []string{}
	if agent.Url != "" {
		targets = append(targets, getA2aTargets(agent.Url)...)
	}
	application, err := getApplication("admin", agent.Application)
	if err != nil {
		return nil, err
	}
	if application != nil && application.ClientId != "" {
		targets = append(targets, application.ClientId)
	}
	res := []*AgentCall{}
	if len(targets) == 0 {
		return res, nil
	}

	tokens := []*Token{}
	err = ormer.Engine.In("resource", targets).Desc("created_time").Limit(100).Find(&tokens)
	if err != nil {
		return nil, err
	}

	for _, token := range tokens {
		call := &AgentCall{
			CreatedTime: token.CreatedTime,
			Application: token.Application,
			GrantType:   token.GrantType,
			Scope:       token.Scope,
			Chain:       []string{},
		}
		if token.User != "" && token.User != token.Application {
			call.User = util.GetId(token.Organization, token.User)
		}
		for actor := token.GetActor(); actor != nil; actor = actor.Act {
			if actor.Agent != "" {
				call.Chain = append(call.Chain, actor.Agent)
			} else {
				call.Chain = append(call.Chain, actor.Sub)
			}
		}
		if len(call.Chain) > 0 {
			call.Caller = call.Chain[0]
		} else {
			tokenApplication, err := getApplication("admin", token.Application)
			if err != nil {
				return nil, err
			}
			call.Caller, err = getCallerAgentId(tokenApplication, nil)
			if err != nil {
				return nil, err
			}
			if call.Caller == "" {
				call.Caller = token.Application
			}
		}
		isExpired, _ := util.IsTokenExpired(token.CreatedTime, token.ExpiresIn)
		call.IsActive = token.ExpiresIn > 0 && !isExpired && !token.IsTokenUsedUp()
		res = append(res, call)
	}
	return res, nil
}
