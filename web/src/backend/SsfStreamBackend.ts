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

export function getSsfStreams(owner, page: any = "", pageSize: any = "", field: any = "", value: any = "", sortField: any = "", sortOrder: any = "") {
  return fetch(`${Setting.ServerUrl}/api/get-ssf-streams?owner=${owner}&p=${page}&pageSize=${pageSize}&field=${field}&value=${encodeURIComponent(value)}&sortField=${sortField}&sortOrder=${sortOrder}`, {
    method: "GET",
    credentials: "include",
  }).then(res => res.json());
}

export function getSsfStream(owner, name) {
  return fetch(`${Setting.ServerUrl}/api/get-ssf-stream?id=${owner}/${encodeURIComponent(name)}`, {
    method: "GET",
    credentials: "include",
  }).then(res => res.json());
}

export function updateSsfStream(owner, name, stream) {
  const newStream = Setting.deepCopy(stream);
  return fetch(`${Setting.ServerUrl}/api/update-ssf-stream?id=${owner}/${encodeURIComponent(name)}`, {
    method: "POST",
    credentials: "include",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify(newStream),
  }).then(res => res.json());
}

export function addSsfStream(stream) {
  const newStream = Setting.deepCopy(stream);
  return fetch(`${Setting.ServerUrl}/api/add-ssf-stream`, {
    method: "POST",
    credentials: "include",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify(newStream),
  }).then(res => res.json());
}

export function deleteSsfStream(stream) {
  const newStream = Setting.deepCopy(stream);
  return fetch(`${Setting.ServerUrl}/api/delete-ssf-stream`, {
    method: "POST",
    credentials: "include",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify(newStream),
  }).then(res => res.json());
}

export function verifySsfStream(owner, name) {
  return fetch(`${Setting.ServerUrl}/api/verify-ssf-stream?id=${owner}/${encodeURIComponent(name)}`, {
    method: "POST",
    credentials: "include",
  }).then(res => res.json());
}
