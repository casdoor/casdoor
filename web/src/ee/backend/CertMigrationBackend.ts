// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

import * as Setting from "@/lib/setting";

export function migrateCert(id: string, algorithm: string, dryRun: boolean) {
  const query = `id=${encodeURIComponent(id)}&algorithm=${encodeURIComponent(algorithm)}&dryRun=${dryRun}`;
  return fetch(`${Setting.ServerUrl}/api/migrate-cert?${query}`, {
    method: "POST",
    credentials: "include",
    headers: {"Accept-Language": Setting.getAcceptLanguage()},
  }).then(res => res.json());
}
