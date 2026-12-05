import * as React from "react";
import i18next from "i18next";
import {useParams} from "react-router-dom";
import {SimpleEditPage, type EditField} from "@/components/crud/SimpleEditPage";
import {Button} from "@/components/ui/button";
import {useAccount} from "@/hooks/use-account";
import {useApplicationOptions, useOrganizationOptions} from "@/hooks/use-options";
import * as SsfStreamBackend from "@/backend/SsfStreamBackend";
import * as Setting from "@/lib/setting";

const ssfEvents = [
  {value: "https://schemas.openid.net/secevent/caep/event-type/session-revoked", label: "CAEP session revoked"},
  {value: "https://schemas.openid.net/secevent/caep/event-type/credential-change", label: "CAEP credential change"},
  {value: "https://schemas.openid.net/secevent/risc/event-type/account-disabled", label: "RISC account disabled"},
  {value: "https://schemas.openid.net/secevent/risc/event-type/account-enabled", label: "RISC account enabled"},
  {value: "https://schemas.openid.net/secevent/risc/event-type/account-purged", label: "RISC account purged"},
];

function VerifyButton({owner, name}: {owner: string; name: string}) {
  const [sending, setSending] = React.useState(false);
  const verify = () => {
    setSending(true);
    SsfStreamBackend.verifySsfStream(owner, name)
      .then((res: any) => {
        if (res.status === "ok") {
          Setting.showMessage("success", i18next.t("ssf:The receiver accepted the verification event"));
        } else {
          Setting.showMessage("error", res.msg);
        }
      })
      .finally(() => setSending(false));
  };
  return (
    <Button variant="outline" size="sm" loading={sending} onClick={verify}>
      {i18next.t("ssf:Send verification event")}
    </Button>
  );
}

export default function SsfStreamEditPage() {
  const {organizationName = "", streamName = ""} = useParams();
  const {account} = useAccount();
  const organizations = useOrganizationOptions();
  const applications = useApplicationOptions(organizationName);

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
    {type: "select", name: "application", labelKey: "general:Application", options: () => applications, required: true},
    {
      type: "custom",
      name: "applicationHelp",
      label: "",
      block: true,
      render: () => (
        <p className="text-xs text-muted-foreground">
          {i18next.t("ssf:The receiver is a system that trusts the tokens of this application, such as an MCP server or an API. The events are signed with the certificate of the application, and its client ID is the audience")}
        </p>
      ),
    },
    {type: "url", name: "endpointUrl", labelKey: "ssf:Endpoint URL", required: true},
    {type: "password", name: "authorizationHeader", labelKey: "ssf:Authorization header"},
    {type: "multiselect", name: "eventsRequested", labelKey: "ssf:Events requested", options: () => ssfEvents},
    {
      type: "select",
      name: "status",
      labelKey: "general:Status",
      options: () => [
        {value: "enabled", label: "enabled"},
        {value: "paused", label: "paused"},
        {value: "disabled", label: "disabled"},
      ],
    },
    {type: "text", name: "reason", labelKey: "rule:Reason"},
    {type: "text", name: "issuer", labelKey: "application:Issuer"},
    {type: "text", name: "audience", labelKey: "application:Audience"},
    {
      type: "custom",
      name: "delivery",
      labelKey: "ssf:Delivery",
      when: ({mode}) => mode !== "add",
      render: ({record}) => (
        <div className="flex flex-col gap-2 text-sm">
          <span>
            {i18next.t("ssf:Delivered")}: {record.deliveredCount ?? 0}, {i18next.t("webhook:Failed")}: {record.failedCount ?? 0}
            {record.lastDeliveryTime ? `, ${Setting.getFormattedDate(record.lastDeliveryTime)}` : ""}
          </span>
          {record.lastError ? <span className="break-all text-destructive">{record.lastError}</span> : null}
          <div>
            <VerifyButton owner={record.owner} name={record.name} />
          </div>
        </div>
      ),
    },
  ];

  return (
    <SimpleEditPage
      titleKey="ssf:Edit SSF Stream"
      backTo="/ssf-streams"
      deps={[organizationName, streamName]}
      fields={fields}
      fetch={() => SsfStreamBackend.getSsfStream(organizationName, streamName)}
      add={(record) => SsfStreamBackend.addSsfStream(record)}
      update={(record) => SsfStreamBackend.updateSsfStream(organizationName, streamName, record)}
      editUrl={(record) => `/ssf-streams/${record.owner}/${record.name}`}
    />
  );
}
