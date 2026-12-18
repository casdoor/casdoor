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

package object

import (
	"strings"
	"testing"
)

func TestProviderCopyNameFitsColumn(t *testing.T) {
	short := providerCopyName("github")
	if !strings.HasPrefix(short, "github_") || len(short) != len("github")+7 || len(short) > providerNameMaxLen {
		t.Fatalf("short copy name = %q", short)
	}

	long := strings.Repeat("n", providerNameMaxLen)
	copied := providerCopyName(long)
	if len(copied) != providerNameMaxLen || !strings.HasPrefix(copied, strings.Repeat("n", 93)+"_") {
		t.Fatalf("long copy name = %q len %d", copied, len(copied))
	}
}

func TestProviderCopyDisplayNameFitsColumn(t *testing.T) {
	display := providerCopyDisplayName(strings.Repeat("d", providerNameMaxLen))
	if len(display) != providerNameMaxLen || !strings.HasPrefix(display, "Copy Provider - ") {
		t.Fatalf("display name = %q len %d", display, len(display))
	}
}

func TestCloneProviderCopiesSecretsAndMaps(t *testing.T) {
	src := &Provider{
		Name:         "github",
		ClientSecret: "secret",
		UserMapping:  map[string]string{"id": "sub"},
		HttpHeaders:  map[string]string{"Authorization": "Bearer token"},
	}

	copied := cloneProvider(src)
	copied.UserMapping["id"] = "changed"
	copied.HttpHeaders["Authorization"] = "changed"
	copied.ClientSecret = "other"

	if src.UserMapping["id"] != "sub" || src.HttpHeaders["Authorization"] != "Bearer token" || src.ClientSecret != "secret" {
		t.Fatalf("source mutated: %#v", src)
	}
}
