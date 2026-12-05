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
	"bytes"
	stdcontext "context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/beego/beego/v2/core/logs"
	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/controllers"
	"github.com/casdoor/casdoor/ee"
	"github.com/casdoor/casdoor/mcpself"
	"github.com/casdoor/casdoor/object"

	"github.com/beego/beego/v2/server/web/context"
	"github.com/casdoor/casdoor/authz"
	"github.com/casdoor/casdoor/util"
)

var orgOwnerObject = []string{
	"-organization",
	"-syncer",
	"-migration",
	"-webhook",
	"-application",
	"-token",
}

// organizationParamObject lists the APIs whose controllers scope the returned or
// modified objects by the "organization" query param, which makes that param the
// object to authorize against.
var organizationParamObject = []string{
	"/api/get-applications",
	"/api/get-organization-applications",
	"/api/get-syncers",
	"/api/get-syncer",
	"/api/run-syncer",
	"/api/get-migrations",
	"/api/get-migration",
	"/api/get-tokens",
	"/api/get-token",
	"/api/get-webhooks",
	"/api/get-webhook",
	"/api/get-webhook-events",
}

var ownerParamObject = []string{
	"/api/get-dashboard",
	"/api/get-dashboard-providers",
	"/api/get-dashboard-mfa",
	"/api/get-dashboard-heatmap",
	"/api/get-dashboard-security",
	"/api/get-user-count",
}

var sessionPkIdObject = []string{
	"/api/get-session",
	"/api/is-session-duplicated",
}

// sessionObject lists the APIs whose controllers ignore the request parameters and
// act on the signed-in user's organization (false) or on the user themselves (true),
// which makes that the object to authorize against.
var sessionObject = map[string]bool{
	"/api/upload-groups":                false,
	"/api/upload-roles":                 false,
	"/api/upload-permissions":           false,
	"/api/get-permissions-by-submitter": true,
}

func getSessionObject(ctx *context.Context, withName bool) (string, string, error) {
	userId, ok := ctx.Input.GetData("currentUserId").(string)
	if !ok || userId == "" {
		return "", "", nil
	}

	owner, name, err := util.GetOwnerAndNameFromIdWithError(userId)
	if err != nil {
		return "", "", err
	}
	if !withName {
		name = ""
	}
	return owner, name, nil
}

func getSessionPkIdObject(ctx *context.Context) (string, string, error) {
	sessionPkId := ctx.Input.Query("sessionPkId")
	tokens := strings.Split(sessionPkId, "/")
	if len(tokens) != 3 || tokens[0] == "" || tokens[1] == "" {
		return "", "", fmt.Errorf("invalid sessionPkId: %s", sessionPkId)
	}
	return tokens[0], tokens[1], nil
}

type Object struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

type ObjectWithOrg struct {
	Object
	Organization string `json:"organization"`
}

// ownerNameFromForm parses form or multipart body for authorization checks when the
// request is not JSON (e.g. MFA APIs use FormData). RequestBodyFilter caches the raw
// body but leaves Request.Body restorable for ParseForm/ParseMultipartForm.
func ownerNameFromForm(ctx *context.Context) (string, string) {
	ct := ctx.Request.Header.Get("Content-Type")
	if strings.Contains(ct, "multipart/form-data") {
		_ = ctx.Request.ParseMultipartForm(32 << 20)
	} else {
		_ = ctx.Request.ParseForm()
	}
	return ctx.Request.Form.Get("owner"), ctx.Request.Form.Get("name")
}

var provisioningObject = []string{
	"/api/test-provisioning",
	"/api/sync-provisioning",
	"/api/retry-provisioning",
	"/api/get-provisioned-accounts",
	"/api/get-provisioning-tasks",
	"/api/test-federated-token",
}

func getProvisioningObject(ctx *context.Context) (string, string, error) {
	application, err := object.GetApplication(ctx.Input.Query("id"))
	if err != nil {
		return "", "", err
	}
	if application == nil {
		return "", "", nil
	}
	return application.Organization, application.Name, nil
}

func checkIsOrgOwnerObject(urlPath string) bool {
	for _, suffix := range orgOwnerObject {
		if strings.HasSuffix(urlPath, suffix) || strings.Contains(urlPath, suffix+"s") {
			return true
		}
	}
	return false
}

func getUsername(ctx *context.Context) (username string) {
	username, ok := ctx.Input.Session("username").(string)
	if !ok || username == "" {
		username, _ = getUsernameByClientIdSecret(ctx)
	}

	session := ctx.Input.Session("SessionData")
	if session == nil {
		return
	}

	sessionData := &controllers.SessionData{}
	err := util.JsonToStruct(session.(string), sessionData)
	if err != nil {
		logs.Error("GetSessionData failed, error: %s", err)
		return ""
	}

	if sessionData.ExpireTime != 0 &&
		sessionData.ExpireTime < time.Now().Unix() {
		err = ctx.Input.CruSession.Set(stdcontext.Background(), "username", "")
		if err != nil {
			logs.Error("Failed to clear expired session, error: %s", err)
			return ""
		}
		err = ctx.Input.CruSession.Delete(stdcontext.Background(), "SessionData")
		if err != nil {
			logs.Error("Failed to clear expired session, error: %s", err)
		}
		return ""
	}

	if username != "" && sessionData.SlidingHours > 0 {
		extendSlidingSession(ctx, sessionData)
	}

	return
}

const requestCredentialUserKey = "requestCredentialUser"

func isCrossOriginCookieRequest(ctx *context.Context) bool {
	method := ctx.Request.Method
	if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
		return false
	}
	if strings.HasPrefix(getRequestPath(ctx), "/api/saml/logout/") {
		return false
	}

	origin := ctx.Request.Header.Get("Origin")
	if origin == "" || util.IsCredentialedOrigin(origin, conf.GetConfigString("origin"), ctx.Request.Host) {
		return false
	}

	requestCredentialUser, _ := ctx.Input.GetData(requestCredentialUserKey).(string)
	return requestCredentialUser == ""
}

func getSubject(ctx *context.Context) (string, string) {
	username := getUsername(ctx)
	if username == "" || isCrossOriginCookieRequest(ctx) {
		return "anonymous", "anonymous"
	}

	// username == "built-in/admin"
	owner, name, err := util.GetOwnerAndNameFromIdWithError(username)
	if err != nil {
		panic(err)
	}
	return owner, name
}

func getRunSyncerObject(ctx *context.Context) (string, string, error) {
	_, name, err := util.GetOwnerAndNameFromIdWithError(ctx.Input.Query("id"))
	if err != nil {
		return "", "", err
	}
	return ctx.Input.Query("organization"), name, nil
}

func getObject(ctx *context.Context) (string, string, error) {
	method := ctx.Request.Method
	path := getRequestPath(ctx)

	// an application row is owned by "admin", the provisioning of an application is authorized by its organization
	if util.InSlice(provisioningObject, path) {
		return getProvisioningObject(ctx)
	}
	// the controller imports the applications into the organization of the admin who uploads them
	if path == "/api/upload-applications" {
		username := getUsername(ctx)
		if username == "" {
			return "", "", nil
		}
		owner, _ := util.GetOwnerAndNameFromIdNoCheck(username)
		return owner, "", nil
	}

	if strings.HasPrefix(path, "/api/server/") {
		return ctx.Input.Param(":owner"), ctx.Input.Param(":name"), nil
	}

	if withName, ok := sessionObject[path]; ok {
		return getSessionObject(ctx, withName)
	}

	if method == http.MethodGet {
		if util.InSlice(sessionPkIdObject, path) {
			return getSessionPkIdObject(ctx)
		}

		if util.InSlice(ownerParamObject, path) {
			return ctx.Input.Query("owner"), "", nil
		}

		if path == "/api/get-policies" {
			// GetPolicies() works on the adapter as soon as "adapterId" is given and
			// falls back to the enforcer of "id", so authorize the same way.
			adapterId := ctx.Input.Query("adapterId")
			if adapterId != "" {
				return util.GetOwnerAndNameFromIdWithError(adapterId)
			}

			// query == "?id=built-in/admin"
			id := ctx.Input.Query("id")
			if id != "" && id != "/" {
				return util.GetOwnerAndNameFromIdWithError(id)
			}
		}

		// The "organization" query param may decide the authorized object only for the
		// APIs whose controllers really scope the operation by it. Anywhere else it is
		// an unverified claim that would let a client get a request authorized against
		// its own organization and executed against another organization's object.
		organization := ""
		if util.InSlice(organizationParamObject, path) {
			organization = ctx.Input.Query("organization")
		}

		if !(strings.HasPrefix(path, "/api/get-") && strings.HasSuffix(path, "s")) || path == "/api/get-ldap-users" {
			// query == "?id=built-in/admin"
			id := ctx.Input.Query("id")
			if id != "" {
				owner, name, err := util.GetOwnerAndNameFromIdWithError(id)
				if err != nil {
					return owner, name, err
				}
				if organization != "" {
					return organization, name, nil
				}

				if strings.HasSuffix(path, "organization") {
					return name, name, nil
				}
				return owner, name, nil
			}
		}

		owner := ctx.Input.Query("owner")
		if organization != "" {
			return organization, "", nil
		}
		if owner != "" {
			return owner, "", nil
		}

		return "", "", nil
	} else {
		if path == "/api/run-syncer" || path == "/api/run-migration" {
			return getRunSyncerObject(ctx)
		}

		if path == "/api/add-policy" || path == "/api/remove-policy" || path == "/api/update-policy" || path == "/api/send-invitation" {
			id := ctx.Input.Query("id")
			if id != "" {
				return util.GetOwnerAndNameFromIdWithError(id)
			}
		}

		if path == "/api/enforce" || path == "/api/batch-enforce" {
			// the body is the casbin request, the object is the permission, model or enforcer
			for _, param := range []string{"permissionId", "modelId", "enforcerId"} {
				if id := ctx.Input.Query(param); id != "" {
					return util.GetOwnerAndNameFromIdWithError(id)
				}
			}

			// a resource ID has no owner, the controller checks the permissions of the caller's organization
			if ctx.Input.Query("resourceId") != "" {
				user, err := object.GetUserOrAppUser(getUsername(ctx))
				if err != nil {
					return "", "", err
				}
				if user != nil {
					return user.Owner, "", nil
				}
			}
		}

		isOwnerObjPath := checkIsOrgOwnerObject(path)

		// For non-GET requests, if the `id` query param is present it is the
		// authoritative identifier of the object being operated on.  Use it
		// instead of the request body so that an attacker cannot spoof the
		// object owner by injecting "owner":"admin" (or any other value) into
		// the request body while pointing the URL at a different organization's
		// resource.
		if id := ctx.Input.Query("id"); id != "" && (!isOwnerObjPath || strings.HasSuffix(path, "update-organization")) {
			owner, name, err := util.GetOwnerAndNameFromIdWithError(id)
			if err == nil {
				// an organization row is owned by "admin", authorize it by its own name
				if strings.HasSuffix(path, "-organization") {
					return name, name, nil
				}
				return owner, name, nil
			}
		}

		owner, name := getObjectFromBody(ctx, path)
		return owner, name, nil
	}
}

// getObjectFromBody returns the object described by the request body, which is the
// object most controllers actually operate on.
func getObjectFromBody(ctx *context.Context, path string) (string, string) {
	body := ctx.Input.RequestBody
	if len(body) == 0 {
		return ctx.Request.Form.Get("owner"), ctx.Request.Form.Get("name")
	}

	if items, ok := getBodyItems(body); ok {
		for _, item := range items {
			owner, name, ok := getObjectFromJson(item, path)
			if ok && owner != "" {
				return owner, name
			}
		}
		return ownerNameFromForm(ctx)
	}

	owner, name, ok := getObjectFromJson(body, path)
	if !ok {
		// Form-urlencoded, multipart, or other non-JSON body (common for web FormData).
		return ownerNameFromForm(ctx)
	}
	return owner, name
}

func getObjectsFromBody(ctx *context.Context, path string) []Object {
	items, ok := getBodyItems(ctx.Input.RequestBody)
	if !ok {
		return nil
	}

	objects := []Object{}
	for _, item := range items {
		owner, name, ok := getObjectFromJson(item, path)
		if ok {
			objects = append(objects, Object{Owner: owner, Name: name})
		}
	}
	return objects
}

func getBodyItems(body []byte) ([]json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, false
	}

	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, false
	}
	return items, true
}

func getObjectFromJson(body []byte, path string) (string, string, bool) {
	if checkIsOrgOwnerObject(path) && !strings.HasSuffix(path, "-organization") {
		var objWithOrg ObjectWithOrg
		err := json.Unmarshal(body, &objWithOrg)
		if err != nil {
			return "", "", false
		}
		return objWithOrg.Organization, objWithOrg.Name, true
	}

	var obj Object
	err := json.Unmarshal(body, &obj)
	if err != nil {
		return "", "", false
	}

	if strings.HasSuffix(path, "-organization") {
		return obj.Name, obj.Name, true
	}

	if path == "/api/delete-resource" {
		tokens := strings.Split(obj.Name, "/")
		if len(tokens) >= 5 {
			obj.Name = tokens[4]
		}
	}

	return obj.Owner, obj.Name, true
}

// getObjects returns every object the request may act on. The authorization layer
// resolves the object from the "?id=" query param, while many controllers ignore it
// and act on the owner and name carried by the request body, so both objects must be
// authorized. Otherwise an org admin can have a request authorized against an object
// of their own organization and executed against another organization's object.
func getObjects(ctx *context.Context) ([]Object, error) {
	path := getRequestPath(ctx)
	if object.IsBuiltinMcpPath(path) && ctx.Request.Method == http.MethodPost {
		objects, err := getMcpObjects(ctx)
		if err != nil {
			return nil, err
		}
		if len(objects) == 0 {
			objects = []Object{{}}
		}
		return objects, nil
	}

	owner, name, err := getObject(ctx)
	if err != nil {
		return nil, err
	}

	objects := []Object{{Owner: owner, Name: name}}

	if ctx.Request.Method == http.MethodGet {
		// Some APIs accept both "?id=" and "?owner=" and read the latter, e.g.
		// /api/get-user-count and /api/get-dashboard, so authorize it as well. The
		// APIs scoped by "?organization=" are left out, their row owner is "admin".
		queryOwner := ctx.Input.Query("owner")
		if queryOwner != "" && queryOwner != owner && !util.InSlice(organizationParamObject, path) {
			objects = append(objects, Object{Owner: queryOwner})
		}
		return objects, nil
	}

	if _, ok := sessionObject[path]; ok {
		return objects, nil
	}

	bodyOwner, bodyName := getObjectFromBody(ctx, path)
	objects = appendObject(objects, bodyOwner, bodyName)

	for _, obj := range getObjectsFromBody(ctx, path) {
		objects = appendObject(objects, obj.Owner, obj.Name)
	}

	formOwner, formName := ownerNameFromForm(ctx)
	objects = appendObject(objects, formOwner, formName)

	return objects, nil
}

func appendObject(objects []Object, owner string, name string) []Object {
	if owner == "" {
		return objects
	}

	for _, obj := range objects {
		if obj.Owner == owner && obj.Name == name {
			return objects
		}
	}
	return append(objects, Object{Owner: owner, Name: name})
}

func willLog(subOwner string, subName string, method string, urlPath string, objOwner string, objName string) bool {
	if subOwner == "anonymous" && subName == "anonymous" && method == "GET" && (urlPath == "/api/get-account" || urlPath == "/api/get-app-login" || urlPath == "/api/get-init-admin-status") && objOwner == "" && objName == "" {
		return false
	}
	return true
}

// getRequestPath returns the request path normalized the same way beego normalizes it
// before routing, so the authorized path is always the path that gets dispatched
func getRequestPath(ctx *context.Context) string {
	return path.Clean(ctx.Request.URL.Path)
}

func getUrlPath(ctx *context.Context) string {
	urlPath := getRequestPath(ctx)

	if strings.HasPrefix(urlPath, "/cas") && (strings.HasSuffix(urlPath, "/serviceValidate") || strings.HasSuffix(urlPath, "/proxy") || strings.HasSuffix(urlPath, "/proxyValidate") || strings.HasSuffix(urlPath, "/validate") || strings.HasSuffix(urlPath, "/p3/serviceValidate") || strings.HasSuffix(urlPath, "/p3/proxyValidate") || strings.HasSuffix(urlPath, "/samlValidate")) {
		return "/cas"
	}

	if strings.HasPrefix(urlPath, "/scim") {
		return "/scim"
	}

	if object.IsBuiltinMcpPath(urlPath) {
		return "/api/mcp"
	}

	if strings.HasPrefix(urlPath, "/api/login/oauth") {
		return "/api/login/oauth"
	}

	if strings.HasPrefix(urlPath, "/api/oauth/register") {
		return "/api/oauth/register"
	}

	if strings.HasPrefix(urlPath, "/api/webauthn") {
		return "/api/webauthn"
	}

	if strings.HasPrefix(urlPath, "/api/saml/redirect") {
		return "/api/saml/redirect"
	}

	if strings.HasPrefix(urlPath, "/api/saml/logout") {
		return "/api/saml/logout"
	}

	return urlPath
}

func getExtraInfo(ctx *context.Context, urlPath string) map[string]interface{} {
	var extra map[string]interface{}
	if urlPath == "/api/mcp" {
		var req mcpself.McpRequest
		if err := json.Unmarshal(ctx.Input.RequestBody, &req); err != nil || req.Method == "" {
			return nil
		}

		extra = map[string]interface{}{
			"detailPathUrl": req.Method,
		}

		// a tool that an extension adds calls the REST APIs inside the server, each call is authorized by itself
		var params mcpself.McpCallToolParams
		if req.Method == "tools/call" && json.Unmarshal(req.Params, &params) == nil && mcpself.IsExtraTool(params.Name) {
			extra["isExtraTool"] = true
		}
	}
	return extra
}

func getImpersonateUser(ctx *context.Context, subOwner, subName, username string) (string, string, string) {
	impersonateUser, ok := ctx.Input.Session("impersonateUser").(string)
	impersonateUserCookie := ctx.GetCookie("impersonateUser")
	if ok && impersonateUser != "" && impersonateUserCookie != "" {
		user, err := object.GetUser(util.GetId(subOwner, subName))
		if err != nil {
			panic(err)
		}

		if user != nil {
			impUserOwner, impUserName, err := util.GetOwnerAndNameFromIdWithError(impersonateUser)
			if err != nil {
				panic(err)
			}

			if user.IsGlobalAdmin() || (user.IsAdmin && impUserOwner == user.Owner) {
				ctx.Input.SetData("impersonating", true)
				// For exit-impersonate-user, keep the real admin identity so authz uses admin's permissions
				if getUrlPath(ctx) == "/api/exit-impersonate-user" {
					return subOwner, subName, username
				}
				return impUserOwner, impUserName, impersonateUser
			}
		}
	}

	return subOwner, subName, username
}

func ApiFilter(ctx *context.Context) {
	urlPath := getUrlPath(ctx)
	// the MCP server has no SSE stream to open with GET, so the Streamable HTTP transport requires 405 for it
	if urlPath == "/api/mcp" && ctx.Request.Method != http.MethodPost && ctx.Request.Method != http.MethodOptions {
		ctx.Output.Header("Allow", http.MethodPost)
		ctx.Output.SetStatus(http.StatusMethodNotAllowed)
		ctx.Output.Body([]byte{})
		return
	}

	// before the subject is read: it may sign out a session left by another application's token
	if !checkDynamicClientSession(ctx, urlPath) {
		return
	}

	subOwner, subName := getSubject(ctx)
	// stash current user info into request context for controllers
	username := ""
	if !(subOwner == "anonymous" && subName == "anonymous") {
		username = fmt.Sprintf("%s/%s", subOwner, subName)
		subOwner, subName, username = getImpersonateUser(ctx, subOwner, subName, username)
	}
	ctx.Input.SetData("currentUserId", username)

	// the Session row belongs to the signed-in user, not to the impersonated one
	if sessionUser := getSessionUser(ctx); sessionUser != "" {
		sessionOwner, sessionName := util.GetOwnerAndNameFromIdNoCheck(sessionUser)
		beegoSessionId := ctx.Input.CruSession.SessionID(stdcontext.Background())
		util.SafeGoroutine(func() {
			err := object.UpdateSessionLastActiveTime(sessionOwner, sessionName, beegoSessionId)
			if err != nil {
				logs.Error("UpdateSessionLastActiveTime failed, error: %s", err)
			}
		})
	}

	method := ctx.Request.Method
	if strings.HasPrefix(urlPath, "/api/notify-payment") {
		urlPath = "/api/notify-payment"
	}
	extraInfo := getExtraInfo(ctx, urlPath)

	isAllowed, objOwner, objName, err := authorizeRequest(ctx, subOwner, subName, method, urlPath, extraInfo)
	if err != nil {
		responseError(ctx, err.Error())
		return
	}

	if method != "GET" && !strings.HasSuffix(urlPath, "-entry") {
		util.SafeGoroutine(func() {
			writePermissionLog(objOwner, subOwner, subName, method, urlPath, isAllowed)
		})
	}

	result := "deny"
	if isAllowed {
		result = "allow"
	}

	if willLog(subOwner, subName, method, urlPath, objOwner, objName) {
		logLine := fmt.Sprintf("subOwner = %s, subName = %s, method = %s, urlPath = %s, obj.Owner = %s, obj.Name = %s, result = %s",
			subOwner, subName, method, urlPath, objOwner, objName, result)
		extra := formatExtraInfo(extraInfo)
		if extra != "" {
			logLine += fmt.Sprintf(", extraInfo = %s", extra)
		}
		fmt.Println(logLine)
		util.LogInfo(ctx, logLine)
	}

	if !isAllowed {
		denyRequest(ctx)
		record, err := object.NewRecord(ctx)
		if err != nil {
			return
		}

		// "anonymous" is the sentinel subject of an unauthenticated request, not a real user
		if subOwner == "anonymous" {
			record.User = subName
			record.Organization = getOrganizationFromRequest(ctx)
		} else {
			err = record.SetUser(util.GetId(subOwner, subName))
			if err != nil {
				return
			}
		}
		record.Response = fmt.Sprintf("{status:\"error\", msg:\"%s\"}", T(ctx, "auth:Unauthorized operation"))

		util.SafeGoroutine(func() {
			object.AddRecord(record)
		})
	}
}

// authorizeRequest tells whether the subject may make the request, and the object that decided it
func authorizeRequest(ctx *context.Context, subOwner string, subName string, method string, urlPath string, extraInfo map[string]interface{}) (bool, string, string, error) {
	objects := []Object{{}}
	if urlPath != "/api/get-app-login" && urlPath != "/api/get-resource" {
		var err error
		objects, err = getObjects(ctx)
		if err != nil {
			return false, "", "", err
		}
	}
	objOwner, objName := objects[0].Owner, objects[0].Name

	isAllowed := true
	for _, obj := range objects {
		allowed, err := authz.IsAllowed(subOwner, subName, method, urlPath, obj.Owner, obj.Name, extraInfo)
		if err != nil {
			return false, "", "", err
		}

		if !allowed {
			isAllowed = false
			objOwner, objName = obj.Owner, obj.Name
			break
		}
	}

	// a delegated admin may administer the users, groups and applications in their scope, the controllers check
	// the objects against the scope
	scope, err := checkDelegatedAdmin(ctx, subOwner, subName, method, urlPath, objects)
	if err != nil {
		return false, "", "", err
	}
	if scope != nil && !isAllowed {
		isAllowed = true
		objOwner, objName = objects[0].Owner, objects[0].Name
	}

	// the separation of the system, security and audit admins narrows what an allowed admin may do
	if isAllowed {
		err := ee.CheckAdminDuty(subOwner, subName, method, urlPath, objOwner, objName)
		if dutyErr, ok := err.(*ee.AdminDutyError); ok {
			return false, "", "", errors.New(translateAdminDutyError(ctx, dutyErr))
		}
	}

	return isAllowed, objOwner, objName, nil
}

// authorizeInternalRequest authorizes a request that a tool of the MCP server makes to the REST API inside the server,
// for the user of the tool call, as the same request from outside would be
func authorizeInternalRequest(ctx *context.Context) error {
	subOwner, subName := "anonymous", "anonymous"
	if username, _ := ctx.Input.GetData("currentUserId").(string); username != "" {
		subOwner, subName = util.GetOwnerAndNameFromIdNoCheck(username)
	}

	urlPath := getUrlPath(ctx)
	isAllowed, _, _, err := authorizeRequest(ctx, subOwner, subName, ctx.Request.Method, urlPath, nil)
	if err != nil {
		return err
	}
	if !isAllowed {
		return errors.New(T(ctx, "auth:Unauthorized operation"))
	}
	return nil
}

func init() {
	mcpself.AuthorizeRequestHook = authorizeInternalRequest
}

// dynamicClientApis are the only APIs a session signed in with the access token of a dynamically
// registered client may call: anyone can register such a client and get users to authorize it
var dynamicClientApis = []string{
	"/api/userinfo",
	"/api/user",
	"/api/mcp",
	"/api/login/oauth",
}

// crossOrgClientApis are the only APIs a session signed in with the access token of another
// organization's application may call: its admin gets the token of any global admin signing in to it
var crossOrgClientApis = []string{
	"/api/userinfo",
	"/api/user",
	"/api/login/oauth",
}

// checkDynamicClientSession keys on the "aud" that AutoSigninFilter stores in the session, so the
// session cookie returned with a token-authenticated response is limited the same as the token
func checkDynamicClientSession(ctx *context.Context, urlPath string) bool {
	aud, ok := ctx.Input.Session("aud").(string)
	if !ok || aud == "" {
		return true
	}

	application, err := object.GetApplicationByClientId(aud)
	if err != nil {
		responseError(ctx, err.Error())
		return false
	}
	// the application is gone (e.g. a dynamic client deleted itself): the session can no longer be limited by it
	if application != nil && isClientSessionApiAllowed(application, getSessionUser(ctx), urlPath) {
		return true
	}

	// a request that carries the access token itself is the client using it: keep it within the token's limits
	if credentialUser, _ := ctx.Input.GetData(requestCredentialUserKey).(string); credentialUser != "" {
		denyRequest(ctx)
		return false
	}

	// otherwise it is the browser, sending only the cookie that the token-authenticated response left behind:
	// sign that session out and go on as anonymous, so the login page and the rest of Casdoor keep working there
	err = clearSessionOfToken(ctx)
	if err != nil {
		responseError(ctx, err.Error())
		return false
	}
	return true
}

func isRestrictedClientSession(ctx *context.Context) (bool, error) {
	aud, ok := ctx.Input.Session("aud").(string)
	if !ok || aud == "" {
		return false, nil
	}

	application, err := object.GetApplicationByClientId(aud)
	if err != nil {
		return false, err
	}
	if application == nil {
		return true, nil
	}
	return !isClientSessionApiAllowed(application, getSessionUser(ctx), "/login/oauth/authorize"), nil
}

func isClientSessionApiAllowed(application *object.Application, userId string, urlPath string) bool {
	if isCrossOrgClient(application, userId) {
		return util.InSlice(crossOrgClientApis, urlPath)
	}
	if application.IsDynamicClient() {
		return util.InSlice(dynamicClientApis, urlPath) || strings.HasPrefix(urlPath, "/api/server/")
	}
	return true
}

func isCrossOrgClient(application *object.Application, userId string) bool {
	if application.Organization == "built-in" || userId == "" || object.IsAppUser(userId) {
		return false
	}
	owner, _ := util.GetOwnerAndNameFromIdNoCheck(userId)
	return owner != application.Organization
}

func writePermissionLog(objOwner, subOwner, subName, method, urlPath string, allowed bool) {
	providers, err := object.GetProvidersByCategory(objOwner, "Log")
	if err != nil {
		return
	}

	severity := "info"
	if !allowed {
		severity = "warning"
	}
	message := fmt.Sprintf("sub=%s/%s method=%s url=%s objOwner=%s allowed=%v", subOwner, subName, method, urlPath, objOwner, allowed)

	for _, provider := range providers {
		// System Log is a pull-based collector; it does not accept Write calls.
		if provider.Type == "System Log" {
			continue
		}
		if provider.State == "Disabled" {
			continue
		}
		logProvider, err := object.GetLogProviderFromProvider(provider)
		if err != nil {
			continue
		}
		_ = logProvider.Write(severity, message)
	}
}

func formatExtraInfo(extra map[string]interface{}) string {
	if extra == nil {
		return ""
	}
	b, err := json.Marshal(extra)
	if err != nil {
		return ""
	}
	return string(b)
}

// translateAdminDutyError names each message literally, for the i18n generator
func translateAdminDutyError(ctx *context.Context, err *ee.AdminDutyError) string {
	switch err.Key {
	case "The audit admin can only view, not change anything":
		return T(ctx, "enterprise:The audit admin can only view, not change anything")
	case "Only the audit admin can view the audit records":
		return T(ctx, "enterprise:Only the audit admin can view the audit records")
	case "The security admin can only manage permissions, roles, certs and security settings":
		return T(ctx, "enterprise:The security admin can only manage permissions, roles, certs and security settings")
	case "Only the security admin can manage permissions, roles, certs and security settings":
		return T(ctx, "enterprise:Only the security admin can manage permissions, roles, certs and security settings")
	}
	return err.Key
}
