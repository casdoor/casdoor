import i18next from "i18next";
import {CrudListPage} from "@/components/crud/CrudListPage";
import {dateColumn, linkColumn, organizationColumn, textColumn, urlColumn} from "@/components/crud/columns";
import type {ColumnDef} from "@/components/crud/types";
import {Badge} from "@/components/ui/badge";
import {useAccount} from "@/hooks/use-account";
import {useRequestOrganization} from "@/hooks/use-organization";
import * as SsfStreamBackend from "@/backend/SsfStreamBackend";
import {newSsfStream} from "@/pages/defaults";

export default function SsfStreamListPage() {
  const {account} = useAccount();
  const organizationName = useRequestOrganization();

  const columns: ColumnDef<any>[] = [
    linkColumn({dataIndex: "name", to: (r) => `/ssf-streams/${r.owner}/${r.name}`}),
    organizationColumn(),
    dateColumn(),
    textColumn({dataIndex: "displayName", title: i18next.t("general:Display name"), searchable: true, width: 180}),
    textColumn({dataIndex: "application", title: i18next.t("general:Application"), width: 160, searchable: true}),
    urlColumn({dataIndex: "endpointUrl", title: i18next.t("ssf:Endpoint URL"), width: 240, max: 40}),
    {
      dataIndex: "status",
      title: i18next.t("general:Status"),
      width: 110,
      render: (value: string) => <Badge variant={value === "enabled" ? "default" : "secondary"}>{value}</Badge>,
    },
    textColumn({dataIndex: "deliveredCount", title: i18next.t("ssf:Delivered"), width: 100}),
    textColumn({dataIndex: "failedCount", title: i18next.t("webhook:Failed"), width: 100}),
    textColumn({dataIndex: "lastError", title: i18next.t("ssf:Last error"), width: 220}),
  ];

  return (
    <CrudListPage
      title={i18next.t("general:SSF Streams")}
      columns={columns}
      formType="ssf-streams"
      deps={[organizationName]}
      fetch={(q) =>
        SsfStreamBackend.getSsfStreams(organizationName, q.page, q.pageSize, q.searchedColumn, q.searchText, q.sortField, q.sortOrder)
      }
      newRecord={account ? () => newSsfStream(account) : undefined}
      editUrl={(r) => `/ssf-streams/${r.owner}/${r.name}`}
      remove={(r) => SsfStreamBackend.deleteSsfStream(r)}
    />
  );
}
