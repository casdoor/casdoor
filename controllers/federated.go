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

	"github.com/casdoor/casdoor/object"
)

// TestFederatedToken
// @Title TestFederatedToken
// @Tag Application API
// @Description check an external token against the federated credentials of the application, without signing in
// @Param   id     query    string  true        "The id ( owner/name ) of the application"
// @Param   body    body   object.FederatedTokenTest  true        "The token in the field token"
// @Success 200 {object} object.FederatedTokenTest The Response object
// @router /test-federated-token [post]
func (c *ApiController) TestFederatedToken() {
	id := c.Ctx.Input.Query("id")
	application, err := object.GetApplication(id)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if application == nil {
		c.ResponseError(fmt.Sprintf(c.T("auth:The application: %s does not exist"), id))
		return
	}
	if !c.IsAdminOfOrganization(application.Organization) {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	var form struct {
		Token                string                        `json:"token"`
		FederatedCredentials []*object.FederatedCredential `json:"federatedCredentials"`
	}
	err = json.Unmarshal(c.Ctx.Input.RequestBody, &form)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	// the rows being edited are tested, before they are saved
	if form.FederatedCredentials != nil {
		application.FederatedCredentials = form.FederatedCredentials
	}

	c.ResponseOk(object.TestFederatedToken(application, form.Token, c.Ctx.Request.Host))
}
