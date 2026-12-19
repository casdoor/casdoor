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

package routers

import (
	stdcontext "context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/beego/beego/v2/server/web/context"
	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/i18n"
	"github.com/casdoor/casdoor/mcpself"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

type Response struct {
	Status string      `json:"status"`
	Msg    string      `json:"msg"`
	Data   interface{} `json:"data"`
	Data2  interface{} `json:"data2"`
}

func isMcpRequest(urlPath string) bool {
	// "/api/mcp" (or "/api/mcp/orgs/:organization") is Casdoor's own MCP server, "/api/server/:owner/:name" is the MCP server proxy
	return object.IsBuiltinMcpPath(urlPath) || strings.HasPrefix(urlPath, "/api/server/")
}

// responseInvalidToken answers 401 with a challenge on the userinfo endpoint (RFC 6750 section 3.1,
// RFC 9449 section 7.1), other APIs keep answering 200 with the error in the body
func responseInvalidToken(ctx *context.Context, token *object.Token, errorCode string, error string) {
	if isMcpRequest(ctx.Request.URL.Path) {
		denyMcpRequest(ctx, error, true)
		return
	}

	if ctx.Request.URL.Path == "/api/userinfo" {
		challenge := fmt.Sprintf("Bearer error=\"%s\", error_description=%q", errorCode, error)
		if (token != nil && token.TokenType == "DPoP") || strings.HasPrefix(ctx.Request.Header.Get("Authorization"), "DPoP ") {
			challenge = fmt.Sprintf("DPoP error=\"%s\", error_description=%q, algs=\"%s\"", errorCode, error, strings.Join(object.DPoPSigningAlgs, " "))
		}
		ctx.Output.Header("WWW-Authenticate", challenge)
		ctx.Output.SetStatus(http.StatusUnauthorized)
	}
	responseError(ctx, error)
}

func responseError(ctx *context.Context, error string, data ...interface{}) {
	// ctx.ResponseWriter.WriteHeader(http.StatusForbidden)
	urlPath := ctx.Request.URL.Path
	if isMcpRequest(urlPath) {
		denyMcpRequest(ctx, error, getSessionUser(ctx) == "")
		return
	}

	resp := Response{Status: "error", Msg: util.GetReadableError(error)}
	switch len(data) {
	case 2:
		resp.Data2 = data[1]
		fallthrough
	case 1:
		resp.Data = data[0]
	}

	err := ctx.Output.JSON(resp, true, false)
	if err != nil {
		panic(err)
	}
}

// getSessionAuthMethods returns the RFC 8176 "amr" values of the sign-in the session keeps the time of
func getSessionAuthMethods(ctx *context.Context) []string {
	methods, _ := ctx.Input.Session("authMethods").(string)
	return strings.Fields(methods)
}

func getAcceptLanguage(ctx *context.Context) string {
	return conf.GetAcceptLanguage(ctx.Request.Header.Get("Accept-Language"))
}

func T(ctx *context.Context, error string) string {
	return i18n.Translate(getAcceptLanguage(ctx), error)
}

func denyRequest(ctx *context.Context) {
	responseError(ctx, T(ctx, "auth:Unauthorized operation"))
}

// denyMcpRequest answers 401 with a challenge only when the request has no valid credential, so that the
// MCP client starts the OAuth flow. A signed-in subject that is refused gets 403: a 401 would make the
// client drop its credentials and sign in again for an operation that it still won't be allowed to do.
func denyMcpRequest(ctx *context.Context, message string, isUnauthenticated bool) {
	status := http.StatusForbidden
	if isUnauthenticated {
		status = http.StatusUnauthorized
		challenge := fmt.Sprintf("Bearer realm=\"casdoor\", resource_metadata=\"%s\"", mcpself.GetResourceMetadataUrl(ctx.Request))
		if object.IsBuiltinMcpPath(ctx.Request.URL.Path) {
			challenge += fmt.Sprintf(", scope=\"%s\"", strings.Join(object.McpScopesSupported, " "))
		}
		ctx.Output.Header("WWW-Authenticate", challenge)
	}

	req := mcpself.McpRequest{}
	err := json.Unmarshal(ctx.Input.RequestBody, &req)
	if err != nil || req.ID == nil {
		// the request body is not a JSON-RPC request (e.g., the GET request of the MCP proxy) or is a notification
		ctx.Output.SetStatus(status)
		ctx.Output.Body([]byte{})
		return
	}

	resp := mcpself.BuildMcpResponse(req.ID, nil, &mcpself.McpError{
		Code:    -32001,
		Message: http.StatusText(status),
		Data:    message,
	})

	ctx.Output.SetStatus(status)
	_ = ctx.Output.JSON(resp, true, false)
}

func getUsernameByClientIdSecret(ctx *context.Context) (string, error) {
	clientId, clientSecret, fromBasicAuth := ctx.Request.BasicAuth()
	if !fromBasicAuth {
		clientId = ctx.Input.Query("clientId")
		clientSecret = ctx.Input.Query("clientSecret")
	}

	if clientId == "" || clientSecret == "" {
		return "", nil
	}

	application, err := object.GetApplicationByClientId(clientId)
	if err != nil {
		return "", err
	}
	if application == nil {
		if fromBasicAuth {
			// The Basic Auth credentials may come from a reverse proxy protecting Casdoor with
			// HTTP Basic Auth. In that case, the username is not an OAuth client ID, so we
			// silently ignore it instead of returning an error that would break the whole system.
			return "", nil
		}
		return "", fmt.Errorf("Application not found for client ID: %s", clientId)
	}

	if !application.IsClientSecretValid(clientSecret) {
		if fromBasicAuth {
			// Same as above: the secret mismatch may be due to proxy-level Basic Auth credentials.
			return "", nil
		}
		return "", fmt.Errorf("Incorrect client secret for application: %s", application.Name)
	}

	return object.GetAppUserId(application), nil
}

func getUsernameByAccessKey(ctx *context.Context) (string, error) {
	accessKey := ctx.Input.Query("accessKey")
	accessSecret := ctx.Input.Query("accessSecret")
	// the agent platforms that only send fixed headers to an MCP server, e.g. Alibaba Cloud Bailian, Baidu Qianfan and Coze
	if accessKey == "" && accessSecret == "" && (strings.HasPrefix(ctx.Request.URL.Path, "/api/server/") || object.IsBuiltinMcpPath(ctx.Request.URL.Path)) {
		accessKey = ctx.Request.Header.Get("X-Casdoor-Access-Key")
		accessSecret = ctx.Request.Header.Get("X-Casdoor-Access-Secret")
	}
	return getUsernameByKeyPair(accessKey, accessSecret)
}

// getUsernameByKeyPair authenticates an access key of the "Keys" page, which belongs to a user or an application
func getUsernameByKeyPair(accessKey string, accessSecret string) (string, error) {
	if accessKey == "" || accessSecret == "" {
		return "", nil
	}

	key, err := object.GetKeyByAccessKey(accessKey)
	if err != nil {
		return "", err
	}
	if key == nil {
		return "", fmt.Errorf("Access key not found: %s", accessKey)
	}

	if key.AccessSecret != accessSecret {
		return "", fmt.Errorf("Incorrect access secret for key: %s", key.Name)
	}

	if key.State != "Active" {
		return "", fmt.Errorf("Access key is not active: %s", key.Name)
	}

	if key.ExpireTime != "" {
		expireTime, err := time.Parse(time.RFC3339, key.ExpireTime)
		if err != nil {
			return "", fmt.Errorf("Invalid expire time format for key: %s", key.Name)
		}
		if time.Now().After(expireTime) {
			return "", fmt.Errorf("Access key has expired, expireTime = %s", key.ExpireTime)
		}
	}

	if key.User != "" {
		isUserActive, err := key.IsUserActive()
		if err != nil {
			return "", err
		}
		if !isUserActive {
			return "", fmt.Errorf("The user of access key: %s is forbidden or deleted", key.Name)
		}
		return util.GetId(key.Organization, key.User), nil
	}

	if key.Application != "" {
		return fmt.Sprintf("app/%s", key.Application), nil
	}

	return "", nil
}

func getSessionUser(ctx *context.Context) string {
	user := ctx.Input.CruSession.Get(stdcontext.Background(), "username")
	if user == nil {
		return ""
	}

	return user.(string)
}

func setSessionUser(ctx *context.Context, user string) {
	ctx.Input.SetData(requestCredentialUserKey, user)

	err := ctx.Input.CruSession.Set(stdcontext.Background(), "username", user)
	if err != nil {
		panic(err)
	}

	// https://github.com/beego/beego/issues/3445#issuecomment-455411915
	ctx.Input.CruSession.SessionRelease(stdcontext.Background(), ctx.ResponseWriter)
}

func setSessionSigninToken(ctx *context.Context, userId string, token *object.Token) {
	tokenId, _ := ctx.Input.CruSession.Get(stdcontext.Background(), object.SessionSigninTokenId).(string)
	if tokenId == "" && getSessionUser(ctx) == userId {
		return
	}

	err := ctx.Input.CruSession.Set(stdcontext.Background(), object.SessionSigninTokenId, token.GetId())
	if err != nil {
		panic(err)
	}
}

func clearSessionOfRevokedToken(ctx *context.Context) error {
	tokenId, _ := ctx.Input.CruSession.Get(stdcontext.Background(), object.SessionSigninTokenId).(string)
	if tokenId == "" {
		return nil
	}

	token, err := object.GetToken(tokenId)
	if err != nil {
		return err
	}
	if token != nil && token.ExpiresIn > 0 {
		isExpired, _ := util.IsTokenExpired(token.CreatedTime, token.ExpiresIn)
		if !isExpired {
			return nil
		}
	}

	return clearSessionOfToken(ctx)
}

// clearSessionOfToken signs out the session that AutoSigninFilter created from an access token
func clearSessionOfToken(ctx *context.Context) error {
	for _, key := range []string{"username", "SessionData", "accessToken", "scope", "aud", object.SessionSigninTokenId} {
		err := ctx.Input.CruSession.Delete(stdcontext.Background(), key)
		if err != nil {
			return err
		}
	}
	ctx.Input.CruSession.SessionRelease(stdcontext.Background(), ctx.ResponseWriter)
	return nil
}

func setSessionExpire(ctx *context.Context, ExpireTime int64) {
	SessionData := struct{ ExpireTime int64 }{ExpireTime: ExpireTime}
	err := ctx.Input.CruSession.Set(stdcontext.Background(), "SessionData", util.StructToJson(SessionData))
	if err != nil {
		panic(err)
	}
	ctx.Input.CruSession.SessionRelease(stdcontext.Background(), ctx.ResponseWriter)
}

func setSessionOidc(ctx *context.Context, scope string, aud string) {
	err := ctx.Input.CruSession.Set(stdcontext.Background(), "scope", scope)
	if err != nil {
		panic(err)
	}
	err = ctx.Input.CruSession.Set(stdcontext.Background(), "aud", aud)
	if err != nil {
		panic(err)
	}
	ctx.Input.CruSession.SessionRelease(stdcontext.Background(), ctx.ResponseWriter)
}

func parseBearerToken(ctx *context.Context) string {
	header := ctx.Request.Header.Get("Authorization")
	tokens := strings.Split(header, " ")
	if len(tokens) != 2 {
		return ""
	}

	// Accept both "Bearer" (RFC 6750) and "DPoP" (RFC 9449) authorization schemes.
	prefix := tokens[0]
	if prefix != "Bearer" && prefix != "DPoP" {
		return ""
	}

	return tokens[1]
}

func getHostname(s string) string {
	if s == "" {
		return ""
	}

	l, err := url.Parse(s)
	if err != nil {
		panic(err)
	}

	res := l.Hostname()
	return res
}

func removePort(s string) string {
	ipStr, _, err := net.SplitHostPort(s)
	if err != nil {
		ipStr = s
	}
	return ipStr
}
