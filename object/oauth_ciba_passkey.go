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
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const CibaApprovalMethodPasskey = "Passkey"

func isCibaPasskeyRequired(request *CibaRequest) (bool, error) {
	application, err := LookupApplication("admin", request.Application)
	if err != nil || application == nil {
		return false, err
	}
	return application.RequirePasskeyForApproval, nil
}

// GetCibaActionDigest hashes what the user approves: the request, the client, the scope, the message and the
// authorization details
func GetCibaActionDigest(request *CibaRequest) string {
	text := strings.Join([]string{request.Owner, request.Name, request.ClientId, request.UserId, request.Scope, request.BindingMessage, request.AuthorizationDetails}, "\n")
	hash := sha256.Sum256([]byte(text))
	return hex.EncodeToString(hash[:])
}

// GetCibaPasskeyChallenge is the WebAuthn challenge of an approval: it binds the passkey's signature to the action and a
// fresh nonce, so the signature proves that the user approved this action and can't be replayed for another one
func GetCibaPasskeyChallenge(request *CibaRequest, nonce string) []byte {
	hash := sha256.Sum256([]byte("casdoor-ciba-approval:" + GetCibaActionDigest(request) + ":" + nonce))
	return hash[:]
}

// CibaPasskeyEvidence is what is kept of a passkey approval: with the user's public key, the assertion checks against
// the challenge, which is rebuilt from the action digest and the nonce
type CibaPasskeyEvidence struct {
	CredentialId string          `json:"credentialId"`
	ActionDigest string          `json:"actionDigest"`
	Nonce        string          `json:"nonce"`
	Challenge    string          `json:"challenge"`
	UserVerified bool            `json:"userVerified"`
	SignedTime   string          `json:"signedTime"`
	Assertion    json.RawMessage `json:"assertion"`
}

// ApproveCibaRequestWithPasskey records an approval that the user signed with a passkey, after the controller verified
// the assertion against the challenge of the action
func ApproveCibaRequestWithPasskey(id string, userId string, nonce string, challenge []byte, credentialId []byte, userVerified bool, assertion []byte) (string, error) {
	owner := strings.SplitN(userId, "/", 2)[0]
	request, err := getCibaRequestById(owner, id)
	if err != nil {
		return "", err
	}
	if request == nil || request.UserId != userId {
		return "", fmt.Errorf("the request does not exist or has expired")
	}
	expected := GetCibaPasskeyChallenge(request, nonce)
	if string(expected) != string(challenge) {
		return "", fmt.Errorf("the passkey signed another request")
	}

	evidence := &CibaPasskeyEvidence{
		CredentialId: base64.RawURLEncoding.EncodeToString(credentialId),
		ActionDigest: GetCibaActionDigest(request),
		Nonce:        nonce,
		Challenge:    base64.RawURLEncoding.EncodeToString(challenge),
		UserVerified: userVerified,
		SignedTime:   time.Now().Format(time.RFC3339),
		Assertion:    json.RawMessage(assertion),
	}
	data, err := json.Marshal(evidence)
	if err != nil {
		return "", err
	}
	return answerCibaRequest(id, userId, true, CibaApprovalMethodPasskey, string(data))
}
