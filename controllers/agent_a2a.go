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

	"github.com/casdoor/casdoor/object"
)

func (c *ApiController) serveRawJson(status int, value interface{}) {
	c.Ctx.Output.Status = status
	c.Data["json"] = value
	c.ServeJSON()
}

// GetAgentCard
// @Title GetAgentCard
// @Tag Agent API
// @Description the A2A agent card of an agent, signed by Casdoor. Anyone can get a published card, an administrator of the organization can preview the others.
// @Param   id     query    string  true        "The id ( owner/name ) of the agent"
// @Success 200 {object} object.Agent The agent card
// @router /get-agent-card [get]
func (c *ApiController) GetAgentCard() {
	id := c.Ctx.Input.Query("id")
	agent, err := object.GetAgent(id)
	if err != nil {
		c.serveRawJson(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	isVisible := agent != nil && agent.IsCardPublic && agent.GetInactiveReason() == ""
	if agent != nil && !isVisible {
		isVisible = c.IsAdminOfOrganization(agent.Owner)
	}
	if !isVisible {
		c.serveRawJson(http.StatusNotFound, map[string]string{"error": fmt.Sprintf("the agent card: %s is not published", id)})
		return
	}

	card, err := object.GetAgentCard(agent, c.Ctx.Request.Host)
	if err != nil {
		c.serveRawJson(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	c.serveRawJson(http.StatusOK, card)
}

// GetAgentCards
// @Title GetAgentCards
// @Tag Agent API
// @Description the published A2A agent cards of an organization, a registry of its agents
// @Param   owner     query    string  true        "The organization"
// @Success 200 {array} object.Agent The agent cards
// @router /get-agent-cards [get]
func (c *ApiController) GetAgentCards() {
	agents, err := object.GetPublicAgents(c.Ctx.Input.Query("owner"))
	if err != nil {
		c.serveRawJson(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	cards := []interface{}{}
	for _, agent := range agents {
		card, err := object.GetAgentCard(agent, c.Ctx.Request.Host)
		if err != nil {
			c.serveRawJson(http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		cards = append(cards, card)
	}
	c.serveRawJson(http.StatusOK, cards)
}

// GetAgentCalls
// @Title GetAgentCalls
// @Tag Agent API
// @Description the latest tokens that agents and applications got to call the agent
// @Param   id     query    string  true        "The id ( owner/name ) of the agent"
// @Success 200 {array} object.AgentCall The Response object
// @router /get-agent-calls [get]
func (c *ApiController) GetAgentCalls() {
	agent, err := object.GetAgent(c.Ctx.Input.Query("id"))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if agent == nil {
		c.ResponseError(fmt.Sprintf("the agent: %s does not exist", c.Ctx.Input.Query("id")))
		return
	}

	calls, err := object.GetAgentCalls(agent)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.ResponseOk(calls)
}

// GetWebBotAuthKey
// @Title GetWebBotAuthKey
// @Tag Agent API
// @Description the Web Bot Auth key of an agent as a JWK with its private part, for an agent that signs its requests itself
// @Param   id     query    string  true        "The id ( owner/name ) of the agent"
// @Success 200 {object} controllers.Response The Response object
// @router /get-agent-web-bot-auth-key [get]
func (c *ApiController) GetWebBotAuthKey() {
	agent, err := object.GetAgent(c.Ctx.Input.Query("id"))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if agent == nil || agent.WebBotAuthKey == "" {
		c.ResponseError(fmt.Sprintf("the agent: %s does not exist", c.Ctx.Input.Query("id")))
		return
	}

	jwk, err := agent.GetWebBotAuthJwk(true)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.ResponseOk(jwk, object.GetWebBotAuthSignatureAgent(c.Ctx.Request.Host))
}

// SignWebBotAuthRequest
// @Title SignWebBotAuthRequest
// @Tag Agent API
// @Description sign an HTTP request of an agent with its Web Bot Auth key. The agent authenticates as its application: an access token of the client credentials grant, or its client ID and secret with Basic authentication.
// @Param   body    body   object.WebBotAuthSignature  true        "url: the URL of the request, expiresIn: how long the signature lasts in seconds"
// @Success 200 {object} object.WebBotAuthSignature The headers to add to the request
// @router /web-bot-auth/sign [post]
func (c *ApiController) SignWebBotAuthRequest() {
	application, status, message := c.getRequestingApplication()
	if status != 0 {
		c.serveRawJson(status, map[string]string{"error": message})
		return
	}
	if application == nil {
		c.Ctx.Output.Header("WWW-Authenticate", `Bearer realm="web-bot-auth"`)
		c.serveRawJson(http.StatusUnauthorized, map[string]string{"error": "the agent must authenticate as its application: an access token from the client credentials grant, or the client ID and secret with Basic authentication"})
		return
	}

	agent, err := object.GetAgentByApplication(application.Name)
	if err != nil {
		c.serveRawJson(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if agent == nil {
		c.serveRawJson(http.StatusForbidden, map[string]string{"error": fmt.Sprintf("the application: %s is not the application of an agent", application.Name)})
		return
	}

	var request struct {
		Url       string `json:"url"`
		ExpiresIn int    `json:"expiresIn"`
	}
	if err = json.Unmarshal(c.Ctx.Input.RequestBody, &request); err != nil {
		c.serveRawJson(http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	signature, err := object.SignWebBotAuthRequest(agent, request.Url, request.ExpiresIn, c.Ctx.Request.Host)
	if err != nil {
		c.serveRawJson(http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	c.serveRawJson(http.StatusOK, signature)
}

// GetWebBotAuthDirectory
// @Title GetWebBotAuthDirectory
// @Tag Agent API
// @Description the HTTP Message Signatures directory with the Web Bot Auth keys of the agents
// @Success 200 {object} controllers.Response The JSON Web Key Set
// @router /.well-known/http-message-signatures-directory [get]
func (c *RootController) GetWebBotAuthDirectory() {
	scheme := "http"
	if c.Ctx.Request.TLS != nil || c.Ctx.Request.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	directory, signatureInput, signature, err := object.GetWebBotAuthDirectory(scheme, c.Ctx.Request.Host)
	if err != nil {
		c.Ctx.Output.Status = http.StatusInternalServerError
		c.Data["json"] = map[string]string{"error": err.Error()}
		c.ServeJSON()
		return
	}

	data, err := json.Marshal(directory)
	if err != nil {
		c.Ctx.Output.Status = http.StatusInternalServerError
		return
	}
	c.Ctx.Output.Header("Content-Type", object.WebBotAuthDirectoryMediaType)
	c.Ctx.Output.Header("Cache-Control", "max-age=3600")
	if signature != "" {
		c.Ctx.Output.Header("Signature-Input", signatureInput)
		c.Ctx.Output.Header("Signature", signature)
	}
	_ = c.Ctx.Output.Body(data)
}
