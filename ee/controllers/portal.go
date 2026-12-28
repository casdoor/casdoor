// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package controllers

import (
	"encoding/json"
	"strconv"

	"github.com/casdoor/casdoor/edition"
	"github.com/casdoor/casdoor/ee"
	"github.com/casdoor/casdoor/object"
)

// requirePortalUser checks the license of the portal and returns the signed-in user
func (c *ApiController) requirePortalUser() (*object.User, bool) {
	if err := edition.Require(edition.Commercial, edition.FeaturePortal); err != nil {
		c.ResponseError(err.Error())
		return nil, false
	}
	return c.RequireSignedInUser()
}

// GetPortal
// @Title GetPortal
// @Tag Portal API
// @Description get the applications and links the current user can open from the portal, with what they pinned and opened lately
// @Success 200 {object} ee.Portal The Response object
// @router /get-portal [get]
func (c *ApiController) GetPortal() {
	user, ok := c.requirePortalUser()
	if !ok {
		return
	}

	portal, err := ee.GetPortal(user, c.GetAcceptLanguage())
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(portal)
}

// OpenPortalEntry
// @Title OpenPortalEntry
// @Tag Portal API
// @Description record that the current user opened an entry of the portal
// @Param   body    body   ee.PortalEntry  true        "The entry, only its key is read"
// @Success 200 {object} controllers.Response The Response object
// @router /open-portal-entry [post]
func (c *ApiController) OpenPortalEntry() {
	user, ok := c.requirePortalUser()
	if !ok {
		return
	}

	var entry ee.PortalEntry
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &entry)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	err = ee.OpenPortalEntry(user, entry.Key)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk()
}

// SetPortalFavorites
// @Title SetPortalFavorites
// @Tag Portal API
// @Description set the entries the current user pins on the portal, in their order
// @Param   body    body   []string  true        "The keys of the entries"
// @Success 200 {object} controllers.Response The Response object
// @router /set-portal-favorites [post]
func (c *ApiController) SetPortalFavorites() {
	user, ok := c.requirePortalUser()
	if !ok {
		return
	}

	var favorites []string
	err := json.Unmarshal(c.Ctx.Input.RequestBody, &favorites)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	err = ee.SetPortalFavorites(user, favorites)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk()
}

// GetPortalStats
// @Title GetPortalStats
// @Tag Portal API
// @Description count the entries the users of an organization opened from the portal in the last days
// @Param   owner     query    string  true        "The organization"
// @Param   days      query    int     false       "The days to count, 30 by default"
// @Success 200 {object} ee.PortalStats The Response object
// @router /get-portal-stats [get]
func (c *ApiController) GetPortalStats() {
	owner, ok := c.requireLicensedAdmin(edition.Commercial, edition.FeaturePortal)
	if !ok {
		return
	}

	days, _ := strconv.Atoi(c.Ctx.Input.Query("days"))
	if days <= 0 || days > 180 {
		days = 30
	}

	stats, err := ee.GetPortalStats(owner, days)
	if err != nil {
		c.ResponseError(err.Error())
		return
	}

	c.ResponseOk(stats)
}
