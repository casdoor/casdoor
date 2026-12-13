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
	"net/url"
	"testing"

	"github.com/casdoor/casdoor/object"
)

func publicPathMatches(rawUrl string, publicPaths []string) bool {
	u, err := url.Parse(rawUrl)
	if err != nil {
		panic(err)
	}
	return isSitePublicPath(&object.Site{PublicPaths: publicPaths}, u)
}

func TestWholeSiteIsPublicWhateverTheEncoding(t *testing.T) {
	for _, raw := range []string{
		"/",
		"/web/index.html",
		"/web/node_modules.@jellyfin.sdk.bundle.js?x=1",
		// url.Parse sets RawPath here ("%40" is not the canonical escaping of "@"), which is
		// what made a whole-site bypass answer a login for Jellyfin's web client.
		"/web/node_modules.%40jellyfin.sdk.bundle.js?x=1",
	} {
		if !publicPathMatches(raw, []string{"/"}) {
			t.Fatalf("%s should be public for a whole-site bypass", raw)
		}
	}
}

func TestNarrowerPublicPathsKeepTheGuards(t *testing.T) {
	if !publicPathMatches("/ext", []string{"/ext"}) {
		t.Fatal("/ext should match its own public path")
	}
	// "one of the site's public paths or under one of them" — the prefix is the contract
	if !publicPathMatches("/ext/deep", []string{"/ext"}) {
		t.Fatal("/ext/deep is under /ext and must stay public")
	}
	if publicPathMatches("/ext", []string{"/other"}) {
		t.Fatal("/ext is not public when the site lists /other")
	}
	// the guard still refuses a re-encoded path for a narrow public path, which is the
	// direction that cannot widen access
	if publicPathMatches("/%65xt", []string{"/ext"}) {
		t.Fatal("a re-encoded path must not become public through normalization")
	}
}
