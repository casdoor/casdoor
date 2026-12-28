// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

import * as React from "react";
import i18next from "i18next";
import {Input} from "@/components/ui/input";
import {Switch} from "@/components/ui/switch";
import {Textarea} from "@/components/ui/textarea";
import {Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from "@/components/ui/table";
import {EditionNotice, useFeatureMissing} from "@/components/common/EditionNotice";
import {MultiSelect} from "@/components/common/MultiSelect";
import {SelectField} from "@/components/common/SelectField";
import {TagsInput} from "@/components/common/TagsInput";
import {EditableTable} from "@/components/crud/EditableTable";
import {FormRow} from "@/components/crud/FormRow";
import {useGroupNameOptions} from "@/hooks/use-options";
import * as ApplicationBackend from "@/backend/ApplicationBackend";
import * as PortalBackend from "@/ee/backend/PortalBackend";
import * as Setting from "@/lib/setting";

function useApplicationList(owner: string) {
  const [applications, setApplications] = React.useState<any[]>([]);
  React.useEffect(() => {
    if (!owner) {
      return;
    }
    ApplicationBackend.getApplicationsByOrganization("admin", owner).then((res: any) => {
      if (res.status === "ok") {
        setApplications(res.data ?? []);
      }
    });
  }, [owner]);
  return applications;
}

function PortalStats({owner, names}: {owner: string; names: Map<string, string>}) {
  const [stats, setStats] = React.useState<any>(null);
  const [error, setError] = React.useState("");

  React.useEffect(() => {
    PortalBackend.getPortalStats(owner).then((res: any) => {
      if (res.status === "ok") {
        setStats(res.data);
      } else {
        setError(res.msg);
      }
    });
  }, [owner]);

  if (error) {
    return <p className="text-sm text-muted-foreground">{error}</p>;
  }
  if (!stats) {
    return null;
  }

  const max = Math.max(1, ...stats.entries.map((entry: any) => entry.opens));
  return (
    <div className="space-y-2">
      <p className="text-sm text-muted-foreground">
        {i18next.t("portal:In the last %d days, %s users opened apps from the portal %s times")
          .replace("%d", String(stats.days))
          .replace("%s", String(stats.activeUsers))
          .replace("%s", String(stats.opens))}
      </p>
      {stats.entries.length > 0 ? (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{i18next.t("general:Name")}</TableHead>
              <TableHead className="w-[40%]">{i18next.t("portal:Opens")}</TableHead>
              <TableHead>{i18next.t("general:Users")}</TableHead>
              <TableHead>{i18next.t("portal:Last opened")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {stats.entries.map((entry: any) => (
              <TableRow key={entry.key}>
                <TableCell>{names.get(entry.key) ?? entry.key}</TableCell>
                <TableCell>
                  <div className="flex items-center gap-2">
                    <div className="h-2 rounded bg-primary" style={{width: `${(entry.opens / max) * 100}%`, minWidth: 2}} />
                    <span className="text-xs tabular-nums">{entry.opens}</span>
                  </div>
                </TableCell>
                <TableCell className="tabular-nums">{entry.users}</TableCell>
                <TableCell className="text-xs text-muted-foreground">{Setting.getFormattedDate(entry.lastTime)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      ) : null}
    </div>
  );
}

/** The organization's workbench portal, which needs a commercial edition license. */
export function PortalTab({owner, portal, onChange}: {owner: string; portal: any; onChange: (portal: any) => void}) {
  const value = portal ?? {};
  const set = (key: string, v: any) => onChange({...value, [key]: v});
  const applications = useApplicationList(owner);
  const groupOptions = useGroupNameOptions(owner);
  const isMissing = useFeatureMissing("portal");

  const links: any[] = value.links ?? [];
  const names = new Map<string, string>();
  for (const application of applications) {
    names.set(`app:${application.name}`, application.displayName || application.name);
  }
  for (const link of links) {
    if (link.name) {
      names.set(`link:${link.name}`, link.displayName || link.name);
    }
  }
  const entryOptions = Array.from(names.entries()).map(([key, name]) => ({value: key, label: name, keywords: key}));
  const translations: any[] = value.translations ?? [];
  const configured = value.enabled || value.title || value.notice || links.length > 0 || (value.recommended ?? []).length > 0 || translations.length > 0;

  return (
    <>
      <FormRow labelKey="portal:Enable the portal">
        <Switch checked={!!value.enabled} onCheckedChange={(v) => set("enabled", v)} />
        {configured ? <EditionNotice /> : null}
        {value.enabled && owner ? (
          <p className="mt-1.5 text-xs text-muted-foreground">
            {`${Setting.getOriginUrl()}/portal`}
          </p>
        ) : null}
      </FormRow>
      <FormRow labelKey="portal:Portal title">
        <Input value={value.title ?? ""} onChange={(e) => set("title", e.target.value)} />
      </FormRow>
      <FormRow labelKey="portal:Notice" block>
        <Textarea rows={3} value={value.notice ?? ""} onChange={(e) => set("notice", e.target.value)} />
      </FormRow>
      <FormRow labelKey="portal:Recommended apps">
        <MultiSelect value={value.recommended ?? []} onChange={(v) => set("recommended", v)} options={entryOptions} />
      </FormRow>
      <FormRow labelKey="portal:Group order">
        <TagsInput value={value.groupOrder ?? []} onChange={(v) => set("groupOrder", v)} />
      </FormRow>
      <FormRow labelKey="portal:Extra links" block>
        <EditableTable
          rows={links}
          onChange={(rows) => set("links", rows)}
          newRow={() => ({name: `link-${links.length + 1}`, displayName: "", url: "", logo: "", group: "", description: "", groups: []})}
          rowKey={(row: any, index) => `${row.name}-${index}`}
          columns={[
            {
              key: "name",
              title: `${i18next.t("general:Name")} / ${i18next.t("general:Display name")}`,
              width: 170,
              render: (row: any, _, update) => (
                <div className="space-y-1.5">
                  <Input value={row.name ?? ""} onChange={(e) => update({name: e.target.value})} />
                  <Input value={row.displayName ?? ""} placeholder={i18next.t("general:Display name")} onChange={(e) => update({displayName: e.target.value})} />
                </div>
              ),
            },
            {
              key: "url",
              title: `${i18next.t("general:URL")} / ${i18next.t("general:Logo")}`,
              width: 280,
              render: (row: any, _, update) => (
                <div className="space-y-1.5">
                  <Input value={row.url ?? ""} placeholder="https://" onChange={(e) => update({url: e.target.value})} />
                  <Input value={row.logo ?? ""} placeholder={i18next.t("general:Logo")} onChange={(e) => update({logo: e.target.value})} />
                </div>
              ),
            },
            {key: "group", title: i18next.t("subscription:Group"), width: 100, render: (row: any, _, update) => <Input value={row.group ?? ""} onChange={(e) => update({group: e.target.value})} />},
            {
              key: "groups",
              title: i18next.t("portal:Visible to groups"),
              width: 170,
              render: (row: any, _, update) => (
                <MultiSelect value={row.groups ?? []} onChange={(v) => update({groups: v})} options={groupOptions.map((item) => ({value: String(item.value), label: String(item.value)}))} placeholder={i18next.t("portal:Everyone")} />
              ),
            },
          ]}
        />
      </FormRow>
      <FormRow labelKey="portal:Translations" block>
        <EditableTable
          rows={translations}
          onChange={(rows) => set("translations", rows)}
          newRow={() => ({language: Setting.getLanguage() === "en" ? "zh" : Setting.getLanguage(), text: "", translation: ""})}
          rowKey={(_row: any, index) => String(index)}
          columns={[
            {
              key: "language",
              title: i18next.t("user:Language"),
              width: 130,
              render: (row: any, _, update) => (
                <SelectField value={row.language} onChange={(v) => update({language: v})} options={Setting.Countries.map((item) => ({id: item.key, name: item.label}))} />
              ),
            },
            {key: "text", title: i18next.t("portal:Original text"), render: (row: any, _, update) => <Input value={row.text ?? ""} onChange={(e) => update({text: e.target.value})} />},
            {key: "translation", title: i18next.t("portal:Translation"), render: (row: any, _, update) => <Input value={row.translation ?? ""} onChange={(e) => update({translation: e.target.value})} />},
          ]}
        />
      </FormRow>
      {!isMissing && owner ? (
        <FormRow labelKey="portal:Usage statistics" block>
          <PortalStats owner={owner} names={names} />
        </FormRow>
      ) : null}
    </>
  );
}
