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

package action

import (
	"encoding/json"
	"strings"
)

// Module is an installed action: its name in the organization, the WebAssembly module and the hosts it may call
type Module struct {
	Name   string
	Module []byte
	Hosts  []string
}

type CheckPasswordResp struct {
	Ok     bool   `json:"ok"`
	Reason string `json:"reason"`
}

// CheckPassword runs an action of kind "password-check"
func CheckPassword(m *Module, config *Config, password string, username string, isSignin bool) (*CheckPasswordResp, error) {
	resp := &CheckPasswordResp{}
	err := Call(m.Name, m.Module, m.Hosts, "password.check", config, map[string]interface{}{
		"password": password,
		"username": username,
		"isSignin": isSignin,
	}, resp)
	return resp, err
}

// VerifyPassword runs an action of kind "password-migration"
func VerifyPassword(m *Module, config *Config, username string, password string) (bool, error) {
	resp := struct {
		Valid bool `json:"valid"`
	}{}
	err := Call(m.Name, m.Module, m.Hosts, "password.verify", config, map[string]string{
		"username": username,
		"password": password,
	}, &resp)
	return resp.Valid, err
}

// SendPush runs an action of kind "push"
func SendPush(m *Module, config *Config, receiver string, title string, description string, url string) error {
	return Call(m.Name, m.Module, m.Hosts, "push.send", config, map[string]string{
		"receiver":    receiver,
		"title":       title,
		"description": description,
		"url":         url,
	}, nil)
}

type SyncerUser struct {
	Id            string            `json:"id"`
	Name          string            `json:"name"`
	DisplayName   string            `json:"displayName"`
	Email         string            `json:"email"`
	EmailVerified bool              `json:"emailVerified"`
	Phone         string            `json:"phone"`
	CountryCode   string            `json:"countryCode"`
	Avatar        string            `json:"avatar"`
	Gender        string            `json:"gender"`
	Affiliation   string            `json:"affiliation"`
	Title         string            `json:"title"`
	IsForbidden   bool              `json:"isForbidden"`
	CreatedTime   string            `json:"createdTime"`
	Properties    map[string]string `json:"properties"`
	// the IDs of the user's departments, the Id of a SyncerGroup
	Groups []string `json:"groups"`
}

// SyncerGroup is a department of the external system, ParentId is empty for a top department
type SyncerGroup struct {
	Id          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	ParentId    string `json:"parentId"`
}

// IsNotImplemented tells the error of calling a method that the action doesn't have, such as an optional one
func IsNotImplemented(err error) bool {
	return err != nil && strings.Contains(err.Error(), "the action does not implement")
}

// ListSyncerGroups runs the optional method "syncer.listGroups" of an action of kind "syncer"
func ListSyncerGroups(m *Module, config *Config) ([]*SyncerGroup, error) {
	groups := []*SyncerGroup{}
	err := Call(m.Name, m.Module, m.Hosts, "syncer.listGroups", config, map[string]string{}, &groups)
	return groups, err
}

type IdpToken struct {
	AccessToken  string            `json:"accessToken"`
	RefreshToken string            `json:"refreshToken"`
	ExpiresIn    int               `json:"expiresIn"`
	Extra        map[string]string `json:"extra"`
}

type IdpUser struct {
	Id          string            `json:"id"`
	Username    string            `json:"username"`
	DisplayName string            `json:"displayName"`
	Email       string            `json:"email"`
	Phone       string            `json:"phone"`
	CountryCode string            `json:"countryCode"`
	Avatar      string            `json:"avatar"`
	Extra       map[string]string `json:"extra"`
}

// GetIdpToken runs "idp.getToken" of an action of kind "idp", which exchanges the authorization code. challenge is
// the one the action gave this browser to sign, for an action that signs in with its own script on the sign-in page
func GetIdpToken(m *Module, config *Config, code string, redirectUri string, challenge string) (*IdpToken, error) {
	token := &IdpToken{}
	err := Call(m.Name, m.Module, m.Hosts, "idp.getToken", config, map[string]string{"code": code, "redirectUri": redirectUri, "challenge": challenge}, token)
	return token, err
}

// GetIdpChallenge runs "idp.getChallenge" of an action of kind "idp" with a sign-in script: the text, such as a
// message for a wallet to sign, that the user proves to own an account with. origin is the page the user signs in
// on, input what the script sent
func GetIdpChallenge(m *Module, config *Config, origin string, application string, input map[string]string) (string, error) {
	res := struct {
		Challenge string `json:"challenge"`
	}{}
	err := Call(m.Name, m.Module, m.Hosts, "idp.getChallenge", config, map[string]interface{}{"origin": origin, "application": application, "input": input}, &res)
	return res.Challenge, err
}

// GetIdpUserInfo runs "idp.getUserInfo" of an action of kind "idp"
func GetIdpUserInfo(m *Module, config *Config, token *IdpToken) (*IdpUser, error) {
	user := &IdpUser{}
	err := Call(m.Name, m.Module, m.Hosts, "idp.getUserInfo", config, map[string]interface{}{"token": token}, user)
	return user, err
}

// IdvRequest asks an action of kind "idv" to check a user's identity. UserId is organization/name, ReturnUrl is where
// a check on the service's own page sends the user back to, and SessionId asks again about such a check
type IdvRequest struct {
	IdCardType string `json:"idCardType"`
	IdCard     string `json:"idCard"`
	RealName   string `json:"realName"`
	Phone      string `json:"phone"`
	UserId     string `json:"userId"`
	ReturnUrl  string `json:"returnUrl"`
	SessionId  string `json:"sessionId"`
}

type IdvResult struct {
	Ok          bool   `json:"ok"`
	Reason      string `json:"reason"`
	RedirectUrl string `json:"redirectUrl"`
	SessionId   string `json:"sessionId"`
	Pending     bool   `json:"pending"`
}

// VerifyIdentity runs "idv.verify" of an action of kind "idv"
func VerifyIdentity(m *Module, config *Config, req *IdvRequest) (*IdvResult, error) {
	res := &IdvResult{}
	err := Call(m.Name, m.Module, m.Hosts, "idv.verify", config, req, res)
	return res, err
}

// ListSyncerUsers runs an action of kind "syncer"
func ListSyncerUsers(m *Module, config *Config) ([]*SyncerUser, error) {
	users := []*SyncerUser{}
	err := Call(m.Name, m.Module, m.Hosts, "syncer.listUsers", config, map[string]string{}, &users)
	return users, err
}

// TestSyncer runs the connection test of an action of kind "syncer"
func TestSyncer(m *Module, config *Config) error {
	return Call(m.Name, m.Module, m.Hosts, "syncer.test", config, map[string]string{}, nil)
}

// CertVerifyRequest asks an action of kind "cert" to check a certificate sign-in, for the certificate algorithms that
// Casdoor itself doesn't verify. The binary values are in base64
type CertVerifyRequest struct {
	// the DER certificates the user presented, the user's own one first
	Certificates []string `json:"certificates"`
	// the PEM certificates of the organization's trusted CAs
	TrustedCas string `json:"trustedCas"`
	// the DER or PEM CRLs fetched from the organization's CRL URLs
	Crls []string `json:"crls"`
	// for a UKey plug-in: the challenge and the signature the UKey made of it
	Message   string `json:"message,omitempty"`
	Signature string `json:"signature,omitempty"`
	Time      string `json:"time"`
}

type CertVerifyResult struct {
	Valid bool `json:"valid"`
	// when not valid: "expired", "untrusted", "revoked", "signature" or "invalid"
	Reason string `json:"reason"`
	Detail string `json:"detail"`
	// the fields of the user's certificate: CN, SERIALNUMBER, Email, UID and Fingerprint (SHA-256 of the DER in hex)
	Fields map[string]string `json:"fields"`
}

// VerifyCertificate runs "cert.verify" of an action of kind "cert"
func VerifyCertificate(m *Module, req *CertVerifyRequest) (*CertVerifyResult, error) {
	res := &CertVerifyResult{}
	err := Call(m.Name, m.Module, m.Hosts, "cert.verify", &Config{}, req, res)
	return res, err
}

// ImportFile is a file the admin uploaded for an import, such as the realm export of another identity system
type ImportFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

// ImportListRequest asks an action of kind "import" for a page of one kind of objects of the other system
type ImportListRequest struct {
	// "certs", "groups", "applications", "users", "roles" or "permissions"
	Kind         string        `json:"kind"`
	Cursor       string        `json:"cursor"`
	Organization string        `json:"organization"`
	Files        []*ImportFile `json:"files"`
}

// ImportListResult holds the objects in Casdoor's own JSON, and the cursor of the next page, empty after the last one
type ImportListResult struct {
	Items    []json.RawMessage `json:"items"`
	Cursor   string            `json:"cursor"`
	Warnings []string          `json:"warnings"`
}

// ListImport runs "import.list" of an action of kind "import"
func ListImport(m *Module, config *Config, req *ImportListRequest) (*ImportListResult, error) {
	res := &ImportListResult{}
	err := Call(m.Name, m.Module, m.Hosts, "import.list", config, req, res)
	return res, err
}

// TestImport runs the optional "import.test" of an action of kind "import"
func TestImport(m *Module, config *Config, files []*ImportFile) error {
	return Call(m.Name, m.Module, m.Hosts, "import.test", config, map[string]interface{}{"files": files}, nil)
}

// VerifyImportedPassword runs "import.verifyPassword" of an action of kind "import" on the sign-in of a user whose
// password hash came from the other system in a format Casdoor doesn't know, with the configuration of the migration,
// for an action that checks the password with the other system
func VerifyImportedPassword(m *Module, config *Config, password string, hash string, salt string) (bool, error) {
	resp := struct {
		Valid bool `json:"valid"`
	}{}
	err := Call(m.Name, m.Module, m.Hosts, "import.verifyPassword", config, map[string]string{
		"password": password,
		"hash":     hash,
		"salt":     salt,
	}, &resp)
	return resp.Valid, err
}
