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

package authz

import (
	"strings"

	"github.com/casbin/casbin/v2"
	"github.com/casdoor/casdoor/conf"
	"github.com/casdoor/casdoor/object"
	"github.com/casdoor/casdoor/util"
	stringadapter "github.com/qiangmzsx/string-adapter/v2"
)

var Enforcer *casbin.Enforcer

func InitApi() {
	e, err := object.GetInitializedEnforcer(util.GetId("built-in", "api-enforcer-built-in"))
	if err != nil {
		panic(err)
	}

	Enforcer = e.Enforcer
	Enforcer.ClearPolicy()

	// if len(Enforcer.GetPolicy()) == 0 {
	if true {
		ruleText := `
p, built-in, *, *, *, *, *
p, app-dcr, *, *, /api/login/oauth/*, *, *
p, app-dcr, *, *, /api/get-oauth-token, *, *
p, app-dcr, *, *, /api/userinfo, *, *
p, app-dcr, *, *, /api/get-application, *, *
p, *, *, POST, /api/signup, *, *
p, *, *, GET, /api/get-email-and-phone, *, *
p, *, *, POST, /api/login, *, *
p, *, *, GET, /api/get-app-login, *, *
p, *, *, POST, /api/logout, *, *
p, *, *, GET, /api/logout, *, *
p, *, *, POST, /api/sso-logout, *, *
p, *, *, GET, /api/sso-logout, *, *
p, *, *, POST, /api/callback, *, *
p, *, *, POST, /api/device-auth, *, *
p, *, *, POST, /api/cancel-device-auth, *, *
p, *, *, POST, /api/device-auth-complete, *, *
p, *, *, GET, /api/get-account, *, *
p, *, *, GET, /api/userinfo, *, *
p, *, *, POST, /api/userinfo, *, *
p, *, *, GET, /api/user, *, *
p, *, *, GET, /api/health, *, *
p, *, *, *, /api/webhook, *, *
p, *, *, GET, /api/get-qrcode, *, *
p, *, *, GET, /api/get-webhook-event, *, *
p, *, *, GET, /api/get-captcha-status, *, *
p, *, *, *, /api/login/oauth, *, *
p, *, *, *, /api/oauth/register, *, *
p, *, *, GET, /api/get-application, *, *
p, *, *, GET, /api/get-organization-applications, *, *
p, *, *, GET, /api/get-user, *, *
p, *, *, GET, /api/get-user-application, *, *
p, *, *, POST, /api/upload-users, *, *
p, *, *, GET, /api/get-resources, *, *
p, *, *, GET, /api/get-records, *, *
p, *, *, GET, /api/get-product, *, *
p, *, *, GET, /api/get-products, *, *
p, *, *, POST, /api/buy-product, *, *
p, *, *, GET, /api/get-order, *, *
p, *, *, GET, /api/get-orders, *, *
p, *, *, GET, /api/get-user-orders, *, *
p, *, *, GET, /api/get-payment, *, *
p, *, *, POST, /api/invoice-payment, *, *
p, *, *, POST, /api/notify-payment, *, *
p, *, *, POST, /api/place-order, *, *
p, *, *, POST, /api/cancel-order, *, *
p, *, *, POST, /api/pay-order, *, *
p, *, *, POST, /api/validate-coupon, *, *
p, *, *, POST, /api/unlink, *, *
p, *, *, POST, /api/set-password, *, *
p, *, *, GET, /api/get-init-admin-status, *, *
p, *, *, POST, /api/init-admin-password, *, *
p, *, *, POST, /api/send-verification-code, *, *
p, *, *, POST, /api/mfa/push/send, *, *
p, *, *, GET, /api/get-user-personal-info, *, *
p, *, *, GET, /api/get-mcp-records, *, *
p, *, *, GET, /api/get-my-mcp-servers, *, *
p, *, *, GET, /api/get-my-sessions, *, *
p, *, *, POST, /api/delete-my-session, *, *
p, *, *, GET, /api/get-my-agent-connections, *, *
p, *, *, POST, /api/revoke-my-agent-connection, *, *
p, *, *, GET, /api/get-my-vault-credentials, *, *
p, *, *, POST, /api/set-my-vault-credential-application, *, *
p, *, *, POST, /api/delete-my-vault-credential, *, *
p, *, *, GET, /api/get-vault-connect-info, *, *
p, *, *, GET, /api/get-my-ciba-requests, *, *
p, *, *, *, /api/ssf/stream, *, *
p, *, *, *, /api/ssf/status, *, *
p, *, *, POST, /api/ssf/verify, *, *
p, *, *, POST, /api/ssf/receive/*, *, *
p, *, *, POST, /api/authzen/access/v1/evaluation, *, *
p, *, *, POST, /api/authzen/access/v1/evaluations, *, *
p, *, *, POST, /api/authzen/access/v1/search/subject, *, *
p, *, *, POST, /api/authzen/access/v1/search/resource, *, *
p, *, *, POST, /api/authzen/access/v1/search/action, *, *
p, *, *, GET, /api/get-agent-card, *, *
p, *, *, GET, /api/get-agent-cards, *, *
p, *, *, POST, /api/web-bot-auth/sign, *, *
p, *, *, GET, /api/get-form-fill-sites, *, *
p, *, *, GET, /api/get-form-fill-account, *, *
p, *, *, POST, /api/save-form-fill-account, *, *
p, *, *, GET, /api/get-privileged-access, *, *
p, *, *, POST, /api/request-privileged-access, *, *
p, *, *, POST, /api/approve-privileged-request, *, *
p, *, *, POST, /api/reject-privileged-request, *, *
p, *, *, POST, /api/cancel-privileged-request, *, *
p, *, *, POST, /api/return-privileged-request, *, *
p, *, *, POST, /api/reveal-privileged-password, *, *
p, *, *, GET, /api/get-my-access-review-items, *, *
p, *, *, POST, /api/decide-access-review-items, *, *
p, *, *, POST, /api/device/enroll, *, *
p, *, *, POST, /api/device/status, *, *
p, *, *, POST, /api/device/report, *, *
p, *, *, GET, /api/device/challenge, *, *
p, *, *, GET, /api/get-device-enrollment, *, *
p, *, *, POST, /api/approve-device-enrollment, *, *
p, *, *, GET, /api/get-my-devices, *, *
p, *, *, GET, /api/get-portal, *, *
p, *, *, POST, /api/open-portal-entry, *, *
p, *, *, POST, /api/set-portal-favorites, *, *
p, *, *, POST, /api/delete-device, *, *
p, *, *, GET, /api/export-own-data, *, *
p, *, *, POST, /api/delete-own-account, *, *
p, *, *, GET, /api/mfa/push/challenge, *, *
p, *, *, POST, /api/mfa/push/answer, *, *
p, *, *, GET, /api/mfa/step-up/methods, *, *
p, *, *, POST, /api/mfa/step-up/send-code, *, *
p, *, *, POST, /api/mfa/step-up/verify, *, *
p, *, *, POST, /api/mfa/step-up/redeem, *, *
p, *, *, GET, /api/get-step-up-records, *, *
p, *, *, GET, /api/get-captcha, *, *
p, *, *, GET, /api/get-altcha-challenge, *, *
p, *, *, POST, /api/verify-captcha, *, *
p, *, *, POST, /api/verify-code, *, *
p, *, *, POST, /api/v1/traces, *, *
p, *, *, POST, /api/v1/metrics, *, *
p, *, *, POST, /api/v1/logs, *, *
p, *, *, POST, /api/reset-email-or-phone, *, *
p, *, *, GET, /api/check-user-merge, *, *
p, *, *, POST, /api/merge-user, *, *
p, *, *, POST, /api/upload-resource, *, *
p, *, *, GET, /.well-known/openid-configuration, *, *
p, *, *, GET, /.well-known/oauth-authorization-server, *, *
p, *, *, GET, /.well-known/oauth-protected-resource, *, *
p, *, *, GET, /.well-known/webfinger, *, *
p, *, *, GET, /.well-known/ssf-configuration, *, *
p, *, *, GET, /.well-known/authzen-configuration, *, *
p, *, *, GET, /.well-known/http-message-signatures-directory, *, *
p, *, *, *, /.well-known/jwks, *, *
p, *, *, GET, /.well-known/:application/openid-configuration, *, *
p, *, *, GET, /.well-known/:application/oauth-authorization-server, *, *
p, *, *, GET, /.well-known/:application/oauth-protected-resource, *, *
p, *, *, GET, /.well-known/oauth-protected-resource/api/server/:owner/:name, *, *
p, *, *, GET, /.well-known/oauth-protected-resource/api/mcp/orgs/:organization, *, *
p, *, *, GET, /.well-known/:application/webfinger, *, *
p, *, *, GET, /orgs/:organization/.well-known/openid-configuration, *, *
p, *, *, GET, /orgs/:organization/.well-known/oauth-authorization-server, *, *
p, *, *, GET, /.well-known/openid-configuration/orgs/:organization, *, *
p, *, *, GET, /.well-known/oauth-authorization-server/orgs/:organization, *, *
p, *, *, *, /.well-known/:application/jwks, *, *
p, *, *, GET, /api/get-saml-login, *, *
p, *, *, POST, /api/acs, *, *
p, *, *, GET, /api/saml/metadata, *, *
p, *, *, *, /api/saml/redirect, *, *
p, *, *, *, /api/saml/logout, *, *
p, *, *, *, /cas, *, *
p, *, *, *, /scim, *, *
p, *, *, *, /api/webauthn, *, *
p, *, *, GET, /api/get-release, *, *
p, *, *, GET, /api/get-default-application, *, *
p, *, *, GET, /api/get-prometheus-info, *, *
p, *, *, *, /api/metrics, *, *
p, *, *, GET, /api/get-pricing, *, *
p, *, *, GET, /api/get-plan, *, *
p, *, *, GET, /api/get-subscriptions, *, *
p, *, *, GET, /api/get-subscription, *, *
p, *, *, POST, /api/set-subscription-auto-renew, *, *
p, *, *, GET, /api/get-transactions, *, *
p, *, *, GET, /api/get-transaction, *, *
p, *, *, GET, /api/get-provider, *, *
p, *, *, GET, /api/get-organization-names, *, *
p, *, *, GET, /api/get-organizations, *, *
p, *, *, GET, /api/get-all-objects, *, *
p, *, *, GET, /api/get-all-actions, *, *
p, *, *, GET, /api/get-all-roles, *, *
p, *, *, GET, /api/get-invitation-info, *, *
p, *, *, GET, /api/get-license, *, *
p, *, *, GET, /api/faceid-signin-begin, *, *
p, *, *, GET, /api/login/cert, *, *
p, *, *, POST, /api/cloud-signin, *, *
p, *, *, GET, /api/get-cert-challenge, *, *
p, *, *, POST, /api/get-plugin-challenge, *, *
p, *, *, GET, /api/get-plugin-script, *, *
p, *, *, GET, /api/kerberos-login, *, *
p, *, *, POST, /api/grant-consent, *, *
p, *, *, POST, /api/revoke-consent, *, *
`

		sa := stringadapter.NewAdapter(ruleText)
		// load all rules from string adapter to enforcer's memory
		err = sa.LoadPolicy(Enforcer.GetModel())
		if err != nil {
			panic(err)
		}

		// save all rules from enforcer's memory to Xorm adapter (DB)
		// same as:
		// a.SavePolicy(Enforcer.GetModel())
		err = Enforcer.SavePolicy()
		if err != nil {
			panic(err)
		}
	}
}

// IsAllowed tells whether the subject may make the request, getQuery reads its query params for the "API" permissions scoped by them
func IsAllowed(subOwner string, subName string, method string, urlPath string, objOwner string, objName string, extraInfo map[string]interface{}, getQuery func(string) string) (bool, error) {
	if urlPath == "/api/mcp" {
		// every MCP request needs a credential, so that MCP clients start the OAuth flow when they connect
		if subOwner == "anonymous" && subName == "anonymous" {
			return false, nil
		}

		// only a tool call acts on objects, the MCP server answers the other methods by itself
		if detailPath, _ := extraInfo["detailPathUrl"].(string); detailPath != "tools/call" {
			return true, nil
		}

		// a tool that an extension adds acts through the REST APIs, every call of them is authorized by itself
		if isExtraTool, _ := extraInfo["isExtraTool"].(bool); isExtraTool {
			return true, nil
		}
	}

	if conf.IsDemoMode() {
		if !isAllowedInDemoMode(subOwner, subName, method, urlPath, objOwner, objName) {
			return false, nil
		}
	}

	if subOwner == "app" {
		// An application credential is an admin of its own organization only, and a
		// global admin only when the application belongs to the built-in organization.
		appUser, err := object.GetAppUser(util.GetId(subOwner, subName))
		if err != nil {
			return false, err
		}
		if appUser == nil {
			return false, nil
		}

		if appUser.IsGlobalAdmin() || appUser.Owner == objOwner {
			return true, nil
		}
	}

	user, err := object.GetUser(util.GetId(subOwner, subName))
	if err != nil {
		return false, err
	}

	if user != nil {
		if user.IsDeleted {
			return false, nil
		}

		if user.IsGlobalAdmin() {
			return true, nil
		}

		if user.IsAdmin && subOwner == objOwner {
			return true, nil
		}

		if strings.HasPrefix(urlPath, "/api/server/") && subOwner == objOwner {
			allowed, err := object.IsServerAllowed(user, objOwner, objName)
			if err != nil || allowed {
				return allowed, err
			}
		}
	}

	objOwner, objName = dropAnonymousSelfObject(subOwner, subName, objOwner, objName)
	objName = dropNonUserSelfObject(subOwner, subName, urlPath, objOwner, objName)

	res, err := Enforcer.Enforce(subOwner, subName, method, urlPath, objOwner, objName)
	if err != nil {
		return false, err
	}

	if !res {
		res, err = object.CheckApiPermission(util.GetId(subOwner, subName), objOwner, urlPath, method, getQuery)
		if err != nil {
			return false, err
		}
	}

	return res, nil
}

func dropAnonymousSelfObject(subOwner string, subName string, objOwner string, objName string) (string, string) {
	if subOwner == "anonymous" && subName == "anonymous" && objOwner == "anonymous" && objName == "anonymous" {
		return "", ""
	}
	return objOwner, objName
}

// userObjectApis lists the APIs whose object is a user (or a row keyed by the user), the
// only ones the self-match of the API model may authorize. Any other API only reads the
// owner and name of the request to authorize it, so a client could put its own ones there
// and have the request run on another object, e.g. an MCP tool call or a sent email.
var userObjectApis = []string{
	"/api/get-user",
	"/api/update-user",
	"/api/delete-user",
	"/api/check-user-password",
	"/api/remove-user-from-group",
	"/api/verify-identification",
	"/api/mfa/setup/initiate",
	"/api/mfa/setup/verify",
	"/api/mfa/setup/enable",
	"/api/delete-mfa",
	"/api/set-preferred-mfa",
	"/api/get-session",
	"/api/is-session-duplicated",
	"/api/add-session",
	"/api/update-session",
	"/api/delete-session",
	"/api/get-permissions-by-submitter",
	"/api/delete-resource",
}

func dropNonUserSelfObject(subOwner string, subName string, urlPath string, objOwner string, objName string) string {
	if subOwner == objOwner && subName == objName && !util.InSlice(userObjectApis, urlPath) {
		return ""
	}
	return objName
}

func isAllowedInDemoMode(subOwner string, subName string, method string, urlPath string, objOwner string, objName string) bool {
	if method == "POST" {
		if strings.HasPrefix(urlPath, "/api/login") || urlPath == "/api/logout" || urlPath == "/api/sso-logout" || urlPath == "/api/signup" || urlPath == "/api/callback" || urlPath == "/api/send-verification-code" || urlPath == "/api/send-email" || urlPath == "/api/verify-captcha" || urlPath == "/api/verify-code" || urlPath == "/api/check-user-password" || strings.HasPrefix(urlPath, "/api/mfa/") || urlPath == "/api/webhook" || urlPath == "/api/get-qrcode" {
			return true
		} else if urlPath == "/api/update-user" {
			// Allow ordinary users to update their own information
			if (subOwner == objOwner && subName == objName || subOwner == "app") && !(subOwner == "built-in" && subName == "admin") {
				return true
			}
			return false
		} else if urlPath == "/api/upload-resource" || urlPath == "/api/add-transaction" {
			if subOwner == "app" && subName == "app-casibase" {
				return true
			}
			return false
		} else {
			return false
		}
	}

	// If method equals GET
	return true
}
