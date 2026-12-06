import * as React from "react";
import dayjs from "dayjs";
import i18next from "i18next";
import {useParams} from "react-router-dom";
import {SimpleEditPage, type EditField} from "@/components/crud/SimpleEditPage";
import {Badge} from "@/components/ui/badge";
import {Input} from "@/components/ui/input";
import {useAccount} from "@/hooks/use-account";
import {useApplicationOptions, useOrganizationOptions, useUserOptions} from "@/hooks/use-options";
import {AgentCallTable, AgentCardLinks, AgentSkillTable, SectionTitle, WebBotAuthKeyPanel} from "@/components/agent/AgentA2aFields";
import * as AgentBackend from "@/backend/AgentBackend";
import * as Setting from "@/lib/setting";

export default function AgentEditPage() {
  const {organizationName = "", agentName = ""} = useParams();
  const {account} = useAccount();
  const organizations = useOrganizationOptions();
  const applications = useApplicationOptions(organizationName);
  const users = useUserOptions(organizationName);
  const [agents, setAgents] = React.useState<any[]>([]);

  React.useEffect(() => {
    AgentBackend.getAgents(organizationName).then((res: any) => setAgents(res.status === "ok" ? res.data ?? [] : []));
  }, [organizationName]);

  const callerOptions = agents
    .filter((agent) => agent.name !== agentName)
    .map((agent) => ({value: `${agent.owner}/${agent.name}`, label: agent.displayName ? `${agent.displayName} (${agent.owner}/${agent.name})` : `${agent.owner}/${agent.name}`}));

  const fields: EditField[] = [
    {
      type: "select",
      name: "owner",
      labelKey: "general:Organization",
      options: () => organizations,
      disabled: () => !Setting.isAdminUser(account),
    },
    {type: "text", name: "name", labelKey: "general:Name", required: true},
    {type: "text", name: "displayName", labelKey: "general:Display name"},
    {type: "text", name: "description", labelKey: "general:Description"},
    {type: "text", name: "url", labelKey: "general:Listening URL"},
    {type: "text", name: "token", labelKey: "token:Access token"},
    {type: "select", name: "application", labelKey: "general:Application", options: () => applications},
    {
      type: "custom",
      name: "identityHelp",
      label: "",
      block: true,
      render: () => (
        <p className="text-xs text-muted-foreground">
          {i18next.t("agent:The application is the agent's OAuth client. The tokens it gets, with client credentials or when a user signs in through it, and the keys of the application are the agent's identity at the MCP gateway")}
        </p>
      ),
    },
    {type: "select", name: "manager", labelKey: "group:Manager", options: () => users},
    {type: "switch", name: "isForbidden", labelKey: "user:Is forbidden"},
    {
      type: "custom",
      name: "expireTime",
      labelKey: "general:Expire time",
      render: ({record}, update) => (
        <Input
          type="datetime-local"
          className="w-[240px]"
          value={record.expireTime ? dayjs(record.expireTime).format("YYYY-MM-DDTHH:mm") : ""}
          onChange={(e) => update("expireTime", e.target.value ? dayjs(e.target.value).format() : "")}
        />
      ),
    },
    {
      type: "custom",
      name: "status",
      labelKey: "general:Status",
      when: ({mode}) => mode !== "add",
      render: ({record}) => <Badge variant={record.status === "Active" ? "success" : "destructive"}>{record.status}</Badge>,
    },
    {
      type: "custom",
      name: "a2aTitle",
      label: "",
      block: true,
      render: () => <SectionTitle title={i18next.t("agent:Agent card (A2A)")} description={i18next.t("agent:Agent card (A2A) - Tooltip")} />,
    },
    {type: "switch", name: "isCardPublic", labelKey: "agent:Publish agent card"},
    {
      type: "custom",
      name: "cardLinks",
      labelKey: "general:URL",
      when: ({mode}) => mode !== "add",
      render: ({record}) => <AgentCardLinks agent={record} />,
    },
    {type: "text", name: "version", labelKey: "system:Version"},
    {
      type: "select",
      name: "protocolBinding",
      labelKey: "agent:Protocol binding",
      options: () => ["JSONRPC", "HTTP+JSON", "GRPC"].map((value) => ({value, label: value})),
    },
    {
      type: "custom",
      name: "skills",
      labelKey: "agent:Skills",
      block: true,
      render: ({record}, update) => <AgentSkillTable skills={record.skills} onChange={(skills) => update("skills", skills)} />,
    },
    {type: "tags", name: "inputModes", labelKey: "agent:Input modes", placeholder: "text/plain"},
    {type: "tags", name: "outputModes", labelKey: "agent:Output modes", placeholder: "text/plain"},
    {type: "switch", name: "streaming", labelKey: "agent:Streaming"},
    {type: "switch", name: "pushNotifications", labelKey: "agent:Push notifications"},
    {type: "multiselect", name: "allowedCallers", labelKey: "agent:Allowed callers", options: () => callerOptions, creatable: true},
    {
      type: "custom",
      name: "calls",
      labelKey: "agent:Calls",
      block: true,
      when: ({mode}) => mode !== "add",
      render: ({record}) => <AgentCallTable owner={record.owner} name={record.name} />,
    },
    {
      type: "custom",
      name: "webBotAuthTitle",
      label: "",
      block: true,
      render: () => <SectionTitle title="Web Bot Auth" description={i18next.t("agent:Web Bot Auth - Tooltip")} />,
    },
    {type: "switch", name: "enableWebBotAuth", labelKey: "agent:Sign HTTP requests"},
    {
      type: "custom",
      name: "webBotAuthKey",
      labelKey: "agent:Signing key",
      when: ({record}) => !!record.enableWebBotAuth,
      render: ({record}, update) => <WebBotAuthKeyPanel agent={record} update={update} />,
    },
  ];

  return (
    <SimpleEditPage
      titleKey="agent:Edit Agent"
      backTo="/agents"
      deps={[organizationName, agentName]}
      fields={fields}
      fetch={() => AgentBackend.getAgent(organizationName, agentName)}
      add={(record) => AgentBackend.addAgent(record)}
      update={(record) => AgentBackend.updateAgent(organizationName, agentName, record)}
      editUrl={(record) => `/agents/${record.owner}/${record.name}`}
      reloadAfterSave
    />
  );
}
