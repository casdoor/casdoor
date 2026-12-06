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
	"net/http"

	"github.com/beego/beego/v2/server/web/pagination"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

// GetSsfReceivers
// @Title GetSsfReceivers
// @Tag SSF API
// @Description get the SSF receivers of an organization, which receive the security events of transmitters such as Google, Microsoft Entra or Okta
// @Param   owner     query    string  true        "The organization"
// @Success 200 {array} object.SsfReceiver The Response object
// @router /get-ssf-receivers [get]
func (c *ApiController) GetSsfReceivers() {
	owner := c.Ctx.Input.Query("owner")
	if owner == "admin" {
		owner = ""
	}

	limit := util.ParseInt(c.Ctx.Input.Query("pageSize"))
	if limit <= 0 {
		limit = 1000
	}
	field := c.Ctx.Input.Query("field")
	value := c.Ctx.Input.Query("value")
	count, err := object.GetSsfReceiverCount(owner, field, value)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	paginator := pagination.SetPaginator(c.Ctx, limit, count)
	receivers, err := object.GetPaginationSsfReceivers(owner, paginator.Offset(), limit, field, value, c.Ctx.Input.Query("sortField"), c.Ctx.Input.Query("sortOrder"))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.ResponseOk(object.GetMaskedSsfReceivers(receivers), paginator.Nums())
}

type ssfReceiverResponse struct {
	*object.SsfReceiver
	EndpointUrl string `json:"endpointUrl"`
}

// GetSsfReceiver
// @Title GetSsfReceiver
// @Tag SSF API
// @Description get an SSF receiver with the endpoint that its transmitter pushes to
// @Param   id     query    string  true        "The id ( owner/name ) of the receiver"
// @Success 200 {object} object.SsfReceiver The Response object
// @router /get-ssf-receiver [get]
func (c *ApiController) GetSsfReceiver() {
	receiver, err := object.GetSsfReceiver(c.Ctx.Input.Query("id"))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if receiver == nil {
		c.ResponseOk(nil)
		return
	}
	c.ResponseOk(&ssfReceiverResponse{SsfReceiver: object.GetMaskedSsfReceiver(receiver), EndpointUrl: object.GetSsfReceiverEndpointUrl(c.Ctx.Request.Host, receiver)})
}

// UpdateSsfReceiver
// @Title UpdateSsfReceiver
// @Tag SSF API
// @Description update an SSF receiver
// @Param   id     query    string  true        "The id ( owner/name ) of the receiver"
// @Param   body    body   object.SsfReceiver  true        "The details of the receiver"
// @Success 200 {object} controllers.Response The Response object
// @router /update-ssf-receiver [post]
func (c *ApiController) UpdateSsfReceiver() {
	var receiver object.SsfReceiver
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &receiver)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Data["json"] = WrapActionResponse(object.UpdateSsfReceiver(c.Ctx.Input.Query("id"), &receiver))
	c.ServeJSON()
}

// AddSsfReceiver
// @Title AddSsfReceiver
// @Tag SSF API
// @Description add an SSF receiver
// @Param   body    body   object.SsfReceiver  true        "The details of the receiver"
// @Success 200 {object} controllers.Response The Response object
// @router /add-ssf-receiver [post]
func (c *ApiController) AddSsfReceiver() {
	var receiver object.SsfReceiver
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &receiver)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Data["json"] = WrapActionResponse(object.AddSsfReceiver(&receiver))
	c.ServeJSON()
}

// DeleteSsfReceiver
// @Title DeleteSsfReceiver
// @Tag SSF API
// @Description delete an SSF receiver
// @Param   body    body   object.SsfReceiver  true        "The details of the receiver"
// @Success 200 {object} controllers.Response The Response object
// @router /delete-ssf-receiver [post]
func (c *ApiController) DeleteSsfReceiver() {
	var receiver object.SsfReceiver
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &receiver)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Data["json"] = WrapActionResponse(object.DeleteSsfReceiver(&receiver))
	c.ServeJSON()
}

// GetSsfReceivedEvents
// @Title GetSsfReceivedEvents
// @Tag SSF API
// @Description get the latest security events that an SSF receiver got, with the user each matched and what was done
// @Param   id     query    string  true        "The id ( owner/name ) of the receiver"
// @Success 200 {array} object.SsfReceivedEvent The Response object
// @router /get-ssf-received-events [get]
func (c *ApiController) GetSsfReceivedEvents() {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(c.Ctx.Input.Query("id"))
	user := c.GetCurrentUser()
	if user == nil || !(c.IsGlobalAdmin() || (user.IsAdmin && user.Owner == owner)) {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	events, err := object.GetSsfReceivedEvents(owner, name, 100)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.ResponseOk(events)
}

// ReceiveSsfEvent
// @Title ReceiveSsfEvent
// @Tag SSF API
// @Description the push endpoint (RFC 8935) where a transmitter delivers security event tokens to an SSF receiver
// @Param   owner     path    string  true        "The organization of the receiver"
// @Param   name      path    string  true        "The name of the receiver"
// @Success 202
// @router /ssf/receive/:owner/:name [post]
func (c *ApiController) ReceiveSsfEvent() {
	receiveError := object.ReceiveSsfEvent(c.Ctx.Input.Param(":owner"), c.Ctx.Input.Param(":name"), c.Ctx.Request.Header.Get("Authorization"), string(c.Ctx.Input.RequestBody))
	c.EnableRender = false
	if receiveError != nil {
		c.Ctx.Output.Header("Content-Type", "application/json")
		c.Ctx.Output.SetStatus(receiveError.Status)
		data, _ := json.Marshal(receiveError)
		_ = c.Ctx.Output.Body(data)
		return
	}
	c.Ctx.Output.SetStatus(http.StatusAccepted)
	_ = c.Ctx.Output.Body([]byte{})
}
