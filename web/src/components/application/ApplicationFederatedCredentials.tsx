import * as React from "react";
import i18next from "i18next";
import {Input} from "@/components/ui/input";
import {Switch} from "@/components/ui/switch";
import {Button} from "@/components/ui/button";
import {Textarea} from "@/components/ui/textarea";
import {Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle} from "@/components/ui/dialog";
import {SelectField} from "@/components/common/SelectField";
import {TagsInput} from "@/components/common/TagsInput";
import {EditableTable} from "@/components/crud/EditableTable";
import {FormRow} from "@/components/crud/FormRow";
import type {ApplicationTabProps} from "@/components/application/types";
import * as ApplicationBackend from "@/backend/ApplicationBackend";
import * as Setting from "@/lib/setting";

/** the identity providers of common workloads, with the subject and claims their tokens carry */
const TEMPLATES = [
  {
    name: "GitHub Actions",
    issuer: "https://token.actions.githubusercontent.com",
    subject: "repo:OWNER/REPO:ref:refs/heads/main",
    conditions: ["repository_owner=OWNER"],
  },
  {
    name: "GitLab CI/CD",
    issuer: "https://gitlab.com",
    subject: "project_path:GROUP/PROJECT:ref_type:branch:ref:main",
    conditions: [],
  },
  {
    name: "Kubernetes service account",
    issuer: "https://kubernetes.default.svc.cluster.local",
    subject: "system:serviceaccount:NAMESPACE:NAME",
    conditions: [],
  },
  {
    name: "SPIFFE / SPIRE",
    issuer: "https://SPIRE_OIDC_DISCOVERY_HOST",
    subject: "spiffe://TRUST_DOMAIN/*",
    conditions: [],
  },
  {
    name: "Google Cloud service account",
    issuer: "https://accounts.google.com",
    subject: "SERVICE_ACCOUNT_UNIQUE_ID",
    conditions: [],
  },
  {
    name: "Azure managed identity",
    issuer: "https://login.microsoftonline.com/TENANT_ID/v2.0",
    subject: "MANAGED_IDENTITY_OBJECT_ID",
    conditions: [],
  },
  {
    name: "HCP Terraform",
    issuer: "https://app.terraform.io",
    subject: "organization:ORG:project:*:workspace:WORKSPACE:run_phase:*",
    conditions: [],
  },
  {
    name: "CircleCI",
    issuer: "https://oidc.circleci.com/org/ORG_ID",
    subject: "org/ORG_ID/project/PROJECT_ID/user/*",
    conditions: [],
  },
];

function TestTokenDialog({application, open, onClose}: {application: any; open: boolean; onClose: () => void}) {
  const [token, setToken] = React.useState("");
  const [result, setResult] = React.useState<any>(null);
  const [testing, setTesting] = React.useState(false);

  const test = () => {
    setTesting(true);
    ApplicationBackend.testFederatedToken(`${application.owner}/${application.name}`, token.trim(), application.federatedCredentials ?? [])
      .then((res: any) => {
        if (res.status === "ok") {
          setResult(res.data);
        } else {
          Setting.showMessage("error", res.msg);
        }
      })
      .finally(() => setTesting(false));
  };

  const rows: Array<[string, React.ReactNode]> = result ? [
    [i18next.t("application:Issuer"), result.issuer],
    [i18next.t("provider:Subject"), result.subject],
    [i18next.t("application:Audience"), (result.audience ?? []).join(", ")],
    [i18next.t("application:Matched row"), result.row > 0 ? result.row : "-"],
    [i18next.t("general:User"), result.user || "-"],
  ] : [];

  return (
    <Dialog open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{i18next.t("application:Test a token")}</DialogTitle>
          <DialogDescription>{i18next.t("application:Test a token - Tooltip")}</DialogDescription>
        </DialogHeader>
        <Textarea
          rows={5}
          className="font-mono text-xs"
          value={token}
          placeholder="eyJhbGciOi..."
          onChange={(e) => setToken(e.target.value)}
        />
        <div>
          <Button type="button" disabled={testing || token.trim() === ""} onClick={test}>
            {i18next.t("flow:Test")}
          </Button>
        </div>
        {result ? (
          <div className="space-y-3 text-sm">
            <div className={result.error ? "text-destructive" : "text-green-600"}>
              {result.error || i18next.t("application:The token is trusted")}
            </div>
            {result.note ? <div className="text-muted-foreground">{result.note}</div> : null}
            <div className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
              {rows.map(([label, value]) => (
                <React.Fragment key={label}>
                  <div className="text-muted-foreground">{label}</div>
                  <div className="break-all">{value || "-"}</div>
                </React.Fragment>
              ))}
            </div>
            {result.claims ? (
              <pre className="max-h-64 overflow-auto rounded bg-muted p-2 text-xs">{JSON.stringify(result.claims, null, 2)}</pre>
            ) : null}
          </div>
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

/**
 * The external identity providers whose tokens workloads (CI jobs, Kubernetes pods, cloud
 * services) exchange for tokens of this application, without a client secret.
 */
export function FederatedCredentialsField({application, updateField}: ApplicationTabProps) {
  const [testOpen, setTestOpen] = React.useState(false);
  const rows = application.federatedCredentials ?? [];

  const addTemplate = (name: string) => {
    const template = TEMPLATES.find((t) => t.name === name);
    if (template) {
      updateField("federatedCredentials", [...rows, {
        issuer: template.issuer,
        jwksUri: "",
        subject: template.subject,
        audience: "",
        user: "",
        autoSignup: false,
        conditions: template.conditions,
      }]);
    }
  };

  return (
    <FormRow labelKey="application:Federated credentials" block>
      <div className="space-y-2">
        <div className="flex flex-wrap items-center gap-2">
          <SelectField
            className="w-72"
            value=""
            allowUnknownValue={false}
            placeholder={i18next.t("application:Add from template")}
            options={TEMPLATES.map((t) => ({id: t.name, name: t.name}))}
            onChange={addTemplate}
          />
          <Button type="button" variant="outline" disabled={rows.length === 0} onClick={() => setTestOpen(true)}>
            {i18next.t("application:Test a token")}
          </Button>
        </div>
        <EditableTable
          rows={rows}
          onChange={(next) => updateField("federatedCredentials", next)}
          newRow={() => ({issuer: "", jwksUri: "", subject: "", audience: "", user: "", autoSignup: false, conditions: []})}
          columns={[
            {
              key: "issuer",
              title: i18next.t("application:Issuer"),
              width: "18%",
              render: (row: any, _i, patch) => (
                <Input
                  value={row.issuer ?? ""}
                  placeholder="https://token.actions.githubusercontent.com"
                  onChange={(e) => patch({issuer: e.target.value})}
                />
              ),
            },
            {
              key: "jwksUri",
              title: i18next.t("application:JWKS URL"),
              width: "15%",
              render: (row: any, _i, patch) => (
                <Input
                  value={row.jwksUri ?? ""}
                  placeholder={i18next.t("application:Discovered from the issuer if empty")}
                  onChange={(e) => patch({jwksUri: e.target.value})}
                />
              ),
            },
            {
              key: "subject",
              title: i18next.t("provider:Subject"),
              width: "18%",
              render: (row: any, _i, patch) => (
                <Input
                  value={row.subject ?? ""}
                  placeholder="repo:my-org/my-repo:*"
                  aria-invalid={!(row.subject ?? "").trim()}
                  onChange={(e) => patch({subject: e.target.value})}
                />
              ),
            },
            {
              key: "conditions",
              title: i18next.t("application:Conditions"),
              width: "18%",
              render: (row: any, _i, patch) => (
                <TagsInput
                  value={row.conditions ?? []}
                  placeholder="claim=pattern"
                  onChange={(value) => patch({conditions: value})}
                />
              ),
            },
            {
              key: "audience",
              title: i18next.t("application:Audience"),
              width: "11%",
              render: (row: any, _i, patch) => (
                <Input value={row.audience ?? ""} onChange={(e) => patch({audience: e.target.value})} />
              ),
            },
            {
              key: "user",
              title: i18next.t("general:User"),
              render: (row: any, _i, patch) => (
                <Input
                  value={row.user ?? ""}
                  placeholder={i18next.t("application:The application itself if empty")}
                  onChange={(e) => patch({user: e.target.value})}
                />
              ),
            },
            {
              key: "autoSignup",
              title: i18next.t("application:Enable signup"),
              width: 100,
              render: (row: any, _i, patch) => (
                <Switch
                  checked={!!row.autoSignup}
                  disabled={!(row.user ?? "").trim()}
                  onCheckedChange={(checked) => patch({autoSignup: checked})}
                />
              ),
            },
          ]}
        />
      </div>
      <TestTokenDialog application={application} open={testOpen} onClose={() => setTestOpen(false)} />
    </FormRow>
  );
}
