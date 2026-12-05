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
	"sort"
	"strconv"
	"strings"

	"github.com/casbin/casbin/v2"
	"github.com/casdoor/casdoor/util"
)

// The OpenID AuthZEN Authorization API 1.0: a policy enforcement point (an API, an MCP server, a RAG retriever) asks
// Casdoor whether a subject may do an action on a resource, and Casdoor decides with the permissions of the
// organization of the calling application.

type AuthzenEntity struct {
	Type       string                 `json:"type"`
	Id         string                 `json:"id"`
	Properties map[string]interface{} `json:"properties,omitempty"`
}

type AuthzenAction struct {
	Name       string                 `json:"name"`
	Properties map[string]interface{} `json:"properties,omitempty"`
}

type AuthzenEvaluation struct {
	Subject  *AuthzenEntity         `json:"subject,omitempty"`
	Resource *AuthzenEntity         `json:"resource,omitempty"`
	Action   *AuthzenAction         `json:"action,omitempty"`
	Context  map[string]interface{} `json:"context,omitempty"`
}

type AuthzenDecision struct {
	Decision bool                   `json:"decision"`
	Context  map[string]interface{} `json:"context,omitempty"`
}

type AuthzenEvaluationsRequest struct {
	AuthzenEvaluation
	Evaluations []*AuthzenEvaluation `json:"evaluations"`
	Options     map[string]string    `json:"options,omitempty"`
}

type AuthzenPage struct {
	Token string `json:"token,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

type AuthzenSearchRequest struct {
	AuthzenEvaluation
	Page *AuthzenPage `json:"page,omitempty"`
}

type AuthzenPageResult struct {
	NextToken string `json:"next_token"`
	Count     int    `json:"count"`
	Total     int    `json:"total"`
}

type AuthzenSearchResponse struct {
	Results []interface{}      `json:"results"`
	Page    *AuthzenPageResult `json:"page"`
}

const (
	authzenDefaultPageLimit = 50
	authzenMaxPageLimit     = 1000
	// at most this many candidates are evaluated in one search
	authzenMaxCandidates = 10000
)

// authzenModel is the enforcer of one model and adapter of the organization's permissions, with where the request
// and policy fields are
type authzenModel struct {
	enforcer      *casbin.Enforcer
	requestTokens []string
	policyTokens  []string
	matcher       string
}

type AuthzenEvaluator struct {
	owner  string
	models []*authzenModel
	// tools of MCP servers, checked by their own rules, see getMcpToolDecision
	application *Application
}

// NewAuthzenEvaluator loads the enabled permissions of the organization, one enforcer for each model and adapter
func NewAuthzenEvaluator(application *Application) (*AuthzenEvaluator, error) {
	evaluator := &AuthzenEvaluator{owner: application.Organization, application: application}

	permissions, err := GetPermissions(application.Organization)
	if err != nil {
		return nil, err
	}
	permissions = getEnabledPermissions(permissions)

	groups := GroupPermissionsByModelAdapter(permissions)
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		permissionIds := groups[key]
		firstPermission, err := GetPermission(permissionIds[0])
		if err != nil {
			return nil, err
		}
		if firstPermission == nil {
			continue
		}
		enforcer, err := getEnforcingPermissionEnforcer(firstPermission, permissionIds...)
		if err != nil {
			return nil, err
		}

		m := &authzenModel{enforcer: enforcer}
		casbinModel := enforcer.GetModel()
		if assertion, ok := casbinModel["r"]["r"]; ok {
			m.requestTokens = assertion.Tokens
		}
		if assertion, ok := casbinModel["p"]["p"]; ok {
			m.policyTokens = assertion.Tokens
		}
		if assertion, ok := casbinModel["m"]["m"]; ok {
			m.matcher = assertion.Value
		}
		evaluator.models = append(evaluator.models, m)
	}
	return evaluator, nil
}

func getTokenField(token string) string {
	if i := strings.LastIndex(token, "_"); i >= 0 {
		return token[i+1:]
	}
	return token
}

// getAuthzenSubjectId names a subject the way permissions do: users and groups as <organization>/<name>
func (evaluator *AuthzenEvaluator) getAuthzenSubjectId(subject *AuthzenEntity) string {
	if subject == nil {
		return ""
	}
	id := strings.TrimSpace(subject.Id)
	if id == "" {
		return ""
	}
	if (subject.Type == "" || subject.Type == "user" || subject.Type == "group") && !strings.Contains(id, "/") {
		return util.GetId(evaluator.owner, id)
	}
	return id
}

func getAuthzenEnforceValue(id string, properties map[string]interface{}, field string, matcher string) interface{} {
	// an ABAC model reads the fields of r.sub or r.obj, it gets the properties with the id
	if len(properties) > 0 && strings.Contains(matcher, "r."+field+".") {
		value := map[string]interface{}{}
		for key, property := range properties {
			value[key] = property
		}
		if _, ok := value["Id"]; !ok {
			value["Id"] = id
		}
		return value
	}
	return id
}

func getAuthzenDomain(evaluation *AuthzenEvaluation) string {
	for _, properties := range []map[string]interface{}{evaluation.Context, getEntityProperties(evaluation.Resource), getEntityProperties(evaluation.Subject)} {
		if domain, ok := properties["domain"].(string); ok && domain != "" {
			return domain
		}
	}
	return ""
}

func getEntityProperties(entity *AuthzenEntity) map[string]interface{} {
	if entity == nil {
		return nil
	}
	return entity.Properties
}

// getRequest builds the Casbin request of a model from an evaluation
func (m *authzenModel) getRequest(subjectId string, evaluation *AuthzenEvaluation) ([]interface{}, error) {
	tokens := m.requestTokens
	if len(tokens) == 0 {
		tokens = []string{"r_sub", "r_obj", "r_act"}
	}

	request := []interface{}{}
	for _, token := range tokens {
		switch getTokenField(token) {
		case "sub":
			request = append(request, getAuthzenEnforceValue(subjectId, getEntityProperties(evaluation.Subject), "sub", m.matcher))
		case "obj":
			resourceId := ""
			if evaluation.Resource != nil {
				resourceId = evaluation.Resource.Id
			}
			request = append(request, getAuthzenEnforceValue(resourceId, getEntityProperties(evaluation.Resource), "obj", m.matcher))
		case "act":
			actionName := ""
			if evaluation.Action != nil {
				actionName = evaluation.Action.Name
			}
			request = append(request, actionName)
		case "dom":
			request = append(request, getAuthzenDomain(evaluation))
		default:
			field := getTokenField(token)
			value, ok := evaluation.Context[field]
			if !ok {
				return nil, fmt.Errorf("the model needs the request field: %s, give it in context", field)
			}
			request = append(request, value)
		}
	}
	return util.InterfaceToEnforceArray(request), nil
}

// Evaluate decides one evaluation: it is permitted when the permissions of any model allow it
func (evaluator *AuthzenEvaluator) Evaluate(evaluation *AuthzenEvaluation) (*AuthzenDecision, error) {
	if evaluation.Subject == nil || evaluation.Resource == nil || evaluation.Action == nil {
		return nil, fmt.Errorf("subject, resource and action are required")
	}
	if evaluation.Resource.Type == AuthzenMcpToolType {
		return evaluator.getMcpToolDecision(evaluation)
	}

	subjectId := evaluator.getAuthzenSubjectId(evaluation.Subject)
	if subjectId == "" {
		return nil, fmt.Errorf("subject.id is required")
	}

	if evaluation.Subject.Type == "" || evaluation.Subject.Type == "user" {
		user, err := GetUser(subjectId)
		if err != nil {
			return nil, err
		}
		if user != nil && (user.IsForbidden || user.IsDeleted) {
			return getAuthzenDeny("the user is forbidden"), nil
		}
	}

	for _, m := range evaluator.models {
		request, err := m.getRequest(subjectId, evaluation)
		if err != nil {
			return nil, err
		}
		allowed, explain, err := m.enforcer.EnforceEx(request...)
		if err != nil {
			return nil, err
		}
		if allowed {
			decision := &AuthzenDecision{Decision: true}
			if len(explain) >= 6 && explain[5] != "" {
				decision.Context = map[string]interface{}{"permission": explain[5]}
			}
			return decision, nil
		}
	}
	return getAuthzenDeny(fmt.Sprintf("no permission of the organization: %s allows it", evaluator.owner)), nil
}

func getAuthzenDeny(reason string) *AuthzenDecision {
	return &AuthzenDecision{Decision: false, Context: map[string]interface{}{"reason_admin": map[string]string{"en": reason}}}
}

// mergeAuthzenEvaluation fills an item of a boxcar request with the defaults of the request
func mergeAuthzenEvaluation(defaults *AuthzenEvaluation, item *AuthzenEvaluation) *AuthzenEvaluation {
	result := *item
	if result.Subject == nil {
		result.Subject = defaults.Subject
	}
	if result.Resource == nil {
		result.Resource = defaults.Resource
	}
	if result.Action == nil {
		result.Action = defaults.Action
	}
	if result.Context == nil {
		result.Context = defaults.Context
	}
	return &result
}

// EvaluateAll decides the evaluations of a boxcar request, with the semantic of options.evaluations_semantic
func (evaluator *AuthzenEvaluator) EvaluateAll(request *AuthzenEvaluationsRequest) ([]*AuthzenDecision, error) {
	semantic := request.Options["evaluations_semantic"]
	if semantic == "" {
		semantic = "execute_all"
	}
	if semantic != "execute_all" && semantic != "deny_on_first_deny" && semantic != "permit_on_first_permit" {
		return nil, fmt.Errorf("unknown evaluations_semantic: %s", semantic)
	}

	decisions := []*AuthzenDecision{}
	for _, item := range request.Evaluations {
		if item == nil {
			item = &AuthzenEvaluation{}
		}
		evaluation := mergeAuthzenEvaluation(&request.AuthzenEvaluation, item)
		decision, err := evaluator.Evaluate(evaluation)
		if err != nil {
			decision = getAuthzenDeny(err.Error())
			decision.Context["error"] = map[string]interface{}{"status": 400, "message": err.Error()}
		}
		decisions = append(decisions, decision)
		if (semantic == "deny_on_first_deny" && !decision.Decision) || (semantic == "permit_on_first_permit" && decision.Decision) {
			break
		}
	}
	return decisions, nil
}

func addUniqueString(values *[]string, seen map[string]bool, value string) {
	if value == "" || seen[value] {
		return
	}
	seen[value] = true
	*values = append(*values, value)
}

func (m *authzenModel) getPolicyIndex(field string) int {
	for i, token := range m.policyTokens {
		if getTokenField(token) == field {
			return i
		}
	}
	return -1
}

// getSubjectCandidates lists the users that may be allowed: those named by policies or roles, or all users of the
// organization when a policy names users with a wildcard
func (evaluator *AuthzenEvaluator) getSubjectCandidates() ([]string, error) {
	type userName struct {
		Owner string
		Name  string
	}
	users := []*userName{}
	err := ormer.Engine.Table("user").Where("owner = ? and is_deleted = ?", evaluator.owner, false).Cols("owner", "name").Asc("name").Limit(authzenMaxCandidates).Find(&users)
	if err != nil {
		return nil, err
	}
	allUsers := []string{}
	isUser := map[string]bool{}
	for _, user := range users {
		id := util.GetId(user.Owner, user.Name)
		allUsers = append(allUsers, id)
		isUser[id] = true
	}

	named := map[string]bool{}
	for _, m := range evaluator.models {
		subIndex := m.getPolicyIndex("sub")
		policies := m.enforcer.GetPolicy()
		for _, policy := range policies {
			if subIndex < 0 || subIndex >= len(policy) {
				continue
			}
			if strings.Contains(policy[subIndex], "*") {
				return allUsers, nil
			}
			named[policy[subIndex]] = true
		}
		groupings := m.enforcer.GetGroupingPolicy()
		for _, grouping := range groupings {
			if len(grouping) > 0 {
				named[grouping[0]] = true
			}
		}
	}

	candidates := []string{}
	for _, id := range allUsers {
		if named[id] {
			candidates = append(candidates, id)
		}
	}
	// when there are more users than were scanned, a named one beyond them may be a user, not a role
	if len(users) >= authzenMaxCandidates {
		for id := range named {
			if isUser[id] || !strings.HasPrefix(id, evaluator.owner+"/") {
				continue
			}
			user, err := GetUser(id)
			if err != nil {
				return nil, err
			}
			if user != nil {
				candidates = append(candidates, id)
			}
		}
	}
	return candidates, nil
}

// getPolicyCandidates lists the distinct values of one policy field, plus the actions and resources of the permissions
func (evaluator *AuthzenEvaluator) getPolicyCandidates(field string) []string {
	values := []string{}
	seen := map[string]bool{}
	for _, m := range evaluator.models {
		index := m.getPolicyIndex(field)
		policies := m.enforcer.GetPolicy()
		for _, policy := range policies {
			if index >= 0 && index < len(policy) {
				addUniqueString(&values, seen, policy[index])
			}
		}
	}
	sort.Strings(values)
	if len(values) > authzenMaxCandidates {
		values = values[:authzenMaxCandidates]
	}
	return values
}

func getAuthzenPage(page *AuthzenPage) (int, int, error) {
	offset := 0
	limit := authzenDefaultPageLimit
	if page != nil {
		if page.Token != "" {
			value, err := strconv.Atoi(page.Token)
			if err != nil || value < 0 {
				return 0, 0, fmt.Errorf("page.token is not valid")
			}
			offset = value
		}
		if page.Limit > 0 {
			limit = page.Limit
		}
	}
	if limit > authzenMaxPageLimit {
		limit = authzenMaxPageLimit
	}
	return offset, limit, nil
}

// Search finds the subjects, resources or actions (kind) that the evaluation permits for the rest of it
func (evaluator *AuthzenEvaluator) Search(kind string, request *AuthzenSearchRequest) (*AuthzenSearchResponse, error) {
	offset, limit, err := getAuthzenPage(request.Page)
	if err != nil {
		return nil, err
	}

	var candidates []string
	switch kind {
	case "subject":
		if request.Resource == nil || request.Action == nil {
			return nil, fmt.Errorf("resource and action are required")
		}
		candidates, err = evaluator.getSubjectCandidates()
		if err != nil {
			return nil, err
		}
	case "resource":
		if request.Subject == nil || request.Action == nil {
			return nil, fmt.Errorf("subject and action are required")
		}
		candidates = evaluator.getPolicyCandidates("obj")
	case "action":
		if request.Subject == nil || request.Resource == nil {
			return nil, fmt.Errorf("subject and resource are required")
		}
		candidates = evaluator.getPolicyCandidates("act")
	default:
		return nil, fmt.Errorf("unknown search: %s", kind)
	}

	matched := []interface{}{}
	for _, candidate := range candidates {
		evaluation := request.AuthzenEvaluation
		var result interface{}
		switch kind {
		case "subject":
			subjectType := "user"
			if request.Subject != nil && request.Subject.Type != "" {
				subjectType = request.Subject.Type
			}
			entity := &AuthzenEntity{Type: subjectType, Id: candidate}
			evaluation.Subject = entity
			result = entity
		case "resource":
			resourceType := ""
			if request.Resource != nil {
				resourceType = request.Resource.Type
			}
			entity := &AuthzenEntity{Type: resourceType, Id: candidate}
			evaluation.Resource = entity
			result = entity
		case "action":
			action := &AuthzenAction{Name: candidate}
			evaluation.Action = action
			result = action
		}

		decision, err := evaluator.Evaluate(&evaluation)
		if err != nil {
			return nil, err
		}
		if decision.Decision {
			matched = append(matched, result)
		}
	}

	response := &AuthzenSearchResponse{Results: []interface{}{}, Page: &AuthzenPageResult{Total: len(matched)}}
	if offset < len(matched) {
		end := offset + limit
		if end > len(matched) {
			end = len(matched)
		}
		response.Results = matched[offset:end]
		if end < len(matched) {
			response.Page.NextToken = strconv.Itoa(end)
		}
	}
	response.Page.Count = len(response.Results)
	return response, nil
}
