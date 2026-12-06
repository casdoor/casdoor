import * as React from "react";
import i18next from "i18next";
import {useParams} from "react-router-dom";
import {SimpleEditPage, type EditField} from "@/components/crud/SimpleEditPage";
import {Button} from "@/components/ui/button";
import {useAccount} from "@/hooks/use-account";
import {useOrganizationOptions, useProviderOptions} from "@/hooks/use-options";
import * as SsfReceiverBackend from "@/backend/SsfReceiverBackend";
import * as Setting from "@/lib/setting";

function shortEventType(value: string) {
  const index = value.lastIndexOf("/");
  return index >= 0 ? value.slice(index + 1) : value;
}

function ReceivedEvents({owner, name}: {owner: string; name: string}) {
  const [events, setEvents] = React.useState<any[]>([]);
  const [loading, setLoading] = React.useState(false);
  const load = React.useCallback(() => {
    setLoading(true);
    SsfReceiverBackend.getSsfReceivedEvents(owner, name)
      .then((res: any) => {
        if (res.status === "ok") {
          setEvents(res.data ?? []);
        } else {
          Setting.showMessage("error", res.msg);
        }
      })
      .finally(() => setLoading(false));
  }, [owner, name]);
  React.useEffect(() => {
    load();
  }, [load]);

  return (
    <div className="flex flex-col gap-2">
      <div>
        <Button variant="outline" size="sm" loading={loading} onClick={load}>
          {i18next.t("general:Refresh")}
        </Button>
      </div>
      {events.length === 0 ? (
        <span className="text-sm text-muted-foreground">{i18next.t("ssf:No events have been received yet")}</span>
      ) : (
        <div className="overflow-x-auto rounded-md border">
          <table className="w-full text-sm">
            <thead className="bg-muted/50 text-left">
              <tr>
                <th className="px-3 py-2 font-medium">{i18next.t("general:Created time")}</th>
                <th className="px-3 py-2 font-medium">{i18next.t("webhook:Events")}</th>
                <th className="px-3 py-2 font-medium">{i18next.t("general:User")}</th>
                <th className="px-3 py-2 font-medium">{i18next.t("ssf:Actions taken")}</th>
                <th className="px-3 py-2 font-medium">{i18next.t("payment:Result")}</th>
              </tr>
            </thead>
            <tbody>
              {events.map((event) => (
                <tr key={event.name} className="border-t align-top">
                  <td className="whitespace-nowrap px-3 py-2">{Setting.getFormattedDate(event.createdTime)}</td>
                  <td className="px-3 py-2">{(event.eventTypes ?? []).map(shortEventType).join(", ")}</td>
                  <td className="px-3 py-2">{event.user || <span className="break-all text-muted-foreground">{event.subject}</span>}</td>
                  <td className="px-3 py-2">{(event.actions ?? []).join(", ")}</td>
                  <td className="break-all px-3 py-2">{event.result}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

export default function SsfReceiverEditPage() {
  const {organizationName = "", receiverName = ""} = useParams();
  const {account} = useAccount();
  const organizations = useOrganizationOptions();
  const providers = useProviderOptions(organizationName, "OAuth");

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
    {type: "switch", name: "isEnabled", labelKey: "general:Enabled"},
    {
      type: "custom",
      name: "endpointUrl",
      labelKey: "ssf:Endpoint URL",
      when: ({mode}) => mode !== "add",
      render: ({record}) => (
        <div className="flex flex-col gap-1">
          <code className="break-all text-sm">{record.endpointUrl}</code>
          <p className="text-xs text-muted-foreground">
            {i18next.t("ssf:Give this URL to the transmitter, such as Google RISC, Microsoft Entra or Okta, as the push delivery endpoint of the stream")}
          </p>
        </div>
      ),
    },
    {type: "url", name: "issuer", labelKey: "application:Issuer", required: true},
    {type: "text", name: "audience", labelKey: "application:Audience", required: true},
    {
      type: "textarea",
      name: "jwksUri",
      labelKey: "ssf:JWKS URI",
      rows: 2,
      placeholder: i18next.t("ssf:Leave empty to discover it from the issuer, or paste a JWKS document"),
    },
    {type: "password", name: "authorizationHeader", labelKey: "ssf:Authorization header"},
    {
      type: "select",
      name: "subjectProvider",
      labelKey: "ssf:Subject provider",
      options: () => [{value: "", label: i18next.t("general:None")}, ...providers],
    },
    {
      type: "custom",
      name: "subjectProviderHelp",
      label: "",
      block: true,
      render: () => (
        <p className="text-xs text-muted-foreground">
          {i18next.t("ssf:The provider whose accounts the subjects of the transmitter are, such as Google. Subjects are matched to users by their linked accounts, then by email or phone")}
        </p>
      ),
    },
    {type: "switch", name: "revokeTokens", labelKey: "ssf:Revoke tokens"},
    {type: "switch", name: "revokeVault", labelKey: "ssf:Revoke vault grants"},
    {type: "switch", name: "signOut", labelKey: "ssf:Sign out sessions"},
    {type: "switch", name: "disableUser", labelKey: "ssf:Disable the user when the account is disabled"},
    {
      type: "custom",
      name: "status",
      labelKey: "system:Received",
      when: ({mode}) => mode !== "add",
      render: ({record}) => (
        <div className="flex flex-col gap-1 text-sm">
          <span>
            {record.receivedCount ?? 0}
            {record.lastReceivedTime ? `, ${Setting.getFormattedDate(record.lastReceivedTime)}` : ""}
          </span>
          {record.lastError ? <span className="break-all text-destructive">{record.lastError}</span> : null}
        </div>
      ),
    },
    {
      type: "custom",
      name: "events",
      labelKey: "ssf:Recent events",
      block: true,
      when: ({mode}) => mode !== "add",
      render: ({record}) => <ReceivedEvents owner={record.owner} name={record.name} />,
    },
  ];

  return (
    <SimpleEditPage
      titleKey="ssf:Edit SSF Receiver"
      backTo="/ssf-receivers"
      deps={[organizationName, receiverName]}
      fields={fields}
      fetch={() => SsfReceiverBackend.getSsfReceiver(organizationName, receiverName)}
      add={(record) => SsfReceiverBackend.addSsfReceiver(record)}
      update={(record) => SsfReceiverBackend.updateSsfReceiver(organizationName, receiverName, record)}
      editUrl={(record) => `/ssf-receivers/${record.owner}/${record.name}`}
    />
  );
}
