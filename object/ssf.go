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
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/util"
	"github.com/golang-jwt/jwt/v5"
	"github.com/xorm-io/core"
)

// The events of the OpenID Shared Signals Framework (SSF 1.0) that Casdoor transmits: CAEP tells the receivers that
// sessions and tokens were revoked or credentials changed, RISC that accounts were disabled, enabled or deleted
const (
	SsfEventSessionRevoked   = "https://schemas.openid.net/secevent/caep/event-type/session-revoked"
	SsfEventCredentialChange = "https://schemas.openid.net/secevent/caep/event-type/credential-change"
	SsfEventAccountDisabled  = "https://schemas.openid.net/secevent/risc/event-type/account-disabled"
	SsfEventAccountEnabled   = "https://schemas.openid.net/secevent/risc/event-type/account-enabled"
	SsfEventAccountPurged    = "https://schemas.openid.net/secevent/risc/event-type/account-purged"
	SsfEventVerification     = "https://schemas.openid.net/secevent/ssf/event-type/verification"
	SsfEventStreamUpdated    = "https://schemas.openid.net/secevent/ssf/event-type/stream-updated"

	SsfDeliveryPush = "urn:ietf:rfc:8935"

	SsfStatusEnabled  = "enabled"
	SsfStatusPaused   = "paused"
	SsfStatusDisabled = "disabled"
)

var SsfEventsSupported = []string{SsfEventSessionRevoked, SsfEventCredentialChange, SsfEventAccountDisabled, SsfEventAccountEnabled, SsfEventAccountPurged}

// SsfStream is an SSF event stream to a receiver, such as an application or MCP server that trusts Casdoor's tokens:
// Casdoor pushes signed security event tokens (RFC 8417) to its endpoint (RFC 8935) when access ends early
type SsfStream struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`
	UpdatedTime string `xorm:"varchar(100)" json:"updatedTime"`
	DisplayName string `xorm:"varchar(100)" json:"displayName"`
	Description string `xorm:"varchar(500)" json:"description"`

	// the receiver's application: the events are signed with its certificate and its client ID is the audience
	Application string `xorm:"varchar(100)" json:"application"`
	Issuer      string `xorm:"varchar(200)" json:"issuer"`
	Audience    string `xorm:"varchar(500)" json:"audience"`

	EndpointUrl         string   `xorm:"varchar(500)" json:"endpointUrl"`
	AuthorizationHeader string   `xorm:"varchar(1000)" json:"authorizationHeader"`
	EventsRequested     []string `xorm:"varchar(2000)" json:"eventsRequested"`
	Status              string   `xorm:"varchar(20)" json:"status"`
	Reason              string   `xorm:"varchar(500)" json:"reason"`

	DeliveredCount   int    `json:"deliveredCount"`
	FailedCount      int    `json:"failedCount"`
	LastDeliveryTime string `xorm:"varchar(100)" json:"lastDeliveryTime"`
	LastError        string `xorm:"varchar(1000)" json:"lastError"`
}

func (stream *SsfStream) GetId() string {
	return fmt.Sprintf("%s/%s", stream.Owner, stream.Name)
}

// GetEventsDelivered are the requested events that Casdoor transmits, all of them when none is requested
func (stream *SsfStream) GetEventsDelivered() []string {
	if len(stream.EventsRequested) == 0 {
		return SsfEventsSupported
	}
	res := []string{}
	for _, event := range stream.EventsRequested {
		if slices.Contains(SsfEventsSupported, event) {
			res = append(res, event)
		}
	}
	return res
}

func GetMaskedSsfStream(stream *SsfStream) *SsfStream {
	if stream != nil && stream.AuthorizationHeader != "" {
		stream.AuthorizationHeader = "***"
	}
	return stream
}

func GetMaskedSsfStreams(streams []*SsfStream) []*SsfStream {
	for _, stream := range streams {
		GetMaskedSsfStream(stream)
	}
	return streams
}

func GetSsfStreams(owner string) ([]*SsfStream, error) {
	streams := []*SsfStream{}
	err := ormer.Engine.Desc("created_time").Find(&streams, &SsfStream{Owner: owner})
	return streams, err
}

func GetSsfStreamCount(owner, field, value string) (int64, error) {
	session := GetSession(owner, -1, -1, field, value, "", "")
	return session.Count(&SsfStream{})
}

func GetPaginationSsfStreams(owner string, offset, limit int, field, value, sortField, sortOrder string) ([]*SsfStream, error) {
	streams := []*SsfStream{}
	session := GetSession(owner, offset, limit, field, value, sortField, sortOrder)
	err := session.Find(&streams)
	return streams, err
}

func getSsfStream(owner string, name string) (*SsfStream, error) {
	stream := SsfStream{Owner: owner, Name: name}
	existed, err := ormer.Engine.Get(&stream)
	if err != nil || !existed {
		return nil, err
	}
	return &stream, nil
}

func GetSsfStream(id string) (*SsfStream, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)
	return getSsfStream(owner, name)
}

func GetSsfStreamsByApplication(owner string, application string) ([]*SsfStream, error) {
	streams := []*SsfStream{}
	err := ormer.Engine.Where("owner = ? and application = ?", owner, application).Desc("created_time").Find(&streams)
	return streams, err
}

func checkSsfStream(stream *SsfStream) error {
	if stream.Status == "" {
		stream.Status = SsfStatusEnabled
	}
	if stream.Status != SsfStatusEnabled && stream.Status != SsfStatusPaused && stream.Status != SsfStatusDisabled {
		return fmt.Errorf("the status of the stream must be enabled, paused or disabled: %s", stream.Status)
	}
	if stream.EndpointUrl != "" {
		endpointUrl, err := url.Parse(stream.EndpointUrl)
		if err != nil || (endpointUrl.Scheme != "https" && endpointUrl.Scheme != "http") || endpointUrl.Host == "" {
			return fmt.Errorf("the endpoint of the stream must be an http or https URL: %s", stream.EndpointUrl)
		}
	}
	if stream.Application != "" {
		application, err := getApplication("admin", stream.Application)
		if err != nil {
			return err
		}
		if application == nil || application.Organization != stream.Owner {
			return fmt.Errorf("the application: %s does not exist in the organization: %s", stream.Application, stream.Owner)
		}
		if stream.Audience == "" {
			stream.Audience = application.ClientId
		}
	}
	for _, event := range stream.EventsRequested {
		if event != SsfEventVerification && !slices.Contains(SsfEventsSupported, event) {
			return fmt.Errorf("the event type is not supported: %s", event)
		}
	}
	return nil
}

func AddSsfStream(stream *SsfStream) (bool, error) {
	if stream.Name == "" {
		stream.Name = util.GenerateId()
	}
	if stream.CreatedTime == "" {
		stream.CreatedTime = util.GetCurrentTime()
	}
	stream.UpdatedTime = stream.CreatedTime
	if err := checkSsfStream(stream); err != nil {
		return false, err
	}
	affected, err := ormer.Engine.Insert(stream)
	return affected != 0, err
}

func UpdateSsfStream(id string, stream *SsfStream) (bool, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)
	oldStream, err := getSsfStream(owner, name)
	if err != nil || oldStream == nil {
		return false, err
	}
	if stream.AuthorizationHeader == "***" {
		stream.AuthorizationHeader = oldStream.AuthorizationHeader
	}
	stream.UpdatedTime = util.GetCurrentTime()
	if err = checkSsfStream(stream); err != nil {
		return false, err
	}
	_, err = ormer.Engine.ID(core.PK{owner, name}).AllCols().Update(stream)
	if err != nil {
		return false, err
	}

	if oldStream.Status != stream.Status {
		go sendSsfStreamUpdated(stream)
	}
	return true, nil
}

func DeleteSsfStream(stream *SsfStream) (bool, error) {
	affected, err := ormer.Engine.ID(core.PK{stream.Owner, stream.Name}).Delete(&SsfStream{})
	return affected != 0, err
}

// SsfSubject builds the subject of an event (RFC 9493): the user, and the application whose access ended
func newSsfUserSubject(issuer string, user *User) map[string]interface{} {
	res := map[string]interface{}{"format": "iss_sub", "iss": issuer, "sub": user.Id}
	return res
}

func newSsfSubject(issuer string, user *User, clientId string) map[string]interface{} {
	if user == nil {
		return map[string]interface{}{"format": "complex", "application": map[string]interface{}{"format": "opaque", "id": clientId}}
	}
	if clientId == "" {
		return newSsfUserSubject(issuer, user)
	}
	return map[string]interface{}{
		"format":      "complex",
		"user":        newSsfUserSubject(issuer, user),
		"application": map[string]interface{}{"format": "opaque", "id": clientId},
	}
}

func getSsfIssuer(stream *SsfStream) string {
	if stream.Issuer != "" {
		return stream.Issuer
	}
	return GetOidcIssuer(conf.GetConfigString("origin"))
}

// signSsfEvent signs a security event token (RFC 8417) for the stream with the certificate of its application
func signSsfEvent(stream *SsfStream, eventType string, subject map[string]interface{}, event map[string]interface{}) (string, error) {
	application, err := getApplication("admin", stream.Application)
	if err != nil {
		return "", err
	}
	if application == nil {
		return "", fmt.Errorf("the application: %s of the stream: %s does not exist", stream.Application, stream.GetId())
	}
	cert, err := GetCertByApplication(application)
	if err != nil {
		return "", err
	}
	if cert == nil {
		return "", fmt.Errorf("the cert of the application: %s does not exist", application.Name)
	}

	if event == nil {
		event = map[string]interface{}{}
	}
	if _, ok := event["event_timestamp"]; !ok && eventType != SsfEventVerification && eventType != SsfEventStreamUpdated {
		event["event_timestamp"] = time.Now().Unix()
	}

	claims := jwt.MapClaims{
		"iss":    getSsfIssuer(stream),
		"aud":    stream.Audience,
		"iat":    time.Now().Unix(),
		"jti":    util.GenerateId(),
		"sub_id": subject,
		"events": map[string]interface{}{eventType: event},
	}

	method := GetJwtSigningMethod(application)
	key, err := getJwtSigningKey(method, cert)
	if err != nil {
		return "", err
	}
	token := jwt.NewWithClaims(method, claims)
	token.Header["typ"] = "secevent+jwt"
	token.Header["kid"] = cert.GetKeyId()
	return signJwtToken(token, key)
}

func getSsfHttpClient(stream *SsfStream) *http.Client {
	if IsIntranetTrusted(stream.Owner) || conf.GetConfigBool("ssfAllowIntranet") {
		return &http.Client{Timeout: 15 * time.Second}
	}
	return util.NewInternetOnlyHttpClient(15 * time.Second)
}

// pushSsfEvent delivers a security event token with RFC 8935 push delivery, retrying three times
func pushSsfEvent(stream *SsfStream, set string) error {
	if stream.EndpointUrl == "" {
		return fmt.Errorf("the stream: %s has no endpoint", stream.GetId())
	}

	var lastErr error
	for i, delay := range []time.Duration{0, 2 * time.Second, 10 * time.Second} {
		if i > 0 {
			time.Sleep(delay)
		}
		req, err := http.NewRequest(http.MethodPost, stream.EndpointUrl, bytes.NewBufferString(set))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/secevent+jwt")
		req.Header.Set("Accept", "application/json")
		if stream.AuthorizationHeader != "" {
			req.Header.Set("Authorization", stream.AuthorizationHeader)
		}

		resp, err := getSsfHttpClient(stream).Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1000))
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		lastErr = fmt.Errorf("the receiver returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		// a request the receiver rejects won't succeed when sent again
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			break
		}
	}
	return lastErr
}

func deliverSsfEvent(stream *SsfStream, eventType string, subject map[string]interface{}, event map[string]interface{}) error {
	set, err := signSsfEvent(stream, eventType, subject, event)
	if err == nil {
		err = pushSsfEvent(stream, set)
	}

	stream.LastDeliveryTime = util.GetCurrentTime()
	columns := []string{"last_delivery_time", "last_error"}
	if err != nil {
		stream.LastError = err.Error()
		stream.FailedCount++
		columns = append(columns, "failed_count")
	} else {
		stream.LastError = ""
		stream.DeliveredCount++
		columns = append(columns, "delivered_count")
	}
	_, updateErr := ormer.Engine.ID(core.PK{stream.Owner, stream.Name}).Cols(columns...).Update(stream)
	if err != nil {
		return err
	}
	return updateErr
}

// SendSsfEvent sends an event to the enabled streams of the organization that requested it, in the background
func SendSsfEvent(owner string, eventType string, user *User, clientId string, event map[string]interface{}) {
	util.SafeGoroutine(func() {
		streams, err := GetSsfStreams(owner)
		if err != nil {
			fmt.Println(err)
			return
		}
		for _, stream := range streams {
			if stream.Status != SsfStatusEnabled || !slices.Contains(stream.GetEventsDelivered(), eventType) {
				continue
			}
			eventCopy := map[string]interface{}{}
			for key, value := range event {
				eventCopy[key] = value
			}
			if err = deliverSsfEvent(stream, eventType, newSsfSubject(getSsfIssuer(stream), user, clientId), eventCopy); err != nil {
				fmt.Printf("SSF stream %s: %s\n", stream.GetId(), err.Error())
			}
		}
	})
}

// SendSsfVerification sends the verification event that a receiver asks for, echoing its state
func SendSsfVerification(stream *SsfStream, state string) error {
	event := map[string]interface{}{}
	if state != "" {
		event["state"] = state
	}
	subject := map[string]interface{}{"format": "opaque", "id": stream.Name}
	return deliverSsfEvent(stream, SsfEventVerification, subject, event)
}

func sendSsfStreamUpdated(stream *SsfStream) {
	if stream.Status == SsfStatusDisabled || stream.EndpointUrl == "" || stream.Application == "" {
		return
	}
	event := map[string]interface{}{"status": stream.Status}
	if stream.Reason != "" {
		event["reason"] = stream.Reason
	}
	subject := map[string]interface{}{"format": "opaque", "id": stream.Name}
	_ = deliverSsfEvent(stream, SsfEventStreamUpdated, subject, event)
}

// onAgentDisabled tells the receivers that the agent's sessions ended when it is disabled or expires
func onAgentDisabled(agent *Agent) {
	if agent.Application == "" {
		return
	}
	application, err := getApplication("admin", agent.Application)
	if err != nil || application == nil {
		return
	}
	SendSsfEvent(agent.Owner, SsfEventSessionRevoked, nil, application.ClientId, map[string]interface{}{
		"initiating_entity": "admin",
		"reason_admin":      map[string]string{"en": fmt.Sprintf("the agent %s is disabled", agent.GetId())},
	})
}

// onUserAccessChanged tells the receivers that a user was disabled or enabled again, a soft-deleted
// user can still be restored, so it is disabled and not purged, DeleteUser() sends the purge
func onUserAccessChanged(oldUser *User, user *User) {
	if oldUser == nil || user == nil {
		return
	}
	switch {
	case !oldUser.IsDeleted && user.IsDeleted:
		SendSsfEvent(user.Owner, SsfEventAccountDisabled, user, "", nil)
	case oldUser.IsDeleted && !user.IsDeleted:
		if !user.IsForbidden {
			SendSsfEvent(user.Owner, SsfEventAccountEnabled, user, "", nil)
		}
	case !oldUser.IsForbidden && user.IsForbidden:
		SendSsfEvent(user.Owner, SsfEventAccountDisabled, user, "", nil)
	case oldUser.IsForbidden && !user.IsForbidden:
		SendSsfEvent(user.Owner, SsfEventAccountEnabled, user, "", nil)
	}
}

// onUserPasswordChanged tells the receivers that a user's password changed
func onUserPasswordChanged(user *User) {
	if user == nil {
		return
	}
	SendSsfEvent(user.Owner, SsfEventCredentialChange, user, "", map[string]interface{}{
		"credential_type":   "password",
		"change_type":       "update",
		"initiating_entity": "user",
	})
}
