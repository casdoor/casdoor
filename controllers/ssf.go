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

	"github.com/beego/beego/v2/server/web/pagination"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

// GetSsfStreams
// @Title GetSsfStreams
// @Tag SSF API
// @Description get the SSF event streams of an organization
// @Param   owner     query    string  true        "The organization"
// @Success 200 {array} object.SsfStream The Response object
// @router /get-ssf-streams [get]
func (c *ApiController) GetSsfStreams() {
	owner := c.Ctx.Input.Query("owner")
	if owner == "admin" {
		owner = ""
	}

	limit := c.Ctx.Input.Query("pageSize")
	page := c.Ctx.Input.Query("p")
	field := c.Ctx.Input.Query("field")
	value := c.Ctx.Input.Query("value")
	sortField := c.Ctx.Input.Query("sortField")
	sortOrder := c.Ctx.Input.Query("sortOrder")

	if limit == "" || page == "" {
		streams, err := object.GetSsfStreams(owner)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}
		c.ResponseOk(object.GetMaskedSsfStreams(streams))
		return
	}

	limitInt := util.ParseInt(limit)
	count, err := object.GetSsfStreamCount(owner, field, value)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	paginator := pagination.SetPaginator(c.Ctx, limitInt, count)
	streams, err := object.GetPaginationSsfStreams(owner, paginator.Offset(), limitInt, field, value, sortField, sortOrder)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(object.GetMaskedSsfStreams(streams), paginator.Nums())
}

// GetSsfStream
// @Title GetSsfStream
// @Tag SSF API
// @Description get an SSF event stream
// @Param   id     query    string  true        "The id ( owner/name ) of the stream"
// @Success 200 {object} object.SsfStream The Response object
// @router /get-ssf-stream [get]
func (c *ApiController) GetSsfStream() {
	stream, err := object.GetSsfStream(c.Ctx.Input.Query("id"))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(object.GetMaskedSsfStream(stream))
}

// UpdateSsfStream
// @Title UpdateSsfStream
// @Tag SSF API
// @Description update an SSF event stream
// @Param   id     query    string  true        "The id ( owner/name ) of the stream"
// @Param   body    body   object.SsfStream  true        "The details of the stream"
// @Success 200 {object} controllers.Response The Response object
// @router /update-ssf-stream [post]
func (c *ApiController) UpdateSsfStream() {
	var stream object.SsfStream
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &stream)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.setSsfStreamIssuer(&stream)
	c.Data["json"] = WrapActionResponse(object.UpdateSsfStream(c.Ctx.Input.Query("id"), &stream))
	c.ServeJSON()
}

// AddSsfStream
// @Title AddSsfStream
// @Tag SSF API
// @Description add an SSF event stream
// @Param   body    body   object.SsfStream  true        "The details of the stream"
// @Success 200 {object} controllers.Response The Response object
// @router /add-ssf-stream [post]
func (c *ApiController) AddSsfStream() {
	var stream object.SsfStream
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &stream)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.setSsfStreamIssuer(&stream)
	c.Data["json"] = WrapActionResponse(object.AddSsfStream(&stream))
	c.ServeJSON()
}

// DeleteSsfStream
// @Title DeleteSsfStream
// @Tag SSF API
// @Description delete an SSF event stream
// @Param   body    body   object.SsfStream  true        "The details of the stream"
// @Success 200 {object} controllers.Response The Response object
// @router /delete-ssf-stream [post]
func (c *ApiController) DeleteSsfStream() {
	var stream object.SsfStream
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &stream)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Data["json"] = WrapActionResponse(object.DeleteSsfStream(&stream))
	c.ServeJSON()
}

// VerifySsfStream
// @Title VerifySsfStream
// @Tag SSF API
// @Description send a verification event to the receiver of an SSF event stream
// @Param   id     query    string  true        "The id ( owner/name ) of the stream"
// @Success 200 {object} controllers.Response The Response object
// @router /verify-ssf-stream [post]
func (c *ApiController) VerifySsfStream() {
	stream, err := object.GetSsfStream(c.Ctx.Input.Query("id"))
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if stream == nil {
		c.ResponseError(c.T("general:The stream does not exist"))
		return
	}

	err = object.SendSsfVerification(stream, util.GenerateId())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.ResponseOk()
}

// setSsfStreamIssuer keeps the issuer that the receivers know Casdoor by, as the events are sent in the background
func (c *ApiController) setSsfStreamIssuer(stream *object.SsfStream) {
	if stream.Issuer != "" || stream.Application == "" {
		return
	}
	application, err := object.GetApplication(util.GetId("admin", stream.Application))
	if err != nil || application == nil {
		return
	}
	issuer, err := object.GetOidcIssuerByApplication(c.Ctx.Request.Host, application)
	if err == nil {
		stream.Issuer = issuer
	}
}

// The SSF transmitter API (OpenID Shared Signals Framework 1.0) that a receiver calls with an access token of its own
// application, obtained with the client credentials grant: it manages the streams of that application

type ssfDelivery struct {
	Method              string `json:"method"`
	EndpointUrl         string `json:"endpoint_url,omitempty"`
	AuthorizationHeader string `json:"authorization_header,omitempty"`
}

type ssfStreamConfig struct {
	StreamId        string       `json:"stream_id,omitempty"`
	Iss             string       `json:"iss,omitempty"`
	Aud             string       `json:"aud,omitempty"`
	Delivery        *ssfDelivery `json:"delivery,omitempty"`
	EventsSupported []string     `json:"events_supported,omitempty"`
	EventsRequested []string     `json:"events_requested,omitempty"`
	EventsDelivered []string     `json:"events_delivered,omitempty"`
	Description     string       `json:"description,omitempty"`
}

type ssfStreamStatus struct {
	StreamId string `json:"stream_id"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
}

func (c *ApiController) ssfError(status int, message string) {
	c.Ctx.Output.Status = status
	c.Data["json"] = map[string]string{"error": message}
	c.ServeJSON()
}

// getSsfReceiver is the application whose client credentials token calls the transmitter API
func (c *ApiController) getSsfReceiver() *object.Application {
	accessToken := ""
	if scheme, value, ok := strings.Cut(c.Ctx.Request.Header.Get("Authorization"), " "); ok && strings.EqualFold(scheme, "Bearer") {
		accessToken = value
	}
	if accessToken == "" {
		c.ssfError(http.StatusUnauthorized, "an access token of the receiver's application is required")
		return nil
	}

	token, err := object.GetTokenByAccessToken(accessToken)
	if err != nil {
		c.ssfError(http.StatusInternalServerError, err.Error())
		return nil
	}
	if token == nil || token.GrantType != "client_credentials" {
		c.ssfError(http.StatusUnauthorized, "the access token must be issued to the receiver's application with the client credentials grant")
		return nil
	}
	if isExpired, _ := util.IsTokenExpired(token.CreatedTime, token.ExpiresIn); isExpired {
		c.ssfError(http.StatusUnauthorized, "the access token has expired")
		return nil
	}

	application, err := object.GetApplication(util.GetId("admin", token.Application))
	if err != nil {
		c.ssfError(http.StatusInternalServerError, err.Error())
		return nil
	}
	if application == nil || application.Organization == "" {
		c.ssfError(http.StatusUnauthorized, "the application of the access token does not exist")
		return nil
	}
	return application
}

func (c *ApiController) getSsfReceiverStream(application *object.Application, streamId string) *object.SsfStream {
	if streamId == "" {
		c.ssfError(http.StatusBadRequest, "stream_id is required")
		return nil
	}
	stream, err := object.GetSsfStream(util.GetId(application.Organization, streamId))
	if err != nil {
		c.ssfError(http.StatusInternalServerError, err.Error())
		return nil
	}
	if stream == nil || stream.Application != application.Name {
		c.ssfError(http.StatusNotFound, "the stream does not exist")
		return nil
	}
	return stream
}

func getSsfStreamConfig(stream *object.SsfStream) *ssfStreamConfig {
	return &ssfStreamConfig{
		StreamId:        stream.Name,
		Iss:             stream.Issuer,
		Aud:             stream.Audience,
		Delivery:        &ssfDelivery{Method: object.SsfDeliveryPush, EndpointUrl: stream.EndpointUrl},
		EventsSupported: object.SsfEventsSupported,
		EventsRequested: stream.EventsRequested,
		EventsDelivered: stream.GetEventsDelivered(),
		Description:     stream.Description,
	}
}

func (c *ApiController) parseSsfStreamConfig(stream *object.SsfStream) bool {
	var config ssfStreamConfig
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &config)
	if err != nil {
		c.ssfError(http.StatusBadRequest, err.Error())
		return false
	}
	if config.Delivery != nil {
		if config.Delivery.Method != object.SsfDeliveryPush {
			c.ssfError(http.StatusBadRequest, fmt.Sprintf("only the push delivery (%s) is supported", object.SsfDeliveryPush))
			return false
		}
		stream.EndpointUrl = config.Delivery.EndpointUrl
		if config.Delivery.AuthorizationHeader != "" {
			stream.AuthorizationHeader = config.Delivery.AuthorizationHeader
		}
	}
	if config.EventsRequested != nil {
		stream.EventsRequested = config.EventsRequested
	}
	if config.Description != "" {
		stream.Description = config.Description
	}
	return true
}

// SsfStreamConfiguration
// @Title SsfStreamConfiguration
// @Tag SSF API
// @Description the SSF stream configuration endpoint: GET reads, POST creates, PATCH and PUT update, DELETE removes a stream of the calling receiver
// @Param   stream_id     query    string  false        "The ID of the stream"
// @Success 200 {object} controllers.ssfStreamConfig The Response object
// @router /ssf/stream [get]
func (c *ApiController) SsfStreamConfiguration() {
	application := c.getSsfReceiver()
	if application == nil {
		return
	}

	streamId := c.Ctx.Input.Query("stream_id")
	switch c.Ctx.Request.Method {
	case http.MethodGet:
		if streamId == "" {
			streams, err := object.GetSsfStreamsByApplication(application.Organization, application.Name)
			if err != nil {
				c.ssfError(http.StatusInternalServerError, err.Error())
				return
			}
			configs := []*ssfStreamConfig{}
			for _, stream := range streams {
				configs = append(configs, getSsfStreamConfig(stream))
			}
			c.Data["json"] = configs
			c.ServeJSON()
			return
		}
		stream := c.getSsfReceiverStream(application, streamId)
		if stream == nil {
			return
		}
		c.Data["json"] = getSsfStreamConfig(stream)
		c.ServeJSON()
	case http.MethodPost:
		stream := &object.SsfStream{
			Owner:       application.Organization,
			Name:        util.GenerateId(),
			DisplayName: application.DisplayName,
			Application: application.Name,
		}
		if !c.parseSsfStreamConfig(stream) {
			return
		}
		c.setSsfStreamIssuer(stream)
		_, err := object.AddSsfStream(stream)
		if err != nil {
			c.ssfError(http.StatusBadRequest, err.Error())
			return
		}
		c.Ctx.Output.Status = http.StatusCreated
		c.Data["json"] = getSsfStreamConfig(stream)
		c.ServeJSON()
	case http.MethodPatch, http.MethodPut:
		if streamId == "" {
			var config ssfStreamConfig
			_ = json.Unmarshal(c.Ctx.Input.RequestBody, &config)
			streamId = config.StreamId
		}
		stream := c.getSsfReceiverStream(application, streamId)
		if stream == nil {
			return
		}
		if c.Ctx.Request.Method == http.MethodPut {
			stream.EventsRequested = nil
			stream.Description = ""
		}
		if !c.parseSsfStreamConfig(stream) {
			return
		}
		_, err := object.UpdateSsfStream(stream.GetId(), stream)
		if err != nil {
			c.ssfError(http.StatusBadRequest, err.Error())
			return
		}
		c.Data["json"] = getSsfStreamConfig(stream)
		c.ServeJSON()
	case http.MethodDelete:
		stream := c.getSsfReceiverStream(application, streamId)
		if stream == nil {
			return
		}
		_, err := object.DeleteSsfStream(stream)
		if err != nil {
			c.ssfError(http.StatusInternalServerError, err.Error())
			return
		}
		c.Ctx.Output.Status = http.StatusNoContent
		c.ServeJSON()
	default:
		c.ssfError(http.StatusMethodNotAllowed, "method not allowed")
	}
}

// SsfStreamStatus
// @Title SsfStreamStatus
// @Tag SSF API
// @Description the SSF stream status endpoint: GET reads and POST changes the status of a stream of the calling receiver
// @Param   stream_id     query    string  false        "The ID of the stream"
// @Success 200 {object} controllers.ssfStreamStatus The Response object
// @router /ssf/status [get]
func (c *ApiController) SsfStreamStatus() {
	application := c.getSsfReceiver()
	if application == nil {
		return
	}

	streamId := c.Ctx.Input.Query("stream_id")
	var status ssfStreamStatus
	if c.Ctx.Request.Method == http.MethodPost {
		err := json.Unmarshal(c.Ctx.Input.RequestBody, &status)
		if err != nil {
			c.ssfError(http.StatusBadRequest, err.Error())
			return
		}
		streamId = status.StreamId
	}

	stream := c.getSsfReceiverStream(application, streamId)
	if stream == nil {
		return
	}

	if c.Ctx.Request.Method == http.MethodPost {
		stream.Status = status.Status
		stream.Reason = status.Reason
		_, err := object.UpdateSsfStream(stream.GetId(), stream)
		if err != nil {
			c.ssfError(http.StatusBadRequest, err.Error())
			return
		}
	}

	c.Data["json"] = ssfStreamStatus{StreamId: stream.Name, Status: stream.Status, Reason: stream.Reason}
	c.ServeJSON()
}

// SsfStreamVerification
// @Title SsfStreamVerification
// @Tag SSF API
// @Description the SSF verification endpoint: asks Casdoor to send a verification event that echoes the state
// @Success 204 {object} controllers.Response The Response object
// @router /ssf/verify [post]
func (c *ApiController) SsfStreamVerification() {
	application := c.getSsfReceiver()
	if application == nil {
		return
	}

	var req struct {
		StreamId string `json:"stream_id"`
		State    string `json:"state"`
	}
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &req)
	if err != nil {
		c.ssfError(http.StatusBadRequest, err.Error())
		return
	}

	stream := c.getSsfReceiverStream(application, req.StreamId)
	if stream == nil {
		return
	}
	if stream.Status != object.SsfStatusEnabled {
		c.ssfError(http.StatusConflict, "the stream is not enabled")
		return
	}

	err = object.SendSsfVerification(stream, req.State)
	if err != nil {
		c.ssfError(http.StatusBadGateway, err.Error())
		return
	}
	c.Ctx.Output.Status = http.StatusNoContent
	c.ServeJSON()
}

// GetSsfConfiguration
// @Title GetSsfConfiguration
// @Tag SSF API
// @Description the SSF transmitter configuration metadata
// @Success 200 {object} controllers.Response The Response object
// @router /.well-known/ssf-configuration [get]
func (c *RootController) GetSsfConfiguration() {
	_, originBackend := object.GetOriginFromHost(c.Ctx.Request.Host)
	c.Data["json"] = map[string]interface{}{
		"spec_version":               "1_0",
		"issuer":                     object.GetOidcIssuer(c.Ctx.Request.Host),
		"jwks_uri":                   fmt.Sprintf("%s/.well-known/jwks", originBackend),
		"delivery_methods_supported": []string{object.SsfDeliveryPush},
		"configuration_endpoint":     fmt.Sprintf("%s/api/ssf/stream", originBackend),
		"status_endpoint":            fmt.Sprintf("%s/api/ssf/status", originBackend),
		"verification_endpoint":      fmt.Sprintf("%s/api/ssf/verify", originBackend),
		"authorization_schemes":      []map[string]string{{"spec_urn": "urn:ietf:rfc:6749"}},
		"default_subjects":           "ALL",
	}
	c.ServeJSON()
}
