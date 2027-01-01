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
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/util"
	"github.com/golang-jwt/jwt/v5"
	"github.com/xorm-io/core"
)

// The events that a receiver acts on: the transmitter, such as Google, Microsoft Entra or Okta, says that the user's
// sessions or tokens were revoked, the credentials changed or were compromised, or the account was disabled
var ssfRevokingEvents = []string{
	SsfEventSessionRevoked,
	SsfEventCredentialChange,
	"https://schemas.openid.net/secevent/caep/event-type/token-claims-change",
	"https://schemas.openid.net/secevent/risc/event-type/sessions-revoked",
	"https://schemas.openid.net/secevent/risc/event-type/tokens-revoked",
	"https://schemas.openid.net/secevent/risc/event-type/account-credential-change-required",
	"https://schemas.openid.net/secevent/risc/event-type/credential-compromise",
	SsfEventAccountDisabled,
	SsfEventAccountPurged,
}

var ssfDisablingEvents = []string{SsfEventAccountDisabled, SsfEventAccountPurged}

// SsfReceiver receives the security events of a transmitter (RFC 8935 push) about the users of the organization, and
// ends what agents and applications can do for a user when the transmitter says the user's access ended there
type SsfReceiver struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100)" json:"createdTime"`
	UpdatedTime string `xorm:"varchar(100)" json:"updatedTime"`
	DisplayName string `xorm:"varchar(100)" json:"displayName"`
	Description string `xorm:"varchar(500)" json:"description"`
	IsEnabled   bool   `json:"isEnabled"`

	// the transmitter: its issuer and keys, the audience its events name and the Authorization header it sends
	Issuer              string `xorm:"varchar(200)" json:"issuer"`
	JwksUri             string `xorm:"mediumtext" json:"jwksUri"`
	Audience            string `xorm:"varchar(500)" json:"audience"`
	AuthorizationHeader string `xorm:"varchar(1000)" json:"authorizationHeader"`
	// the provider whose account IDs are the "sub" of the iss_sub subjects, such as the Google provider for Google RISC
	SubjectProvider string `xorm:"varchar(100)" json:"subjectProvider"`

	RevokeTokens bool `json:"revokeTokens"`
	RevokeVault  bool `json:"revokeVault"`
	SignOut      bool `json:"signOut"`
	DisableUser  bool `json:"disableUser"`

	ReceivedCount    int    `json:"receivedCount"`
	LastReceivedTime string `xorm:"varchar(100)" json:"lastReceivedTime"`
	LastError        string `xorm:"varchar(1000)" json:"lastError"`
}

// SsfReceivedEvent is a security event token that a receiver got, with the user it matched and what Casdoor did
type SsfReceivedEvent struct {
	Owner       string `xorm:"varchar(100) notnull pk" json:"owner"`
	Name        string `xorm:"varchar(100) notnull pk" json:"name"`
	CreatedTime string `xorm:"varchar(100) index" json:"createdTime"`
	Receiver    string `xorm:"varchar(100) index" json:"receiver"`
	Jti         string `xorm:"varchar(200) index" json:"jti"`

	EventTypes []string `xorm:"varchar(2000)" json:"eventTypes"`
	Subject    string   `xorm:"varchar(1000)" json:"subject"`
	User       string   `xorm:"varchar(200)" json:"user"`
	Actions    []string `xorm:"varchar(500)" json:"actions"`
	Result     string   `xorm:"varchar(1000)" json:"result"`
	Payload    string   `xorm:"mediumtext" json:"payload"`
}

func (receiver *SsfReceiver) GetId() string {
	return fmt.Sprintf("%s/%s", receiver.Owner, receiver.Name)
}

func GetMaskedSsfReceiver(receiver *SsfReceiver) *SsfReceiver {
	if receiver != nil && receiver.AuthorizationHeader != "" {
		receiver.AuthorizationHeader = "***"
	}
	return receiver
}

func GetMaskedSsfReceivers(receivers []*SsfReceiver) []*SsfReceiver {
	for _, receiver := range receivers {
		GetMaskedSsfReceiver(receiver)
	}
	return receivers
}

func GetSsfReceiverCount(owner, field, value string) (int64, error) {
	session := GetSession(owner, -1, -1, field, value, "", "")
	return session.Count(&SsfReceiver{})
}

func GetPaginationSsfReceivers(owner string, offset, limit int, field, value, sortField, sortOrder string) ([]*SsfReceiver, error) {
	receivers := []*SsfReceiver{}
	session := GetSession(owner, offset, limit, field, value, sortField, sortOrder)
	err := session.Find(&receivers)
	return receivers, err
}

func getSsfReceiver(owner string, name string) (*SsfReceiver, error) {
	receiver := SsfReceiver{Owner: owner, Name: name}
	existed, err := ormer.Engine.Get(&receiver)
	if err != nil || !existed {
		return nil, err
	}
	return &receiver, nil
}

func GetSsfReceiver(id string) (*SsfReceiver, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)
	return getSsfReceiver(owner, name)
}

func isSsfReceiverInternetOnly(receiver *SsfReceiver) bool {
	return !IsIntranetTrusted(receiver.Owner) && !conf.GetConfigBool("ssfAllowIntranet")
}

// discoverSsfJwksUri finds the keys of the transmitter in its SSF metadata, or in the RISC metadata of Google
func discoverSsfJwksUri(receiver *SsfReceiver) (string, error) {
	issuer := strings.TrimSuffix(receiver.Issuer, "/")
	var lastErr error
	for _, path := range []string{"/.well-known/ssf-configuration", "/.well-known/risc-configuration"} {
		metadata := struct {
			Issuer  string `json:"issuer"`
			JwksUri string `json:"jwks_uri"`
		}{}
		err := fetchFederatedJson(issuer+path, &metadata, isSsfReceiverInternetOnly(receiver))
		if err != nil {
			lastErr = err
			continue
		}
		if metadata.JwksUri != "" {
			return metadata.JwksUri, nil
		}
	}
	return "", fmt.Errorf("failed to find the keys of the transmitter: %s in its SSF metadata, fill in the JWKS URL: %v", receiver.Issuer, lastErr)
}

func checkSsfReceiver(receiver *SsfReceiver) error {
	issuerUrl, err := url.Parse(receiver.Issuer)
	if err != nil || (issuerUrl.Scheme != "https" && issuerUrl.Scheme != "http") || issuerUrl.Host == "" {
		return fmt.Errorf("the issuer of the transmitter must be an http or https URL: %s", receiver.Issuer)
	}
	if receiver.Audience == "" {
		return fmt.Errorf("the audience is required: the value of \"aud\" in the events of the transmitter")
	}
	if receiver.SubjectProvider != "" {
		provider, err := getVaultProvider(receiver.Owner, receiver.SubjectProvider)
		if err != nil {
			return err
		}
		if provider == nil {
			return fmt.Errorf("the provider: %s does not exist in the organization: %s", receiver.SubjectProvider, receiver.Owner)
		}
	}
	if receiver.JwksUri == "" && receiver.IsEnabled {
		receiver.JwksUri, err = discoverSsfJwksUri(receiver)
		if err != nil {
			return err
		}
	}
	return nil
}

func AddSsfReceiver(receiver *SsfReceiver) (bool, error) {
	if receiver.Name == "" {
		receiver.Name = util.GenerateId()
	}
	if receiver.CreatedTime == "" {
		receiver.CreatedTime = util.GetCurrentTime()
	}
	receiver.UpdatedTime = receiver.CreatedTime
	if err := checkSsfReceiver(receiver); err != nil {
		return false, err
	}
	affected, err := ormer.Engine.Insert(receiver)
	return affected != 0, err
}

func UpdateSsfReceiver(id string, receiver *SsfReceiver) (bool, error) {
	owner, name := util.GetOwnerAndNameFromIdNoCheck(id)
	oldReceiver, err := getSsfReceiver(owner, name)
	if err != nil || oldReceiver == nil {
		return false, err
	}
	if receiver.AuthorizationHeader == "***" {
		receiver.AuthorizationHeader = oldReceiver.AuthorizationHeader
	}
	receiver.UpdatedTime = util.GetCurrentTime()
	if err = checkSsfReceiver(receiver); err != nil {
		return false, err
	}
	_, err = ormer.Engine.ID(core.PK{owner, name}).AllCols().Update(receiver)
	return err == nil, err
}

func DeleteSsfReceiver(receiver *SsfReceiver) (bool, error) {
	affected, err := ormer.Engine.ID(core.PK{receiver.Owner, receiver.Name}).Delete(&SsfReceiver{})
	return affected != 0, err
}

func GetSsfReceivedEvents(owner string, receiver string, limit int) ([]*SsfReceivedEvent, error) {
	events := []*SsfReceivedEvent{}
	err := ormer.Engine.Where("owner = ? and receiver = ?", owner, receiver).Desc("created_time").Limit(limit).Find(&events)
	return events, err
}

// GetSsfReceiverEndpointUrl is where the transmitter pushes the events of the receiver
func GetSsfReceiverEndpointUrl(host string, receiver *SsfReceiver) string {
	_, originBackend := GetOriginFromHost(host)
	return fmt.Sprintf("%s/api/ssf/receive/%s/%s", originBackend, url.PathEscape(receiver.Owner), url.PathEscape(receiver.Name))
}

// SsfReceiveError is an error of RFC 8935 section 2.3, which the transmitter gets with status 400 or 401
type SsfReceiveError struct {
	Status      int    `json:"-"`
	Err         string `json:"err"`
	Description string `json:"description"`
}

func newSsfReceiveError(status int, code string, format string, args ...interface{}) *SsfReceiveError {
	return &SsfReceiveError{Status: status, Err: code, Description: fmt.Sprintf(format, args...)}
}

// verifySsfReceivedToken checks the signature, issuer and audience of a pushed security event token
func verifySsfReceivedToken(receiver *SsfReceiver, set string) (jwt.MapClaims, *SsfReceiveError) {
	claims := jwt.MapClaims{}
	credential := &FederatedCredential{Issuer: receiver.Issuer, JwksUri: receiver.JwksUri}
	token, err := jwt.ParseWithClaims(set, claims, func(token *jwt.Token) (interface{}, error) {
		kid, _ := token.Header["kid"].(string)
		return getFederatedKey(credential, kid, isSsfReceiverInternetOnly(receiver))
	}, jwt.WithValidMethods(federatedSigningMethods), jwt.WithLeeway(federatedTokenLeeway), jwt.WithIssuedAt())
	if err != nil || !token.Valid {
		return nil, newSsfReceiveError(400, "invalid_key", "the signature of the security event token is invalid: %v", err)
	}
	if typ, _ := token.Header["typ"].(string); typ != "" && !strings.EqualFold(typ, "secevent+jwt") && !strings.EqualFold(typ, "JWT") {
		return nil, newSsfReceiveError(400, "invalid_request", "the type of the token is not secevent+jwt: %s", typ)
	}
	if issuer, _ := claims["iss"].(string); strings.TrimSuffix(issuer, "/") != strings.TrimSuffix(receiver.Issuer, "/") {
		return nil, newSsfReceiveError(400, "invalid_issuer", "the issuer of the token is not: %s", receiver.Issuer)
	}
	audiences, _ := claims.GetAudience()
	if !slices.Contains(audiences, receiver.Audience) {
		return nil, newSsfReceiveError(400, "invalid_audience", "the audience of the token does not contain: %s", receiver.Audience)
	}
	if _, ok := claims["events"].(map[string]interface{}); !ok {
		return nil, newSsfReceiveError(400, "invalid_request", "the token has no events")
	}
	return claims, nil
}

// getSsfSubjectUser finds the user that a subject identifier (RFC 9493) names: an email, a phone number, an account at
// the subject provider, or a user ID of Casdoor; the older "subject_type" of Google RISC is understood too
func getSsfSubjectUser(receiver *SsfReceiver, subject map[string]interface{}) (*User, error) {
	if subject == nil {
		return nil, nil
	}
	format, _ := subject["format"].(string)
	if format == "" {
		format, _ = subject["subject_type"].(string)
	}
	format = strings.ReplaceAll(format, "-", "_")

	switch format {
	case "complex":
		user, _ := subject["user"].(map[string]interface{})
		return getSsfSubjectUser(receiver, user)
	case "email":
		email, _ := subject["email"].(string)
		if email == "" {
			return nil, nil
		}
		return GetUserByEmail(receiver.Owner, email)
	case "phone_number", "phone":
		phone, _ := subject["phone_number"].(string)
		if phone == "" {
			return nil, nil
		}
		return GetUserByPhone(receiver.Owner, phone)
	case "iss_sub", "id_token_claims":
		sub, _ := subject["sub"].(string)
		if sub == "" {
			return nil, nil
		}
		if receiver.SubjectProvider != "" {
			user, err := GetUserByThirdPartyLink(receiver.Owner, receiver.SubjectProvider, sub)
			if err != nil || user != nil {
				return user, err
			}
			provider, err := getVaultProvider(receiver.Owner, receiver.SubjectProvider)
			if err != nil || provider == nil {
				return nil, err
			}
			return GetUserByField(receiver.Owner, strings.ToLower(provider.Type), sub)
		}
		return GetUserByUserId(receiver.Owner, sub)
	case "opaque":
		id, _ := subject["id"].(string)
		if id == "" {
			return nil, nil
		}
		return GetUserByUserId(receiver.Owner, id)
	}
	return nil, nil
}

// applySsfActions ends what the user's agents and applications can do, as the receiver is set to
func applySsfActions(receiver *SsfReceiver, user *User, eventTypes []string) ([]string, error) {
	actions := []string{}
	isRevoking, isDisabling := false, false
	for _, eventType := range eventTypes {
		isRevoking = isRevoking || slices.Contains(ssfRevokingEvents, eventType)
		isDisabling = isDisabling || slices.Contains(ssfDisablingEvents, eventType)
	}
	if !isRevoking {
		return actions, nil
	}

	if receiver.DisableUser && isDisabling && !user.IsForbidden {
		user.IsForbidden = true
		if _, err := ormer.Engine.ID(core.PK{user.Owner, user.Name}).Cols("is_forbidden").Update(user); err != nil {
			return actions, err
		}
		actions = append(actions, "Disable user")
	}
	if receiver.RevokeTokens {
		if _, err := ExpireTokenByUser(user.Owner, user.Name); err != nil {
			return actions, err
		}
		actions = append(actions, "Revoke tokens")
	}
	if receiver.RevokeVault {
		if err := DeleteVaultCredentialsByUser(user.Owner, user.Name); err != nil {
			return actions, err
		}
		actions = append(actions, "Revoke vault")
	}
	if receiver.SignOut {
		if _, err := DeleteAllUserSessions(user.Owner, user.Name); err != nil {
			return actions, err
		}
		actions = append(actions, "Sign out")
	}
	if len(actions) > 0 {
		SendSsfEvent(user.Owner, SsfEventSessionRevoked, user, "", map[string]interface{}{
			"event_timestamp": time.Now().Unix(),
			"reason_admin":    map[string]string{"en": fmt.Sprintf("Access ended by a security event from %s", receiver.Issuer)},
		})
	}
	return actions, nil
}

// ReceiveSsfEvent handles a security event token pushed to a receiver (RFC 8935): it verifies it, matches the user,
// acts on it and keeps it, a token already received is accepted again without acting twice
func ReceiveSsfEvent(owner string, name string, authorization string, set string) *SsfReceiveError {
	receiver, err := getSsfReceiver(owner, name)
	if err != nil {
		return newSsfReceiveError(400, "invalid_request", "%s", err.Error())
	}
	if receiver == nil || !receiver.IsEnabled {
		return newSsfReceiveError(400, "invalid_request", "the receiver does not exist or is disabled")
	}
	if receiver.AuthorizationHeader != "" && subtle.ConstantTimeCompare([]byte(authorization), []byte(receiver.AuthorizationHeader)) != 1 {
		return newSsfReceiveError(401, "authentication_failed", "the Authorization header is invalid")
	}

	claims, receiveError := verifySsfReceivedToken(receiver, strings.TrimSpace(set))
	if receiveError != nil {
		receiver.updateReceiveStatus(receiveError.Description)
		return receiveError
	}

	jti, _ := claims["jti"].(string)
	if jti != "" {
		count, err := ormer.Engine.Where("owner = ? and receiver = ? and jti = ?", owner, name, jti).Count(&SsfReceivedEvent{})
		if err != nil {
			return newSsfReceiveError(400, "invalid_request", "%s", err.Error())
		}
		if count > 0 {
			return nil
		}
	}

	events := claims["events"].(map[string]interface{})
	eventTypes := []string{}
	var subject map[string]interface{}
	if subId, ok := claims["sub_id"].(map[string]interface{}); ok {
		subject = subId
	}
	for eventType, value := range events {
		eventTypes = append(eventTypes, eventType)
		if event, ok := value.(map[string]interface{}); ok && subject == nil {
			subject, _ = event["subject"].(map[string]interface{})
		}
	}
	slices.Sort(eventTypes)

	payload, _ := json.Marshal(claims)
	subjectJson := []byte{}
	if subject != nil {
		subjectJson, _ = json.Marshal(subject)
	}
	record := &SsfReceivedEvent{
		Owner:       owner,
		Name:        util.GenerateId(),
		CreatedTime: util.GetCurrentTime(),
		Receiver:    name,
		Jti:         jti,
		EventTypes:  eventTypes,
		Subject:     TruncateString(string(subjectJson), 1000),
		Payload:     string(payload),
		Actions:     []string{},
	}

	if slices.Contains(eventTypes, SsfEventVerification) {
		record.Result = "Verification"
	} else {
		user, err := getSsfSubjectUser(receiver, subject)
		if err != nil {
			record.Result = err.Error()
		} else if user == nil {
			record.Result = "No user matches the subject"
		} else {
			record.User = user.GetId()
			record.Actions, err = applySsfActions(receiver, user, eventTypes)
			if err != nil {
				record.Result = err.Error()
			} else if len(record.Actions) == 0 {
				record.Result = "No action for the events"
			} else {
				record.Result = "Done"
			}
		}
	}

	if _, err = ormer.Engine.Insert(record); err != nil {
		return newSsfReceiveError(400, "invalid_request", "%s", err.Error())
	}
	receiver.updateReceiveStatus("")
	return nil
}

func (receiver *SsfReceiver) updateReceiveStatus(lastError string) {
	update := &SsfReceiver{LastError: TruncateString(lastError, 1000)}
	cols := []string{"last_error"}
	if lastError == "" {
		update.ReceivedCount = receiver.ReceivedCount + 1
		update.LastReceivedTime = util.GetCurrentTime()
		cols = append(cols, "received_count", "last_received_time")
	}
	_, _ = ormer.Engine.ID(core.PK{receiver.Owner, receiver.Name}).Cols(cols...).Update(update)
}
