// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

import * as React from "react";
import i18next from "i18next";
import {Link} from "react-router-dom";
import {AppWindow, ArrowLeft, ArrowRight, Check, Clock, ListTodo, Megaphone, Pencil, Search, Star, X} from "lucide-react";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Loading} from "@/components/common/Loading";
import * as PortalBackend from "@/ee/backend/PortalBackend";
import type {Portal, PortalEntry} from "@/ee/backend/PortalBackend";
import {useLanguage} from "@/hooks/use-language";
import * as Setting from "@/lib/setting";
import {cn} from "@/lib/utils";

/** An application opened from the portal signs the user in without asking again, see GridCards. */
function getEntryHref(entry: PortalEntry) {
  if (entry.type !== "app" || !entry.url.startsWith("http")) {
    return entry.url;
  }
  return entry.url + (entry.url.includes("?") ? "&silentSignin=1" : "?silentSignin=1");
}

function getEntryName(entry: PortalEntry) {
  return entry.displayName || entry.name;
}

function matchesQuery(entry: PortalEntry, query: string) {
  const text = [entry.name, entry.displayName, entry.description, entry.group, ...(entry.tags ?? [])].join("\n").toLowerCase();
  return query.toLowerCase().split(/\s+/).filter(Boolean).every((word) => text.includes(word));
}

interface TileProps {
  entry: PortalEntry;
  isFavorite: boolean;
  onOpen: (entry: PortalEntry) => void;
  onToggleFavorite: (entry: PortalEntry) => void;
  editing?: {onMove: (offset: number) => void; isFirst: boolean; isLast: boolean};
}

function PortalTile({entry, isFavorite, onOpen, onToggleFavorite, editing}: TileProps) {
  const [logoFailed, setLogoFailed] = React.useState(false);
  const name = getEntryName(entry);

  return (
    <div className="group relative">
      <a
        href={editing ? undefined : getEntryHref(entry)}
        target="_blank"
        rel="noreferrer"
        title={entry.description ? `${name}\n${entry.description}` : name}
        onClick={(e) => {
          if (editing) {
            e.preventDefault();
            return;
          }
          onOpen(entry);
        }}
        className={cn(
          "flex h-full flex-col items-center gap-2 rounded-lg px-1 py-3 text-center outline-none transition-colors",
          editing ? "cursor-default" : "hover:bg-accent focus-visible:bg-accent",
        )}
      >
        <span className="flex h-12 w-12 items-center justify-center overflow-hidden rounded-xl border bg-background">
          {entry.logo && !logoFailed ? (
            <img src={entry.logo} alt="" className="h-9 w-9 object-contain" onError={() => setLogoFailed(true)} />
          ) : (
            <AppWindow className="h-6 w-6 text-muted-foreground" />
          )}
        </span>
        <span className="line-clamp-2 w-full break-words text-xs leading-4">{name}</span>
      </a>
      {editing ? (
        <div className="-mt-1 flex justify-center gap-0.5">
          <Button variant="ghost" size="icon" className="h-6 w-6" disabled={editing.isFirst} title={i18next.t("portal:Move left")} onClick={() => editing.onMove(-1)}>
            <ArrowLeft className="h-3.5 w-3.5" />
          </Button>
          <Button variant="ghost" size="icon" className="h-6 w-6" title={i18next.t("portal:Remove from favorites")} onClick={() => onToggleFavorite(entry)}>
            <X className="h-3.5 w-3.5" />
          </Button>
          <Button variant="ghost" size="icon" className="h-6 w-6" disabled={editing.isLast} title={i18next.t("portal:Move right")} onClick={() => editing.onMove(1)}>
            <ArrowRight className="h-3.5 w-3.5" />
          </Button>
        </div>
      ) : (
        <button
          type="button"
          onClick={() => onToggleFavorite(entry)}
          title={isFavorite ? i18next.t("portal:Remove from favorites") : i18next.t("portal:Pin to favorites")}
          aria-label={isFavorite ? i18next.t("portal:Remove from favorites") : i18next.t("portal:Pin to favorites")}
          className={cn(
            "absolute right-1 top-1 rounded p-1 text-muted-foreground transition-opacity hover:text-foreground focus-visible:opacity-100",
            isFavorite ? "opacity-100" : "opacity-0 group-hover:opacity-100",
          )}
        >
          <Star className={cn("h-3.5 w-3.5", isFavorite && "fill-amber-400 text-amber-400")} />
        </button>
      )}
    </div>
  );
}

function TileGrid({children}: {children: React.ReactNode}) {
  return <div className="grid grid-cols-4 gap-x-1 gap-y-3 sm:grid-cols-6 md:grid-cols-8 xl:grid-cols-10">{children}</div>;
}

function Section({title, icon, action, children}: {title: React.ReactNode; icon?: React.ReactNode; action?: React.ReactNode; children: React.ReactNode}) {
  return (
    <section className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <h2 className="flex items-center gap-1.5 text-sm font-semibold">
          {icon}
          {title}
        </h2>
        {action}
      </div>
      {children}
    </section>
  );
}

/**
 * The workbench of the user's organization: the applications they may sign in to and the links the administrators
 * added, with the ones they pinned and opened lately first. Used by the console's Apps page and the full page /portal.
 */
export function PortalView({account, showTodos}: {account: any; showTodos: boolean}) {
  const [portal, setPortal] = React.useState<Portal | null>(null);
  const [error, setError] = React.useState("");
  const [query, setQuery] = React.useState("");
  const [group, setGroup] = React.useState<string | null>(null);
  const [editing, setEditing] = React.useState(false);
  const searchRef = React.useRef<HTMLInputElement>(null);
  // the portal's own texts come translated for the UI language, so they are fetched again when it changes
  const language = useLanguage();

  React.useEffect(() => {
    PortalBackend.getPortal().then((res: any) => {
      if (res.status === "ok") {
        setPortal(res.data);
        setGroup(null);
        setError("");
      } else {
        setError(res.msg);
      }
    });
  }, [language]);

  React.useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement;
      if (e.key === "/" && !["INPUT", "TEXTAREA"].includes(target.tagName) && !target.isContentEditable) {
        e.preventDefault();
        searchRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  if (error) {
    return <div className="py-16 text-center text-muted-foreground">{error}</div>;
  }
  if (portal === null) {
    return <Loading />;
  }

  const entries = [...portal.entries].sort((a, b) => (a.type === b.type ? a.order - b.order : a.type === "app" ? -1 : 1));
  const byKey = new Map(entries.map((entry) => [entry.key, entry]));
  const favorites = portal.favorites.map((key) => byKey.get(key)).filter(Boolean) as PortalEntry[];
  const recent = portal.recent.map((key) => byKey.get(key)).filter(Boolean).slice(0, 10) as PortalEntry[];

  const saveFavorites = (keys: string[]) => {
    const old = portal.favorites;
    setPortal({...portal, favorites: keys});
    PortalBackend.setPortalFavorites(keys).then((res: any) => {
      if (res.status !== "ok") {
        Setting.showMessage("error", res.msg);
        setPortal((current) => (current ? {...current, favorites: old} : current));
      }
    });
  };

  const toggleFavorite = (entry: PortalEntry) => {
    saveFavorites(portal.favorites.includes(entry.key) ? portal.favorites.filter((key) => key !== entry.key) : [...portal.favorites, entry.key]);
  };

  const moveFavorite = (index: number, offset: number) => {
    const keys = favorites.map((entry) => entry.key);
    const [key] = keys.splice(index, 1);
    keys.splice(index + offset, 0, key);
    saveFavorites(keys);
  };

  const openEntry = (entry: PortalEntry) => {
    setPortal((current) => (current ? {...current, recent: [entry.key, ...current.recent.filter((key) => key !== entry.key)]} : current));
    PortalBackend.openPortalEntry(entry.key).catch(() => {});
  };

  const tile = (entry: PortalEntry) => (
    <PortalTile
      key={entry.key}
      entry={entry}
      isFavorite={portal.favorites.includes(entry.key)}
      onOpen={openEntry}
      onToggleFavorite={toggleFavorite}
    />
  );

  // the groups the administrators ordered come first, the others where their first entry would be, the ungrouped last
  const groupOrder = portal.groupOrder ?? [];
  const groupNames: string[] = [];
  for (const entry of entries) {
    const name = (entry.group ?? "").trim();
    if (name !== "" && !groupNames.includes(name)) {
      groupNames.push(name);
    }
  }
  groupNames.sort((a, b) => {
    const ia = groupOrder.indexOf(a);
    const ib = groupOrder.indexOf(b);
    return (ia === -1 ? Infinity : ia) - (ib === -1 ? Infinity : ib);
  });
  const hasUngrouped = entries.some((entry) => (entry.group ?? "").trim() === "");
  const groups = [...groupNames, ...(hasUngrouped && groupNames.length > 0 ? [""] : [])];
  const groupTitle = (name: string) => name || i18next.t("application:Other apps");

  const pendingReviews = account?.pendingAccessReviews ?? 0;
  const trimmedQuery = query.trim();
  const results = trimmedQuery ? entries.filter((entry) => matchesQuery(entry, trimmedQuery)) : [];

  return (
    <div className="space-y-6">
      {portal.notice ? (
        <div className="flex items-start gap-2.5 rounded-lg border bg-muted/40 px-4 py-3 text-sm">
          <Megaphone className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
          <p className="whitespace-pre-wrap break-words">{portal.notice}</p>
        </div>
      ) : null}

      <div className="relative max-w-xl">
        <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          ref={searchRef}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              setQuery("");
            } else if (e.key === "Enter" && results.length > 0) {
              openEntry(results[0]);
              window.open(getEntryHref(results[0]), "_blank", "noreferrer");
            }
          }}
          placeholder={i18next.t("portal:Search apps")}
          className="pl-9"
        />
      </div>

      {trimmedQuery ? (
        <Section title={i18next.t("portal:Search results")}>
          {results.length > 0 ? (
            <TileGrid>{results.map(tile)}</TileGrid>
          ) : (
            <p className="py-6 text-sm text-muted-foreground">{i18next.t("portal:No apps match the search")}</p>
          )}
        </Section>
      ) : (
        <>
          {showTodos && pendingReviews > 0 ? (
            <Section title={i18next.t("portal:To do")} icon={<ListTodo className="h-4 w-4 text-muted-foreground" />}>
              <Link to="/my-access-reviews" className="flex items-center justify-between rounded-lg border px-4 py-3 text-sm hover:bg-accent">
                <span>{i18next.t("enterprise:My access reviews")}</span>
                <span className="rounded-full bg-primary px-2 py-0.5 text-xs text-primary-foreground">{pendingReviews}</span>
              </Link>
            </Section>
          ) : null}

          <Section
            title={i18next.t("portal:Favorites")}
            icon={<Star className="h-4 w-4 text-muted-foreground" />}
            action={favorites.length > 1 || editing ? (
              <Button variant="ghost" size="sm" className="h-7" onClick={() => setEditing(!editing)}>
                {editing ? <Check className="mr-1 h-3.5 w-3.5" /> : <Pencil className="mr-1 h-3.5 w-3.5" />}
                {editing ? i18next.t("edition:Done") : i18next.t("general:Edit")}
              </Button>
            ) : null}
          >
            {favorites.length > 0 ? (
              <TileGrid>
                {favorites.map((entry, index) => (
                  <PortalTile
                    key={entry.key}
                    entry={entry}
                    isFavorite
                    onOpen={openEntry}
                    onToggleFavorite={toggleFavorite}
                    editing={editing ? {onMove: (offset) => moveFavorite(index, offset), isFirst: index === 0, isLast: index === favorites.length - 1} : undefined}
                  />
                ))}
              </TileGrid>
            ) : (
              <p className="rounded-lg border border-dashed px-4 py-5 text-sm text-muted-foreground">
                {i18next.t("portal:Pin the apps you use most with the star on them, they stay here on every device")}
              </p>
            )}
          </Section>

          {recent.length > 0 ? (
            <Section title={i18next.t("portal:Recently used")} icon={<Clock className="h-4 w-4 text-muted-foreground" />}>
              <TileGrid>{recent.map(tile)}</TileGrid>
            </Section>
          ) : null}

          <Section title={i18next.t("portal:All apps")} action={<span className="text-xs text-muted-foreground">{entries.length}</span>}>
            {entries.length === 0 ? (
              <p className="py-6 text-sm text-muted-foreground">{i18next.t("portal:There are no apps for you yet, ask your administrator to add them")}</p>
            ) : groups.length === 0 ? (
              <TileGrid>{entries.map(tile)}</TileGrid>
            ) : (
              <div className="space-y-4">
                <div className="flex flex-wrap gap-1.5">
                  {[null, ...groups].map((name) => (
                    <button
                      key={name ?? "-all"}
                      type="button"
                      onClick={() => setGroup(name)}
                      className={cn(
                        "rounded-full border px-3 py-1 text-xs transition-colors",
                        group === name ? "border-primary bg-primary text-primary-foreground" : "hover:bg-accent",
                      )}
                    >
                      {name === null ? i18next.t("general:All") : groupTitle(name)}
                    </button>
                  ))}
                </div>
                {groups.filter((name) => group === null || group === name).map((name) => {
                  const items = entries.filter((entry) => (entry.group ?? "").trim() === name);
                  return (
                    <div key={name} className="space-y-1">
                      <div className="flex items-baseline gap-1.5 text-xs font-medium text-muted-foreground">
                        <span>{groupTitle(name)}</span>
                        <span className="font-normal">{items.length}</span>
                      </div>
                      <TileGrid>{items.map(tile)}</TileGrid>
                    </div>
                  );
                })}
              </div>
            )}
          </Section>
        </>
      )}
    </div>
  );
}
