// Copyright 2021 The Casdoor Authors. All Rights Reserved.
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

	"github.com/beego/beego/v2/core/utils/pagination"
	"github.com/casdoor/casdoor/ee"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

// getMaskedCerts hides the private keys of the certs the current user doesn't
// administer: a global admin sees them all, an org admin only those of their own
// organization, never the global "admin" certs listed alongside them.
func (c *ApiController) getMaskedCerts(certs []*object.Cert) []*object.Cert {
	isGlobalAdmin, user := c.isGlobalAdmin()
	if isGlobalAdmin {
		return certs
	}

	for _, cert := range certs {
		if user == nil || !user.IsAdmin || cert.Owner != user.Owner {
			object.GetMaskedCert(cert)
		}
	}
	return certs
}

// GetCerts
// @Title GetCerts
// @Tag Cert API
// @Description get certs
// @Param   owner     query    string  true        "The owner of certs"
// @Success 200 {array} object.Cert The Response object
// @router /get-certs [get]
func (c *ApiController) GetCerts() {
	owner := c.Ctx.Input.Query("owner")
	limit := c.Ctx.Input.Query("pageSize")
	page := c.Ctx.Input.Query("p")
	field := c.Ctx.Input.Query("field")
	value := c.Ctx.Input.Query("value")
	sortField := c.Ctx.Input.Query("sortField")
	sortOrder := c.Ctx.Input.Query("sortOrder")

	if limit == "" || page == "" {
		certs, err := object.GetCerts(owner)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.ResponseOk(c.getMaskedCerts(certs))
	} else {
		limit := util.ParseInt(limit)
		count, err := object.GetCertCount(owner, field, value)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		paginator := pagination.NewPaginator(c.Ctx.Request, limit, count)
		certs, err := object.GetPaginationCerts(owner, paginator.Offset(), limit, field, value, sortField, sortOrder)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.ResponseOk(c.getMaskedCerts(certs), paginator.Nums())
	}
}

// GetGlobalCerts
// @Title GetGlobalCerts
// @Tag Cert API
// @Description get global certs
// @Success 200 {array} object.Cert The Response object
// @router /get-global-certs [get]
func (c *ApiController) GetGlobalCerts() {
	if !c.RequireGlobalAdmin() {
		return
	}

	limit := c.Ctx.Input.Query("pageSize")
	page := c.Ctx.Input.Query("p")
	field := c.Ctx.Input.Query("field")
	value := c.Ctx.Input.Query("value")
	sortField := c.Ctx.Input.Query("sortField")
	sortOrder := c.Ctx.Input.Query("sortOrder")

	if limit == "" || page == "" {
		certs, err := object.GetGlobalCerts()
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.ResponseOk(c.getMaskedCerts(certs))
	} else {
		limit := util.ParseInt(limit)
		count, err := object.GetGlobalCertsCount(field, value)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		paginator := pagination.NewPaginator(c.Ctx.Request, limit, count)
		certs, err := object.GetPaginationGlobalCerts(paginator.Offset(), limit, field, value, sortField, sortOrder)
		if err != nil {
			c.ResponseError(err.Error())
			return
		}

		c.ResponseOk(c.getMaskedCerts(certs), paginator.Nums())
	}
}

// GetCert
// @Title GetCert
// @Tag Cert API
// @Description get cert
// @Param   id     query    string  true        "The id ( owner/name ) of the cert"
// @Success 200 {object} object.Cert The Response object
// @router /get-cert [get]
func (c *ApiController) GetCert() {
	id := c.Ctx.Input.Query("id")
	cert, err := object.GetCert(id)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if cert != nil {
		cert = c.getMaskedCerts([]*object.Cert{cert})[0]
	}

	c.ResponseOk(cert)
}

// UpdateCert
// @Title UpdateCert
// @Tag Cert API
// @Description update cert
// @Param   id     query    string  true        "The id ( owner/name ) of the cert"
// @Param   body    body   object.Cert  true        "The details of the cert"
// @Success 200 {object} controllers.Response The Response object
// @router /update-cert [post]
func (c *ApiController) UpdateCert() {
	id := c.Ctx.Input.Query("id")

	var cert object.Cert
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &cert)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if err = object.CheckCertName(&cert, id, c.GetAcceptLanguage()); err != nil {
		c.ResponseError(err.Error())
		return
	}

	if err = object.CheckCertEdition(&cert); err != nil {
		c.ResponseError(err.Error())
		return
	}

	if err = object.ApplyCertCryptoPolicy(&cert, false, c.GetAcceptLanguage()); err != nil {
		c.ResponseError(err.Error())
		return
	}

	if err = c.checkHsmCertChange(&cert, id); err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Data["json"] = WrapActionResponse(object.UpdateCert(id, &cert))
	c.ServeJSON()
}

// AddCert
// @Title AddCert
// @Tag Cert API
// @Description add cert
// @Param   body    body   object.Cert  true        "The details of the cert"
// @Success 200 {object} controllers.Response The Response object
// @router /add-cert [post]
func (c *ApiController) AddCert() {
	var cert object.Cert
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &cert)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if err = object.CheckCertName(&cert, "", c.GetAcceptLanguage()); err != nil {
		c.ResponseError(err.Error())
		return
	}

	if err = object.CheckCertEdition(&cert); err != nil {
		c.ResponseError(err.Error())
		return
	}

	if err = object.ApplyCertCryptoPolicy(&cert, true, c.GetAcceptLanguage()); err != nil {
		c.ResponseError(err.Error())
		return
	}

	if err = c.checkHsmCertChange(&cert, ""); err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Data["json"] = WrapActionResponse(object.AddCert(&cert))
	c.ServeJSON()
}

// DeleteCert
// @Title DeleteCert
// @Tag Cert API
// @Description delete cert
// @Param   body    body   object.Cert  true        "The details of the cert"
// @Success 200 {object} controllers.Response The Response object
// @router /delete-cert [post]
func (c *ApiController) DeleteCert() {
	var cert object.Cert
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &cert)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.Data["json"] = WrapActionResponse(object.DeleteCert(&cert))
	c.ServeJSON()
}

// UpdateCertDomainExpire
// @Title UpdateCertDomainExpire
// @Tag Cert API
// @Description update cert domain expire time
// @Param   id     query   string  true        "The ID of the cert"
// @Success 200 {object} controllers.Response The Response object
// @router /update-cert-domain-expire [post]
func (c *ApiController) UpdateCertDomainExpire() {
	if _, ok := c.RequireSignedIn(); !ok {
		return
	}

	id := c.Ctx.Input.Query("id")
	cert, err := object.GetCert(id)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if cert == nil {
		c.ResponseError(c.T("general:The object does not exist"))
		return
	}

	domainExpireTime, err := object.GetDomainExpireTime(cert.Name)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	if domainExpireTime == "" {
		c.ResponseError("Failed to determine domain expiration time for domain " + cert.Name +
			". Please verify that the domain is valid, publicly resolvable, and has a retrievable expiration date, " +
			"or update the domain expiration time manually.")
		return
	}
	cert.DomainExpireTime = domainExpireTime

	c.Data["json"] = WrapActionResponse(object.UpdateCert(id, cert))
	c.ServeJSON()
}

// RotateCert
// @Title RotateCert
// @Tag Cert API
// @Description generate a new key pair for a JWT signing cert, the previous public key stays in the JWKS for the tokens it signed
// @Param   id     query    string  true        "The id ( owner/name ) of the cert"
// @Success 200 {object} controllers.Response The Response object
// @router /rotate-cert [post]
func (c *ApiController) RotateCert() {
	id := c.Ctx.Input.Query("id")
	cert, err := object.GetCert(id)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if cert == nil {
		c.ResponseError("the cert does not exist: " + id)
		return
	}

	err = ee.RotateCert(cert)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.ResponseOk(cert.KeyId)
}
