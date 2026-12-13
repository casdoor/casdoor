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
	"testing"
)

func TestGetForwardedRequestFromHeaders(t *testing.T) {
	r, _ := http.NewRequest("GET", "http://casdoor:8000"+ForwardAuthPath+"/ignored", nil)
	r.Header.Set("X-Forwarded-Host", "app.example.com")
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Uri", "/path?q=1")

	scheme, host, uri := getForwardedRequest(r)
	if scheme != "https" || host != "app.example.com" || uri != "/path?q=1" {
		t.Fatalf("headers should win: got %q %q %q", scheme, host, uri)
	}
}

func TestGetForwardedRequestFromOriginalUrl(t *testing.T) {
	r, _ := http.NewRequest("GET", "http://casdoor:8000"+ForwardAuthPath+"/ignored", nil)
	r.Header.Set("X-Original-URL", "https://app.example.com/path?q=1")

	scheme, host, uri := getForwardedRequest(r)
	if scheme != "https" || host != "app.example.com" || uri != "/path?q=1" {
		t.Fatalf("X-Original-URL should win: got %q %q %q", scheme, host, uri)
	}
}

// The subrequest shape Envoy's ext_authz sends: the original path is appended to the
// configured path, and neither proxy header is present.
func TestGetForwardedRequestFromSubrequest(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{ForwardAuthPath + "/", "/"},
		{ForwardAuthPath + "/caswaf-handler?code=x&state=y", "/caswaf-handler?code=x&state=y"},
		{ForwardAuthPath + "/ext", "/ext"},
	} {
		r, _ := http.NewRequest("GET", "http://casdoor:8000"+tc.path, nil)
		r.Host = "app.example.com"

		scheme, host, uri := getForwardedRequest(r)
		if scheme != "http" || host != "app.example.com" || uri != tc.want {
			t.Fatalf("%s: want host app.example.com and uri %q, got %q %q %q", tc.path, tc.want, scheme, host, uri)
		}
	}
}
