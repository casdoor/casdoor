// Copyright 2026 The Casdoor Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

import * as React from "react";
import i18next from "i18next";
import {Navigate, useLocation, useParams} from "react-router-dom";
import {CheckCircle2} from "lucide-react";
import {Alert, AlertDescription} from "@/components/ui/alert";
import {Button} from "@/components/ui/button";
import {AuthLayout} from "@/components/auth/AuthLayout";
import {Loading} from "@/components/common/Loading";
import {useAccount} from "@/hooks/use-account";
import * as AgentAccessBackend from "@/backend/AgentAccessBackend";
import * as Provider from "@/auth/Provider";
import * as Setting from "@/lib/setting";

// the connection the user started before going to the provider, finished when the user comes back
const PendingKey = "casdoor_vault_connect";

/**
 * An agent needs the user's account at another service, e.g. GitHub or Google, and sent the user here: the user
 * connects the account, and lets the agent use it. Casdoor keeps the tokens and gives them only to the agents the
 * user allowed, through token exchange.
 */
export default function VaultConnectPage() {
  const {owner = "", applicationName = "", providerName = ""} = useParams();
  const {account, loading} = useAccount();
  const location = useLocation();
  const [info, setInfo] = React.useState<any>(undefined);
  const [credential, setCredential] = React.useState<any>(undefined);
  const [error, setError] = React.useState("");
  const [allowing, setAllowing] = React.useState(false);

  const pendingValue = `${applicationName}/${providerName}`;

  const allow = React.useCallback(() => {
    setAllowing(true);
    return AgentAccessBackend.setMyVaultCredentialApplication(providerName, applicationName, true)
      .then((res: any) => {
        if (res.status === "ok") {
          setCredential((value: any) => ({...value, applications: [...(value?.applications ?? []), applicationName]}));
        } else {
          setError(res.msg);
        }
      })
      .finally(() => setAllowing(false));
  }, [applicationName, providerName]);

  React.useEffect(() => {
    if (!account) {
      return;
    }
    Promise.all([AgentAccessBackend.getVaultConnectInfo(applicationName, providerName), AgentAccessBackend.getMyVaultCredentials()])
      .then(([infoRes, credentialsRes]: any[]) => {
        if (infoRes.status !== "ok") {
          setError(infoRes.msg);
          setInfo(null);
          return;
        }
        setInfo(infoRes.data);
        const found = credentialsRes.status === "ok" ? (credentialsRes.data ?? []).find((item: any) => item.provider === providerName) : undefined;
        setCredential(found ?? null);
        // back from the provider: the account is connected now, so let the agent use it as the user asked
        if (found && sessionStorage.getItem(PendingKey) === pendingValue) {
          sessionStorage.removeItem(PendingKey);
          if (!(found.applications ?? []).includes(applicationName)) {
            allow();
          }
        }
      })
      .catch((err: any) => {
        setError(err.message);
        setInfo(null);
      });
  }, [account, applicationName, providerName, pendingValue, allow]);

  if (loading || account === undefined) {
    return <Loading className="min-h-screen" />;
  }
  if (account === null) {
    return <Navigate to={`/login/${owner}`} replace state={{from: location.pathname}} />;
  }

  const connect = () => {
    const provider = {...info.provider};
    if (provider.vaultScopes) {
      provider.scopes = provider.vaultScopes;
    }
    let url = Provider.getAuthUrl(info.application, provider, "link");
    // Google issues a refresh token only for offline access, and again only when the user consents again
    if (provider.type === "Google" && url.startsWith("https://")) {
      url += `${url.includes("?") ? "&" : "?"}access_type=offline&prompt=consent`;
    }
    sessionStorage.setItem(PendingKey, pendingValue);
    Setting.goToLink(url);
  };

  const renderBody = () => {
    if (info === undefined || credential === undefined) {
      return <p className="text-center text-sm text-muted-foreground">{i18next.t("general:Loading")}</p>;
    }
    if (info === null) {
      return (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      );
    }

    const appName = info.agent?.displayName || info.application.displayName || info.application.name;
    const providerTitle = info.provider.displayName || info.provider.name;
    const isAllowed = !!credential && (credential.applications ?? []).includes(applicationName);
    if (isAllowed) {
      return (
        <div className="flex flex-col items-center gap-3 py-4 text-center">
          <CheckCircle2 className="h-10 w-10 text-success" />
          <p className="text-sm">{i18next.t("agent:The agent can use your account now. You can stop it any time on your account page")}</p>
        </div>
      );
    }

    return (
      <div className="space-y-4">
        {info.application.logo ? <img src={info.application.logo} alt="" className="mx-auto h-10 object-contain" /> : null}
        <p className="text-center text-sm">
          {i18next.t("agent:{app} wants to use your {provider} account for you").replace("{app}", appName).replace("{provider}", providerTitle)}
        </p>
        <dl className="space-y-2 rounded-md border p-3 text-sm">
          <div className="flex gap-3">
            <dt className="w-24 shrink-0 text-muted-foreground">{i18next.t("general:User")}</dt>
            <dd className="break-all">{`${account.owner}/${account.name}`}</dd>
          </div>
          <div className="flex gap-3">
            <dt className="w-24 shrink-0 text-muted-foreground">{i18next.t("general:Provider")}</dt>
            <dd className="break-all">{`${providerTitle} (${info.provider.type})`}</dd>
          </div>
          {info.provider.vaultScopes || info.provider.scopes ? (
            <div className="flex gap-3">
              <dt className="w-24 shrink-0 text-muted-foreground">{i18next.t("provider:Scope")}</dt>
              <dd className="break-all">{info.provider.vaultScopes || info.provider.scopes}</dd>
            </div>
          ) : null}
        </dl>
        <p className="text-xs text-muted-foreground">
          {i18next.t("agent:Casdoor keeps the tokens of your account and gives them only to the agents you allow. The agent never sees your password")}
        </p>
        <div className="flex flex-col gap-2">
          {credential ? (
            <Button loading={allowing} onClick={() => allow()}>{i18next.t("permission:Allow")}</Button>
          ) : null}
          <Button variant={credential ? "outline" : "default"} onClick={connect}>
            {credential ? i18next.t("agent:Connect the account again") : i18next.t("agent:Connect and allow")}
          </Button>
        </div>
        {error ? (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}
      </div>
    );
  };

  return (
    <AuthLayout>
      <div className="space-y-4">
        <h2 className="text-center text-xl font-semibold tracking-tight">{i18next.t("agent:Connect an account for an agent")}</h2>
        {renderBody()}
      </div>
    </AuthLayout>
  );
}
