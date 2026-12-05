import i18next from "i18next";
import {CrudListPage} from "@/components/crud/CrudListPage";
import {boolColumn, dateColumn, linkColumn, organizationColumn, textColumn, urlColumn} from "@/components/crud/columns";
import type {ColumnDef} from "@/components/crud/types";
import {Badge} from "@/components/ui/badge";
import {useAccount} from "@/hooks/use-account";
import {useRequestOrganization} from "@/hooks/use-organization";
import * as AgentBackend from "@/backend/AgentBackend";
import {newAgent} from "@/pages/defaults";

export default function AgentListPage() {
  const {account} = useAccount();
  const organizationName = useRequestOrganization();

  const columns: ColumnDef<any>[] = [
    linkColumn({dataIndex: "name", to: (r) => `/agents/${r.owner}/${r.name}`}),
    organizationColumn(),
    dateColumn(),
    textColumn({dataIndex: "displayName", title: i18next.t("general:Display name"), searchable: true, width: 180}),
    urlColumn({dataIndex: "url", title: i18next.t("general:Listening URL"), width: 240, max: 40}),
    textColumn({dataIndex: "application", title: i18next.t("general:Application"), width: 160, searchable: true}),
    textColumn({dataIndex: "manager", title: i18next.t("group:Manager"), width: 160, searchable: true}),
    boolColumn({dataIndex: "isForbidden", title: i18next.t("user:Is forbidden"), invertColor: true}),
    {
      dataIndex: "status",
      title: i18next.t("general:Status"),
      width: 110,
      sortable: false,
      render: (value: string) => <Badge variant={value === "Active" ? "success" : "destructive"}>{value}</Badge>,
    },
  ];

  return (
    <CrudListPage
      title={i18next.t("general:Agents")}
      columns={columns}
      formType="agents"
      deps={[organizationName]}
      fetch={(q) =>
        AgentBackend.getAgents(organizationName, q.page, q.pageSize, q.searchedColumn, q.searchText, q.sortField, q.sortOrder)
      }
      newRecord={account ? () => newAgent(account) : undefined}
      editUrl={(r) => `/agents/${r.owner}/${r.name}`}
      remove={(r) => AgentBackend.deleteAgent(r)}
    />
  );
}
