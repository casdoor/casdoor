// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

import * as Setting from "@/lib/setting";

export function getClusterStatus() {
  return fetch(`${Setting.ServerUrl}/api/get-cluster-status`, {
    method: "GET",
    credentials: "include",
    headers: {"Accept-Language": Setting.getAcceptLanguage()},
  }).then(res => res.json());
}

export function setClusterNodeDraining(id: string, draining: boolean) {
  return fetch(`${Setting.ServerUrl}/api/set-cluster-node-draining?id=${encodeURIComponent(id)}&draining=${draining}`, {
    method: "POST",
    credentials: "include",
    headers: {"Accept-Language": Setting.getAcceptLanguage()},
  }).then(res => res.json());
}
