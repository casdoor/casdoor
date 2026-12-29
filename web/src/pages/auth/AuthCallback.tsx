import * as React from "react";
import i18next from "i18next";
import {useLocation, useNavigate} from "react-router-dom";
import {AlertCircle} from "lucide-react";
import {Alert, AlertDescription} from "@/components/ui/alert";
import {Button} from "@/components/ui/button";
import {Loading} from "@/components/common/Loading";
import {AuthLayout} from "@/components/auth/AuthLayout";
import {MfaVerify, NextMfa} from "@/components/auth/MfaVerify";
import {RedirectForm} from "@/components/auth/RedirectForm";
import * as Provider from "@/auth/Provider";
import * as Util from "@/auth/Util";
import * as ApplicationBackend from "@/backend/ApplicationBackend";
import * as AuthBackend from "@/backend/AuthBackend";
import * as UserBackend from "@/backend/UserBackend";
import * as Setting from "@/lib/setting";

/**
 * Landing page of the OAuth/OIDC/SAML/CAS round trip. It re-posts the provider's
 * code to /api/login and then performs whatever redirect the original request asked
 * for — the same contract the antd AuthCallback implemented.
 */
/**
 * `routers/lightweight_auth_filter.go` answers `/callback?state=...` with a tiny
 * static page that posts the provider's code itself, so the browser does not have
 * to download the whole bundle first. When that page meets something it cannot
 * finish — an MFA challenge, a plan to pick — it stores what it already got and
 * sends the browser here with `__casdoor_callback_react=1`.
 *
 * The authorization code is single-use, so this page must continue from that
 * stored response instead of POSTing the code a second time.
 */
const REACT_FALLBACK_KEY = "__casdoor_callback_react";
const REACT_FALLBACK_PAYLOAD_KEY = "casdoor_callback_react_fallback";
/**
 * Put on the callback URL in place of the provider's code once the backend has
 * redeemed it and asked for the second factor, so a reload offers a new sign-in
 * instead of posting the spent code again.
 */
const SPENT_KEY = "__casdoor_callback_spent";

// the parameters getStateFromQueryParams adds to the query of the sign-in page
const STATE_ONLY_KEYS = ["application", "provider", "method", "from", "linkNonce", "userCode"];

/** The authorize request a provider sign-in started from, to begin it again; "" when it was not one. */
function getSigninAgainUrl(innerParams: URLSearchParams): string {
  if (!innerParams.get("client_id") || !innerParams.get("redirect_uri")) {
    return "";
  }
  const query = new URLSearchParams(innerParams);
  STATE_ONLY_KEYS.forEach((key) => query.delete(key));
  return `/login/oauth/authorize?${query.toString()}`;
}

interface ReactFallbackPayload {
  search: string;
  res: any;
  body?: Record<string, any>;
  flow?: "cas" | "oauth";
  casService?: string;
  responseType?: string;
  /** the decoded `state` query string, so the payload survives a lost sessionStorage entry */
  innerParams?: string;
  queryString?: string;
}

/** The callback URL without the marker the static page adds, for comparing the two. */
function normalizedSearch(search: string): string {
  const url = new URL(`${window.location.origin}/callback${search || ""}`);
  url.searchParams.delete(REACT_FALLBACK_KEY);
  return url.search;
}

/**
 * Reads and clears the handover, but only when it belongs to *this* callback —
 * a stale payload from an earlier sign-in must not be replayed onto a new code.
 */
function consumeReactFallbackPayload(currentSearch: string): ReactFallbackPayload | null {
  const raw = sessionStorage.getItem(REACT_FALLBACK_PAYLOAD_KEY);
  if (!raw) {
    return null;
  }

  try {
    const payload = JSON.parse(raw) as ReactFallbackPayload;
    if (normalizedSearch(payload.search) !== normalizedSearch(currentSearch)) {
      return null;
    }
    sessionStorage.removeItem(REACT_FALLBACK_PAYLOAD_KEY);
    return payload;
  } catch {
    sessionStorage.removeItem(REACT_FALLBACK_PAYLOAD_KEY);
    return null;
  }
}

/** A login the backend answered with "NextMfa", waiting on the second factor. */
interface PendingMfa {
  props: any;
  values: Record<string, any>;
  authParams: any;
  onSuccess: (res: any) => void;
}

export default function AuthCallback() {
  const location = useLocation();
  const navigate = useNavigate();
  const [msg, setMsg] = React.useState<string | null>(null);
  const [saml, setSaml] = React.useState<{response: string; redirectUrl: string; relayState: string} | null>(null);
  // The provider's authorization code is single-use, so the second factor has to
  // be collected here; sending the user back to /login would drop the pending
  // login and leave them unable to finish.
  const [mfa, setMfa] = React.useState<PendingMfa | null>(null);
  const [application, setApplication] = React.useState<any>(null);
  // the third-party account being linked already belongs to another account, which can be merged into this one
  const [merge, setMerge] = React.useState<{name: string; displayName: string; from: string} | null>(null);
  const [merging, setMerging] = React.useState(false);
  // reloaded after the provider's code was spent: the authorize request to start again, "" when there is none
  const [signinAgainUrl, setSigninAgainUrl] = React.useState<string | null>(null);
  // signed in for the device verification page: the user goes back to the device, so stay here
  const [deviceDone, setDeviceDone] = React.useState(false);
  // where "Sign in again" goes after a failed sign-in
  const [retryUrl, setRetryUrl] = React.useState("/");
  const startedRef = React.useRef(false);

  React.useEffect(() => {
    if (startedRef.current) {
      return;
    }
    startedRef.current = true;

    // the WeChat QR code on the sign-in page comes back here inside its frame: finish in the page itself
    // (the frame's own name does not survive WeChat's page, its element's does; a cross-origin parent hides it)
    if (window.frameElement?.getAttribute("name") === Provider.WECHAT_QR_FRAME_NAME) {
      window.parent.location.replace(window.location.href);
      return;
    }

    const params = new URLSearchParams(location.search);
    const state = params.get("state") ?? "";
    const innerParams = new URLSearchParams(Util.getQueryParamsFromState(state));

    if (params.get(SPENT_KEY) === "1") {
      setSigninAgainUrl(getSigninAgainUrl(innerParams));
      return;
    }

    const getResponseType = (): string => {
      const method = innerParams.get("method");
      if (method === "signup" || method === "signin") {
        const userCode = innerParams.get("userCode");
        if (userCode) {
          return "device";
        }
        const realRedirectUri = innerParams.get("redirect_uri");
        if (realRedirectUri === null) {
          const samlRequest = Util.getParameterIgnoreCase(innerParams, "SAMLRequest");
          const casService = innerParams.get("service");
          if (samlRequest) {
            return "saml";
          }
          if (casService) {
            return "cas";
          }
          return "login";
        }
        if (Setting.isSelfRedirectUri(realRedirectUri)) {
          return "login";
        }
        return innerParams.get("response_type") ?? "code";
      }
      if (method === "link") {
        return "link";
      }
      return "unknown";
    };

    // Providers disagree on the parameter name for the authorization code.
    // Yunzhijia sends a "ticket", which its plugin exchanges like a code
    let code =
      params.get("code") ?? params.get("auth_code") ?? params.get("authCode") ?? params.get("ticket") ?? null;
    const isSteam = params.get("openid.mode");
    if (isSteam !== null && code === null) {
      code = location.search;
    }

    // Telegram passes the auth data as individual query params.
    const telegramId = params.get("id");
    if (telegramId !== null && !code) {
      const telegramAuthData: Record<string, any> = {id: parseInt(telegramId, 10)};
      ["hash", "auth_date", "first_name", "last_name", "username", "photo_url"].forEach((field) => {
        const value = params.get(field);
        if (value) {
          telegramAuthData[field] = value;
        }
      });
      code = JSON.stringify(telegramAuthData);
    }

    const responseType = getResponseType();
    const applicationName = innerParams.get("application");
    const casService = innerParams.get("service") ?? "";
    const codeVerifier = Provider.getCodeVerifier(state);

    // shown in the application's sign-in panel, with a way back to its sign-in page
    const fail = (message: string) => {
      setRetryUrl(getSigninAgainUrl(innerParams) || "/");
      if (applicationName) {
        ApplicationBackend.getApplication("admin", applicationName)
          .then((appRes: any) => setApplication(appRes.status === "ok" ? appRes.data : null))
          .finally(() => setMsg(message));
      } else {
        setMsg(message);
      }
    };

    const body: Record<string, any> = {
      type: responseType,
      application: applicationName,
      provider: innerParams.get("provider"),
      code,
      samlRequest: Util.getParameterIgnoreCase(innerParams, "SAMLRequest"),
      state: applicationName,
      callbackState: state,
      invitationCode: innerParams.get("invitationCode") || "",
      redirectUri: `${Setting.getOriginUrl()}/callback`,
      method: innerParams.get("method"),
      userCode: innerParams.get("userCode") || "",
      codeVerifier,
      language: Setting.getSigninLanguage(),
    };

    if (codeVerifier) {
      Provider.clearCodeVerifier(state);
    }

    // the fallback hands over its own `state`, so these are arguments rather than
    // closures over the ones this page decoded
    const handleOAuth = (res: any, params: URLSearchParams = innerParams, type: string = responseType) => {
      const oAuthParams = Util.getOAuthGetParameters(params);
      const responseTypes = type.split(" ");

      // The backend answers with `data: {required: true}` instead of an authorization
      // code when the user still has to consent. The consent page issues the real code,
      // and reads the original authorization request from the query string, which the
      // state carries rather than the callback URL.
      if (res.data?.required === true) {
        Setting.goToLink(`/consent/${params.get("application") ?? applicationName}?${params.toString()}`);
        return;
      }

      if (type === "device") {
        const deviceApplication = params.get("application") ?? applicationName;
        if (deviceApplication) {
          ApplicationBackend.getApplication("admin", deviceApplication).then((appRes: any) => {
            setApplication(appRes.status === "ok" ? appRes.data : null);
            setDeviceDone(true);
          }).catch(() => setDeviceDone(true));
        } else {
          setDeviceDone(true);
        }
      } else if (type === "login") {
        Setting.showMessage("success", i18next.t("application:Logged in successfully"));
        navigate(Setting.getFromLink());
      } else if (type === "code") {
        const goToRedirectUrl = () => Util.sendOAuthResponse(oAuthParams, {code: res.data});

        // The backend sets data3 when the application has a prompt page: an account a
        // provider just created may still miss what the application wants filled in.
        const promptApplication = params.get("application") ?? applicationName;
        if (res.data3 !== true || !promptApplication) {
          goToRedirectUrl();
          return;
        }
        Promise.all([ApplicationBackend.getApplication("admin", promptApplication), AuthBackend.getAccount()])
          .then(([appRes, accountRes]: any[]) => {
            if (
              appRes.status === "ok" && accountRes.status === "ok" &&
              Setting.hasPromptPage(appRes.data) && !Setting.isPromptAnswered(accountRes.data, appRes.data)
            ) {
              Setting.goToLink(Util.getPromptLink(promptApplication, oAuthParams, res.data));
            } else {
              goToRedirectUrl();
            }
          })
          .catch(goToRedirectUrl);
      } else if (responseTypes.includes("token") || responseTypes.includes("id_token")) {
        Util.sendOAuthResponse(oAuthParams, Util.getTokenResponsePayload(type, res));
      } else if (type === "link") {
        let from = params.get("from") ?? "/";
        const oauth = params.get("oauth");
        if (oauth) {
          from += `?oauth=${oauth}`;
        }
        if (res.data?.merge === true) {
          setMerge({name: res.data.name, displayName: res.data.displayName, from});
          return;
        }
        navigate(from);
      } else if (type === "saml") {
        if (res.data2?.method === "POST") {
          setSaml({response: res.data, redirectUrl: res.data2.redirectUrl, relayState: oAuthParams.relayState});
        } else {
          const redirectUri = res.data2.redirectUrl;
          Setting.goToLink(
            `${redirectUri}${redirectUri.includes("?") ? "&" : "?"}SAMLResponse=${encodeURIComponent(res.data)}&RelayState=${
              oAuthParams.relayState
            }`,
          );
        }
      }
    };

    const checkMfa = (res: any, authParams: any, onDone: (res: any) => void) => {
      if (res.data === Setting.RequiredUpdatePassword) {
        Setting.goToUpdatePassword(applicationName ?? undefined);
      } else if (res.data === Setting.RequiredContact) {
        Setting.goToContactPrompt(applicationName ?? undefined, res.data2);
      } else if (res.data === "RequiredMfa") {
        // the account reload in the console then bounces to /mfa/setup, which resumes the
        // authorize request this provider sign-in started from once the factor is set up
        localStorage.setItem("mfaRedirectUrl", getSigninAgainUrl(innerParams) || Setting.getOriginUrl());
        Setting.goToLink(Setting.getOriginUrl());
      } else if (res.data === NextMfa) {
        // the code is single-use and the pending sign-in lives on in the session, so take
        // the code out of the address bar; the React marker keeps the static callback page
        // from handling the reload
        const spent = new URLSearchParams({state, [REACT_FALLBACK_KEY]: "1", [SPENT_KEY]: "1"});
        window.history.replaceState(window.history.state, "", `${window.location.pathname}?${spent.toString()}`);
        // the panel needs the application for its branding and the captcha rule
        // behind "Get Code"
        if (applicationName) {
          ApplicationBackend.getApplication("admin", applicationName).then((appRes: any) => {
            setApplication(appRes.status === "ok" ? appRes.data : null);
          });
        }
        setMfa({
          props: res.data2,
          values: {...body, providerBack: body.provider, provider: ""},
          authParams,
          onSuccess: (mfaRes: any) => checkMfa(mfaRes, authParams, onDone),
        });
      } else if (res.data === "SelectPlan") {
        const pricing = res.data2;
        Setting.goToLink(`/select-plan/${pricing.owner}/${pricing.name}?user=${body.username}`);
      } else if (res.data === "BuyPlanResult") {
        const sub = res.data2;
        Setting.goToLink(`/buy-plan/${sub.owner}/${sub.pricing}/result?subscription=${sub.name}`);
      } else {
        onDone(res);
      }
    };

    const handleCas = (ok: any, service: string) => {
      let message = "Logged in successfully.";
      if (service === "") {
        message += " Now you can visit apps protected by Casdoor.";
      }
      Setting.showMessage("success", message);
      if (service !== "") {
        const newUrl = new URL(service);
        newUrl.searchParams.append("ticket", ok.data);
        Setting.goToLink(newUrl.toString());
      }
    };

    // The static callback page already spent the authorization code and handed the
    // answer over, so continue from it instead of signing in again.
    const fallback = consumeReactFallbackPayload(location.search);
    if (fallback !== null) {
      if (fallback.res?.status !== "ok") {
        fail(fallback.res?.msg || i18next.t("application:Failed to sign in"));
        return;
      }
      if (fallback.flow === "cas") {
        const service = fallback.casService ?? casService;
        checkMfa(fallback.res, {service}, (ok) => handleCas(ok, service));
      } else {
        const fallbackParams = new URLSearchParams(
          fallback.innerParams || Util.getQueryParamsFromState(state),
        );
        const fallbackType = fallback.responseType || responseType;
        checkMfa(fallback.res, Util.getOAuthGetParameters(fallbackParams), (ok) =>
          handleOAuth(ok, fallbackParams, fallbackType),
        );
      }
      return;
    }

    if (responseType === "cas") {
      AuthBackend.loginCas(body, {service: casService}).then((res: any) => {
        if (res.status === "ok") {
          checkMfa(res, {service: casService}, (ok) => handleCas(ok, casService));
        } else {
          fail(res.msg);
        }
      });
      return;
    }

    if (responseType === "link" && !Util.consumeLinkNonce(innerParams.get("linkNonce"))) {
      fail(i18next.t("general:Unauthorized"));
      return;
    }

    const oAuthParams = Util.getOAuthGetParameters(innerParams);
    AuthBackend.login(body, oAuthParams)
      .then((res: any) => {
        if (res.status === "ok") {
          checkMfa(res, oAuthParams, handleOAuth);
        } else {
          fail(res.msg);
        }
      })
      .catch((error) => fail(`${i18next.t("general:Failed to connect to server")}: ${error}`));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (saml !== null) {
    return <RedirectForm samlResponse={saml.response} redirectUrl={saml.redirectUrl} relayState={saml.relayState} />;
  }

  if (mfa !== null) {
    return (
      <AuthLayout application={application}>
        <MfaVerify
          formValues={mfa.values}
          authParams={mfa.authParams}
          mfaProps={mfa.props}
          application={application}
          onSuccess={(res) => mfa.onSuccess(res)}
        />
      </AuthLayout>
    );
  }

  if (merge !== null) {
    const confirmMerge = () => {
      setMerging(true);
      UserBackend.mergeUser({type: "provider"})
        .then((res: any) => {
          if (res.status === "ok") {
            Setting.showMessage("success", i18next.t("user:Accounts merged successfully"));
            navigate(merge.from);
          } else {
            setMerge(null);
            setMsg(res.msg);
          }
        })
        .finally(() => setMerging(false));
    };
    const otherAccount = merge.displayName ? `${merge.displayName} (${merge.name})` : merge.name;

    return (
      <AuthLayout application={application}>
        <div className="space-y-4">
          <h1 className="text-center text-lg font-semibold">{i18next.t("user:Merge accounts")}</h1>
          <p className="text-sm text-muted-foreground">
            {i18next.t("user:This third-party account is already linked to the account {account}. Merge it into the account you are signed in with? Its sign-in methods will move to your current account and it will be deleted.").replace("{account}", otherAccount)}
          </p>
          <div className="flex gap-2">
            <Button variant="outline" className="flex-1" disabled={merging} onClick={() => navigate(merge.from)}>
              {i18next.t("general:Cancel")}
            </Button>
            <Button className="flex-1" loading={merging} onClick={confirmMerge}>
              {i18next.t("user:Merge accounts")}
            </Button>
          </div>
        </div>
      </AuthLayout>
    );
  }

  if (deviceDone) {
    return (
      <AuthLayout application={application}>
        <Alert>
          <AlertDescription>{i18next.t("application:Logged in successfully")}</AlertDescription>
        </Alert>
      </AuthLayout>
    );
  }

  if (signinAgainUrl !== null) {
    return (
      <AuthLayout>
        <div className="space-y-4">
          <Alert>
            <AlertDescription>{i18next.t("login:Sign-in interrupted")}</AlertDescription>
          </Alert>
          {signinAgainUrl ? (
            <Button className="w-full" onClick={() => Setting.goToLink(signinAgainUrl)}>
              {i18next.t("login:Sign in again")}
            </Button>
          ) : null}
        </div>
      </AuthLayout>
    );
  }

  if (msg !== null) {
    return (
      <AuthLayout application={application}>
        <div className="flex flex-col items-center gap-4 text-center">
          <AlertCircle className="h-10 w-10 text-destructive" />
          <h1 className="text-lg font-semibold">{i18next.t("application:Failed to sign in")}</h1>
          <p className="text-sm text-muted-foreground">{msg}</p>
          <Button className="w-full" onClick={() => Setting.goToLink(retryUrl)}>
            {i18next.t("login:Sign in again")}
          </Button>
        </div>
      </AuthLayout>
    );
  }

  return <Loading className="min-h-screen" />;
}
