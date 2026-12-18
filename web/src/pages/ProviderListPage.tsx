import * as React from "react";
import i18next from "i18next";
import {useNavigate} from "react-router-dom";
import {CrudListPage} from "@/components/crud/CrudListPage";
import {dateColumn, linkColumn, organizationColumn, textColumn, valueFilters} from "@/components/crud/columns";
import type {ColumnDef} from "@/components/crud/types";
import {useAccount} from "@/hooks/use-account";
import {useRequestOrganization} from "@/hooks/use-organization";
import * as ProviderBackend from "@/backend/ProviderBackend";
import * as Setting from "@/lib/setting";
import {newProvider} from "@/pages/defaults";

/** the provider categories the antd list offers as filters, in its order */
const PROVIDER_CATEGORIES = [
  "Audit", "Captcha", "Email", "Face ID", "ID Verification", "Log", "MFA", "Notification",
  "OAuth", "Payment", "SAML", "Scan", "SMS", "Storage",
];

function canDuplicateProvider(account: any, record: any) {
  if (!account || !Setting.isLocalAdminUser(account)) {
    return false;
  }
  // Providers owned by "admin" are global. An organization admin can see them
  // but cannot save them, so a copy would be refused too.
  if (Setting.isAdminUser(account)) {
    return true;
  }
  return record.owner !== "admin" && record.owner === account.owner;
}

export default function ProviderListPage({formItems}: {formItems?: any[]} = {}) {
  const {account} = useAccount();
  const navigate = useNavigate();
  const organizationName = useRequestOrganization();
  const isGlobal = account ? Setting.isDefaultOrganizationSelected(account) : false;
  const [copying, setCopying] = React.useState("");

  /**
   * Saves a copy on the server, then opens it. Secrets stay in the database:
   * the list only has them masked, and storing that mask would wipe the copy.
   */
  const duplicate = (record: any) => {
    setCopying(record.name);
    ProviderBackend.copyProvider(record.owner, record.name)
      .then((res: any) => {
        if (res.status === "ok") {
          Setting.showMessage("success", i18next.t("general:Successfully copied"));
          navigate(`/providers/${res.data.owner}/${res.data.name}`);
        } else {
          Setting.showMessage("error", `${i18next.t("general:Failed to copy")}: ${res.msg}`);
        }
      })
      .catch((error: any) => Setting.showMessage("error", `${i18next.t("general:Failed to connect to server")}: ${error}`))
      .finally(() => setCopying(""));
  };

  const columns: ColumnDef<any>[] = [
    linkColumn({dataIndex: "name", to: (r) => `/providers/${r.owner}/${r.name}`, width: 160}),
    organizationColumn(),
    dateColumn(),
    textColumn({dataIndex: "displayName", title: i18next.t("general:Display name"), searchable: true, width: 170}),
    textColumn({dataIndex: "category", title: i18next.t("general:Category"), width: 120, filters: valueFilters(PROVIDER_CATEGORIES)}),
    {
      dataIndex: "type",
      title: i18next.t("general:Type"),
      width: 150,
      sortable: true,
      // antd's two-level type filter: the provider types grouped by their category
      filters: PROVIDER_CATEGORIES.map((category) => ({
        value: category,
        label: category,
        children: Setting.getProviderTypeOptions(category).map((option: any) => ({value: option.name, label: option.id})),
      })),
      render: (_value, record) => (
        <span className="flex items-center gap-2">
          {Setting.getProviderLogo(record)}
          <span>{record.type}</span>
        </span>
      ),
    },
    {
      ...textColumn({dataIndex: "clientId", title: i18next.t("provider:Client ID"), width: 180, mono: true, searchable: true}),
      render: (value: string) => (value ? Setting.getShortText(value) : null),
    },
    {
      dataIndex: "providerUrl",
      sortable: true,
      searchable: true,
      title: i18next.t("provider:Provider URL"),
      width: 220,
      render: (value) =>
        value ? (
          <a href={value} target="_blank" rel="noreferrer" className="underline-offset-4 hover:underline">
            {Setting.getShortText(value)}
          </a>
        ) : null,
    },
  ];

  return (
    <CrudListPage
      title={i18next.t("application:Providers")}
      columns={columns}
      formType="providers"
      formItems={formItems}
      deps={[organizationName, isGlobal]}
      fetch={(q) =>
        isGlobal
          ? ProviderBackend.getGlobalProviders(q.page, q.pageSize, q.searchedColumn, q.searchText, q.sortField, q.sortOrder)
          : ProviderBackend.getProviders(
            organizationName,
            q.page,
            q.pageSize,
            q.searchedColumn,
            q.searchText,
            q.sortField,
            q.sortOrder,
          )
      }
      newRecord={account ? () => newProvider(account, organizationName) : undefined}
      editUrl={(r) => `/providers/${r.owner}/${r.name}`}
      actionColumnWidth={260}
      rowActions={(record) => [
        canDuplicateProvider(account, record) ? {
          key: "duplicate",
          label: i18next.t("general:Duplicate"),
          loading: copying === record.name,
          onSelect: () => duplicate(record),
        } : null,
      ]}
      remove={(r) => ProviderBackend.deleteProvider(r)}
    />
  );
}
