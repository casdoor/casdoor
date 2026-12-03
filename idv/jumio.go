// Copyright 2025 The Casdoor Authors. All Rights Reserved.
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

package idv

import (
	"fmt"
)

type JumioIdvProvider struct {
	ClientId     string
	ClientSecret string
	Endpoint     string
}

type JumioInitiateRequest struct {
	CustomerInternalReference string `json:"customerInternalReference"`
	UserReference             string `json:"userReference"`
	WorkflowId                string `json:"workflowId,omitempty"`
}

type JumioInitiateResponse struct {
	TransactionReference string `json:"transactionReference"`
	RedirectUrl          string `json:"redirectUrl"`
}

type JumioVerificationData struct {
	IdCard   string `json:"idNumber"`
	RealName string `json:"firstName"`
	Type     string `json:"type"`
}

func NewJumioIdvProvider(clientId string, clientSecret string, endpoint string) *JumioIdvProvider {
	return &JumioIdvProvider{
		ClientId:     clientId,
		ClientSecret: clientSecret,
		Endpoint:     endpoint,
	}
}

func (provider *JumioIdvProvider) VerifyIdentity(idCardType string, idCard string, realName string) (bool, error) {
	if provider.ClientId == "" || provider.ClientSecret == "" {
		return false, fmt.Errorf("Jumio credentials not configured")
	}

	if provider.Endpoint == "" {
		return false, fmt.Errorf("Jumio endpoint not configured")
	}

	if idCard == "" || realName == "" {
		return false, fmt.Errorf("ID card and real name are required")
	}

	// a Jumio check is finished by the user on Jumio's page, starting a session verifies nothing
	return false, fmt.Errorf("Jumio needs the user to finish the check on its page, which this provider does not support, use an ID verification plugin from the Marketplace instead")
}
