import dayjs from "dayjs";
import i18next from "i18next";
import {useParams} from "react-router-dom";
import {SimpleEditPage, type EditField} from "@/components/crud/SimpleEditPage";
import {Badge} from "@/components/ui/badge";
import {Input} from "@/components/ui/input";
import {useAccount} from "@/hooks/use-account";
import {useApplicationOptions, useOrganizationOptions, useUserOptions} from "@/hooks/use-options";
import * as AgentBackend from "@/backend/AgentBackend";
import * as Setting from "@/lib/setting";

export default function AgentEditPage() {
  const {organizationName = "", agentName = ""} = useParams();
  const {account} = useAccount();
  const organizations = useOrganizationOptions();
  const applications = useApplicationOptions(organizationName);
  const users = useUserOptions(organizationName);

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
    />
  );
}
