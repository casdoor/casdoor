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

import * as Setting from "@/lib/setting";

function get(path: string) {
  return fetch(`${Setting.ServerUrl}${path}`, {
    method: "GET",
    credentials: "include",
    headers: {
      "Accept-Language": Setting.getAcceptLanguage(),
    },
  }).then(res => res.json());
}

function post(path: string) {
  return fetch(`${Setting.ServerUrl}${path}`, {
    method: "POST",
    credentials: "include",
    headers: {
      "Accept-Language": Setting.getAcceptLanguage(),
    },
  }).then(res => res.json());
}

export function getMyAgentConnections() {
  return get("/api/get-my-agent-connections");
}

export function revokeMyAgentConnection(application: string) {
  return post(`/api/revoke-my-agent-connection?application=${encodeURIComponent(application)}`);
}

export function getAgentConnections(owner: string, user = "", all = false) {
  return get(`/api/get-agent-connections?owner=${encodeURIComponent(owner)}&user=${encodeURIComponent(user)}&all=${all}`);
}

/** user empty ends the grants of all the users of the organization */
export function revokeAgentConnection(owner: string, user: string, application: string) {
  return post(`/api/revoke-agent-connection?id=${encodeURIComponent(`${owner}/${user}`)}&application=${encodeURIComponent(application)}`);
}

export function getMyVaultCredentials() {
  return get("/api/get-my-vault-credentials");
}

export function setMyVaultCredentialApplication(provider: string, application: string, allowed: boolean) {
  return post(`/api/set-my-vault-credential-application?provider=${encodeURIComponent(provider)}&application=${encodeURIComponent(application)}&allowed=${allowed}`);
}

export function deleteMyVaultCredential(provider: string) {
  return post(`/api/delete-my-vault-credential?provider=${encodeURIComponent(provider)}`);
}

export function getVaultConnectInfo(application: string, provider: string) {
  return get(`/api/get-vault-connect-info?application=${encodeURIComponent(application)}&provider=${encodeURIComponent(provider)}`);
}

export function getMyCibaRequests() {
  return get("/api/get-my-ciba-requests");
}
