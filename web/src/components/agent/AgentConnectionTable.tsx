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

import i18next from "i18next";
import {Link} from "react-router-dom";
import {Badge} from "@/components/ui/badge";
import {Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from "@/components/ui/table";
import {ConfirmButton} from "@/components/common/ConfirmButton";
import * as Setting from "@/lib/setting";

export function getConnectionKindText(kind: string) {
  switch (kind) {
  case "Agent":
    return i18next.t("server:Agent");
  case "AI client":
    return i18next.t("agent:AI client");
  case "MCP":
    return i18next.t("agent:MCP client");
  default:
    return i18next.t("general:Application");
  }
}

function getAgentStatusVariant(status: string) {
  return status === "Active" ? "success" : status === "Disabled" || status === "Expired" ? "destructive" : "secondary";
}

/**
 * The applications acting for users: agents, AI clients that registered themselves and the clients of MCP servers,
 * with what they may do, how much they did and a button that ends the grant at once.
 */
export function AgentConnectionTable({connections, showUser, onRevoke}: {connections: any[] | null; showUser?: boolean; onRevoke: (connection: any) => Promise<void>}) {
  const rows = connections ?? [];
  const columnCount = showUser ? 8 : 7;
  return (
    <div className="overflow-x-auto rounded-lg border">
      <Table>
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            {showUser ? <TableHead>{i18next.t("general:User")}</TableHead> : null}
            <TableHead>{i18next.t("general:Application")}</TableHead>
            <TableHead>{i18next.t("general:Type")}</TableHead>
            <TableHead>{i18next.t("enterprise:Access")}</TableHead>
            <TableHead>{i18next.t("agent:Connected accounts")}</TableHead>
            <TableHead>{i18next.t("coupon:Usage")}</TableHead>
            <TableHead>{i18next.t("general:Last active")}</TableHead>
            <TableHead className="w-[120px]">{i18next.t("general:Action")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.length === 0 ? (
            <TableRow className="hover:bg-transparent">
              <TableCell colSpan={columnCount} className="h-20 text-center text-muted-foreground">
                {connections === null ? i18next.t("general:Loading") : i18next.t("general:No data")}
              </TableCell>
            </TableRow>
          ) : (
            rows.map((connection: any) => (
              <TableRow key={`${connection.user}/${connection.application}`}>
                {showUser ? (
                  <TableCell className="break-all">
                    <Link className="hover:underline" to={`/users/${connection.organization}/${connection.userName}`}>{connection.userName}</Link>
                  </TableCell>
                ) : null}
                <TableCell>
                  <div className="flex items-center gap-2">
                    {connection.appLogo ? <img src={connection.appLogo} alt="" className="h-5 w-5 object-contain" /> : null}
                    <span className="break-all">{connection.appDisplayName || connection.application}</span>
                  </div>
                </TableCell>
                <TableCell>
                  <div className="flex flex-col items-start gap-1">
                    <Badge variant="secondary">{getConnectionKindText(connection.kind)}</Badge>
                    {connection.agent ? (
                      <Badge variant={getAgentStatusVariant(connection.agentStatus) as any}>{connection.agentStatus}</Badge>
                    ) : null}
                  </div>
                </TableCell>
                <TableCell className="max-w-[260px] text-xs">
                  {(connection.scopes ?? []).length > 0 ? <div className="break-all">{connection.scopes.join(" ")}</div> : null}
                  {(connection.resources ?? []).map((resource: string) => (
                    <div key={resource} className="break-all font-mono text-muted-foreground">{resource}</div>
                  ))}
                  {(connection.actors ?? []).length > 0 ? (
                    <div className="break-all text-muted-foreground">{`${i18next.t("agent:Acting")}: ${connection.actors.join(", ")}`}</div>
                  ) : null}
                </TableCell>
                <TableCell className="text-xs">{(connection.vaultProviders ?? []).join(", ")}</TableCell>
                <TableCell className="whitespace-nowrap text-xs">
                  <div>{`${i18next.t("agent:Active tokens")}: ${connection.activeTokens}`}</div>
                  {connection.toolCalls > 0 ? <div>{`${i18next.t("entry:Tool calls")}: ${connection.toolCalls}`}</div> : null}
                  {connection.approvalCount > 0 ? <div>{`${i18next.t("agent:Approved actions")}: ${connection.approvalCount}`}</div> : null}
                </TableCell>
                <TableCell className="whitespace-nowrap text-xs">
                  {Setting.getFormattedDate(connection.lastToolCall > connection.lastTime ? connection.lastToolCall : connection.lastTime) ?? ""}
                </TableCell>
                <TableCell>
                  <ConfirmButton
                    variant="outline"
                    size="sm"
                    title={i18next.t("agent:Revoke access") + "?"}
                    description={i18next.t("agent:Its tokens stop working at once, the consent is withdrawn and it can no longer use the connected accounts. The systems that trust its tokens are told through SSF")}
                    onConfirm={() => onRevoke(connection)}
                  >
                    {i18next.t("enterprise:Revoke")}
                  </ConfirmButton>
                </TableCell>
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
    </div>
  );
}
