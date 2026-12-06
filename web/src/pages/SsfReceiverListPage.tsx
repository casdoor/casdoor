import i18next from "i18next";
import {CrudListPage} from "@/components/crud/CrudListPage";
import {dateColumn, linkColumn, organizationColumn, textColumn} from "@/components/crud/columns";
import type {ColumnDef} from "@/components/crud/types";
import {Badge} from "@/components/ui/badge";
import {useAccount} from "@/hooks/use-account";
import {useRequestOrganization} from "@/hooks/use-organization";
import * as SsfReceiverBackend from "@/backend/SsfReceiverBackend";
import * as Setting from "@/lib/setting";
import {newSsfReceiver} from "@/pages/defaults";

export default function SsfReceiverListPage() {
  const {account} = useAccount();
  const organizationName = useRequestOrganization();

  const columns: ColumnDef<any>[] = [
    linkColumn({dataIndex: "name", to: (r) => `/ssf-receivers/${r.owner}/${r.name}`}),
    organizationColumn(),
    dateColumn(),
    textColumn({dataIndex: "displayName", title: i18next.t("general:Display name"), searchable: true, width: 180}),
    textColumn({dataIndex: "issuer", title: i18next.t("application:Issuer"), searchable: true, width: 220}),
    {
      dataIndex: "isEnabled",
      title: i18next.t("general:Status"),
      width: 110,
      render: (value: boolean) => (
        <Badge variant={value ? "default" : "secondary"}>{value ? i18next.t("general:Enabled") : i18next.t("general:Disabled")}</Badge>
      ),
    },
    textColumn({dataIndex: "receivedCount", title: i18next.t("system:Received"), width: 100}),
    {
      dataIndex: "lastReceivedTime",
      title: i18next.t("ssf:Last received"),
      width: 170,
      render: (value: string) => (value ? Setting.getFormattedDate(value) : ""),
    },
    textColumn({dataIndex: "lastError", title: i18next.t("ssf:Last error"), width: 220}),
  ];

  return (
    <CrudListPage
      title={i18next.t("general:SSF Receivers")}
      columns={columns}
      formType="ssf-receivers"
      deps={[organizationName]}
      fetch={(q) =>
        SsfReceiverBackend.getSsfReceivers(organizationName, q.page, q.pageSize, q.searchedColumn, q.searchText, q.sortField, q.sortOrder)
      }
      newRecord={account ? () => newSsfReceiver(account) : undefined}
      editUrl={(r) => `/ssf-receivers/${r.owner}/${r.name}`}
      remove={(r) => SsfReceiverBackend.deleteSsfReceiver(r)}
    />
  );
}
