// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

import * as Setting from "@/lib/setting";

export interface PortalEntry {
  key: string;
  type: "app" | "link";
  name: string;
  displayName: string;
  description: string;
  logo: string;
  url: string;
  group: string;
  tags: string[] | null;
  order: number;
}

export interface Portal {
  organization: string;
  title: string;
  logo: string;
  logoDark: string;
  notice: string;
  groupOrder: string[] | null;
  entries: PortalEntry[];
  favorites: string[];
  recent: string[];
  recommended: string[];
}

export function getPortal() {
  return fetch(`${Setting.ServerUrl}/api/get-portal`, {
    method: "GET",
    credentials: "include",
    headers: {
      "Accept-Language": Setting.getAcceptLanguage(),
    },
  }).then(res => res.json());
}

export function openPortalEntry(key: string) {
  return fetch(`${Setting.ServerUrl}/api/open-portal-entry`, {
    method: "POST",
    credentials: "include",
    keepalive: true,
    body: JSON.stringify({key}),
    headers: {
      "Accept-Language": Setting.getAcceptLanguage(),
    },
  }).then(res => res.json());
}

export function setPortalFavorites(favorites: string[]) {
  return fetch(`${Setting.ServerUrl}/api/set-portal-favorites`, {
    method: "POST",
    credentials: "include",
    body: JSON.stringify(favorites),
    headers: {
      "Accept-Language": Setting.getAcceptLanguage(),
    },
  }).then(res => res.json());
}

export function getPortalStats(owner: string, days = 30) {
  return fetch(`${Setting.ServerUrl}/api/get-portal-stats?owner=${encodeURIComponent(owner)}&days=${days}`, {
    method: "GET",
    credentials: "include",
    headers: {
      "Accept-Language": Setting.getAcceptLanguage(),
    },
  }).then(res => res.json());
}
