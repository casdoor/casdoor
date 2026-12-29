import * as React from "react";
import i18next from "i18next";
import * as Conf from "@/Conf";
import {Link, useLocation, useNavigate, useParams} from "react-router-dom";
import {Button} from "@/components/ui/button";
import {Checkbox} from "@/components/ui/checkbox";
import {Input} from "@/components/ui/input";
import {Label} from "@/components/ui/label";
import {Avatar, AvatarFallback, AvatarImage} from "@/components/ui/avatar";
import {Alert, AlertDescription} from "@/components/ui/alert";
import {showCloudOwnerLink} from "@/components/common/CloudPromo";
import {CustomHtml, CustomStyle} from "@/components/common/CustomHtml";
import {isTrustedApplication} from "@/lib/custom-html";
import {AuthDivider, AuthLayout, AuthLoading} from "@/components/auth/AuthLayout";
import {SigninMethodTabs} from "@/components/auth/SigninMethodTabs";
import {MfaVerify, NextMfa, RequiredMfa} from "@/components/auth/MfaVerify";
import {AgreementCheckbox, getAgreementDefaultValue, isSigninAgreementShown} from "@/components/auth/AgreementModal";
import {DeviceLoginPanel} from "@/components/auth/DeviceLoginPanel";
import {CertLoginPanel, CertLoginParams} from "@/ee/components/auth/CertLoginPanel";
import {TrustedDeviceSignin} from "@/components/auth/TrustedDeviceSignin";
import {enableDeviceAgent} from "@/lib/device-agent";
import {GoogleOneTap} from "@/components/auth/GoogleOneTap";
import {ProviderButtons, getVisibleProviders} from "@/components/auth/ProviderButtons";
import {WeChatLoginPanel} from "@/components/auth/WeChatLoginPanel";
import {QrCornerSwitch, WeChatQrConnectPanel} from "@/components/auth/WeChatQrConnectPanel";
import {needsWeChatQrDialog} from "@/components/auth/WeChatQrDialog";
import {OrganizationSelect} from "@/components/common/OrganizationSelect";
import {RedirectForm} from "@/components/auth/RedirectForm";
import {CountryCodeSelect} from "@/components/common/CountryCodeSelect";
import {PasswordInput} from "@/components/common/PasswordInput";
import {useSendCode, type CaptchaValues} from "@/components/auth/SendCodeInput";
import {CodeInput, VerificationCodeLength} from "@/components/auth/CodeInput";
import {CaptchaModal, type CaptchaHandle} from "@/components/common/CaptchaModal";
import {getCaptchaProvider} from "@/lib/captcha";
import {useAccount} from "@/hooks/use-account";
import {authConfig} from "@/auth/Auth";
import * as Util from "@/auth/Util";
import {withBasePath} from "@/lib/base-path";
import * as Provider from "@/auth/Provider";
import {signInWithWebAuthn} from "@/auth/webauthn";
import * as Obfuscator from "@/auth/Obfuscator";
import * as ApplicationBackend from "@/backend/ApplicationBackend";
import * as AuthBackend from "@/backend/AuthBackend";
import * as UserBackend from "@/backend/UserBackend";
import * as OrganizationBackend from "@/backend/OrganizationBackend";
import * as Setting from "@/lib/setting";

const FaceRecognitionCommonModal = React.lazy(() => import("@/components/common/FaceRecognitionCommonModal").then((m) => ({default: m.FaceRecognitionCommonModal})));
const FaceRecognitionModal = React.lazy(() => import("@/components/common/FaceRecognitionModal").then((m) => ({default: m.FaceRecognitionModal})));

type LoginType = "login" | "code" | "cas" | "saml" | "device";
function getMagicLinkEmailKey(application: any) {
  return `magicLinkEmail:${application?.organization}/${application?.name}`;
}

type LoginMethod = "password" | "verificationCode" | "verificationCodeEmail" | "verificationCodePhone" | "ldap" | "webAuthn" | "wechat" | "faceId" | "magicLink" | "device" | "certificate";

/** Whether the application has a provider that can send it sign-in codes of the category, "Email" or "SMS". */
function hasCodeProvider(application: any, category: string): boolean {
  return (application?.providers?.some((providerItem: any) => providerItem?.provider?.category === category &&
    ["login", "", "All", "all", "None"].includes(providerItem.rule)) ?? false) ||
    (category === "Email" && Conf.HasDefaultEmailProvider);
}

/**
 * The rule a sign-in method can be used with: "All" of the verification code offers only the email, or only the
 * phone, when the application has no provider to send the codes of the other one, instead of a dead end.
 */
function getUsableRule(application: any, signinMethod: any): string {
  if (signinMethod?.name !== "Verification code" || signinMethod?.rule !== "All") {
    return signinMethod?.rule;
  }
  const hasEmail = hasCodeProvider(application, "Email");
  const hasSms = hasCodeProvider(application, "SMS");
  if (hasEmail && !hasSms) {
    return "Email only";
  }
  if (!hasEmail && hasSms) {
    return "Phone only";
  }
  return "All";
}

function getDefaultLoginMethod(application: any): LoginMethod {
  const first = application?.signinMethods?.[0];
  switch (first?.name) {
  case "Password":
    return "password";
  case "Verification code":
    switch (getUsableRule(application, first)) {
    case "All":
      return "verificationCode";
    case "Email only":
      return "verificationCodeEmail";
    case "Phone only":
      return "verificationCodePhone";
    }
    break;
  case "LDAP":
    return "ldap";
  case "WebAuthn":
    return "webAuthn";
  case "Face ID":
    return "faceId";
  case "Magic link":
    return "magicLink";
  case "Certificate":
    return "certificate";
  case "Device login":
    if (first?.rule === "Tab") {
      return "device";
    }
    break;
  case "WeChat":
    if (first?.rule === "Tab" || first?.rule === "None") {
      return "wechat";
    }
    break;
  }
  return "password";
}

/**
 * The method strip of the antd page: the application lists its sign-in methods in
 * the order they should appear, each with its own rule and display name.
 */
const SIGNIN_METHOD_KEYS = new Map<string, LoginMethod>([
  ["Password-All", "password"],
  ["Password-Non-LDAP", "password"],
  ["Verification code-All", "verificationCode"],
  ["Verification code-Email only", "verificationCodeEmail"],
  ["Verification code-Phone only", "verificationCodePhone"],
  ["WebAuthn-None", "webAuthn"],
  ["LDAP-None", "ldap"],
  ["Face ID-None", "faceId"],
  ["Device login-Tab", "device"],
  ["WeChat-Tab", "wechat"],
  ["WeChat-None", "wechat"],
  ["Certificate-None", "certificate"],
]);

function getSigninMethods(application: any, type: string) {
  const methods: {value: LoginMethod; label: string}[] = [];
  const signinMethods = (application?.signinMethods ?? []) as any[];

  signinMethods.forEach((signinMethod) => {
    if (Setting.isSigninMethodHidden(signinMethod)) {
      return;
    }
    // on the device-approval page the device tab would loop back to itself
    if (type === "device" && signinMethod.name === "Device login") {
      return;
    }
    // the magic link's rule says whether it may sign up, both rules share one tab
    const value = signinMethod.name === "Magic link"
      ? "magicLink"
      : SIGNIN_METHOD_KEYS.get(`${signinMethod.name}-${getUsableRule(application, signinMethod)}`);
    if (!value) {
      return;
    }
    let label = signinMethod.name === signinMethod.displayName ? getSigninMethodLabel(value) : signinMethod.displayName;
    if (signinMethods.length >= 4 && label === "Verification code") {
      label = "Code";
    }
    methods.push({value, label});
  });

  return methods;
}

function getSigninMethodLabel(method: LoginMethod) {
  switch (method) {
  case "password":
    return i18next.t("general:Password");
  case "ldap":
    return i18next.t("login:LDAP");
  case "webAuthn":
    return i18next.t("login:WebAuthn");
  case "faceId":
    return i18next.t("login:Face ID");
  case "magicLink":
    return i18next.t("login:Magic link");
  case "device":
    return i18next.t("login:Device login");
  case "wechat":
    return i18next.t("login:WeChat");
  case "certificate":
    return i18next.t("login:UKey or certificate");
  default:
    return i18next.t("login:Verification code");
  }
}

/** The antd page's getPlaceholder(): what the single credential field accepts. */
function getUsernameRequiredMessage(method: LoginMethod | undefined) {
  switch (method) {
  case "magicLink":
  case "verificationCodeEmail":
    return i18next.t("login:Please input your Email!");
  case "verificationCodePhone":
    return i18next.t("login:Please input your Phone!");
  case "ldap":
    return i18next.t("login:Please input your LDAP username!");
  default:
    return i18next.t("login:Please input your Email or Phone!");
  }
}

function getUsernameLabel(method: LoginMethod | undefined) {
  switch (method) {
  case "verificationCode":
    return i18next.t("login:Email or phone");
  case "magicLink":
  case "verificationCodeEmail":
    return i18next.t("general:Email");
  case "verificationCodePhone":
    return i18next.t("general:Phone");
  case "ldap":
    return i18next.t("login:LDAP username, Email or phone");
  default:
    return i18next.t("login:username, Email or phone");
  }
}

/** The backend's answer to a verification-code sign-in of an email or phone that has no account yet. */
const NextSignup = "NextSignup";

/** A phone number typed without a country code belongs to the organization's only country, if it has just one. */
function getOnlyCountryCode(application: any): string {
  const countryCodes = application?.organizationObj?.countryCodes ?? [];
  return countryCodes.length === 1 ? countryCodes[0] : "";
}

/** Which of the three verification-code methods the "Verification code" tab stands for. */
function getCodeLoginMethod(application: any): LoginMethod {
  const rule = getUsableRule(application, (application?.signinMethods ?? []).find(
    (item: any) => item.name === "Verification code" && !Setting.isSigninMethodHidden(item),
  ));
  if (rule === "Email only") {
    return "verificationCodeEmail";
  }
  if (rule === "Phone only") {
    return "verificationCodePhone";
  }
  return "verificationCode";
}

function getSigninMethodName(method: LoginMethod) {
  if (method === "password") {
    return "Password";
  }
  if (method.startsWith("verificationCode")) {
    return "Verification code";
  }
  if (method === "ldap") {
    return "LDAP";
  }
  if (method === "webAuthn") {
    return "WebAuthn";
  }
  if (method === "faceId") {
    return "Face ID";
  }
  if (method === "magicLink") {
    return "Magic link";
  }
  if (method === "certificate") {
    return "Certificate";
  }
  return "Password";
}

/**
 * Port of the antd `renderOrganizationChoiceBox`: before the sign-in form an
 * application may ask which organization the visitor belongs to, either by
 * picking one or by typing its name.
 */
function OrganizationChoiceBox({mode}: {mode: string}) {
  const [name, setName] = React.useState("");
  const go = (organization: string) => {
    if (!organization) {
      Setting.showMessage("error", i18next.t("login:Please input your organization name!"));
      return;
    }
    Setting.goToLink(`/login/${organization}?orgChoiceMode=None`);
  };

  if (mode === "Select") {
    return (
      <div className="space-y-4">
        <p className="text-sm text-muted-foreground">{i18next.t("login:Please select an organization to sign in")}</p>
        <OrganizationSelect value="" onChange={go} />
      </div>
    );
  }

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        go(name.trim());
      }}
    >
      <p className="text-sm text-muted-foreground">{i18next.t("login:Please type an organization to sign in")}</p>
      <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} />
      <Button type="submit" className="w-full">
        {i18next.t("general:Confirm")}
      </Button>
    </form>
  );
}

/**
 * "Forgot password?" link. The application may point it at a page of its own via
 * `forgetUrl`, and the sign-in URL is remembered so the OAuth flow can resume
 * once the password has been reset.
 */
function ForgetLink({application, label}: {application: any; label?: string}) {
  const url = Setting.getForgetLink(application);
  const className = "text-sm font-medium text-foreground underline-offset-4 hover:underline";
  const text = label || i18next.t("login:Forgot password?");

  if (url?.startsWith("/")) {
    return <Link to={url} onClick={() => Setting.storeSigninUrl(application)} className={className}>{text}</Link>;
  }
  if (url?.startsWith("http")) {
    return <a href={url} onClick={() => Setting.storeSigninUrl(application)} className={className}>{text}</a>;
  }
  return null;
}

interface LoginPageProps {
  type?: LoginType;
  /**
   * Renders the page for the application editor's live preview: the application
   * comes from the form being edited instead of the route, and the flows that
   * would leave the page are turned off.
   */
  application?: any;
  preview?: string;
}

export default function LoginPage({type = "login", application: applicationProp, preview}: LoginPageProps) {
  const params = useParams();
  const location = useLocation();
  const navigate = useNavigate();
  const {account, reload} = useAccount();

  const [application, setApplication] = React.useState<any>(undefined);
  const [msg, setMsg] = React.useState<string | null>(null);
  const [loginMethod, setLoginMethod] = React.useState<LoginMethod | undefined>(undefined);
  const [username, setUsername] = React.useState(() => {
    const query = new URLSearchParams(location.search);
    return query.get("username") || query.get("login_hint") || "";
  });
  const [countryCode, setCountryCode] = React.useState("");
  const [password, setPassword] = React.useState("");
  const [code, setCode] = React.useState("");
  // the verification-code method asks for the address first, and for the code only once it has been sent there
  const [codeSentTo, setCodeSentTo] = React.useState("");
  // which fields failed the last submit; the message is rebuilt on render so it follows a language switch
  const [signinErrors, setSigninErrors] = React.useState<Record<string, boolean>>({});
  const [autoSignin, setAutoSignin] = React.useState(true);
  const [loading, setLoading] = React.useState(false);
  const [mfa, setMfa] = React.useState<{props: any; values: any; authParams: any} | null>(null);
  const [captchaVisible, setCaptchaVisible] = React.useState(false);
  const [pendingValues, setPendingValues] = React.useState<any>(null);
  const [agreed, setAgreed] = React.useState(true);
  const [wechatQrShown, setWechatQrShown] = React.useState(false);
  const [faceValues, setFaceValues] = React.useState<any>(null);
  const [captchaValues, setCaptchaValues] = React.useState<CaptchaValues | undefined>(undefined);
  const captchaRef = React.useRef<CaptchaHandle | null>(null);
  const [saml, setSaml] = React.useState<{response: string; redirectUrl: string; relayState: string} | null>(null);
  // the device-code flow ends on the page itself: "" while it runs, then the outcome
  const [userCodeStatus, setUserCodeStatus] = React.useState<"" | "expired" | "canceled" | "success">("");
  // the magic-link method ends on "check your email" instead of signing in right away
  const [magicLinkSent, setMagicLinkSent] = React.useState(false);
  const [magicLinkVerifying, setMagicLinkVerifying] = React.useState(false);
  // the code mailed with the link, for a mail read on another device
  const [magicLinkCode, setMagicLinkCode] = React.useState("");
  // why the link opened here could not sign in, e.g. the code to type into the browser that asked for it
  const [magicLinkError, setMagicLinkError] = React.useState<string | null>(null);
  const [magicLinkErrorCode, setMagicLinkErrorCode] = React.useState("");
  // a new link asked for from the page of a link that no longer works, sent once the address is in place
  const [resendMagicLink, setResendMagicLink] = React.useState(false);
  const [captchaForMagicLink, setCaptchaForMagicLink] = React.useState(false);

  const owner = params.owner;
  const applicationName = params.applicationName ?? authConfig.appName;
  // OIDC prompt=none: sign in with the existing session or send the reason back, never show a page
  const promptNone = !preview && type === "code" &&
    (new URLSearchParams(location.search).get("prompt") ?? "").split(" ").includes("none");
  // OIDC prompt=login: the user has to enter credentials again, the existing session is not enough
  const promptLogin = !preview && type === "code" &&
    (new URLSearchParams(location.search).get("prompt") ?? "").split(" ").includes("login");

  // the spinner stays on while the browser leaves for the application, and goes off if it comes back
  const stopLoading = () => {
    if (!Setting.isLeavingPage()) {
      setLoading(false);
    }
  };
  React.useEffect(() => Setting.onPageRestored(() => setLoading(false)), []);

  // remember where the sign-in started, for the flows that have to come back to it
  React.useEffect(() => {
    if (preview) {
      return;
    }
    localStorage.setItem("signinUrl", location.pathname + location.search);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  React.useEffect(() => {
    let cancelled = false;
    const onLoaded = (app: any) => {
      if (cancelled) {
        return;
      }
      setApplication(app);
      setCountryCode(app?.organizationObj?.countryCodes?.[0] ?? "");
      setLoginMethod(getDefaultLoginMethod(app));
      setAgreed(getAgreementDefaultValue(app?.signinItems));
      setAutoSignin(Setting.getAutoSigninDefaultValue(app));
    };

    // the preview is handed the application the editor is holding, live
    if (applicationProp) {
      onLoaded(applicationProp);
      return () => {
        cancelled = true;
      };
    }

    if (type === "code" || type === "cas" || type === "device") {
      const loginParams =
        type === "cas"
          ? Util.getCasLoginParameters("admin", params.casApplicationName)
          : type === "device"
            ? {userCode: params.userCode, type}
            : Util.getOAuthGetParameters();
      AuthBackend.getApplicationLogin(loginParams)
        .then((res: any) => {
          if (res.status === "ok") {
            onLoaded(res.data);
          } else {
            if (type === "device") {
              setUserCodeStatus("expired");
            }
            setApplication(null);
            setMsg(res.msg);
          }
        })
        .catch((error) => {
          setApplication(null);
          setMsg(`${i18next.t("general:Failed to connect to server")}: ${error}`);
        });
    } else if (owner && type !== "saml") {
      OrganizationBackend.getDefaultApplication("admin", owner)
        .then((res: any) => {
          if (res.status === "ok") {
            onLoaded(res.data);
          } else {
            setApplication(null);
            setMsg(res.msg);
          }
        })
        .catch((error) => {
          setApplication(null);
          setMsg(`${i18next.t("general:Failed to connect to server")}: ${error}`);
        });
    } else {
      ApplicationBackend.getApplication("admin", params.applicationName ?? applicationName)
        .then((res: any) => {
          if (res.status === "ok") {
            onLoaded(res.data);
          } else {
            setApplication(null);
            setMsg(res.msg);
          }
        })
        .catch((error) => {
          setApplication(null);
          setMsg(`${i18next.t("general:Failed to connect to server")}: ${error}`);
        });
    }
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [type, owner, params.applicationName, params.casApplicationName, params.userCode, applicationProp]);

  // The page to land on after sign-in: the console page that bounced the visitor
  // here, or an explicit ?from=/groups on the login link.
  React.useEffect(() => {
    if (!preview && type === "login") {
      Setting.setFromLink(new URLSearchParams(location.search).get("from") ?? (location.state as any)?.from);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [type, preview]);

  // A new installation without initAdminPassword: built-in/admin gets its first password on the welcome page.
  React.useEffect(() => {
    if (preview || type !== "login" || (owner && owner !== "built-in")) {
      return;
    }
    AuthBackend.getInitAdminStatus()
      .then((res: any) => {
        if (res.status === "ok" && res.data === true) {
          navigate("/init-admin", {replace: true});
        }
      })
      .catch(() => {});
  }, [type, owner, preview, navigate]);

  // Already signed in on a plain /login: go to the console.
  React.useEffect(() => {
    if (!preview && type === "login" && account && !location.search.includes("silentSignin")) {
      navigate(Setting.getFromLink(), {replace: true, state: {from: "/login"}});
    }
  }, [account, type, navigate, location.search, preview]);

  /** An iframe-embedded sign-in reports its progress to the host page. */
  const sendSilentSigninData = (data: string) => {
    if (Setting.inIframe()) {
      window.parent.postMessage({tag: "Casdoor", type: "SilentSignin", data}, "*");
    }
  };

  /** A sign-in opened as a popup hands the result back instead of redirecting. */
  const sendPopupData = (message: any, redirectUri: string) => {
    const searchParams = new URLSearchParams(location.search);
    if (searchParams.get("popup") !== "1") {
      return;
    }
    if ((searchParams.get("popup_type") || "window") === "iframe") {
      window.parent.postMessage(message, new URL(redirectUri).origin);
    } else {
      window.opener?.postMessage(message, redirectUri);
    }
  };

  /** An OAuth error goes back the same way the response would have (RFC 6749 §4.1.2.1). */
  const redirectWithOAuthError = (error: string, description = "") => {
    const payload: Record<string, string> = {error};
    if (description) {
      payload.error_description = description;
    }
    Util.sendOAuthResponse(Util.getOAuthGetParameters(), payload);
  };

  const postCodeLoginAction = (res: any) => {
    const oAuthParams = Util.getOAuthGetParameters();
    const codeValue = res.data;
    const concatChar = oAuthParams?.redirectUri?.includes("?") ? "&" : "?";
    const redirectUrl = `${oAuthParams.redirectUri}${concatChar}code=${encodeURIComponent(
      codeValue,
    )}&state=${encodeURIComponent(oAuthParams.state)}${Setting.getOAuthIssuerParam()}`;
    // response_mode decides whether the code goes in the query string, the fragment or a POST form
    const goToRedirectUrl = () => Util.sendOAuthResponse(oAuthParams, {code: codeValue});

    if (res.data === Setting.RequiredUpdatePassword) {
      Setting.goToUpdatePassword(application?.name);
      return;
    }
    // The backend asks for an explicit consent before handing out the code.
    if (res.data?.required === true) {
      reload().then(() => navigate(`/consent/${application.name}?${window.location.search.substring(1)}`));
      return;
    }
    if (Setting.hasPromptPage(application)) {
      AuthBackend.getAccount().then((accountRes: any) => {
        if (accountRes.status === "ok") {
          const nextAccount = accountRes.data;
          nextAccount.organization = accountRes.data2;
          if (Setting.isPromptAnswered(nextAccount, application)) {
            goToRedirectUrl();
          } else if (promptNone) {
            redirectWithOAuthError("interaction_required");
          } else {
            // the prompt page renders the signed-in account, so it has to be loaded first
            reload().then(() => navigate(Util.getPromptLink(application.name, oAuthParams, codeValue)));
          }
        } else if (promptNone) {
          redirectWithOAuthError("server_error", accountRes.msg);
        } else {
          // in a cross-site iframe the session cookie is not sent, so the account cannot be read: hand the code over as AuthCallback does
          goToRedirectUrl();
        }
      }).catch(goToRedirectUrl);
      return;
    }
    if (oAuthParams.noRedirect === "true") {
      window.close();
      window.open(redirectUrl);
      return;
    }
    const searchParams = new URLSearchParams(location.search);
    const isIframePopup = searchParams.get("popup") === "1" && (searchParams.get("popup_type") || "window") === "iframe";
    if (!isIframePopup) {
      goToRedirectUrl();
    }
    sendPopupData({type: "loginSuccess", data: {code: codeValue, state: oAuthParams.state}}, oAuthParams.redirectUri);
  };

  const handleLoginResult = (res: any, values: any, authParams: any) => {
    const responseType = values["type"];
    const responseTypes = String(responseType).split(" ");

    if (responseType === "login") {
      Setting.showMessage("success", i18next.t("application:Logged in successfully"));
      reload().then(() => navigate(Setting.getFromLink(), {state: {from: "/login"}}));
    } else if (responseType === "device") {
      Setting.showMessage("success", i18next.t("application:Logged in successfully"));
      setUserCodeStatus("success");
    } else if (responseType === "code") {
      postCodeLoginAction(res);
    } else if (responseTypes.includes("token") || responseTypes.includes("id_token")) {
      if (res.data?.required === true) {
        reload().then(() => navigate(`/consent/${application.name}?${window.location.search.substring(1)}`));
        return;
      }
      Util.sendOAuthResponse(authParams, Util.getTokenResponsePayload(responseType, res));
    } else if (responseType === "saml") {
      if (res.data2?.method === "POST") {
        setSaml({response: res.data, redirectUrl: res.data2.redirectUrl, relayState: values["relayState"] ?? ""});
      } else {
        const redirectUri = res.data2.redirectUrl;
        Setting.goToLink(
          `${redirectUri}${redirectUri.includes("?") ? "&" : "?"}SAMLResponse=${encodeURIComponent(
            res.data,
          )}&RelayState=${encodeURIComponent(values["relayState"] ?? "")}`,
        );
      }
    }
  };

  const handleCasLoginResult = (res: any, casParams: any) => {
    let message = "Logged in successfully. ";
    if (casParams.service === "") {
      message += "Now you can visit apps protected by Casdoor.";
    }
    Setting.showMessage("success", message);
    if (casParams.service !== "") {
      const newUrl = new URL(casParams.service);
      newUrl.searchParams.append("ticket", res.data);
      Setting.goToLink(newUrl.toString());
    }
  };

  const interactiveResultHandlers = new Map<string, (res: any, values: any, authParams: any) => void>([
    [Setting.RequiredUpdatePassword, () => Setting.goToUpdatePassword(application?.name)],
    [Setting.RequiredContact, (res: any) => Setting.goToContactPrompt(application?.name, res.data2)],
    [RequiredMfa, () => {
      // The reloaded account would trigger the auto sign-in, whose RequiredMfa can
      // arrive after the wizard has opened and park the wizard itself as the target.
      autoSignedIn.current = true;
      if (!window.location.pathname.includes("/mfa/setup")) {
        localStorage.setItem("mfaRedirectUrl", window.location.href);
      }
      reload().then(() => navigate("/mfa/setup", {state: {from: "/login"}}));
    }],
    // hand over every enabled factor: MfaVerify starts on the preferred one and lets the user switch
    [NextMfa, (res, values, authParams) => setMfa({props: res.data2, values: {...values, providerBack: values.provider, provider: ""}, authParams})],
    ["SelectPlan", (res, values) => {
      const pricing = res.data2;
      Setting.goToLink(`/select-plan/${pricing.owner}/${pricing.name}?user=${values.username}`);
    }],
    ["BuyPlanResult", (res) => {
      const sub = res.data2;
      Setting.goToLink(`/buy-plan/${sub.owner}/${sub.pricing}/result?subscription=${sub.name}`);
    }],
  ]);

  const checkMfa = (res: any, values: any, authParams: any, onDone: (res: any) => void) => {
    const handleInteractiveResult = interactiveResultHandlers.get(res.data);
    if (handleInteractiveResult) {
      handleInteractiveResult(res, values, authParams);
    } else {
      onDone(res);
    }
  };

  /** Stamps the payload with what the current request is: CAS, SAML, OAuth or a plain login. */
  const applyRequestType = (values: Record<string, any>) => {
    if (type === "cas") {
      values.type = type;
      return values;
    }

    const oAuthParams = Util.getOAuthGetParameters();
    values.type = oAuthParams?.responseType ?? (type === "device" ? "device" : "login");
    // A code handed to Casdoor's own /callback would be read there as a social-login
    // round trip and the client's "state" as one of Casdoor's own, so such a request
    // signs the user in instead, the same way AuthCallback treats this redirect URI.
    if (values.type !== "device" && Setting.isSelfRedirectUri(oAuthParams?.redirectUri)) {
      values.type = "login";
    }
    if (params.userCode) {
      values.userCode = params.userCode;
    }
    if (oAuthParams?.samlRequest) {
      values.samlRequest = oAuthParams.samlRequest;
      values.type = "saml";
      values.relayState = oAuthParams.relayState;
    } else if (type === "saml") {
      values.samlRequest = "";
      values.type = "saml";
      values.relayState = Util.getRelayState();
    }
    return values;
  };

  /**
   * "Continue with <current account>": the session cookie already identifies the
   * user, so the payload carries no credentials — the antd page posts the same.
   */
  const loginAsCurrentAccount = () => {
    doLogin(applyRequestType({
      application: application.name,
      organization: application.organization,
      language: Setting.getLanguage(),
    }));
  };

  const buildValues = () => {
    const values: Record<string, any> = {
      application: application.name,
      organization: application.organization,
      username,
      autoSignin,
      signinMethod: getSigninMethodName(loginMethod ?? "password"),
      language: Setting.getLanguage(),
    };

    if (loginMethod === "password" || loginMethod === "ldap") {
      const organization = application.organizationObj;
      const [cipher, errorMessage] = Obfuscator.encryptByPasswordObfuscator(
        organization?.passwordObfuscatorType,
        organization?.passwordObfuscatorKey,
        password,
      );
      if (errorMessage.length > 0) {
        Setting.showMessage("error", errorMessage);
        return null;
      }
      values.password = cipher;
      values.loginMethod = loginMethod;
    } else if (loginMethod !== "webAuthn" && loginMethod !== "faceId") {
      values.code = code;
      values.username = username;
      values.password = "";
      if (loginMethod === "verificationCodePhone") {
        values.countryCode = countryCode;
      }
    }

    return applyRequestType(values);
  };

  /** the checks the antd form ran as Form rules; without them an empty form is posted */
  const validateSignin = () => {
    const found: Record<string, string> = {};
    if (isPanelMethod) {
      return found;
    }

    const value = username.trim();
    // a placeholder set on the "Username" signin item says what the field takes, so the empty message follows it
    const usernamePlaceholder = ((application.signinItems ?? []) as any[]).find((item: any) => item.name === "Username")?.placeholder;
    if (isPhoneCodeMethod) {
      if (countryCode === "" && !application.organizationObj?.countryCodes?.[0]) {
        found.countryCode = i18next.t("signup:Please select your country code!");
      } else if (value === "") {
        found.username = usernamePlaceholder || i18next.t("signup:Please input your phone number!");
      } else if (!Setting.isValidPhone(value, countryCode)) {
        found.username = i18next.t("signup:The input is not valid Phone!");
      }
    } else if (value === "") {
      if (loginMethod !== "webAuthn") {
        found.username = usernamePlaceholder || getUsernameRequiredMessage(loginMethod);
      }
    } else if (loginMethod === "verificationCode" && !Setting.isValidEmail(value) && !Setting.isValidPhone(value, getOnlyCountryCode(application))) {
      found.username = i18next.t("login:The input is not valid Email or phone number!");
    } else if ((loginMethod === "verificationCodeEmail" || loginMethod === "magicLink") && !Setting.isValidEmail(value)) {
      found.username = i18next.t("login:The input is not valid Email!");
    }

    if ((loginMethod === "password" || loginMethod === "ldap") && password === "") {
      found.password = i18next.t("login:Please input your password!");
    }
    if (isCodeMethod && codeSentTo !== "" && code.length < VerificationCodeLength) {
      found.code = i18next.t("login:Please input your code!");
    }
    return found;
  };

  const fieldError = (field: string) => {
    const message = signinErrors[field] ? validateSignin()[field] : "";
    return message ? <p className="text-xs text-destructive">{message}</p> : null;
  };

  const clearError = (field: string) =>
    setSigninErrors((prev) => (prev[field] ? {...prev, [field]: false} : prev));

  // The console sends a signed-out visitor to the last organization signed in to in this
  // browser, which may not be the visitor's own (built-in/admin after testing an app's users).
  const showOtherOrganizationLink = type === "login" && !!owner && (location.state as any)?.lastLoginOrg === true;
  const signInToOtherOrganization = () => {
    localStorage.removeItem("lastLoginOrg");
    navigate("/login", {replace: true, state: {from: (location.state as any)?.from}});
  };

  /** the organization is encoded in the client id or the path, so keep the query string */
  const switchLoginOrganization = (name: string) => {
    const searchParams = new URLSearchParams(window.location.search);

    const clientId = searchParams.get("client_id");
    if (clientId) {
      if (clientId.startsWith("https://")) {
        // a URL client_id (client ID metadata document) is the client's own address and must stay
        // untouched, only the organization it is added to changes
        searchParams.set("organization", name);
      } else {
        searchParams.set("client_id", `${clientId.split("-org-")[0]}-org-${name}`);
      }
      Setting.goToLink(`/login/oauth/authorize?${searchParams.toString()}`);
      return;
    }
    if (Setting.getRoutePath().startsWith("/login/saml/authorize")) {
      Setting.goToLink(`/login/saml/authorize/${name}/${application.name}-org-${name}?${searchParams.toString()}`);
      return;
    }
    if (Setting.getRoutePath().startsWith("/cas")) {
      Setting.goToLink(`/cas/${application.name}-org-${name}/${name}/login?${searchParams.toString()}`);
      return;
    }
    searchParams.set("orgChoiceMode", "None");
    Setting.goToLink(`/login/${name}?${searchParams.toString()}`);
  };

  const refreshInlineCaptcha = () => captchaRef.current?.loadCaptcha();

  /**
   * The magic-link method has no credential to post: the address is mailed a one-time
   * sign-in link that comes back to this page, carrying the request it was asked for.
   */
  const sendMagicLink = (captchaValue?: CaptchaValues) => {
    setLoading(true);
    UserBackend.sendCode(
      captchaValue?.captchaType ?? "none",
      captchaValue?.captchaToken ?? "",
      captchaValue?.clientSecret ?? "",
      "magicLink",
      "",
      username.trim(),
      "email",
      Setting.getApplicationName(application),
      "",
      location.pathname + location.search,
    )
      .then((sent: boolean) => {
        if (sent) {
          setMagicLinkSent(true);
          try {
            localStorage.setItem(getMagicLinkEmailKey(application), username.trim());
          } catch {
            // only a convenience for when the link no longer works
          }
        } else if (Setting.isInlineCaptchaEnabled(application)) {
          refreshInlineCaptcha();
        }
      })
      .finally(() => setLoading(false));
  };

  React.useEffect(() => {
    if (resendMagicLink && username) {
      setResendMagicLink(false);
      requestMagicLink();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [resendMagicLink, username]);

  /** the captcha rules of SendCodeInput, the link is sent the same way a code is */
  const requestMagicLink = () => {
    const sendWithCaptcha = () => {
      // the application asks for a captcha but has no provider to draw one
      if (!getCaptchaProvider(application)) {
        sendMagicLink();
        return;
      }
      if (Setting.isInlineCaptchaEnabled(application)) {
        if (!captchaValues?.captchaType || !captchaValues?.captchaToken) {
          Setting.showMessage("error", i18next.t("general:Please complete the captcha correctly"));
          return;
        }
        sendMagicLink(captchaValues);
        return;
      }
      setCaptchaForMagicLink(true);
      setCaptchaVisible(true);
    };

    const captchaRule = Setting.getCaptchaRule(application);
    if (captchaRule === Setting.CaptchaRule.Always) {
      sendWithCaptcha();
      return;
    }
    if (captchaRule === Setting.CaptchaRule.Dynamic || captchaRule === Setting.CaptchaRule.InternetOnly) {
      AuthBackend.getCaptchaStatus({
        organization: application.organization,
        username: username.trim(),
        application: application.name,
      })
        .then((res: any) => (res.status === "ok" && res.data ? sendWithCaptcha() : sendMagicLink()))
        .catch(() => sendMagicLink());
      return;
    }
    sendMagicLink();
  };

  const doLogin = (values: any) => {
    setLoading(true);
    Setting.setSigninLanguage(Setting.getLanguage());

    // a widget captcha is single-use, so a rejected sign-in needs a fresh one
    const usedInlineCaptcha = Setting.isInlineCaptchaEnabled(application) && captchaValues !== undefined;
    const onRejected = () => {
      if (usedInlineCaptcha && !String(values.signinMethod).includes("Verification code")) {
        refreshInlineCaptcha();
      }
    };

    if (type === "cas") {
      const casParams = Util.getCasParameters();
      AuthBackend.loginCas(values, casParams)
        .then((res: any) => {
          if (res.status === "ok") {
            checkMfa(res, values, casParams, (ok) => handleCasLoginResult(ok, casParams));
          } else {
            Setting.showMessage("error", `${i18next.t("application:Failed to sign in")}: ${res.msg}`);
            onRejected();
          }
        })
        .finally(stopLoading);
      return;
    }

    const oAuthParams = Util.getOAuthGetParameters();
    AuthBackend.login(values, oAuthParams)
      .then((res: any) => {
        if (res.status === "ok" && res.data === NextSignup) {
          goToCodeSignup(res.data2, values.code);
        } else if (res.status === "ok") {
          localStorage.setItem("lastLoginOrg", values?.organization || "");
          checkMfa(res, values, oAuthParams, (ok) => handleLoginResult(ok, values, oAuthParams));
        } else if (values.signinMethod === "Magic link" && !values.username) {
          setMagicLinkErrorCode(res.code ?? "");
          setMagicLinkError(res.msg);
        } else {
          // the owner of a hosted instance tries the email of their Casdoor Cloud account here
          const ownerHint = String(values.username ?? "").includes("@") && showCloudOwnerLink(application) ? ` ${i18next.t("login:cloud-owner-signin-hint")}` : "";
          Setting.showMessage("error", `${i18next.t("application:Failed to sign in")}: ${res.msg}${ownerHint}`);
          if (values.signinMethod === "Magic link") {
            setMagicLinkCode("");
          }
          onRejected();
        }
      })
      .finally(stopLoading);
  };

  /**
   * The code proved an email or phone that has no account: the signup page takes it as
   * verified, with the same code, and asks for the rest of the application's signup items.
   */
  const goToCodeSignup = (address: any, code: string) => {
    const signupUrl = Setting.getSignupLink(application);
    if (!signupUrl?.startsWith("/")) {
      return;
    }
    Setting.storeSigninUrl(application);
    navigate(signupUrl, {state: {verifiedAddress: {...address, code}}});
  };

  /** the user rejected this device-code sign-in from the approval page */
  const cancelDeviceLogin = () => {
    const cancelToken = new URLSearchParams(location.search).get("cancelToken") || "";
    AuthBackend.cancelDeviceLogin(params.userCode, cancelToken)
      .then((res: any) => {
        if (res.status === "ok") {
          setUserCodeStatus("canceled");
        } else {
          Setting.showMessage("error", res.msg || i18next.t("general:Failed to cancel"));
        }
      })
      .catch(() => Setting.showMessage("error", i18next.t("general:Failed to cancel")));
  };

  /** another signed-in device approved the device code, finish the OAuth flow here */
  const completeDeviceLogin = (deviceCode: string) => {
    const oAuthParams = Util.getOAuthGetParameters();
    AuthBackend.completeDeviceLogin(deviceCode, oAuthParams)
      .then((res: any) => {
        if (res.status === "ok") {
          handleLoginResult(res, {type: oAuthParams?.responseType ?? "login"}, oAuthParams);
        } else {
          Setting.showMessage("error", `${i18next.t("application:Failed to sign in")}: ${res.msg}`);
        }
      })
      .catch((err: any) => Setting.showMessage("error", err.message));
  };

  const doWebAuthnLogin = (values: any) => {
    const oAuthParams = Util.getOAuthGetParameters();
    setLoading(true);
    signInWithWebAuthn(application, username, values, oAuthParams)
      .then((res: any) => {
        if (res?.status === "ok") {
          checkMfa(res, values, oAuthParams, (ok) => handleLoginResult(ok, values, oAuthParams));
        } else {
          Setting.showMessage("error", res?.msg);
        }
      })
      .catch((error: any) => {
        Setting.showMessage("error", error.message);
      })
      .finally(stopLoading);
  };

  const checkAgreement = () => {
    if (isSigninAgreementShown(application) && !agreed) {
      Setting.showMessage("error", i18next.t("signup:Please accept the agreement!"));
      return false;
    }
    return true;
  };

  const submit = (e?: React.FormEvent) => {
    e?.preventDefault();
    const found = validateSignin();
    setSigninErrors(Object.fromEntries(Object.keys(found).map((field) => [field, true])));
    const firstError = Object.values(found)[0];
    if (firstError) {
      Setting.showMessage("error", firstError);
      return;
    }
    if (!checkAgreement()) {
      return;
    }
    if (isCodeMethod && codeSentTo === "") {
      codeSender.request();
      return;
    }
    const values = buildValues();
    if (values === null) {
      return;
    }

    if (loginMethod === "magicLink") {
      requestMagicLink();
      return;
    }

    if (loginMethod === "webAuthn") {
      doWebAuthnLogin(values);
      return;
    }

    if (loginMethod === "faceId") {
      // the backend checks the user exists and picks the provider before the camera opens
      setLoading(true);
      fetch(`${Setting.ServerUrl}/api/faceid-signin-begin?owner=${application.organization}&name=${encodeURIComponent(username)}`, {
        method: "GET",
        credentials: "include",
        headers: {"Accept-Language": Setting.getAcceptLanguage()},
      })
        .then((res) => res.json())
        .then((res: any) => {
          if (res.status === "error") {
            setLoading(false);
            Setting.showMessage("error", res.msg);
            return;
          }
          setFaceValues(values);
        });
      return;
    }

    // Password/LDAP sign-in may need a captcha first; the code flow is already
    // rate-limited by the code itself.
    if (loginMethod === "password" || loginMethod === "ldap") {
      const captchaRule = Setting.getCaptchaRule(application);
      if (Setting.isInlineCaptchaEnabled(application)) {
        if (captchaRule === Setting.CaptchaRule.Always && !captchaValues?.captchaToken) {
          Setting.showMessage("error", i18next.t("general:Please complete the captcha correctly"));
          return;
        }
        values.captchaType = captchaValues?.captchaType;
        values.captchaToken = captchaValues?.captchaToken;
        values.clientSecret = captchaValues?.clientSecret;
      } else if (captchaRule === Setting.CaptchaRule.Always) {
        setPendingValues(values);
        setCaptchaVisible(true);
        return;
      } else if (
        captchaRule === Setting.CaptchaRule.Dynamic ||
        captchaRule === Setting.CaptchaRule.InternetOnly
      ) {
        AuthBackend.getCaptchaStatus(values)
          .then((res: any) => {
            if (res.status === "ok" && res.data) {
              setPendingValues(values);
              setCaptchaVisible(true);
            } else {
              doLogin(values);
            }
          })
          .catch(() => doLogin(values));
        return;
      }
    }

    doLogin(values);
  };

  /**
   * The visitor came back from the link in the email: the token is posted as the
   * credential of this sign-in, so MFA, the consent page and every OAuth response type
   * behave exactly as they do for a password sign-in.
   */
  const magicLinkHandled = React.useRef(false);
  React.useEffect(() => {
    if (preview || !application || magicLinkHandled.current) {
      return;
    }
    const searchParams = new URLSearchParams(location.search);
    const token = searchParams.get("magicLinkToken");
    if (!token) {
      return;
    }

    magicLinkHandled.current = true;
    // the token is single use, it has no business staying in the address bar
    searchParams.delete("magicLinkToken");
    const query = searchParams.toString();
    window.history.replaceState(null, "", Setting.withBasePath(`${location.pathname}${query ? `?${query}` : ""}`));

    setMagicLinkVerifying(true);
    doLogin(applyRequestType({
      application: application.name,
      organization: application.organization,
      signinMethod: "Magic link",
      code: token,
      autoSignin: true,
      language: Setting.getLanguage(),
    }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [application, location.search, preview]);

  /**
   * The visitor came back from the certificate sign-in port: its one-time ticket is posted as the credential,
   * like a magic link, so MFA and every response type behave as for a password sign-in.
   */
  const certLoginHandled = React.useRef(false);
  React.useEffect(() => {
    if (preview || !application || certLoginHandled.current) {
      return;
    }
    const searchParams = new URLSearchParams(location.search);
    const token = searchParams.get("certLoginToken");
    const error = searchParams.get("certLoginError");
    if (!token && !error) {
      return;
    }

    certLoginHandled.current = true;
    CertLoginParams.forEach((param) => searchParams.delete(param));
    const query = searchParams.toString();
    window.history.replaceState(null, "", Setting.withBasePath(`${location.pathname}${query ? `?${query}` : ""}`));
    setLoginMethod("certificate");

    if (error) {
      Setting.showMessage("error", error);
      return;
    }
    doLogin(applyRequestType({
      application: application.name,
      organization: application.organization,
      signinMethod: "Certificate",
      code: token,
      autoSignin: true,
      language: Setting.getLanguage(),
    }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [application, location.search, preview]);

  // the device agent is asked to sign each sign-in only for an organization that uses device trust
  React.useEffect(() => {
    enableDeviceAgent(!preview && !!application?.organizationObj?.deviceTrust?.mode);
  }, [application, preview]);

  // A popup host wants to know when the visitor closes the window without signing in.
  React.useEffect(() => {
    const searchParams = new URLSearchParams(location.search);
    if (preview || searchParams.get("popup") !== "1") {
      return;
    }
    const onUnload = () => sendPopupData({type: "windowClosed"}, searchParams.get("redirect_uri") ?? "");
    window.addEventListener("beforeunload", onUnload);
    return () => window.removeEventListener("beforeunload", onUnload);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [location.search]);

  /**
   * The antd page's componentDidUpdate: a visitor already signed in to this
   * organization does not have to touch the form. A silent sign-in reports back to
   * the embedding page, and `enableAutoSignin` submits on its own.
   */
  const autoSignedIn = React.useRef(false);
  React.useEffect(() => {
    if (preview || promptNone || promptLogin || account === undefined) {
      return;
    }
    if (account === null) {
      sendSilentSigninData("user-not-logged-in");
      return;
    }
    if (!application || account.owner !== application.organization || autoSignedIn.current) {
      return;
    }

    // The MFA wizard of a "RequiredMfa" sign-in sent the user back to this very request:
    // carry it on instead of asking for another click on the signed-in box.
    const mfaResumeSignin = sessionStorage.getItem("mfaResumeSignin");
    if (mfaResumeSignin !== null) {
      sessionStorage.removeItem("mfaResumeSignin");
      // a plain /login already moves a signed-in user on to the console
      if (type !== "login" && new URL(withBasePath(mfaResumeSignin), window.location.origin).href === window.location.href) {
        autoSignedIn.current = true;
        loginAsCurrentAccount();
        return;
      }
    }

    const silentSignin = new URLSearchParams(location.search).get("silentSignin");
    if (silentSignin !== null) {
      autoSignedIn.current = true;
      sendSilentSigninData("signing-in");
      loginAsCurrentAccount();
    } else if (application.enableAutoSignin) {
      autoSignedIn.current = true;
      loginAsCurrentAccount();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [account, application, location.search]);

  // Only runs once the application is loaded: getApplicationLogin has then vouched for redirect_uri.
  const promptNoneHandled = React.useRef(false);
  React.useEffect(() => {
    if (!promptNone || !application || account === undefined || promptNoneHandled.current) {
      return;
    }
    promptNoneHandled.current = true;
    if (account === null || account.owner !== application.organization) {
      redirectWithOAuthError("login_required");
      return;
    }

    const values = applyRequestType({
      application: application.name,
      organization: application.organization,
      language: Setting.getLanguage(),
    });
    const oAuthParams = Util.getOAuthGetParameters();
    AuthBackend.login(values, oAuthParams)
      .then((res: any) => {
        if (res.status !== "ok") {
          redirectWithOAuthError(res.data === "login_required" ? "login_required" : "access_denied", res.msg);
        } else if (res.data?.required === true) {
          redirectWithOAuthError("consent_required");
        } else if (interactiveResultHandlers.has(res.data)) {
          redirectWithOAuthError("interaction_required");
        } else {
          handleLoginResult(res, values, oAuthParams);
        }
      })
      .catch(() => redirectWithOAuthError("server_error"));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [promptNone, application, account]);

  // With no form and a single third-party provider there is nothing to choose.
  // The redirect runs once from an effect: doing it in render fired one upstream
  // authorization request per re-render, and the provider consumed the first one.
  const singleProviderAuthUrl = React.useMemo(() => {
    if (!application || preview === "auto" || preview === "theme" || promptNone || application.disableSignin || application.organizationObj?.disableSignin) {
      return null;
    }
    if (Setting.isPasswordEnabled(application) || Setting.isCodeSigninEnabled(application) || Setting.isWebAuthnEnabled(application) || Setting.isLdapEnabled(application) || Setting.isMagicLinkEnabled(application)) {
      return null;
    }
    const visibleOAuthProviderItems = (application.providers ?? []).filter(
      (item: any) => Setting.isProviderVisibleForSignIn(item) && item.provider?.category !== "SAML",
    );
    if (visibleOAuthProviderItems.length !== 1) {
      return null;
    }
    return Provider.getAuthUrl(application, visibleOAuthProviderItems[0].provider, "signin");
  }, [application, preview, promptNone]);
  const singleProviderRedirected = React.useRef(false);
  React.useEffect(() => {
    if (singleProviderAuthUrl === null || singleProviderRedirected.current) {
      return;
    }
    singleProviderRedirected.current = true;
    Setting.goToLink(singleProviderAuthUrl);
  }, [singleProviderAuthUrl]);

  const codeDest = username.trim();
  const codeSender = useSendCode({
    method: "login",
    destType: loginMethod === "verificationCodeEmail" || (loginMethod !== "verificationCodePhone" && codeDest.includes("@")) ? "email" : "phone",
    dest: codeDest,
    countryCode: loginMethod === "verificationCodePhone" ? countryCode : "",
    applicationId: application ? Setting.getApplicationName(application) : "",
    application: application ?? undefined,
    useInlineCaptcha: application ? Setting.isInlineCaptchaEnabled(application) : false,
    captchaValue: captchaValues,
    refreshCaptcha: refreshInlineCaptcha,
    onSent: () => {
      setCodeSentTo(codeDest);
      setCode("");
    },
  });

  // another tab starts over from the address
  React.useEffect(() => {
    setCodeSentTo("");
    setCode("");
  }, [loginMethod]);

  // an organization that offers a single language forces it rather than offering a choice, as the signup page does
  const orgLanguages = application?.organizationObj?.languages as string[] | undefined;
  const forcedLanguage = orgLanguages?.length === 1 && Setting.isSigninItemVisible(application, "Languages") ? orgLanguages[0] : "";
  React.useEffect(() => {
    if (forcedLanguage !== "" && Setting.getLanguage() !== forcedLanguage) {
      Setting.setLanguage(forcedLanguage);
    }
  }, [forcedLanguage]);

  if (saml !== null) {
    return <RedirectForm samlResponse={saml.response} redirectUrl={saml.redirectUrl} relayState={saml.relayState} />;
  }

  if (userCodeStatus === "expired") {
    return (
      <AuthLayout preview={!!preview}>
        <Alert variant="destructive">
          <AlertDescription>{`Code ${i18next.t("subscription:Expired")}`}</AlertDescription>
        </Alert>
      </AuthLayout>
    );
  }

  if (application === undefined) {
    return <AuthLoading preview={!!preview} />;
  }

  if (application === null) {
    return (
      <AuthLayout preview={!!preview}>
        <Alert variant="destructive">
          <AlertDescription>{msg ?? i18next.t("application:Failed to sign in")}</AlertDescription>
        </Alert>
      </AuthLayout>
    );
  }

  if (promptNone) {
    return <AuthLoading application={application} preview={!!preview} />;
  }

  // the token is exchanged as soon as the page has the application, the form is only
  // shown again when that sign-in failed
  const magicLinkPending = !preview && (magicLinkVerifying
    ? loading
    : new URLSearchParams(window.location.search).has("magicLinkToken"));
  if (magicLinkPending) {
    return <AuthLoading application={application} preview={!!preview} />;
  }

  if (magicLinkError !== null) {
    // an expired or used link was a dead end: people clicked the same old link again and again (2026-12)
    const spent = ["magic-link-expired", "magic-link-used", "magic-link-invalid"].includes(magicLinkErrorCode);
    let lastEmail = "";
    try {
      lastEmail = spent ? localStorage.getItem(getMagicLinkEmailKey(application)) ?? "" : "";
    } catch {
      lastEmail = "";
    }
    const backToForm = () => {
      setMagicLinkError(null);
      setMagicLinkErrorCode("");
      if (spent) {
        setLoginMethod("magicLink");
      }
    };
    return (
      <AuthLayout preview={!!preview} application={application}>
        <Alert>
          <AlertDescription>{magicLinkError}</AlertDescription>
        </Alert>
        {lastEmail ? (
          <>
            <Button className="mt-4 w-full" disabled={loading} onClick={() => {
              backToForm();
              setUsername(lastEmail);
              setResendMagicLink(true);
            }}>
              {i18next.t("login:Send a new link to {{email}}", {email: lastEmail})}
            </Button>
            <Button variant="outline" className="mt-2 w-full" onClick={() => {
              backToForm();
              setUsername(lastEmail);
              setMagicLinkCode("");
              setMagicLinkSent(true);
            }}>
              {i18next.t("login:Enter the code from the latest email")}
            </Button>
          </>
        ) : (
          <Button className="mt-4 w-full" onClick={backToForm}>
            {spent ? i18next.t("login:Send a new sign-in link") : i18next.t("login:Sign in again")}
          </Button>
        )}
      </AuthLayout>
    );
  }

  if (magicLinkSent) {
    const signInWithMagicLinkCode = () => {
      if (magicLinkCode.length !== VerificationCodeLength || loading) {
        return;
      }
      doLogin(applyRequestType({
        application: application.name,
        organization: application.organization,
        signinMethod: "Magic link",
        username: username.trim(),
        code: magicLinkCode,
        autoSignin: true,
        language: Setting.getLanguage(),
      }));
    };

    return (
      <AuthLayout preview={!!preview} application={application}>
        <Alert>
          <AlertDescription>{i18next.t("login:A sign-in link and a code have been sent to your email. Open the link in this browser, or enter the code below")}</AlertDescription>
        </Alert>
        <form
          className="mt-4 space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            signInWithMagicLinkCode();
          }}
        >
          <CodeInput
            id="magicLinkCode"
            className="verification-code-input"
            autoFocus
            value={magicLinkCode}
            onChange={setMagicLinkCode}
            onComplete={signInWithMagicLinkCode}
            disabled={loading}
          />
          <Button type="submit" className="w-full" disabled={loading || magicLinkCode.length !== VerificationCodeLength}>
            {i18next.t("login:Sign In")}
          </Button>
        </form>
      </AuthLayout>
    );
  }

  if (mfa !== null) {
    return (
      <AuthLayout preview={!!preview} application={application}>
        <MfaVerify
          formValues={mfa.values}
          authParams={mfa.authParams}
          mfaProps={mfa.props}
          application={application}
          onSuccess={(res) =>
            checkMfa(res, mfa.values, mfa.authParams, (doneRes) =>
              type === "cas"
                ? handleCasLoginResult(doneRes, mfa.authParams)
                : handleLoginResult(doneRes, mfa.values, mfa.authParams),
            )
          }
        />
      </AuthLayout>
    );
  }

  if (userCodeStatus === "canceled") {
    return (
      <AuthLayout preview={!!preview} application={application}>
        <Alert variant="warning">
          <AlertDescription>{i18next.t("login:Device login was canceled")}</AlertDescription>
        </Alert>
      </AuthLayout>
    );
  }

  if (userCodeStatus === "success") {
    return (
      <AuthLayout preview={!!preview} application={application}>
        <Alert>
          <AlertDescription>{i18next.t("application:Logged in successfully")}</AlertDescription>
        </Alert>
      </AuthLayout>
    );
  }

  if (application.disableSignin || application.organizationObj?.disableSignin) {
    return (
      <AuthLayout preview={!!preview} application={application}>
        <Alert variant="warning">
          <AlertDescription>{i18next.t("application:Disable signin")}</AlertDescription>
        </Alert>
      </AuthLayout>
    );
  }

  const captchaProvider = getCaptchaProvider(application);
  const passwordEnabled = Setting.isPasswordEnabled(application);
  const codeEnabled = Setting.isCodeSigninEnabled(application);
  const ldapEnabled = Setting.isLdapEnabled(application);
  const webAuthnEnabled = Setting.isWebAuthnEnabled(application);
  const faceIdEnabled = Setting.isFaceIdEnabled(application);
  const magicLinkEnabled = Setting.isMagicLinkEnabled(application);
  // an application with a Face ID provider lets the backend do the recognition
  const hasFaceIdProvider = (application.providers ?? []).some((item: any) => item.provider?.category === "Face ID");
  const isCodeMethod = (loginMethod ?? "").startsWith("verificationCode");
  // "Email only" and "Phone only" share the "Verification code" tab, but they are
  // different methods: the tab has to lead back to the one the application configured
  const codeMethod = getCodeLoginMethod(application);
  const isPhoneCodeMethod = loginMethod === "verificationCodePhone";
  const activeTab = isCodeMethod ? codeMethod : loginMethod;
  // the application lists its methods in the order it wants them shown, each with
  // its own rule and display name
  const methods = getSigninMethods(application, type);
  const showTabs = methods.length > 1;
  // each block of the form can be hidden from "Signin items" in the application
  const isVisible = (name: string) => Setting.isSigninItemVisible(application, name);
  // the QR panels replace the credential form entirely
  const isPanelMethod = loginMethod === "wechat" || loginMethod === "device" || loginMethod === "certificate";
  // device login is offered next to the form when the application asks for it
  // a guest needs signup to be allowed, Casdoor creates a user for each guest
  const guestSigninOnLoginPage = type !== "device" && !!application.enableGuestSignin && Setting.isSignupAllowed(application);
  const signinAsGuest = () => {
    if (preview) {
      return;
    }
    doLogin(applyRequestType({
      application: application.name,
      organization: application.organization,
      signinMethod: "Guest",
      autoSignin: true,
      language: Setting.getLanguage(),
    }));
  };
  const deviceLoginOnLoginPage = type !== "device" && (application.signinMethods ?? []).some(
    (item: any) => item.name === "Device login" && item.rule === "Login page",
  );
  // the WeChat QR code can sit next to the form instead of replacing it
  const wechatOnLoginPage = (application.signinMethods ?? []).some(
    (item: any) => item.name === "WeChat" && item.rule === "Login page",
  );
  // or behind the panel's corner, from the open platform website app; a phone cannot scan its own screen
  const wechatCornerItem = (application.signinMethods ?? []).some((item: any) => item.name === "WeChat" && item.rule === "Corner") &&
    !navigator.userAgent.includes("MicroMessenger") && !window.matchMedia("(hover: none) and (pointer: coarse)").matches
    ? getVisibleProviders(application, "signin").find((item: any) => item.provider?.type === "WeChat" && !needsWeChatQrDialog(item.provider))
    : undefined;
  const showWechatQr = wechatQrShown && !!wechatCornerItem;
  // without any credential method there is no form, only the providers
  const certLoginEnabled = Setting.isCertLoginEnabled(application);
  const showForm = passwordEnabled || codeEnabled || webAuthnEnabled || ldapEnabled || faceIdEnabled || magicLinkEnabled || certLoginEnabled;

  if (singleProviderAuthUrl !== null) {
    return <AuthLoading application={application} preview={!!preview} />;
  }

  // An application can ask the visitor which organization they belong to before
  // showing the form. Choosing one reloads /login/<org> with the box turned off,
  // exactly as the antd page does.
  const orgChoiceMode = new URLSearchParams(location.search).get("orgChoiceMode") === "None"
    ? "None"
    : application.orgChoiceMode;
  if (type === "login" && (orgChoiceMode === "Select" || orgChoiceMode === "Input")) {
    return (
      <AuthLayout preview={!!preview} application={application}>
        <OrganizationChoiceBox mode={orgChoiceMode} />
      </AuthLayout>
    );
  }

  // Already signed in to this organization: offer the one-click path before the
  // form, which is how an OAuth or device request gets approved.
  const showSignedInBox = !promptLogin && !!account && account.owner === application.organization;
  const accountNameIsGenerated = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(account?.name ?? "");
  const accountTitle: string = account?.displayName || (accountNameIsGenerated ? account?.email || account?.phone : "") || account?.name || "";
  const accountSubtitle: string = [account?.email, account?.phone, accountNameIsGenerated ? "" : account?.name]
    .find((value) => !!value && value !== accountTitle) ?? "";

  // The whole page can be replaced by the application's own markup.
  if (application.signinHtml) {
    return <CustomHtml html={application.signinHtml} trusted={isTrustedApplication(application)} />;
  }

  const signinItems = (application.signinItems ?? []) as any[];
  const hasCodeSigninItem = signinItems.some((item: any) => item.name === "Verification code");

  /**
   * One entry of the application's "Signin items", rendered in the configured
   * order. An item carries its own label, placeholder and custom CSS, and the
   * "Text N" ones carry raw HTML instead of a widget.
   */
  /**
   * The verification-code field, shown once the code has been sent. The application
   * may place it as its own signin item; when it does not, the antd page renders it
   * in the password slot, so a code-based sign-in still has somewhere to type the code.
   */
  const renderCodeInput = (item: any) => (
    <div key={item.name} className="verification-code space-y-2">
      <Label htmlFor="code">{item.label || i18next.t("login:Verification code")}</Label>
      <CodeInput
        id="code"
        className="verification-code-input"
        autoFocus
        value={code}
        onChange={(value) => {
          setCode(value);
          clearError("code");
        }}
        // the last digit signs in by itself, as Enter would
        onComplete={() => {
          if (!loading) {
            submit();
          }
        }}
      />
      {fieldError("code")}
      <div className="flex justify-end">
        <Button
          type="button"
          variant="link"
          className="verification-code-resend h-auto p-0 text-muted-foreground"
          disabled={codeSender.seconds > 0 || codeSender.sending}
          onClick={codeSender.request}
        >
          {codeSender.seconds > 0 ? `${i18next.t("login:Resend code")} (${codeSender.seconds}s)` : i18next.t("login:Resend code")}
        </Button>
      </div>
    </div>
  );

  const renderSigninItem = (item: any) => {
    const key = item.name;
    if (Setting.isCustomFormItem(item)) {
      return item.visible ? <CustomHtml key={key} html={item.customCss} trusted={isTrustedApplication(application)} className="text-center" /> : null;
    }
    // the antd page keeps the auto sign-in checkbox even when the link is hidden
    if (!item.visible && item.name !== "Forgot password?") {
      return null;
    }

    switch (item.name) {
    // Logo and Languages are rendered by AuthLayout, which is told about their
    // visibility, and the browser's own back gesture replaces the back button
    case "Logo":
    case "Languages":
    case "Back button":
      return null;
    case "Signin methods":
      return (
        <React.Fragment key={key}>
          <TrustedDeviceSignin
            application={application}
            onSignin={() =>
              doLogin(applyRequestType({
                application: application.name,
                organization: application.organization,
                signinMethod: "Trusted device",
                autoSignin: true,
                language: Setting.getLanguage(),
              }))
            }
          />
          {showTabs ? (
            <SigninMethodTabs
              className="signin-methods"
              methods={methods}
              value={activeTab}
              onChange={(v) => setLoginMethod(v as LoginMethod)}
            />
          ) : null}
        </React.Fragment>
      );
    case "Select organization":
      return (
        <div key={key} className="login-organization-select">
          <OrganizationSelect value={application.organization} onChange={switchLoginOrganization} />
        </div>
      );
    case "Username":
      if (loginMethod === "wechat") {
        return <WeChatLoginPanel key={key} application={application} />;
      }
      if (loginMethod === "device") {
        return <DeviceLoginPanel key={key} application={application} onSuccess={completeDeviceLogin} />;
      }
      if (loginMethod === "certificate") {
        return <CertLoginPanel key={key} application={application} />;
      }
      if (isCodeMethod && codeSentTo !== "") {
        return (
          <div key={key} className="login-code-sent flex items-center justify-between gap-3 rounded-md border bg-muted/40 px-3 py-2.5 text-sm">
            <div className="min-w-0">
              <div className="text-muted-foreground">{i18next.t("login:Code sent to")}</div>
              <div className="truncate font-medium">{codeSentTo}</div>
            </div>
            <Button
              type="button"
              variant="link"
              className="h-auto shrink-0 p-0"
              onClick={() => {
                setCodeSentTo("");
                setCode("");
                codeSender.resetCountdown();
              }}
            >
              {i18next.t("login:Change")}
            </Button>
          </div>
        );
      }
      if (isPhoneCodeMethod) {
        return (
          <div key={key} className="signin-phone space-y-2">
            <Label htmlFor="username">{item.label || i18next.t("general:Phone")}</Label>
            <div className="flex gap-2">
              <div className="w-28 max-w-[50%] shrink-0">
                <CountryCodeSelect
                  className="px-2"
                  value={countryCode}
                  onChange={setCountryCode}
                  countryCodes={application.organizationObj?.countryCodes}
                />
              </div>
              <Input
                id="username"
                className="login-username-input min-w-0 flex-1"
                autoFocus
                autoComplete="tel"
                placeholder={item.placeholder || i18next.t("general:Phone")}
                value={username}
                onChange={(e) => {
                  setUsername(e.target.value);
                  clearError("username");
                }}
              />
            </div>
            {fieldError("countryCode")}
            {fieldError("username")}
          </div>
        );
      }
      return (
        <div key={key} className="login-username space-y-2">
          <Label htmlFor="username">
            {item.label || (isCodeMethod || loginMethod === "magicLink" ? getUsernameLabel(loginMethod) : i18next.t("signup:Username"))}
          </Label>
          <Input
            id="username"
            className="login-username-input"
            autoFocus
            autoComplete={loginMethod === "magicLink" ? "email" : "username"}
            placeholder={item.placeholder || getUsernameLabel(loginMethod)}
            value={username}
            onChange={(e) => {
              setUsername(e.target.value);
              clearError("username");
            }}
          />
          {fieldError("username")}
        </div>
      );
    case "Verification code":
      if (isPanelMethod || !isCodeMethod || codeSentTo === "") {
        return null;
      }
      return renderCodeInput(item);
    case "Password":
      if (isPanelMethod || loginMethod === "webAuthn" || loginMethod === "faceId" || loginMethod === "magicLink") {
        return null;
      }
      if (isCodeMethod) {
        return hasCodeSigninItem || codeSentTo === "" ? null : renderCodeInput(item);
      }
      return (
        <div key={key} className="login-password space-y-2">
          <Label htmlFor="password">{item.label || i18next.t("general:Password")}</Label>
          <PasswordInput
            id="password"
            className="login-password-input"
            autoComplete="current-password"
            placeholder={item.placeholder}
            value={password}
            onChange={(e) => {
              setPassword(e.target.value);
              clearError("password");
            }}
          />
          {fieldError("password")}
        </div>
      );
    case "Forgot password?":
      if (loginMethod === "magicLink" || (isCodeMethod && codeSentTo === "")) {
        return null;
      }
      // the item's default CSS pins this row at 320px, wider than some panels
      return (
        <div key={key} className="login-forget-password flex max-w-full flex-wrap items-center justify-between gap-x-3 gap-y-2">
          <div className="flex items-center gap-2">
            <Checkbox id="autoSignin" checked={autoSignin} onCheckedChange={(v) => setAutoSignin(v === true)} />
            <Label htmlFor="autoSignin" className="login-auto-signin cursor-pointer text-sm font-normal text-muted-foreground">
              {i18next.t("login:Auto sign in")}
            </Label>
          </div>
          {item.visible ? <ForgetLink application={application} label={item.label} /> : null}
        </div>
      );
    case "Agreement":
      // the agreement was accepted when the code was asked for
      return isSigninAgreementShown(application) && !(isCodeMethod && codeSentTo !== "") ? (
        <AgreementCheckbox key={key} application={application} checked={agreed} onChange={setAgreed} />
      ) : null;
    case "Captcha":
      if (item.rule !== "inline" || !captchaProvider) {
        return null;
      }
      return (
        <CaptchaModal
          key={key}
          noModal
          owner={captchaProvider.owner}
          name={captchaProvider.name}
          isCurrentProvider
          innerRef={captchaRef}
          onUpdateToken={(captchaType, captchaToken, clientSecret) =>
            setCaptchaValues({captchaType, captchaToken, clientSecret})
          }
        />
      );
    case "Login button":
      if (isPanelMethod) {
        return null;
      }
      return (
        <div key={key} className="login-button-box space-y-3">
          <Button type="submit" className="login-button w-full" loading={loading || (isCodeMethod && codeSender.sending)}>
            {isCodeMethod && codeSentTo === ""
              ? i18next.t("code:Get Code")
              : loginMethod === "webAuthn"
                ? i18next.t("login:Sign in with WebAuthn")
                : loginMethod === "faceId"
                  ? i18next.t("login:Sign in with Face ID")
                  : loginMethod === "magicLink"
                    ? i18next.t("login:Send sign-in link")
                    : type === "device"
                      ? i18next.t("login:Approve and sign in")
                      : item.label || i18next.t("login:Sign In")}
          </Button>
          {type === "device" ? (
            <Button type="button" variant="outline" className="w-full" onClick={cancelDeviceLogin}>
              {i18next.t("general:Cancel")}
            </Button>
          ) : null}
          {guestSigninOnLoginPage ? (
            <Button type="button" variant="outline" className="login-guest-button w-full" disabled={loading} onClick={signinAsGuest}>
              {i18next.t("login:Continue as guest")}
            </Button>
          ) : null}
        </div>
      );
    case "Signup link": {
      if (!Setting.isSignupAllowed(application) || application.disableSelfSignup) {
        return null;
      }
      const signupUrl = Setting.getSignupLink(application) ?? "/signup";
      const signupText = item.label || i18next.t("login:sign up now");
      const signupClass = "font-medium text-foreground underline-offset-4 hover:underline";
      return (
        <p key={key} className="login-signup-link pt-1 text-center text-sm text-muted-foreground">
          {item.label ? null : <span className="mr-1">{i18next.t("login:No account?")}</span>}
          {signupUrl.startsWith("/") ? (
            <Link to={signupUrl} onClick={() => Setting.storeSigninUrl(application)} className={signupClass}>{signupText}</Link>
          ) : (
            <a href={signupUrl} onClick={() => Setting.storeSigninUrl(application)} className={signupClass}>{signupText}</a>
          )}
        </p>
      );
    }
    case "Providers":
      if (getVisibleProviders(application, "signin").length === 0) {
        return null;
      }
      return (
        <div key={key} className="space-y-4">
          {showForm ? <AuthDivider /> : null}
          <ProviderButtons
            application={application}
            method="signin"
            rule={Setting.getProvidersRule(application, item)}
            onBeforeClick={checkAgreement}
            onProvider={(providerItem) => {
              if (providerItem.provider?.name !== wechatCornerItem?.provider?.name) {
                return false;
              }
              setWechatQrShown(true);
              return true;
            }}
          />
        </div>
      );
    default:
      return null;
    }
  };

  return (
    <AuthLayout
      preview={preview === "theme" ? "theme" : !!preview}
      application={application}
      hideLogo={!isVisible("Logo")}
      hideLanguages={!isVisible("Languages") || forcedLanguage !== ""}
      corner={wechatCornerItem ? <QrCornerSwitch showingQr={showWechatQr} onClick={() => setWechatQrShown(!showWechatQr)} /> : null}
    >
      {showWechatQr ? <WeChatQrConnectPanel application={application} provider={wechatCornerItem.provider} /> : null}
      {/* hidden rather than unmounted, so what the visitor typed is still there on the way back */}
      <div className="space-y-6" hidden={showWechatQr}>
        {/* each item styles itself; a "Text N" item holds HTML, not CSS */}
        {signinItems.map((item: any) =>
          Setting.isCustomFormItem(item) ? null : <CustomStyle key={`css-${item.name}`} css={item.customCss} />,
        )}

        {type === "device" && params.userCode ? (
          <div className="space-y-1 rounded-lg border bg-muted/50 p-4 text-center">
            <div className="text-sm text-muted-foreground">{i18next.t("login:Confirmation code")}</div>
            <div className="font-mono text-2xl font-semibold tracking-[0.2em]">{params.userCode}</div>
          </div>
        ) : null}

        {showSignedInBox ? (
          <div className="space-y-3">
            <p className="text-sm text-muted-foreground">
              {type === "device"
                ? i18next.t("login:Continue with your current account to approve this sign-in")
                : i18next.t("login:Continue with")}
            </p>
            <Button
              type="button"
              variant="outline"
              className="h-14 w-full justify-start gap-3 px-3 text-left"
              onClick={loginAsCurrentAccount}
            >
              <Avatar className="h-8 w-8">
                {Setting.getEffectiveAvatarUrl(account) ? (
                  <AvatarImage src={Setting.getEffectiveAvatarUrl(account)} alt={accountTitle} />
                ) : null}
                <AvatarFallback style={{backgroundColor: Setting.getAvatarColor(account.name), color: "#fff"}}>
                  {(accountTitle || "?").charAt(0).toUpperCase()}
                </AvatarFallback>
              </Avatar>
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate font-medium">{accountTitle}</span>
                {accountSubtitle ? <span className="truncate text-xs text-muted-foreground">{accountSubtitle}</span> : null}
              </span>
            </Button>
            <AuthDivider label={i18next.t("login:Or sign in with another account")} />
          </div>
        ) : null}

        {showForm ? (
          <form className="space-y-4" onSubmit={submit}>
            {signinItems.map(renderSigninItem)}
            {isCodeMethod ? codeSender.captchaModal : null}
          </form>
        ) : !Setting.hasAnySigninMethod(application) ? (
          <div className="space-y-4">
            <Alert variant="warning">
              <AlertDescription>{i18next.t("login:No sign-in method is enabled for this application. Please contact the administrator.")}</AlertDescription>
            </Alert>
            {signinItems.filter((item: any) => item.name === "Signup link").map(renderSigninItem)}
          </div>
        ) : (
          <div className="space-y-4">
            <p className="text-sm text-muted-foreground">
              {i18next.t("login:To access")}&nbsp;
              <a
                target="_blank"
                rel="noreferrer"
                href={application.homepageUrl}
                className="font-medium text-foreground underline-offset-4 hover:underline"
              >
                {application.displayName}
              </a>
            </p>
            {signinItems
              .filter((item: any) => item.name === "Providers" || item.name === "Signup link")
              .map(renderSigninItem)}
          </div>
        )}

        {showOtherOrganizationLink ? (
          <p className="text-center text-sm">
            <button
              type="button"
              className="text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
              onClick={signInToOtherOrganization}
            >
              {i18next.t("login:Sign in to another organization")}
            </button>
          </p>
        ) : null}

        {wechatOnLoginPage ? (
          <div className="space-y-4">
            <AuthDivider />
            <WeChatLoginPanel application={application} showHint />
          </div>
        ) : null}

        {deviceLoginOnLoginPage ? (
          <div className="space-y-4">
            <AuthDivider />
            <DeviceLoginPanel application={application} onSuccess={completeDeviceLogin} />
          </div>
        ) : null}

        {preview === "auto" || preview === "theme" ? null : <GoogleOneTap application={application} />}

        {faceValues !== null ? (
          <React.Suspense fallback={null}>
            {hasFaceIdProvider ? (
              <FaceRecognitionCommonModal
                visible={true}
                onOk={(faceIdImage) => {
                  doLogin({...faceValues, faceIdImage});
                  setFaceValues(null);
                }}
                onCancel={() => {
                  setFaceValues(null);
                  setLoading(false);
                }}
              />
            ) : (
              <FaceRecognitionModal
                visible={true}
                onOk={(faceId) => {
                  doLogin({...faceValues, faceId});
                  setFaceValues(null);
                }}
                onCancel={() => {
                  setFaceValues(null);
                  setLoading(false);
                }}
              />
            )}
          </React.Suspense>
        ) : null}

        {captchaProvider && !Setting.isInlineCaptchaEnabled(application) ? (
          <CaptchaModal
            owner={captchaProvider.owner}
            name={captchaProvider.name}
            visible={captchaVisible}
            isCurrentProvider
            innerRef={captchaRef}
            onOk={(captchaType, captchaToken, clientSecret) => {
              setCaptchaVisible(false);
              if (captchaForMagicLink) {
                setCaptchaForMagicLink(false);
                sendMagicLink({captchaType, captchaToken, clientSecret});
                return;
              }
              doLogin({...pendingValues, captchaType, captchaToken, clientSecret});
            }}
            onCancel={() => {
              setCaptchaVisible(false);
              setCaptchaForMagicLink(false);
              setLoading(false);
            }}
          />
        ) : null}
      </div>
    </AuthLayout>
  );
}
