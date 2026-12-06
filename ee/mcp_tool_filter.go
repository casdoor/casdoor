// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package ee

import (
	"github.com/casdoor/casdoor/object"
)

// McpToolFilter tells which tools of an MCP server a caller may see in tools/list: the allowed tools whose definition
// is accepted and that the caller has a permission for, so that an agent isn't shown tools it can't call
type McpToolFilter struct {
	server      *object.Server
	caller      *McpCaller
	subject     *mcpToolSubject
	permissions []*object.Permission
	isInactive  bool
}

func NewMcpToolFilter(server *object.Server, caller *McpCaller) (*McpToolFilter, error) {
	filter := &McpToolFilter{server: server, caller: caller, isInactive: caller.Agent.GetInactiveReason() != ""}
	if filter.isInactive || !server.EnableToolPermissions {
		return filter, nil
	}

	filter.subject = &mcpToolSubject{agent: caller.GetAgentId()}
	if caller.IsUser() {
		user, err := object.GetUser(caller.User)
		if err != nil {
			return nil, err
		}
		filter.subject.user = user
		if user != nil {
			filter.subject.groups = getUserGroupsWithAncestors(user)
			roles, err := object.GetRolesByUser(caller.User)
			if err != nil {
				return nil, err
			}
			for _, role := range roles {
				filter.subject.roles = append(filter.subject.roles, role.GetId())
			}
		}
	}

	permissions, err := object.GetPermissions(server.Owner)
	if err != nil {
		return nil, err
	}
	for _, permission := range permissions {
		if permission.IsEnabled && permission.State == "Approved" && permission.ResourceType == object.PermissionResourceTypeMcpTool {
			filter.permissions = append(filter.permissions, permission)
		}
	}
	return filter, nil
}

// IsVisible tells whether the caller may see a tool, isAccepted is false for a tool whose new definition waits for review
func (filter *McpToolFilter) IsVisible(name string, isAccepted bool) bool {
	if filter.isInactive {
		return false
	}
	server := filter.server
	tool := server.GetTool(name)
	if (len(server.Tools) > 0 || server.PinToolDefinitions) && (tool == nil || !tool.IsAllowed) {
		return false
	}
	if server.PinToolDefinitions && (!isAccepted || object.GetMcpToolChangeReason(server, tool) != "") {
		return false
	}
	if !server.EnableToolPermissions {
		return true
	}

	subject := filter.subject
	if !filter.caller.IsUser() && filter.caller.Agent == nil {
		return false
	}
	permissions := []*object.Permission{}
	for _, permission := range filter.permissions {
		if isMcpToolResourceHit(permission, server, name) {
			permissions = append(permissions, permission)
		}
	}
	if filter.caller.IsUser() && (subject.user == nil || !decideMcpTool(permissions, subject.isUserHit, subject.user, nil)) {
		return false
	}
	if filter.caller.Agent != nil {
		if !decideMcpTool(permissions, subject.isAgentHit, subject.user, nil) {
			return false
		}
		reason, err := checkAgentSod(server, subject, name)
		if err != nil || reason != "" {
			return false
		}
	}
	return true
}
