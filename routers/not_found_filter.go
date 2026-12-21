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

package routers

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/beego/beego/v2/server/web"
	"github.com/beego/beego/v2/server/web/context"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
)

// apiAliases are APIs that integrations often guess, with the API that does the same
var apiAliases = map[string]string{
	"/api/get-user-by-id":       "/api/get-user?owner=<organization>&userId=<id>",
	"/api/get-user-by-name":     "/api/get-user?id=<organization>/<name>",
	"/api/get-user-by-username": "/api/get-user?id=<organization>/<name>",
	"/api/token":                "/api/login/oauth/access_token",
	"/api/oauth/token":          "/api/login/oauth/access_token",
	"/api/create-user":          "/api/add-user",
	"/api/delete-users":         "/api/delete-user",
}

func getEditDistance(a string, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// getSimilarApi is the API an unknown one was most likely meant to be, or ""
func getSimilarApi(urlPath string) string {
	if alias, ok := apiAliases[strings.TrimSuffix(urlPath, "/")]; ok {
		return alias
	}

	best, bestDistance := "", len(urlPath)/4+1
	for _, info := range web.BeeApp.Handlers.GetAllControllerInfo() {
		pattern := info.GetPattern()
		if !strings.HasPrefix(pattern, "/api/") || strings.Contains(pattern, ":") || strings.Contains(pattern, "*") {
			continue
		}
		distance := getEditDistance(urlPath, pattern)
		if distance < bestDistance {
			best, bestDistance = pattern, distance
		}
	}
	return best
}

// getApiMethods are the methods the API at the request's path accepts, none when the path is not an API
func getApiMethods(ctx *context.Context) []string {
	method := ctx.Request.Method
	defer func() { ctx.Request.Method = method }()

	var methods []string
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		ctx.Request.Method = m
		if _, ok := web.BeeApp.Handlers.FindRouter(ctx); ok {
			methods = append(methods, m)
		}
	}
	return methods
}

// NotFoundApiFilter answers an API that doesn't exist with a JSON error instead of the HTML 404 page, and names the API
// that was likely meant. It runs before the authorization, so that a caller without the right to the path learns that
// it does not exist instead of "Unauthorized operation". The calls with credentials are recorded: they come from an
// integration that is wrong, and its admins find them with the other errors of their applications.
func NotFoundApiFilter(ctx *context.Context) {
	urlPath := ctx.Request.URL.Path
	if !strings.HasPrefix(urlPath, "/api/") || ctx.Input.RunController != nil {
		return
	}

	if _, ok := web.BeeApp.Handlers.FindRouter(ctx); ok {
		return
	}

	statusCode := http.StatusNotFound
	var msg string
	if methods := getApiMethods(ctx); len(methods) != 0 {
		if ctx.Request.Method == http.MethodOptions {
			return
		}
		// e.g. the Streamable HTTP transport of MCP requires 405 for GET /api/mcp
		statusCode = http.StatusMethodNotAllowed
		ctx.Output.Header("Allow", strings.Join(methods, ", "))
		msg = fmt.Sprintf("the API: %s only accepts %s, not %s", urlPath, strings.Join(methods, ", "), ctx.Request.Method)
	} else {
		msg = fmt.Sprintf("the API: %s %s does not exist", ctx.Request.Method, urlPath)
		if similar := getSimilarApi(urlPath); similar != "" {
			msg += fmt.Sprintf(", did you mean %s", similar)
		}
		msg += ", see /swagger for the list of APIs"
	}
	ctx.Output.SetStatus(statusCode)
	if statusCode == http.StatusMethodNotAllowed {
		// not through responseError, which turns errors of MCP paths into an authentication challenge
		err := ctx.Output.JSON(Response{Status: "error", Msg: msg}, true, false)
		if err != nil {
			panic(err)
		}
	} else {
		responseError(ctx, msg)
	}

	username := getUsername(ctx)
	// MCP clients probe GET /api/mcp as the protocol asks, it is not an error of the integration
	if username == "" || (statusCode == http.StatusMethodNotAllowed && isMcpRequest(urlPath)) {
		return
	}
	record, err := object.NewRecord(ctx)
	if err != nil {
		return
	}
	err = record.SetUser(username)
	if err != nil {
		return
	}
	record.StatusCode = statusCode
	record.Response = fmt.Sprintf("{status:\"error\", msg:\"%s\"}", msg)
	util.SafeGoroutine(func() {
		object.AddRecord(record)
	})
}
