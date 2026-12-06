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

import * as React from "react";
import i18next from "i18next";
import {Badge} from "@/components/ui/badge";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from "@/components/ui/table";
import {TagsInput} from "@/components/common/TagsInput";
import {EditableTable} from "@/components/crud/EditableTable";
import * as AgentBackend from "@/backend/AgentBackend";
import * as Setting from "@/lib/setting";

export function SectionTitle({title, description}: {title: string; description: string}) {
  return (
    <div className="mt-4 border-t pt-4">
      <div className="text-base font-semibold">{title}</div>
      <p className="text-xs text-muted-foreground">{description}</p>
    </div>
  );
}

export function AgentCardLinks({agent}: {agent: any}) {
  const cardUrl = `${Setting.getFullServerUrl()}/api/get-agent-card?id=${agent.owner}/${encodeURIComponent(agent.name)}`;
  const registryUrl = `${Setting.getFullServerUrl()}/api/get-agent-cards?owner=${agent.owner}`;
  return (
    <div className="space-y-1 text-sm">
      {[cardUrl, registryUrl].map((url, i) => (
        <div key={url} className="flex items-center gap-2">
          <span className="w-24 shrink-0 text-muted-foreground">{i === 0 ? i18next.t("agent:Agent card") : i18next.t("agent:All cards")}</span>
          <a className="break-all font-mono text-xs hover:underline" href={url} target="_blank" rel="noreferrer">{url}</a>
          <Button type="button" variant="ghost" size="sm" onClick={() => Setting.copyToClipboard(url)}>{i18next.t("general:Copy")}</Button>
        </div>
      ))}
    </div>
  );
}

export function AgentSkillTable({skills, onChange}: {skills: any[] | null; onChange: (skills: any[]) => void}) {
  return (
    <EditableTable
      rows={skills ?? []}
      onChange={onChange}
      newRow={() => ({id: "", name: "", description: "", tags: [], examples: []})}
      columns={[
        {
          key: "id",
          title: i18next.t("general:ID"),
          width: "14%",
          render: (row: any, _i, patch) => (
            <Input value={row.id ?? ""} placeholder="book-flight" aria-invalid={!(row.id ?? "").trim()} onChange={(e) => patch({id: e.target.value})} />
          ),
        },
        {
          key: "name",
          title: i18next.t("general:Name"),
          width: "16%",
          render: (row: any, _i, patch) => (
            <Input value={row.name ?? ""} aria-invalid={!(row.name ?? "").trim()} onChange={(e) => patch({name: e.target.value})} />
          ),
        },
        {
          key: "description",
          title: i18next.t("general:Description"),
          width: "26%",
          render: (row: any, _i, patch) => (
            <Input value={row.description ?? ""} onChange={(e) => patch({description: e.target.value})} />
          ),
        },
        {
          key: "tags",
          title: i18next.t("organization:Tags"),
          width: "18%",
          render: (row: any, _i, patch) => <TagsInput value={row.tags ?? []} onChange={(value) => patch({tags: value})} />,
        },
        {
          key: "examples",
          title: i18next.t("agent:Examples"),
          render: (row: any, _i, patch) => <TagsInput value={row.examples ?? []} onChange={(value) => patch({examples: value})} />,
        },
      ]}
    />
  );
}

/** the Web Bot Auth key of the agent: its key ID, the Signature-Agent that names Casdoor, and the private JWK for an agent that signs itself */
export function WebBotAuthKeyPanel({agent, update}: {agent: any; update: (field: string, value: any) => void}) {
  const keyId = agent.webBotAuthKeyId ?? "";
  const [signatureAgent, setSignatureAgent] = React.useState("");

  React.useEffect(() => {
    if (!keyId) {
      return;
    }
    AgentBackend.getAgentWebBotAuthKey(agent.owner, agent.name).then((res: any) => {
      if (res.status === "ok") {
        setSignatureAgent(res.data2 ?? "");
      }
    });
  }, [agent.owner, agent.name, keyId]);

  const copyPrivateKey = () => {
    AgentBackend.getAgentWebBotAuthKey(agent.owner, agent.name).then((res: any) => {
      if (res.status === "ok") {
        Setting.copyToClipboard(JSON.stringify(res.data));
      } else {
        Setting.showMessage("error", res.msg);
      }
    });
  };

  if (!keyId) {
    return <p className="text-xs text-muted-foreground">{i18next.t("agent:Casdoor creates the key when you save")}</p>;
  }
  const rows: Array<[string, string]> = [
    [i18next.t("provider:Key ID"), keyId],
    ["Signature-Agent", signatureAgent ? `sig1="${signatureAgent}"` : ""],
    [i18next.t("agent:Directory"), signatureAgent ? `${signatureAgent}/.well-known/http-message-signatures-directory` : ""],
  ];
  return (
    <div className="space-y-2 text-sm">
      <div className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
        {rows.map(([label, value]) => (
          <React.Fragment key={label}>
            <div className="text-muted-foreground">{label}</div>
            <div className="break-all font-mono text-xs">{value || "-"}</div>
          </React.Fragment>
        ))}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" size="sm" onClick={copyPrivateKey}>
          {i18next.t("agent:Copy private key (JWK)")}
        </Button>
        <Button type="button" variant="outline" size="sm" onClick={() => {
          update("webBotAuthKey", "");
          update("webBotAuthKeyId", "");
        }}>
          {i18next.t("application:Regenerate")}
        </Button>
      </div>
    </div>
  );
}

/** the latest tokens that agents and applications got to call this agent */
export function AgentCallTable({owner, name}: {owner: string; name: string}) {
  const [calls, setCalls] = React.useState<any[] | null>(null);

  React.useEffect(() => {
    AgentBackend.getAgentCalls(owner, name).then((res: any) => {
      setCalls(res.status === "ok" ? res.data ?? [] : []);
    });
  }, [owner, name]);

  const rows = calls ?? [];
  return (
    <div className="overflow-x-auto rounded-lg border">
      <Table>
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            <TableHead>{i18next.t("general:Time")}</TableHead>
            <TableHead>{i18next.t("agent:Caller")}</TableHead>
            <TableHead>{i18next.t("general:User")}</TableHead>
            <TableHead>{i18next.t("agent:Acting")}</TableHead>
            <TableHead>{i18next.t("provider:Scope")}</TableHead>
            <TableHead>{i18next.t("general:Status")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.length === 0 ? (
            <TableRow className="hover:bg-transparent">
              <TableCell colSpan={6} className="h-16 text-center text-muted-foreground">
                {calls === null ? i18next.t("general:Loading") : i18next.t("general:No data")}
              </TableCell>
            </TableRow>
          ) : rows.map((call: any, i: number) => (
            <TableRow key={i}>
              <TableCell className="whitespace-nowrap text-xs">{Setting.getFormattedDate(call.createdTime)}</TableCell>
              <TableCell className="break-all text-xs">{call.caller}</TableCell>
              <TableCell className="break-all text-xs">{call.user || "-"}</TableCell>
              <TableCell className="break-all text-xs">{(call.chain ?? []).join(" → ") || "-"}</TableCell>
              <TableCell className="break-all text-xs">{call.scope}</TableCell>
              <TableCell>
                <Badge variant={call.isActive ? "success" : "secondary"}>
                  {call.isActive ? i18next.t("subscription:Active") : i18next.t("subscription:Expired")}
                </Badge>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
