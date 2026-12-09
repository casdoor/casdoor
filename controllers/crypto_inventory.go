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
	"fmt"

	"github.com/casdoor/casdoor/object"
)

// GetCryptoInventory
// @Title GetCryptoInventory
// @Tag Cert API
// @Description list the signing keys, token signing methods and password hashes of an organization, how each holds up against a quantum computer, the riskiest first
// @Param   owner     query    string  true        "The organization"
// @Success 200 {object} object.CryptoInventory The Response object
// @router /get-crypto-inventory [get]
func (c *ApiController) GetCryptoInventory() {
	owner := c.Ctx.Input.Query("owner")
	user := c.GetCurrentUser()
	if owner == "" || user == nil || !(c.IsGlobalAdmin() || (user.IsAdmin && user.Owner == owner)) {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	inventory, err := object.GetCryptoInventory(owner)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if inventory == nil {
		c.ResponseError(fmt.Sprintf(c.T("auth:The organization: %s does not exist"), owner))
		return
	}
	c.ResponseOk(inventory)
}
