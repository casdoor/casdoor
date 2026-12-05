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
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Switch} from "@/components/ui/switch";
import {SearchableSelect} from "@/components/common/SearchableSelect";
import {PageHeader} from "@/components/crud/PageHeader";
import {AgentConnectionTable} from "@/components/agent/AgentConnectionTable";
import {useAccount} from "@/hooks/use-account";
import {useOrganizationOptions} from "@/hooks/use-options";
import * as AgentAccessBackend from "@/backend/AgentAccessBackend";
import * as Setting from "@/lib/setting";

/** Which agents and AI clients act for the users of an organization, to review them and end the ones that should not. */
export default function AgentConnectionListPage() {
  const {account} = useAccount();
  const organizations = useOrganizationOptions();
  const isGlobalAdmin = Setting.isAdminUser(account);
  const [owner, setOwner] = React.useState("");
  const [user, setUser] = React.useState("");
  const [all, setAll] = React.useState(false);
  const [connections, setConnections] = React.useState<any[] | null>(null);
  const [version, setVersion] = React.useState(0);

  React.useEffect(() => {
    if (account && !owner) {
      setOwner(account.owner === "built-in" && isGlobalAdmin ? "built-in" : account.owner);
    }
  }, [account, owner, isGlobalAdmin]);

  React.useEffect(() => {
    if (!owner) {
      return;
    }
    setConnections(null);
    AgentAccessBackend.getAgentConnections(owner, user.trim(), all).then((res: any) => {
      if (res.status === "ok") {
        setConnections(res.data ?? []);
      } else {
        setConnections([]);
        Setting.showMessage("error", res.msg);
      }
    });
    // the user is searched on Enter or with the button
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [owner, all, version]);

  const revoke = async(connection: any) => {
    const res: any = await AgentAccessBackend.revokeAgentConnection(connection.organization, connection.userName, connection.application);
    if (res.status === "ok") {
      Setting.showMessage("success", i18next.t("agent:The access is revoked"));
    } else {
      Setting.showMessage("error", res.msg);
    }
    setVersion((v) => v + 1);
  };

  return (
    <div className="space-y-4">
      <PageHeader
        title={i18next.t("general:AI Connections")}
        description={i18next.t("agent:AI Connections - Tooltip")}
        actions={isGlobalAdmin ? <SearchableSelect className="w-60" value={owner} onChange={setOwner} options={organizations} /> : null}
      />
      <div className="flex flex-wrap items-center gap-3">
        <Input
          className="w-[240px]"
          placeholder={i18next.t("general:User")}
          value={user}
          onChange={(e) => setUser(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              setVersion((v) => v + 1);
            }
          }}
        />
        <Button variant="outline" size="sm" onClick={() => setVersion((v) => v + 1)}>{i18next.t("general:Search")}</Button>
        <label className="flex items-center gap-2 text-sm">
          <Switch checked={all} onCheckedChange={setAll} />
          {i18next.t("agent:Show all applications")}
        </label>
      </div>
      <AgentConnectionTable connections={connections} showUser onRevoke={revoke} />
    </div>
  );
}
