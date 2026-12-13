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

package service

import (
	"net/http"
	"net/url"
	"strings"
)

// ForwardAuthPath is the path HandleForwardAuth is mounted on (main.go). It is also the
// prefix Envoy's ext_authz leaves on the subrequest's own path — the fallback below reads
// the original request path from there, so the two must be the same string.
const ForwardAuthPath = "/api/forward-auth"

func getForwardedRequest(r *http.Request) (string, string, string) {
	if originalUrl := r.Header.Get("X-Original-URL"); originalUrl != "" {
		u, err := url.Parse(originalUrl)
		if err == nil && u.Host != "" {
			scheme := "http"
			if strings.EqualFold(u.Scheme, "https") {
				scheme = "https"
			}
			return scheme, u.Host, u.RequestURI()
		}
	}

	scheme := "http"
	if strings.EqualFold(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]), "https") {
		scheme = "https"
	}

	host := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0])
	if host == "" {
		// No proxy header naming the site: the subrequest's own Host is the original one.
		// Envoy's ext_authz sends it that way (it forwards Host rather than rewriting it),
		// and Envoy Gateway's SecurityPolicy cannot add X-Forwarded-Host to the subrequest.
		host = r.Host
	}

	uri := r.Header.Get("X-Forwarded-Uri")
	if uri == "" {
		// Envoy's ext_authz builds the subrequest path as `<the configured path>` + the
		// original request path, so stripping our own mount point gives the path the
		// forward-auth endpoint would otherwise have to be told in a header. Without this,
		// `uri` defaulted to "/" and every path-scoped decision was made against the root:
		// publicPaths matched a whole name, and the /caswaf-handler callback — which is how
		// a site login completes — never ran.
		uri = strings.TrimPrefix(r.URL.RequestURI(), ForwardAuthPath)
	}
	if !strings.HasPrefix(uri, "/") {
		uri = "/"
	}
	return scheme, host, uri
}

// getRuleRequest rebuilds the original request from the forwarded headers for the site rules.
func getRuleRequest(r *http.Request, scheme string, host string, forwardedUrl *url.URL) *http.Request {
	ruleRequest := r.Clone(r.Context())
	if method := r.Header.Get("X-Forwarded-Method"); method != "" {
		ruleRequest.Method = method
	}

	ruleUrl := *forwardedUrl
	ruleUrl.Scheme = scheme
	ruleUrl.Host = host
	ruleRequest.URL = &ruleUrl
	ruleRequest.Host = host
	ruleRequest.RequestURI = forwardedUrl.RequestURI()
	ruleRequest.Body = http.NoBody
	return ruleRequest
}

// HandleForwardAuth answers the auth subrequest of a reverse proxy (Traefik forwardAuth, Caddy forward_auth,
// Nginx auth_request) for the site whose domain is the forwarded host. Nginx sends X-Original-URL and gets
// 401 with a Location header instead of a redirect.
func HandleForwardAuth(w http.ResponseWriter, r *http.Request) {
	scheme, host, uri := getForwardedRequest(r)
	if host == "" {
		w.WriteHeader(http.StatusBadRequest)
		responseErrorWithoutCode(w, "Casdoor forward auth error: the X-Forwarded-Host or X-Original-URL header is missing")
		return
	}

	site := getSiteByDomainWithWww(host)
	if site == nil || site.CasdoorApplication == "" {
		responseForbidden(w, "Casdoor forward auth error: no site with a Casdoor application is found for host: %s", host)
		return
	}

	forwardedUrl, err := url.Parse(uri)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		responseErrorWithoutCode(w, "Casdoor forward auth error: invalid URI: %s", uri)
		return
	}
	isAuthRequest := r.Header.Get("X-Original-URL") != ""

	isAllowed, statusCode, msg := evaluateSiteRules(site, getRuleRequest(r, scheme, host, forwardedUrl))
	if !isAllowed {
		// Nginx treats any status other than 2xx, 401 and 403 of auth_request as an error
		if isAuthRequest && statusCode != http.StatusUnauthorized {
			statusCode = http.StatusForbidden
		}
		w.WriteHeader(statusCode)
		responseErrorWithoutCode(w, "%s", msg)
		return
	}

	if forwardedUrl.Path == "/caswaf-handler" {
		handleSiteCallback(w, r, site, scheme, host, forwardedUrl.Query())
		return
	}

	if isSitePublicPath(site, forwardedUrl) {
		for _, header := range siteUserHeaders {
			w.Header().Set(header, "")
		}
		w.WriteHeader(http.StatusOK)
		return
	}

	identity, result, msg := authenticateSiteRequest(site, r)
	switch result {
	case siteAuthNeedLogin:
		casdoorClient, err := getCasdoorClientFromSite(site)
		if err != nil {
			responseError(w, "Casdoor forward auth error: getCasdoorClientFromSite() error: %s", err.Error())
			return
		}
		if _, err = r.Cookie("casdoor_access_token"); err == nil {
			clearAccessTokenCookie(w)
		}

		signinUrl := getSiteSigninUrl(casdoorClient, scheme, host, uri)
		if isAuthRequest {
			w.Header().Set("Location", signinUrl)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, signinUrl, http.StatusFound)
		return
	case siteAuthForbidden:
		responseForbidden(w, "Forbidden: %s", msg)
		return
	case siteAuthError:
		responseError(w, "Casdoor forward auth error: %s", msg)
		return
	}

	for header, value := range getUserHeaderValues(identity) {
		w.Header().Set(header, value)
	}
	w.WriteHeader(http.StatusOK)
}
