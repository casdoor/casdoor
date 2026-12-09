// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package controllers

import (
	"github.com/casdoor/casdoor/ee"
	"github.com/casdoor/casdoor/object"
)

// MigrateCert
// @Title MigrateCert
// @Tag Cert API
// @Description move a token signing cert to another algorithm such as ML-DSA, with the applications signing with it; the previous public key stays in the JWKS for the tokens it signed
// @Param   id         query    string  true   "The id ( owner/name ) of the cert"
// @Param   algorithm  query    string  true   "The new algorithm, such as ML-DSA-65 or ML-DSA-65-ES256"
// @Param   dryRun     query    string  false  "true to only return the plan"
// @Success 200 {object} ee.CertMigration The Response object
// @router /migrate-cert [post]
func (c *ApiController) MigrateCert() {
	id := c.Ctx.Input.Query("id")
	algorithm := c.Ctx.Input.Query("algorithm")
	dryRun := c.Ctx.Input.Query("dryRun") == "true"

	cert, err := object.GetCert(id)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	if cert == nil {
		c.ResponseError(c.T("cert:The cert does not exist"))
		return
	}
	user := c.GetCurrentUser()
	if user == nil || !(c.IsGlobalAdmin() || (user.IsAdmin && user.Owner == cert.Owner)) {
		c.ResponseError(c.T("auth:Unauthorized operation"))
		return
	}

	migration, err := ee.MigrateCert(cert, algorithm, dryRun, c.GetAcceptLanguage())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.ResponseOk(migration)
}
