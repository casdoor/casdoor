import * as React from "react";
import i18next from "i18next";
import {useNavigate, useParams} from "react-router-dom";
import {UnauthorizedPage} from "@/components/common/UnauthorizedPage";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Switch} from "@/components/ui/switch";
import {Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from "@/components/ui/table";
import {Loading} from "@/components/common/Loading";
import {SearchableSelect} from "@/components/common/SearchableSelect";
import {SelectField} from "@/components/common/SelectField";
import {TagsInput} from "@/components/common/TagsInput";
import {EditPageShell} from "@/components/crud/EditPageShell";
import {FormRow} from "@/components/crud/FormRow";
import {useAccount} from "@/hooks/use-account";
import {useApplicationOptions, useOrganizationOptions, useProviderList} from "@/hooks/use-options";
import {useEditRecord} from "@/hooks/use-edit-record";
import * as ServerBackend from "@/backend/ServerBackend";
import {submitEdit} from "@/lib/crud";
import * as Setting from "@/lib/setting";
import {EditionNotice} from "@/components/common/EditionNotice";
import {McpRecordTable} from "@/ee/components/server/McpRecordTable";

/** Accepts the definition the MCP server now gives for a held tool, so the gateway lists and calls it again */
function acceptToolChange(tool: any) {
  const definition = tool.changedDefinition ?? {};
  return {
    ...tool,
    title: undefined,
    icons: undefined,
    annotations: undefined,
    outputSchema: undefined,
    ...definition,
    definitionHash: tool.changedHash,
    changedDefinition: undefined,
    changedHash: "",
    changedTime: "",
    warnings: tool.changedWarnings ?? [],
    changedWarnings: undefined,
  };
}

function ToolWarnings({warnings}: {warnings?: string[]}) {
  if (!warnings || warnings.length === 0) {
    return null;
  }
  return (
    <ul className="list-disc pl-4 text-xs text-destructive">
      {warnings.map((warning) => (
        <li key={warning}>{warning}</li>
      ))}
    </ul>
  );
}

function ToolReview({tool, onAccept}: {tool: any; onAccept: () => void}) {
  if (!tool.changedHash) {
    return <ToolWarnings warnings={tool.warnings} />;
  }
  const definition = tool.changedDefinition ?? {};
  return (
    <div className="space-y-1.5 text-xs">
      <div className="font-medium text-destructive">
        {i18next.t("server:The MCP server changed this tool, it is held until the change is accepted")}
        {tool.changedTime ? ` (${Setting.getFormattedDate(tool.changedTime)})` : ""}
      </div>
      <div>
        <span className="text-muted-foreground">{i18next.t("server:New description")}: </span>
        <span className="break-words">{definition.description}</span>
      </div>
      <details>
        <summary className="cursor-pointer text-muted-foreground">{i18next.t("server:New input schema")}</summary>
        <pre className="mt-1 max-h-48 overflow-auto rounded bg-muted p-2">{JSON.stringify(definition.inputSchema ?? {}, null, 2)}</pre>
      </details>
      <ToolWarnings warnings={tool.changedWarnings} />
      <Button size="sm" variant="outline" onClick={onAccept}>
        {i18next.t("server:Accept change")}
      </Button>
    </div>
  );
}

/** The tools the MCP server exposes, with their editable flags */
function ToolTable({tools, onChange}: {tools: any[]; onChange: (tools: any[]) => void}) {
  const rows = tools ?? [];
  const setTool = (index: number, patch: any) => {
    const next = [...rows];
    next[index] = {...next[index], ...patch};
    onChange(next);
  };
  const flags = [
    {key: "isAllowed", title: i18next.t("general:Is allowed"), width: "w-[110px]"},
    {key: "requireApproval", title: i18next.t("server:Needs approval"), width: "w-[120px]"},
    {key: "readsUntrustedContent", title: i18next.t("server:Reads untrusted content"), width: "w-[140px]"},
    {key: "isHighRisk", title: i18next.t("server:High risk"), width: "w-[100px]"},
  ];

  return (
    <div className="overflow-x-auto rounded-lg border">
      <Table>
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            <TableHead className="w-[220px]">{i18next.t("general:Name")}</TableHead>
            <TableHead>{i18next.t("general:Description")}</TableHead>
            {flags.map((flag) => (
              <TableHead key={flag.key} className={flag.width}>{flag.title}</TableHead>
            ))}
            <TableHead className="w-[200px]">{i18next.t("general:Scopes")}</TableHead>
            <TableHead className="w-[280px]">{i18next.t("server:Review")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.length === 0 ? (
            <TableRow className="hover:bg-transparent">
              <TableCell colSpan={flags.length + 4} className="h-20 text-center text-muted-foreground">
                {i18next.t("general:No data")}
              </TableCell>
            </TableRow>
          ) : (
            rows.map((tool, index) => (
              <TableRow key={tool.name || `tool-${index}`} className="align-top">
                <TableCell>{tool.name}</TableCell>
                <TableCell className="text-muted-foreground">{tool.description}</TableCell>
                {flags.map((flag) => (
                  <TableCell key={flag.key}>
                    <Switch checked={!!tool[flag.key]} onCheckedChange={(checked) => setTool(index, {[flag.key]: checked})} />
                  </TableCell>
                ))}
                <TableCell>
                  <TagsInput value={tool.scopes ?? []} onChange={(scopes) => setTool(index, {scopes})} />
                </TableCell>
                <TableCell>
                  <ToolReview
                    tool={tool}
                    onAccept={() => {
                      const next = [...rows];
                      next[index] = acceptToolChange(tool);
                      onChange(next);
                    }}
                  />
                </TableCell>
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
    </div>
  );
}

export default function ServerEditPage() {
  const {organizationName = "", serverName = ""} = useParams();
  const {account} = useAccount();
  const navigate = useNavigate();
  const organizations = useOrganizationOptions();

  const [owner, setOwner] = React.useState(organizationName);
  const [name, setName] = React.useState(serverName);
  const [saving, setSaving] = React.useState(false);

  const {record: server, updateField, setRecord, loading, denied, mode, setMode, reload} = useEditRecord<any>({
    fetch: () => ServerBackend.getServer(organizationName, serverName),
    deps: [organizationName, serverName],
  });

  const applications = useApplicationOptions(server?.owner ?? owner);
  const providers = useProviderList(server?.owner ?? owner);
  const vaultProviders = React.useMemo(
    () => [
      {value: "", label: i18next.t("general:None")},
      ...providers.filter((provider: any) => provider.enableVault).map((provider: any) => ({value: provider.name, label: provider.displayName || provider.name})),
    ],
    [providers],
  );

  const updateServerField = (key: string, value: any) => {
    if (key === "owner") {
      // the applications belong to the organization, so the old choice no longer applies
      setRecord((prev: any) => (prev === null ? prev : {...prev, owner: value, application: ""}));
      return;
    }
    updateField(key, value);
  };

  const save = async(exitAfterSave: boolean) => {
    if (server === null) {
      return;
    }
    setSaving(true);
    await submitEdit({
      mode,
      record: Setting.deepCopy(server),
      add: (record) => ServerBackend.addServer(record),
      update: (record) => ServerBackend.updateServer(owner, name, record),
      onSaved: () => {
        setOwner(server.owner);
        setName(server.name);
        setMode("edit");
        if (exitAfterSave) {
          navigate("/servers");
          return;
        }
        const next = `/servers/${server.owner}/${server.name}`;
        if (next !== Setting.getRoutePath()) {
          navigate(next, {replace: true});
        } else {
          reload();
        }
      },
    });
    setSaving(false);
  };

  const syncMcpTool = (isCleared: boolean) => {
    if (server === null) {
      return;
    }
    ServerBackend.syncMcpTool(owner, name, Setting.deepCopy(server), isCleared)
      .then((res: any) => {
        if (res.status === "ok") {
          Setting.showMessage("success", i18next.t("general:Successfully modified"));
          reload();
        } else {
          Setting.showMessage("error", `${i18next.t("general:Failed to update")}: ${res.msg}`);
        }
      })
      .catch((error: any) => {
        Setting.showMessage("error", `${i18next.t("general:Failed to connect to server")}: ${error}`);
      });
  };

  const getMcpAccessToken = () => {
    if (server === null) {
      return;
    }
    ServerBackend.getMcpAccessToken(server.owner, server.application).then((res: any) => {
      if (res.status === "ok") {
        updateField("token", res.data);
        Setting.showMessage("success", i18next.t("general:Successfully got"));
      } else {
        Setting.showMessage("error", `${i18next.t("general:Failed to get")}: ${res.msg}`);
      }
    });
  };

  if (denied) {
    return <UnauthorizedPage />;
  }

  if (loading || server === null) {
    return <Loading />;
  }

  return (
    <EditPageShell
      grid
      title={mode === "add" ? i18next.t("server:New MCP Server") : i18next.t("server:Edit MCP Server")}
      mode={mode}
      backTo="/servers"
      saving={saving}
      onSave={save}
    >
      <FormRow labelKey="general:Organization">
        <SearchableSelect
          disabled={!Setting.isAdminUser(account)}
          value={server.owner ?? ""}
          onChange={(value) => updateServerField("owner", value)}
          options={organizations}
        />
      </FormRow>
      <FormRow labelKey="general:Name">
        <Input value={server.name ?? ""} onChange={(e) => updateServerField("name", e.target.value)} />
      </FormRow>
      <FormRow labelKey="general:Display name">
        <Input value={server.displayName ?? ""} onChange={(e) => updateServerField("displayName", e.target.value)} />
      </FormRow>
      <FormRow labelKey="general:Description">
        <Input value={server.description ?? ""} onChange={(e) => updateServerField("description", e.target.value)} />
      </FormRow>
      <FormRow labelKey="general:URL">
        <Input value={server.url ?? ""} onChange={(e) => updateServerField("url", e.target.value)} />
      </FormRow>
      <FormRow labelKey="token:Access token">
        <div className="flex items-center gap-2">
          <Input
            type="password"
            placeholder="***"
            value={server.token ?? ""}
            onChange={(e) => updateServerField("token", e.target.value)}
          />
          <Button variant="outline" disabled={!server.application} onClick={getMcpAccessToken}>
            {i18next.t("token:Get access token")}
          </Button>
        </div>
      </FormRow>
      <FormRow labelKey="server:Token header">
        <Input
          placeholder="Authorization: Bearer"
          value={server.tokenHeader ?? ""}
          onChange={(e) => updateServerField("tokenHeader", e.target.value)}
        />
      </FormRow>
      <FormRow block labelKey="general:Application">
        <SearchableSelect
          value={server.application ?? ""}
          onChange={(value) => updateServerField("application", value)}
          options={applications}
        />
      </FormRow>
      <FormRow labelKey="server:Identity header">
        <Input
          placeholder="X-Casdoor-Identity"
          value={server.identityHeader ?? ""}
          onChange={(e) => updateServerField("identityHeader", e.target.value)}
        />
        <p className="mt-1.5 text-xs text-muted-foreground">
          {i18next.t("server:The gateway signs a 5-minute JWT with the certificate of the application, with the user, their groups and roles, the agent acting for them and the trace ID, and sends it to the MCP server in this header. The MCP server verifies it with the JWKS of Casdoor and can pass it on to the business systems. Leave it empty to send no identity")}
        </p>
      </FormRow>
      <FormRow labelKey="server:Vault provider">
        <SearchableSelect
          value={server.vaultProvider ?? ""}
          onChange={(value) => updateServerField("vaultProvider", value)}
          options={vaultProviders}
        />
        <p className="mt-1.5 text-xs text-muted-foreground">
          {i18next.t("server:The gateway takes the token of the calling user at this provider from the token vault, such as their GitHub token, and sends it to the MCP server, so the MCP server acts as the user there. The provider must be one of the vault providers of the application of the caller, and a user who has not connected it gets a link to connect")}
        </p>
      </FormRow>
      <FormRow labelKey="server:Vault header">
        <Input
          placeholder="Authorization"
          disabled={!server.vaultProvider}
          value={server.vaultHeader ?? ""}
          onChange={(e) => updateServerField("vaultHeader", e.target.value)}
        />
      </FormRow>
      <FormRow labelKey="server:Pin tool definitions">
        <Switch
          checked={!!server.pinToolDefinitions}
          onCheckedChange={(checked) => updateServerField("pinToolDefinitions", checked)}
        />
        <p className="mt-1.5 text-xs text-muted-foreground">
          {i18next.t("server:When the MCP server changes the name, description or input schema of a tool after it was accepted, the gateway hides and blocks the tool until an administrator accepts the change, and new tools wait until they are allowed. Descriptions with hidden instructions or invisible characters are flagged")}
        </p>
      </FormRow>
      <FormRow labelKey="server:Tool permissions">
        <Switch
          checked={!!server.enableToolPermissions}
          onCheckedChange={(checked) => updateServerField("enableToolPermissions", checked)}
        />
        <p className="mt-1.5 text-xs text-muted-foreground">
          {i18next.t("server:Every tool call needs an \"MCP tool\" permission of the user, and of the agent when an agent calls, so the agent can do at most what both are allowed. Add the permissions on the Permissions page")}
        </p>
      </FormRow>
      <FormRow labelKey="server:Untrusted content policy">
        <SelectField
          className="w-72"
          value={server.untrustedContentPolicy || "Allow"}
          onChange={(value) => updateServerField("untrustedContentPolicy", value === "Allow" ? "" : value)}
          options={[
            {id: "Allow", name: i18next.t("permission:Allow")},
            {id: "Block", name: i18next.t("rule:Block")},
            {id: "Approve", name: i18next.t("server:Ask the user to approve")},
          ]}
        />
      </FormRow>
      <FormRow labelKey="general:Tool" block>
        <div className="space-y-2">
          {mode !== "add" ? (
            <div className="flex flex-wrap gap-2">
              <Button onClick={() => syncMcpTool(false)}>{i18next.t("general:Sync")}</Button>
              <Button variant="outline" onClick={() => syncMcpTool(true)}>{i18next.t("general:Clear")}</Button>
            </div>
          ) : null}
          <ToolTable tools={server.tools ?? []} onChange={(tools) => updateServerField("tools", tools)} />
        </div>
      </FormRow>
      <FormRow labelKey="provider:Base URL">
        <Input readOnly value={`${Setting.getOriginUrl()}/api/server/${server.owner}/${server.name}`} />
        <EditionNotice />
        <p className="mt-1.5 text-xs text-muted-foreground">
          {i18next.t("server:Agent platforms that only send fixed headers, such as Alibaba Cloud Bailian, Baidu Qianfan and Coze, can use a key of the Keys page: Authorization: Bearer <access key>:<access secret>")}
        </p>
        <p className="mt-1.5 text-xs text-muted-foreground">
          {i18next.t("server:Each call has a trace ID. The gateway takes it from the traceparent or X-Casdoor-Trace-Id header of the agent, or makes one, passes traceparent and X-Casdoor-Trace-Id to the MCP server and returns X-Casdoor-Trace-Id in the response")}
        </p>
      </FormRow>
      {mode !== "add" ? (
        <FormRow labelKey="entry:Tool calls" block>
          <McpRecordTable owner={server.owner} server={server.name} />
        </FormRow>
      ) : null}
    </EditPageShell>
  );
}
