
import * as React from "react";
import i18next from "i18next";
import {Input} from "@/components/ui/input";
import {Switch} from "@/components/ui/switch";
import {MultiSelect} from "@/components/common/MultiSelect";
import {SelectField} from "@/components/common/SelectField";
import {TagsInput} from "@/components/common/TagsInput";
import {EditableTable} from "@/components/crud/EditableTable";
import {FormRow} from "@/components/crud/FormRow";
import type {ApplicationTabProps} from "@/components/application/types";
import {enumSelectOptions, type EnumMap} from "@/lib/enum-labels";
import {useProviderList} from "@/hooks/use-options";
import * as Setting from "@/lib/setting";
import {EditionNotice} from "@/components/common/EditionNotice";
import {Button} from "@/components/ui/button";
import {ConfirmButton} from "@/components/common/ConfirmButton";

/** 20 random bytes in hex, the format util.GenerateClientSecret gives new applications */
function generateClientSecret(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(20));
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

/** how long the replaced secret keeps working after a rotation */
const GRACE_PERIODS = [
  {hours: 0, labelKey: "application:Stop working when saved"},
  {hours: 1, labelKey: "application:Keep working for 1 hour"},
  {hours: 24, labelKey: "application:Keep working for 1 day"},
  {hours: 24 * 7, labelKey: "application:Keep working for 7 days"},
  {hours: 24 * 30, labelKey: "application:Keep working for 30 days"},
];

/**
 * The client secret with copy and regenerate. Regenerating can keep the old secret valid for a
 * while, so the clients can be moved to the new one before the old one stops working.
 */
function ClientSecretField({application, updateField}: ApplicationTabProps) {
  const [graceHours, setGraceHours] = React.useState(24);
  const previousExpireTime = application.previousClientSecretExpireTime
    ? new Date(application.previousClientSecretExpireTime)
    : null;
  const previousActive = !!application.previousClientSecret && !!previousExpireTime &&
    previousExpireTime.getTime() > Date.now();

  return (
    <>
      <FormRow labelKey="provider:Client secret">
        <div className="flex gap-2">
          <Input
            value={application.clientSecret ?? ""}
            onChange={(e) => updateField("clientSecret", e.target.value)}
          />
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              void navigator.clipboard.writeText(application.clientSecret ?? "");
              Setting.showMessage("success", i18next.t("general:Copied to clipboard successfully"));
            }}
          >
            {i18next.t("general:Copy")}
          </Button>
          <ConfirmButton
            type="button"
            variant="outline"
            destructive={false}
            title={i18next.t("application:Regenerate the client secret") + "?"}
            description={
              <span className="flex flex-col gap-3">
                <span>{i18next.t("application:A new secret is generated, it takes effect when you save the application. The current secret can keep working for a while, so that the clients can be moved to the new one first.")}</span>
                <SelectField
                  value={graceHours}
                  onChange={(v) => setGraceHours(Number(v))}
                  options={GRACE_PERIODS.map(({hours, labelKey}) => ({id: hours, name: i18next.t(labelKey)}))}
                  allowUnknownValue={false}
                />
              </span>
            }
            onConfirm={() => {
              const current = application.clientSecret ?? "";
              const keep = graceHours > 0 && current !== "" && current !== "***";
              updateField("previousClientSecret", keep ? current : "");
              updateField("previousClientSecretExpireTime",
                keep ? new Date(Date.now() + graceHours * 3600 * 1000).toISOString() : "");
              updateField("clientSecret", generateClientSecret());
            }}
          >
            {i18next.t("application:Regenerate")}
          </ConfirmButton>
        </div>
      </FormRow>
      {previousActive ? (
        <FormRow labelKey="application:Previous client secret">
          <div className="flex items-center gap-2">
            <span className="text-sm text-muted-foreground">
              {i18next.t("application:Still accepted until {time}").replace("{time}", previousExpireTime!.toLocaleString())}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                updateField("previousClientSecret", "");
                updateField("previousClientSecretExpireTime", "");
              }}
            >
              {i18next.t("application:Stop accepting it")}
            </Button>
          </div>
        </FormRow>
      ) : null}
    </>
  );
}

/** the values the token endpoint matches on, so the RFC URNs are stored as such */
const GRANT_TYPES = [
  {value: "authorization_code", label: "Authorization Code"},
  {value: "password", label: "Password"},
  {value: "client_credentials", label: "Client Credentials"},
  {value: "token", label: "Token"},
  {value: "id_token", label: "ID Token"},
  {value: "refresh_token", label: "Refresh Token"},
  {value: "urn:ietf:params:oauth:grant-type:device_code", label: "Device Code"},
  {value: "urn:ietf:params:oauth:grant-type:jwt-bearer", label: "JWT Bearer"},
  {value: "urn:ietf:params:oauth:grant-type:token-exchange", label: "Token Exchange"},
  {value: "urn:openid:params:grant-type:ciba", label: "CIBA"},
  {value: "urn:casdoor:params:oauth:grant-type:verification-code", label: "Verification Code"},
  {value: "urn:casdoor:params:oauth:grant-type:mobile-one-click", label: "Mobile One-Click"},
];
const TOKEN_FORMATS = ["JWT", "JWT-Empty", "JWT-Custom", "JWT-Standard"];
const TOKEN_SIGNING_METHODS = ["RS256", "RS512", "ES256", "ES512", "ES384", "HS256", "HS384", "HS512", "SM2"];
const TOKEN_GROUP_FORMATS = [
  {id: "ID", name: "ID (org/group)"},
  {id: "Path", name: "Path (org/parent/group)"},
  {id: "Name", name: "Name (group)"},
];
/** the backend only tells "String" (first value) from everything else (the whole list) */
const TOKEN_ATTRIBUTE_TYPES: EnumMap = {
  "Array": {i18nKey: "application:Array"},
  "String": {i18nKey: "application:String"},
};
const TOKEN_ATTRIBUTE_CATEGORIES: EnumMap = {
  "Static Value": {i18nKey: "application:Static Value"},
  "Existing Field": {i18nKey: "application:Existing Field"},
};

/** the user fields an "Existing Field" token attribute may copy */
const TOKEN_ATTRIBUTE_USER_FIELDS = [
  "Owner", "Name", "Id", "DisplayName", "Avatar", "Email", "Phone",
  "Tag", "Roles", "Permissions", "permissionNames", "Groups",
];

/** picking one of these fills in its display name and description, as antd's CustomScopeTable */
const DEFAULT_CUSTOM_SCOPES = [
  {scope: "openid", displayName: "OpenID", description: "Authenticate the user and obtain an ID token"},
  {scope: "profile", displayName: "Profile", description: "Read all user profile data"},
  {scope: "email", displayName: "Email", description: "Access user email addresses (read-only)"},
  {scope: "address", displayName: "Address", description: "Access the user's address information"},
  {scope: "phone", displayName: "Phone", description: "Access the user's phone number information"},
  {scope: "offline_access", displayName: "Offline Access", description: "Obtain refresh tokens for offline access"},
];

/** The "OIDC/OAuth" tab: the client credentials, the token format, and what goes into a token. */
export function ApplicationOidcOauthTab({application, updateField}: ApplicationTabProps) {
  // an empty token format means "whatever the organization defaults to", which is
  // what the tokens will actually carry, so that is what the page shows
  const tokenFormat = application.tokenFormat || application.organizationObj?.defaultTokenFormat || "JWT";

  return (
    <>
      {/* both are editable so that an admin can rotate the pair, as in the antd page */}
      <FormRow labelKey="provider:Client ID">
        <Input value={application.clientId ?? ""} onChange={(e) => updateField("clientId", e.target.value)} />
      </FormRow>
      <ClientSecretField application={application} updateField={updateField} />
      <FormRow block labelKey="application:Redirect URLs">
        <TagsInput value={application.redirectUris ?? []} onChange={(v) => updateField("redirectUris", v)} />
      </FormRow>
      <FormRow block labelKey="application:Forced redirect origin">
        <Input
          value={application.forcedRedirectOrigin ?? ""}
          onChange={(e) => updateField("forcedRedirectOrigin", e.target.value)}
        />
      </FormRow>
      <FormRow block labelKey="application:Backchannel logout URL">
        <Input
          value={application.backchannelLogoutUri ?? ""}
          onChange={(e) => updateField("backchannelLogoutUri", e.target.value)}
        />
      </FormRow>
      <FormRow block labelKey="application:Grant types">
        <MultiSelect
          value={application.grantTypes ?? []}
          onChange={(v) => updateField("grantTypes", v)}
          options={GRANT_TYPES}
        />
        {(application.grantTypes ?? []).includes("urn:casdoor:params:oauth:grant-type:mobile-one-click") ? <EditionNotice /> : null}
      </FormRow>
      {/* scopes are ScopeItem objects (name / displayName / description), the
          same three columns antd's ScopeTable edits */}
      <FormRow labelKey="general:Scopes" block>
        <EditableTable
          rows={application.scopes ?? []}
          onChange={(rows) => updateField("scopes", rows)}
          newRow={() => ({name: "", displayName: "", description: ""})}
          columns={[
            {
              key: "name",
              title: i18next.t("general:Name"),
              width: "25%",
              render: (row: any, index, update) => (
                <Input
                  value={row.name ?? ""}
                  placeholder="e.g., files:read"
                  onChange={(e) => update({name: e.target.value})}
                />
              ),
            },
            {
              key: "displayName",
              title: i18next.t("general:Display name"),
              width: "25%",
              render: (row: any, index, update) => (
                <Input
                  value={row.displayName ?? ""}
                  placeholder="e.g., Read Files"
                  onChange={(e) => update({displayName: e.target.value})}
                />
              ),
            },
            {
              key: "description",
              title: i18next.t("general:Description"),
              width: "40%",
              render: (row: any, index, update) => (
                <Input
                  value={row.description ?? ""}
                  placeholder="e.g., Allow reading your files and documents"
                  onChange={(e) => update({description: e.target.value})}
                />
              ),
            },
          ]}
        />
      </FormRow>
      <FormRow labelKey="application:Federated credentials" block>
        <EditableTable
          rows={application.federatedCredentials ?? []}
          onChange={(rows) => updateField("federatedCredentials", rows)}
          newRow={() => ({issuer: "", jwksUri: "", subject: "", audience: "", user: "", autoSignup: false})}
          columns={[
            {
              key: "issuer",
              title: i18next.t("application:Issuer"),
              width: "24%",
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
              width: "22%",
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
              width: "22%",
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
              key: "audience",
              title: i18next.t("application:Audience"),
              width: "16%",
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
      </FormRow>
      <FormRow labelKey="general:Custom scopes" block>
        <EditableTable
          rows={application.customScopes ?? []}
          onChange={(rows) => updateField("customScopes", rows)}
          newRow={() => ({scope: "", displayName: "", description: ""})}
          columns={[
            {
              key: "scope",
              title: i18next.t("general:Name"),
              width: 200,
              render: (row: any, index, patch) => {
                const used = new Set((application.customScopes ?? [])
                  .filter((_: any, i: number) => i !== index)
                  .map((item: any) => (item?.scope ?? "").trim().toLowerCase()));
                const available = DEFAULT_CUSTOM_SCOPES.filter((item) => !used.has(item.scope));
                return (
                  <>
                    <Input
                      value={row.scope ?? ""}
                      list={`custom-scope-options-${index}`}
                      placeholder="Select or input scope"
                      aria-invalid={!(row.scope ?? "").trim()}
                      onChange={(e) => {
                        const picked = available.find((item) => item.scope === e.target.value);
                        patch(picked ?? {scope: e.target.value});
                      }}
                    />
                    <datalist id={`custom-scope-options-${index}`}>
                      {available.map((item) => <option key={item.scope} value={item.scope} />)}
                    </datalist>
                  </>
                );
              },
            },
            {
              key: "displayName",
              title: i18next.t("general:Display name"),
              width: 200,
              render: (row: any, _i, patch) => (
                <Input value={row.displayName ?? ""} onChange={(e) => patch({displayName: e.target.value})} />
              ),
            },
            {
              key: "description",
              title: i18next.t("general:Description"),
              render: (row: any, _i, patch) => (
                <Input value={row.description ?? ""} onChange={(e) => patch({description: e.target.value})} />
              ),
            },
          ]}
        />
      </FormRow>
      <FormRow block labelKey="application:Token format">
        <SelectField
          value={tokenFormat}
          onChange={(v) => updateField("tokenFormat", v)}
          options={TOKEN_FORMATS.map((item) => ({id: item, name: item}))}
        />
      </FormRow>
      <FormRow block labelKey="application:Token signing method">
        <SelectField
          value={application.tokenSigningMethod || "RS256"}
          onChange={(v) => updateField("tokenSigningMethod", v)}
          options={TOKEN_SIGNING_METHODS.map((item) => ({id: item, name: item}))}
        />
        {application.tokenSigningMethod === "SM2" ? <EditionNotice edition="Enterprise" /> : null}
      </FormRow>
      <FormRow block labelKey="application:Token group format">
        <SelectField
          value={application.tokenGroupFormat || "ID"}
          onChange={(v) => updateField("tokenGroupFormat", v)}
          options={TOKEN_GROUP_FORMATS}
        />
      </FormRow>
      <FormRow block labelKey="application:Token fields">
        <MultiSelect
          value={application.tokenFields ?? []}
          onChange={(v) => updateField("tokenFields", v)}
          creatable
          disabled={tokenFormat !== "JWT-Custom"}
          // the claims are read off the user by Go field name, plus these two extras
          options={["signinMethod", "provider", ...Setting.getUserCommonFields(), "permissionNames"]
            .map((item: string) => ({value: item, label: item}))}
        />
      </FormRow>
      {tokenFormat === "JWT-Custom" ? (
        <FormRow labelKey="general:Token attributes" block>
          <EditableTable
            rows={application.tokenAttributes ?? []}
            onChange={(rows) => updateField("tokenAttributes", rows)}
            newRow={() => ({name: "", category: "Static Value", value: "", type: "Array"})}
            columns={[
              {
                key: "name",
                title: i18next.t("general:Name"),
                width: 180,
                render: (row: any, _i, patch) => (
                  <Input value={row.name ?? ""} onChange={(e) => patch({name: e.target.value})} />
                ),
              },
              {
                key: "category",
                title: i18next.t("general:Category"),
                width: 160,
                render: (row: any, _i, patch) => (
                  <SelectField
                    value={row.category || "Static Value"}
                    onChange={(v) => patch({category: v, value: ""})}
                    options={enumSelectOptions(TOKEN_ATTRIBUTE_CATEGORIES)}
                  />
                ),
              },
              {
                key: "value",
                title: i18next.t("webhook:Value"),
                // an "Existing Field" attribute copies one of the user's own
                // fields, so the value is picked rather than typed
                render: (row: any, _i, patch) =>
                  row.category === "Existing Field" ? (
                    <SelectField
                      value={row.value ?? ""}
                      onChange={(v) => patch({value: v})}
                      options={TOKEN_ATTRIBUTE_USER_FIELDS.map((field) => ({id: field, name: field}))}
                    />
                  ) : (
                    <Input value={row.value ?? ""} onChange={(e) => patch({value: e.target.value})} />
                  ),
              },
              {
                key: "type",
                title: i18next.t("general:Type"),
                width: 140,
                render: (row: any, _i, patch) => (
                  <SelectField
                    value={row.type || "Array"}
                    onChange={(v) => patch({type: v})}
                    options={enumSelectOptions(TOKEN_ATTRIBUTE_TYPES)}
                  />
                ),
              },
            ]}
          />
        </FormRow>
      ) : null}
      <FormRow labelKey="application:Token expire">
        <Input
          type="number"
          step="any"
          value={application.expireInHours ?? 168}
          onChange={(e) => updateField("expireInHours", Setting.myParseFloat(e.target.value))}
        />
      </FormRow>
      <FormRow labelKey="application:Refresh token expire">
        <Input
          type="number"
          step="any"
          value={application.refreshExpireInHours ?? 168}
          onChange={(e) => updateField("refreshExpireInHours", Setting.myParseFloat(e.target.value))}
        />
      </FormRow>
      <FormRow labelKey="application:Disable refresh token rotation">
        <Switch
          checked={!!application.disableRefreshRotation}
          onCheckedChange={(v) => updateField("disableRefreshRotation", v)}
        />
      </FormRow>
      <FormRow labelKey="application:Require PAR">
        <Switch
          checked={!!application.requirePushedAuthorizationRequests}
          onCheckedChange={(v) => updateField("requirePushedAuthorizationRequests", v)}
        />
      </FormRow>
      <AgentAccessFields application={application} updateField={updateField} />
    </>
  );
}

/** what the application may do as an agent: use the accounts that users connected, and ask users to approve actions */
function AgentAccessFields({application, updateField}: ApplicationTabProps) {
  const providers = useProviderList(application.organization);
  const vaultProviderOptions = React.useMemo(
    () => providers.filter((item: any) => item.enableVault).map((item: any) => ({value: item.name, label: item.displayName || item.name})),
    [providers],
  );
  return (
    <>
      <FormRow block labelKey="application:Connected account providers">
        <MultiSelect
          value={application.vaultProviders ?? []}
          onChange={(v) => updateField("vaultProviders", v)}
          options={vaultProviderOptions}
        />
      </FormRow>
      <FormRow block labelKey="application:Authorization details types">
        <TagsInput value={application.authorizationDetailsTypes ?? []} onChange={(v) => updateField("authorizationDetailsTypes", v)} />
      </FormRow>
    </>
  );
}
