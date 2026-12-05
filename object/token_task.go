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
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// TaskTokenOptions narrow the token of a token exchange to one task: what it may do (RFC 9396 authorization_details),
// for how long and how many times. A task token has no refresh token.
type TaskTokenOptions struct {
	AuthorizationDetails string
	ExpiresIn            int
	MaxUses              int
}

func (options *TaskTokenOptions) isTask() bool {
	return options != nil && (options.ExpiresIn > 0 || options.MaxUses > 0)
}

// applyTo shortens the lifetime of a new token and drops its refresh token when it is for one task
func (options *TaskTokenOptions) applyTo(token *Token) {
	if options == nil {
		return
	}
	if options.ExpiresIn > 0 && options.ExpiresIn < token.ExpiresIn {
		token.ExpiresIn = options.ExpiresIn
	}
	if options.isTask() {
		token.RefreshToken = ""
	}
}

// ParseTaskTokenOptions reads the task parameters of a token exchange request
func ParseTaskTokenOptions(authorizationDetails string, expiresIn string, maxUses string) (*TaskTokenOptions, *TokenError) {
	options := &TaskTokenOptions{AuthorizationDetails: strings.TrimSpace(authorizationDetails)}
	if expiresIn != "" {
		value, err := strconv.Atoi(expiresIn)
		if err != nil || value <= 0 {
			return nil, &TokenError{Error: InvalidRequest, ErrorDescription: "expires_in must be a positive number of seconds"}
		}
		options.ExpiresIn = value
	}
	if maxUses != "" {
		value, err := strconv.Atoi(maxUses)
		if err != nil || value <= 0 {
			return nil, &TokenError{Error: InvalidRequest, ErrorDescription: "max_uses must be a positive number"}
		}
		options.MaxUses = value
	}
	return options, nil
}

// ConsumeUse counts one use of a task token, and tells whether the token still had a use left
func (token *Token) ConsumeUse() (bool, error) {
	if token == nil || token.MaxUses <= 0 {
		return true, nil
	}
	affected, err := ormer.Engine.Where("owner = ? and name = ? and use_count < ?", token.Owner, token.Name, token.MaxUses).Incr("use_count").Update(&Token{})
	if err != nil {
		return false, err
	}
	if affected == 0 {
		return false, nil
	}
	token.UseCount++
	return true, nil
}

// takeRemainingUses uses up what is left of a task token, for a token exchanged from it: the new token gets the uses
// instead, so that handing a task on to another agent never adds uses. It returns how many uses were left, or 0.
func (token *Token) takeRemainingUses() (int, error) {
	for i := 0; i < 5; i++ {
		remaining := token.MaxUses - token.UseCount
		if remaining <= 0 {
			return 0, nil
		}
		affected, err := ormer.Engine.Where("owner = ? and name = ? and use_count = ?", token.Owner, token.Name, token.UseCount).Cols("use_count").Update(&Token{UseCount: token.MaxUses})
		if err != nil {
			return 0, err
		}
		if affected > 0 {
			token.UseCount = token.MaxUses
			return remaining, nil
		}

		// another request used the token meanwhile, read it again
		current, err := getTokenByOwnerAndName(token.Owner, token.Name)
		if err != nil {
			return 0, err
		}
		if current == nil {
			return 0, nil
		}
		token.UseCount = current.UseCount
	}
	return 0, nil
}

func getTokenByOwnerAndName(owner string, name string) (*Token, error) {
	token := Token{Owner: owner, Name: name}
	existed, err := ormer.Engine.Get(&token)
	if err != nil || !existed {
		return nil, err
	}
	return &token, nil
}

// getTokenRemainingSeconds is how long a token stays valid, 0 when it has expired
func getTokenRemainingSeconds(token *Token) int {
	createdTime, err := time.Parse(time.RFC3339, token.CreatedTime)
	if err != nil {
		return token.ExpiresIn
	}
	remaining := int(time.Until(createdTime.Add(time.Duration(token.ExpiresIn) * time.Second)).Seconds())
	if remaining < 0 {
		return 0
	}
	return remaining
}

// getDelegationDepth counts the agents that act in a chain of delegation
func getDelegationDepth(actor *ActClaim) int {
	depth := 0
	for ; actor != nil; actor = actor.Act {
		depth++
	}
	return depth
}

// checkDelegationDepth applies the limits of the requesting application and of the application the token is for
func checkDelegationDepth(actor *ActClaim, applications ...*Application) *TokenError {
	depth := getDelegationDepth(actor)
	for _, application := range applications {
		if application == nil || application.MaxDelegationDepth <= 0 {
			continue
		}
		if depth > application.MaxDelegationDepth {
			return &TokenError{
				Error:            InvalidGrant,
				ErrorDescription: fmt.Sprintf("the chain of delegation would have %d agents, but the application: %s allows at most %d", depth, application.Name, application.MaxDelegationDepth),
			}
		}
	}
	return nil
}

// isNarrowerValue tells whether a requested value asks for no more than the granted one: the same value, a subset of
// a granted array, or an object that keeps every field of the granted object and narrows it
func isNarrowerValue(requested interface{}, granted interface{}) bool {
	switch grantedValue := granted.(type) {
	case []interface{}:
		requestedItems, ok := requested.([]interface{})
		if !ok {
			requestedItems = []interface{}{requested}
		}
		for _, item := range requestedItems {
			found := false
			for _, grantedItem := range grantedValue {
				if reflect.DeepEqual(item, grantedItem) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	case map[string]interface{}:
		requestedObject, ok := requested.(map[string]interface{})
		return ok && isNarrowerDetail(requestedObject, grantedValue)
	default:
		return reflect.DeepEqual(requested, granted)
	}
}

// isNarrowerDetail tells whether a requested authorization detail is covered by a granted one: it keeps every field of
// the granted detail, with the same or a narrower value, and may add fields that restrict it further
func isNarrowerDetail(requested map[string]interface{}, granted map[string]interface{}) bool {
	for key, grantedValue := range granted {
		requestedValue, ok := requested[key]
		if !ok || !isNarrowerValue(requestedValue, grantedValue) {
			return false
		}
	}
	return true
}

// getTaskAuthorizationDetails finds the authorization details of an exchanged token. The token keeps those of the
// subject token when none are requested. Requested details must be covered by those of the subject token, or, when
// the subject token has none, be of the types the application accepts.
func getTaskAuthorizationDetails(application *Application, subjectDetails string, requestedDetails string) (string, *TokenError) {
	if requestedDetails == "" {
		return subjectDetails, nil
	}
	if subjectDetails == "" {
		return parseAuthorizationDetails(requestedDetails, application)
	}
	if len(requestedDetails) > maxAuthorizationDetailsBytes {
		return "", &TokenError{Error: "invalid_authorization_details", ErrorDescription: fmt.Sprintf("authorization_details can have at most %d bytes", maxAuthorizationDetailsBytes)}
	}

	requested := []map[string]interface{}{}
	if err := json.Unmarshal([]byte(requestedDetails), &requested); err != nil || len(requested) == 0 {
		return "", &TokenError{Error: "invalid_authorization_details", ErrorDescription: "authorization_details must be a JSON array of objects"}
	}
	granted := []map[string]interface{}{}
	if err := json.Unmarshal([]byte(subjectDetails), &granted); err != nil {
		return "", &TokenError{Error: InvalidGrant, ErrorDescription: "the authorization details of subject_token are not valid"}
	}

	for i, detail := range requested {
		if detailType, _ := detail["type"].(string); detailType == "" {
			return "", &TokenError{Error: "invalid_authorization_details", ErrorDescription: "every authorization detail needs a type"}
		}
		covered := false
		for _, grantedDetail := range granted {
			if isNarrowerDetail(detail, grantedDetail) {
				covered = true
				break
			}
		}
		if !covered {
			return "", &TokenError{Error: "invalid_authorization_details", ErrorDescription: fmt.Sprintf("authorization detail %d asks for more than subject_token allows", i+1)}
		}
	}

	data, _ := json.Marshal(requested)
	return string(data), nil
}

// applyTaskOptions narrows an exchanged token to its task. A token exchanged from a task token or from a delegated
// token never outlives it, and takes over what is left of its uses.
func applyTaskOptions(options *TaskTokenOptions, subjectRecord *Token) (*TaskTokenOptions, *TokenError, error) {
	result := &TaskTokenOptions{}
	if options != nil {
		*result = *options
	}
	if subjectRecord == nil {
		return result, nil, nil
	}

	if subjectRecord.MaxUses > 0 || subjectRecord.Actor != "" {
		remaining := getTokenRemainingSeconds(subjectRecord)
		if remaining <= 0 {
			return nil, &TokenError{Error: InvalidGrant, ErrorDescription: "subject_token has expired"}, nil
		}
		if result.ExpiresIn == 0 || result.ExpiresIn > remaining {
			result.ExpiresIn = remaining
		}
	}

	if subjectRecord.MaxUses > 0 {
		remainingUses, err := subjectRecord.takeRemainingUses()
		if err != nil {
			return nil, nil, err
		}
		if remainingUses <= 0 {
			return nil, &TokenError{Error: InvalidGrant, ErrorDescription: "subject_token has been used up"}, nil
		}
		if result.MaxUses == 0 || result.MaxUses > remainingUses {
			result.MaxUses = remainingUses
		}
	}
	return result, nil, nil
}

// IsTokenUsedUp tells whether a task token has no use left, without using it
func (token *Token) IsTokenUsedUp() bool {
	return token != nil && token.MaxUses > 0 && token.UseCount >= token.MaxUses
}

// getSubjectTokenRecord finds the token record of a Casdoor subject token
func getSubjectTokenRecord(subjectToken string, subjectTokenType string) (*Token, error) {
	if subjectTokenType == "urn:ietf:params:oauth:token-type:id_token" {
		return GetTokenByIdToken(subjectToken)
	}
	return GetTokenByAccessToken(subjectToken)
}
