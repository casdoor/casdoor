// Copyright 2025 The Casdoor Authors. All Rights Reserved.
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
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/beego/beego/v2/server/web/context"
)

var forbiddenChars = `/?:#&%=+;`

// these add APIs either generate the name themselves or have no name field
var addPathsWithoutName = map[string]bool{
	"/api/add-ldap":           true,
	"/api/add-policy":         true,
	"/api/add-record":         true,
	"/api/add-ticket-message": true,
	"/api/add-transaction":    true,
}

// these update APIs find their object without the "id" query parameter
var updatePathsWithoutId = map[string]bool{
	"/api/update-device":      true,
	"/api/update-flow":        true,
	"/api/update-ldap":        true,
	"/api/update-permissions": true,
	"/api/update-session":     true,
	"/api/update-setting":     true,
	"/api/update-user":        true,
}

// these delete APIs take no object with a name in the body
var deletePathsWithoutName = map[string]bool{
	"/api/delete-device":              true,
	"/api/delete-flow":                true,
	"/api/delete-ldap":                true,
	"/api/delete-mfa":                 true,
	"/api/delete-my-session":          true,
	"/api/delete-my-vault-credential": true,
	"/api/delete-own-account":         true,
}

func FieldValidationFilter(ctx *context.Context) {
	if ctx.Input.Method() != "POST" {
		return
	}

	urlPath := ctx.Request.URL.Path
	isDelete := strings.HasPrefix(urlPath, "/api/delete-") && !deletePathsWithoutName[urlPath]
	if !(strings.HasPrefix(urlPath, "/api/add-") || strings.HasPrefix(urlPath, "/api/update-") || isDelete) {
		return
	}

	if strings.HasPrefix(urlPath, "/api/update-") && !updatePathsWithoutId[urlPath] && strings.TrimSpace(ctx.Input.Query("id")) == "" {
		responseError(ctx, "Parameter 'id' cannot be empty, pass the object as ?id=<owner>/<name>")
		return
	}

	bodyBytes, err := io.ReadAll(ctx.Request.Body)
	if err != nil || len(bodyBytes) == 0 {
		return
	}

	ctx.Request.Body = io.NopCloser(strings.NewReader(string(bodyBytes)))

	var requestData struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(bodyBytes, &requestData); err != nil {
		return
	}

	if isDelete {
		if strings.TrimSpace(requestData.Name) == "" {
			responseError(ctx, "Field 'name' cannot be empty, send the object to delete as the JSON body, such as {\"owner\": \"...\", \"name\": \"...\"}")
		}
		return
	}

	if strings.HasPrefix(urlPath, "/api/add-") && !addPathsWithoutName[urlPath] && strings.TrimSpace(requestData.Name) == "" {
		responseError(ctx, "Field 'name' cannot be empty")
		return
	}

	if strings.ContainsAny(requestData.Name, forbiddenChars) {
		responseError(ctx, fmt.Sprintf("Field 'name' contains forbidden characters: %q", forbiddenChars))
		return
	}
}
