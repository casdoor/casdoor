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
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

const authzenMaxEvaluations = 1000

func (c *ApiController) authzenError(status int, message string) {
	c.Ctx.Output.Status = status
	c.Data["json"] = map[string]string{"error": message}
	c.ServeJSON()
}

// getAuthzenEvaluator authenticates the policy enforcement point by an access token of its application from the
// client credentials grant, or by its client ID and secret, and loads the permissions of its organization
func (c *ApiController) getAuthzenEvaluator() *object.AuthzenEvaluator {
	if requestId := c.Ctx.Request.Header.Get("X-Request-ID"); requestId != "" {
		c.Ctx.Output.Header("X-Request-ID", requestId)
	}

	application, status, message := c.getRequestingApplication()
	if status != 0 {
		c.authzenError(status, message)
		return nil
	}
	if application == nil || application.Organization == "" {
		c.Ctx.Output.Header("WWW-Authenticate", `Bearer realm="authzen"`)
		c.authzenError(http.StatusUnauthorized, "the application of the policy enforcement point is required: an access token from the client credentials grant, or the client ID and secret with Basic authentication")
		return nil
	}

	evaluator, err := object.NewAuthzenEvaluator(application)
	if err != nil {
		c.authzenError(http.StatusInternalServerError, err.Error())
		return nil
	}
	return evaluator
}

// AuthzenEvaluation
// @Title AuthzenEvaluation
// @Tag AuthZEN API
// @Description the OpenID AuthZEN access evaluation: may the subject do the action on the resource
// @Param   body    body   object.AuthzenEvaluation  true        "subject, resource, action and context"
// @Success 200 {object} object.AuthzenDecision The Response object
// @router /authzen/access/v1/evaluation [post]
func (c *ApiController) AuthzenEvaluation() {
	evaluator := c.getAuthzenEvaluator()
	if evaluator == nil {
		return
	}

	var evaluation object.AuthzenEvaluation
	if err := json.Unmarshal(c.Ctx.Input.RequestBody, &evaluation); err != nil {
		c.authzenError(http.StatusBadRequest, err.Error())
		return
	}
	decision, err := evaluator.Evaluate(&evaluation)
	if err != nil {
		c.authzenError(http.StatusBadRequest, err.Error())
		return
	}
	c.Data["json"] = decision
	c.ServeJSON()
}

// AuthzenEvaluations
// @Title AuthzenEvaluations
// @Tag AuthZEN API
// @Description the OpenID AuthZEN access evaluations: many evaluations in one request
// @Param   body    body   object.AuthzenEvaluationsRequest  true        "defaults, evaluations and options"
// @Success 200 {object} object.AuthzenDecision The Response object
// @router /authzen/access/v1/evaluations [post]
func (c *ApiController) AuthzenEvaluations() {
	evaluator := c.getAuthzenEvaluator()
	if evaluator == nil {
		return
	}

	var request object.AuthzenEvaluationsRequest
	if err := json.Unmarshal(c.Ctx.Input.RequestBody, &request); err != nil {
		c.authzenError(http.StatusBadRequest, err.Error())
		return
	}

	// without evaluations, the request is one evaluation
	if len(request.Evaluations) == 0 {
		decision, err := evaluator.Evaluate(&request.AuthzenEvaluation)
		if err != nil {
			c.authzenError(http.StatusBadRequest, err.Error())
			return
		}
		c.Data["json"] = decision
		c.ServeJSON()
		return
	}
	if len(request.Evaluations) > authzenMaxEvaluations {
		c.authzenError(http.StatusBadRequest, fmt.Sprintf("at most %d evaluations can be in one request", authzenMaxEvaluations))
		return
	}

	decisions, err := evaluator.EvaluateAll(&request)
	if err != nil {
		c.authzenError(http.StatusBadRequest, err.Error())
		return
	}
	c.Data["json"] = map[string]interface{}{"evaluations": decisions}
	c.ServeJSON()
}

func (c *ApiController) authzenSearch(kind string) {
	evaluator := c.getAuthzenEvaluator()
	if evaluator == nil {
		return
	}

	var request object.AuthzenSearchRequest
	if err := json.Unmarshal(c.Ctx.Input.RequestBody, &request); err != nil {
		c.authzenError(http.StatusBadRequest, err.Error())
		return
	}
	response, err := evaluator.Search(kind, &request)
	if err != nil {
		c.authzenError(http.StatusBadRequest, err.Error())
		return
	}
	c.Data["json"] = response
	c.ServeJSON()
}

// AuthzenSearchSubject
// @Title AuthzenSearchSubject
// @Tag AuthZEN API
// @Description the OpenID AuthZEN subject search: which users may do the action on the resource
// @Param   body    body   object.AuthzenSearchRequest  true        "resource, action, the subject type and page"
// @Success 200 {object} object.AuthzenSearchResponse The Response object
// @router /authzen/access/v1/search/subject [post]
func (c *ApiController) AuthzenSearchSubject() {
	c.authzenSearch("subject")
}

// AuthzenSearchResource
// @Title AuthzenSearchResource
// @Tag AuthZEN API
// @Description the OpenID AuthZEN resource search: which resources the subject may do the action on
// @Param   body    body   object.AuthzenSearchRequest  true        "subject, action, the resource type and page"
// @Success 200 {object} object.AuthzenSearchResponse The Response object
// @router /authzen/access/v1/search/resource [post]
func (c *ApiController) AuthzenSearchResource() {
	c.authzenSearch("resource")
}

// AuthzenSearchAction
// @Title AuthzenSearchAction
// @Tag AuthZEN API
// @Description the OpenID AuthZEN action search: which actions the subject may do on the resource
// @Param   body    body   object.AuthzenSearchRequest  true        "subject, resource and page"
// @Success 200 {object} object.AuthzenSearchResponse The Response object
// @router /authzen/access/v1/search/action [post]
func (c *ApiController) AuthzenSearchAction() {
	c.authzenSearch("action")
}

// GetAuthzenConfiguration
// @Title GetAuthzenConfiguration
// @Tag AuthZEN API
// @Description the OpenID AuthZEN policy decision point metadata
// @Success 200 {object} controllers.Response The Response object
// @router /.well-known/authzen-configuration [get]
func (c *RootController) GetAuthzenConfiguration() {
	_, originBackend := object.GetOriginFromHost(c.Ctx.Request.Host)
	c.Data["json"] = map[string]interface{}{
		"policy_decision_point":       originBackend,
		"access_evaluation_endpoint":  fmt.Sprintf("%s/api/authzen/access/v1/evaluation", originBackend),
		"access_evaluations_endpoint": fmt.Sprintf("%s/api/authzen/access/v1/evaluations", originBackend),
		"search_subject_endpoint":     fmt.Sprintf("%s/api/authzen/access/v1/search/subject", originBackend),
		"search_resource_endpoint":    fmt.Sprintf("%s/api/authzen/access/v1/search/resource", originBackend),
		"search_action_endpoint":      fmt.Sprintf("%s/api/authzen/access/v1/search/action", originBackend),
	}
	c.ServeJSON()
}

// getRequestingApplication authenticates a client by an access token of its application from the client credentials
// grant, or by its client ID and secret with Basic authentication. It returns the HTTP status and message of an error,
// or a nil application when the request names no client.
func (c *ApiController) getRequestingApplication() (*object.Application, int, string) {
	if scheme, value, ok := strings.Cut(c.Ctx.Request.Header.Get("Authorization"), " "); ok && strings.EqualFold(scheme, "Bearer") {
		token, err := object.GetTokenByAccessToken(value)
		if err != nil {
			return nil, http.StatusInternalServerError, err.Error()
		}
		if token == nil || token.GrantType != "client_credentials" {
			return nil, http.StatusUnauthorized, "the access token must be issued to the application with the client credentials grant"
		}
		if isExpired, _ := util.IsTokenExpired(token.CreatedTime, token.ExpiresIn); isExpired || token.ExpiresIn <= 0 {
			return nil, http.StatusUnauthorized, "the access token has expired"
		}
		application, err := object.GetApplication(util.GetId("admin", token.Application))
		if err != nil {
			return nil, http.StatusInternalServerError, err.Error()
		}
		return application, 0, ""
	}
	if clientId, clientSecret, ok := c.getClientBasicAuth(); ok {
		application, err := object.GetApplicationByClientId(clientId)
		if err != nil {
			return nil, http.StatusInternalServerError, err.Error()
		}
		if application != nil && !application.IsClientSecretValid(clientSecret) {
			application = nil
		}
		return application, 0, ""
	}
	return nil, 0, ""
}
