// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package controllers

import (
	"github.com/casdoor/casdoor/controllers"
	"github.com/casdoor/casdoor/ee"
)

// GetClusterStatus
// @Title GetClusterStatus
// @Tag System API
// @Description get the nodes of the cluster, and which one runs the scheduled jobs
// @Success 200 {object} ee.ClusterStatus The Response object
// @router /get-cluster-status [get]
func (c *ApiController) GetClusterStatus() {
	if !c.RequireGlobalAdmin() {
		return
	}

	status := ee.GetClusterStatus()
	if status.Error != "" {
		resp := &controllers.Response{Status: "error", Msg: status.Error}
		c.LocalizeEditionError(resp)
		status.Error = resp.Msg
		status.Code = resp.Code
	}
	c.ResponseOk(status)
}

// SetClusterNodeDraining
// @Title SetClusterNodeDraining
// @Tag System API
// @Description drain a node of the cluster before upgrading it, or take it back
// @Param id query string true "The id of the node"
// @Param draining query string true "true to drain the node, false to take it back"
// @Success 200 {object} controllers.Response The Response object
// @router /set-cluster-node-draining [post]
func (c *ApiController) SetClusterNodeDraining() {
	if !c.RequireGlobalAdmin() {
		return
	}

	err := ee.SetClusterNodeDraining(c.Ctx.Input.Query("id"), c.Ctx.Input.Query("draining") == "true")
	if err != nil {
		c.ResponseError(err.Error())
		return
	}
	c.ResponseOk()
}
