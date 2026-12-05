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
import {X} from "lucide-react";
import {Link} from "react-router-dom";
import {Badge} from "@/components/ui/badge";
import {Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from "@/components/ui/table";
import {ConfirmButton} from "@/components/common/ConfirmButton";
import {AgentConnectionTable} from "@/components/agent/AgentConnectionTable";
import * as AgentAccessBackend from "@/backend/AgentAccessBackend";
import * as Setting from "@/lib/setting";

function useList(load: () => Promise<any>) {
  const [items, setItems] = React.useState<any[] | null>(null);
  const reload = React.useCallback(() => {
    load().then((res: any) => {
      if (res.status === "ok") {
        setItems(res.data ?? []);
      } else {
        setItems([]);
        Setting.showMessage("error", res.msg);
      }
    });
    // the loaders are module functions that never change
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  React.useEffect(reload, [reload]);
  return {items, reload};
}

function showResult(res: any, success: string) {
  if (res.status === "ok") {
    Setting.showMessage("success", success);
  } else {
    Setting.showMessage("error", res.msg);
  }
}

/** The agents and AI clients that act for the current user, each of which can be stopped from here. */
export function MyAgentConnections() {
  const {items, reload} = useList(AgentAccessBackend.getMyAgentConnections);
  const revoke = async(connection: any) => {
    const res: any = await AgentAccessBackend.revokeMyAgentConnection(connection.application);
    showResult(res, i18next.t("agent:The access is revoked"));
    reload();
  };
  return <AgentConnectionTable connections={items} onRevoke={revoke} />;
}

/** The third-party accounts that the current user connected for agents, and which agents may use them. */
export function MyVaultCredentials() {
  const {items, reload} = useList(AgentAccessBackend.getMyVaultCredentials);
  const stopApplication = async(credential: any, application: string) => {
    const res: any = await AgentAccessBackend.setMyVaultCredentialApplication(credential.provider, application, false);
    showResult(res, i18next.t("agent:The access is revoked"));
    reload();
  };
  const forget = async(credential: any) => {
    const res: any = await AgentAccessBackend.deleteMyVaultCredential(credential.provider);
    showResult(res, i18next.t("agent:The account is disconnected"));
    reload();
  };

  const rows = items ?? [];
  return (
    <div className="overflow-x-auto rounded-lg border">
      <Table>
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            <TableHead>{i18next.t("general:Provider")}</TableHead>
            <TableHead>{i18next.t("provider:Scope")}</TableHead>
            <TableHead>{i18next.t("agent:Agents allowed")}</TableHead>
            <TableHead>{i18next.t("agent:Last used")}</TableHead>
            <TableHead className="w-[140px]">{i18next.t("general:Action")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.length === 0 ? (
            <TableRow className="hover:bg-transparent">
              <TableCell colSpan={5} className="h-20 text-center text-muted-foreground">
                {items === null ? i18next.t("general:Loading") : i18next.t("general:No data")}
              </TableCell>
            </TableRow>
          ) : (
            rows.map((credential: any) => (
              <TableRow key={credential.provider}>
                <TableCell>
                  <div className="flex flex-col gap-0.5">
                    <span>{credential.provider}</span>
                    <span className="text-xs text-muted-foreground">{credential.providerType}</span>
                  </div>
                </TableCell>
                <TableCell className="max-w-[240px] break-all text-xs">{credential.scope}</TableCell>
                <TableCell>
                  <div className="flex flex-wrap gap-1">
                    {(credential.applications ?? []).map((application: string) => (
                      <Badge key={application} variant="secondary" className="gap-1">
                        {application}
                        <button type="button" title={i18next.t("enterprise:Revoke")} onClick={() => stopApplication(credential, application)}>
                          <X className="h-3 w-3" />
                        </button>
                      </Badge>
                    ))}
                  </div>
                </TableCell>
                <TableCell className="whitespace-nowrap text-xs">
                  {credential.lastUsedTime ? `${Setting.getFormattedDate(credential.lastUsedTime)} (${credential.lastUsedBy})` : ""}
                </TableCell>
                <TableCell>
                  <ConfirmButton
                    variant="outline"
                    size="sm"
                    title={i18next.t("agent:Disconnect the account") + "?"}
                    description={i18next.t("agent:Casdoor forgets its tokens, and no agent can use it any more")}
                    onConfirm={() => forget(credential)}
                  >
                    {i18next.t("agent:Disconnect")}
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

function getStatusVariant(status: string) {
  return status === "Approved" || status === "Claimed" ? "success" : status === "Denied" ? "destructive" : "secondary";
}

/** The sign-ins and actions that applications and agents asked the current user to approve. */
export function MyCibaRequests() {
  const {items} = useList(AgentAccessBackend.getMyCibaRequests);
  const rows = items ?? [];
  return (
    <div className="overflow-x-auto rounded-lg border">
      <Table>
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            <TableHead>{i18next.t("general:Created time")}</TableHead>
            <TableHead>{i18next.t("general:Application")}</TableHead>
            <TableHead>{i18next.t("general:Request")}</TableHead>
            <TableHead>{i18next.t("general:Status")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.length === 0 ? (
            <TableRow className="hover:bg-transparent">
              <TableCell colSpan={4} className="h-20 text-center text-muted-foreground">
                {items === null ? i18next.t("general:Loading") : i18next.t("general:No data")}
              </TableCell>
            </TableRow>
          ) : (
            rows.map((request: any) => (
              <TableRow key={request.id}>
                <TableCell className="whitespace-nowrap text-xs">{Setting.getFormattedDate(request.createdTime) ?? ""}</TableCell>
                <TableCell>
                  <div className="flex flex-col gap-0.5">
                    <span>{request.appDisplayName || request.application}</span>
                    {request.agent ? <span className="text-xs text-muted-foreground">{request.agentDisplayName || request.agent}</span> : null}
                  </div>
                </TableCell>
                <TableCell className="max-w-[360px] break-all text-xs">
                  {request.bindingMessage ? <div>{request.bindingMessage}</div> : null}
                  {request.authorizationDetails ? <div className="font-mono text-muted-foreground">{request.authorizationDetails}</div> : null}
                  {!request.bindingMessage && !request.authorizationDetails ? <div>{request.scope}</div> : null}
                </TableCell>
                <TableCell>
                  {request.status === "Pending" ? (
                    <Link className="text-primary hover:underline" to={`/ciba/${request.organization}/${request.id}`}>{request.status}</Link>
                  ) : (
                    <Badge variant={getStatusVariant(request.status) as any}>{request.status}</Badge>
                  )}
                </TableCell>
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
    </div>
  );
}
