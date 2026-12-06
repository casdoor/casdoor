// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

package ee

import (
	"fmt"

	"github.com/casdoor/casdoor/object"
)

// McpVaultProblem is why the gateway has no vault token for a call, and where the user can fix it
type McpVaultProblem struct {
	Message    string `json:"message"`
	ConnectUrl string `json:"connectUrl,omitempty"`
}

// GetMcpVaultToken returns the user's token at the vault provider of the MCP server for the agent that calls, so that
// the gateway sends it upstream and the agent never holds it. The administrator lets the agent's application use the
// provider and the user lets the agent use their account, as for a token exchange.
func GetMcpVaultToken(server *object.Server, caller *McpCaller, host string) (string, *McpVaultProblem, error) {
	if !caller.IsUser() {
		return "", &McpVaultProblem{Message: fmt.Sprintf("the MCP server: %s calls the provider: %s with the user's own account, call it with an access token of a user", server.GetId(), server.VaultProvider)}, nil
	}
	if caller.ClientId == "" {
		return "", &McpVaultProblem{Message: fmt.Sprintf("the MCP server: %s calls the provider: %s with the user's own account, which the user lets each application or agent use, call it with an access token that an application issued", server.GetId(), server.VaultProvider)}, nil
	}

	application, err := object.GetApplicationByClientId(caller.ClientId)
	if err != nil {
		return "", nil, err
	}
	if application == nil {
		return "", &McpVaultProblem{Message: fmt.Sprintf("the application of the client: %s does not exist", caller.ClientId)}, nil
	}
	user, err := object.GetUser(caller.User)
	if err != nil {
		return "", nil, err
	}
	if user == nil {
		return "", &McpVaultProblem{Message: fmt.Sprintf("the user: %s does not exist", caller.User)}, nil
	}

	credential, tokenError, err := object.GetVaultAccessToken(user, server.VaultProvider, application, host)
	if err != nil {
		return "", nil, err
	}
	if tokenError != nil {
		problem := &McpVaultProblem{Message: tokenError.ErrorDescription}
		if tokenError.Error == object.ConsentRequired || tokenError.Error == object.InvalidGrant {
			problem.ConnectUrl = object.GetVaultConnectUrl(host, user.Owner, application.Name, server.VaultProvider)
		}
		return "", problem, nil
	}
	return credential.AccessToken, nil, nil
}
