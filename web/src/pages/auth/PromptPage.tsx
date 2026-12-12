import * as React from "react";
import i18next from "i18next";
import {useNavigate, useParams, useSearchParams} from "react-router-dom";
import {Alert, AlertDescription} from "@/components/ui/alert";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Label} from "@/components/ui/label";
import {CountryCodeSelect} from "@/components/common/CountryCodeSelect";
import {Loading} from "@/components/common/Loading";
import {RegionSelect} from "@/components/common/RegionSelect";
import {AuthLayout} from "@/components/auth/AuthLayout";
import {SendCodeInput} from "@/components/auth/SendCodeInput";
import {AffiliationAddressSelect, AffiliationField, useAffiliation} from "@/components/user/AffiliationSelect";
import {ThirdPartyLogins} from "@/components/user/OAuthWidget";
import {useAccount} from "@/hooks/use-account";
import {authConfig} from "@/auth/Auth";
import * as Util from "@/auth/Util";
import * as ApplicationBackend from "@/backend/ApplicationBackend";
import * as UserBackend from "@/backend/UserBackend";
import * as Setting from "@/lib/setting";

/**
 * Collects what an application marks as "prompted" after sign-in — the third-party
 * accounts it wants bound plus the profile fields it still needs — then continues
 * the OAuth redirect it was interrupted from.
 */
const RequiredContactMessages: Record<string, string> = {
  "Phone": "application:Verify your phone number to continue",
  "Email": "application:Verify your email to continue",
  "Phone or Email": "application:Verify your phone number or email to continue",
  "Phone and Email": "application:Verify your phone number and email to continue",
};

export default function PromptPage({application: applicationProp}: {application?: any} = {}) {
  const params = useParams();
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const {account, reload} = useAccount();

  const applicationName = params.applicationName ?? authConfig.appName;
  const [application, setApplication] = React.useState<any>(undefined);
  const [user, setUser] = React.useState<any>(null);
  const [savedUser, setSavedUser] = React.useState<any>(null);
  const [emailCode, setEmailCode] = React.useState("");
  const [phoneCode, setPhoneCode] = React.useState("");
  const [saving, setSaving] = React.useState(false);
  // the new phone or email belongs to another account, which this one is merged into once it is verified
  const [mergeType, setMergeType] = React.useState("");
  // the provider of the sign-in requires a verified phone or email before the application gets a code
  const requiredContact = searchParams.get("contact") ?? "";

  React.useEffect(() => {
    // the application editor's preview hands its own object over
    if (applicationProp) {
      setApplication(applicationProp);
      return;
    }
    ApplicationBackend.getApplication("admin", applicationName)
      .then((res: any) => setApplication(res.status === "ok" ? res.data : null))
      .catch(() => setApplication(null));
  }, [applicationName, applicationProp]);

  const loadUser = React.useCallback(() => {
    if (!account) {
      return;
    }
    UserBackend.getUser(account.owner, account.name).then((res: any) => {
      if (res.status === "ok") {
        setUser(res.data);
        setSavedUser(res.data);
      }
    });
  }, [account]);

  React.useEffect(loadUser, [loadUser]);

  const affiliation = useAffiliation(application, user);

  // update-user drops email and phone for a non-admin, so a new one is confirmed with a code
  // through /api/reset-email-or-phone, the same way the account page changes them
  const emailChanged = (user?.email ?? "") !== (savedUser?.email ?? "");
  const phoneChanged = (user?.phone ?? "") !== (savedUser?.phone ?? "");
  const defaultCountryCode = application?.organizationObj?.countryCodes?.[0] ?? "";
  const phoneCountryCode = user?.countryCode || defaultCountryCode;
  const contactNeedsPhone = requiredContact.includes("Phone");
  const contactNeedsEmail = requiredContact.includes("Email");
  const phoneVerified = !phoneChanged && !!savedUser?.phone && !!savedUser?.phoneVerified;
  const emailVerified = !emailChanged && !!savedUser?.email && !!savedUser?.emailVerified;
  // an unverified phone or email the sign-in requires is confirmed with a code even when it is unchanged
  const phoneNeedsCode = phoneChanged || (contactNeedsPhone && !phoneVerified && (user?.phone ?? "") !== "");
  const emailNeedsCode = emailChanged || (contactNeedsEmail && !emailVerified && (user?.email ?? "") !== "");
  const contactAnswered = Setting.isRequiredContactMet(
    requiredContact,
    phoneVerified || (phoneNeedsCode && phoneCode !== "" && Setting.isValidPhone(user?.phone ?? "", phoneCountryCode)),
    emailVerified || (emailNeedsCode && emailCode !== "" && Setting.isValidEmail(user?.email ?? "")),
  );

  React.useEffect(() => {
    setMergeType("");
    const changed = phoneChanged && Setting.isValidPhone(user?.phone ?? "", phoneCountryCode) ? "phone" :
      emailChanged && Setting.isValidEmail(user?.email ?? "") ? "email" : "";
    if (changed === "") {
      return;
    }
    let active = true;
    const timer = setTimeout(() => {
      const dest = changed === "phone" ? user.phone : user.email;
      UserBackend.checkUserMerge(changed, dest, phoneCountryCode, "other").then((res: any) => {
        if (active && res.status === "ok" && res.data === "merge") {
          setMergeType(changed);
        }
      });
    }, 400);
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [phoneChanged, emailChanged, user?.phone, user?.email, phoneCountryCode]);

  // the session could not get a code before the contact was verified, the sign-in page gets it now
  const resumeSignin = () => {
    const signinUrl = sessionStorage.getItem("signinUrl");
    sessionStorage.removeItem("signinUrl");
    if (signinUrl) {
      Setting.goToLink(`${signinUrl}${signinUrl.includes("?") ? "&" : "?"}silentSignin=1`);
      return;
    }
    finishAndJump();
  };

  const finishAndJump = (newCode = "") => {
    const redirectUri = searchParams.get("redirectUri");
    const code = newCode || searchParams.get("code");
    const state = searchParams.get("state");
    if (redirectUri !== null && code !== null && state !== null) {
      Util.sendOAuthResponse({redirectUri, state, responseMode: searchParams.get("responseMode") ?? ""}, {code});
      return;
    }
    const signinUrl = searchParams.get("oauth") === "true" ? sessionStorage.getItem("signinUrl") : null;
    if (signinUrl) {
      Setting.goToLink(signinUrl);
      return;
    }
    const loginLink = Setting.getLoginLink(application);
    if (loginLink.startsWith("http://") || loginLink.startsWith("https://")) {
      Setting.goToLink(loginLink);
    } else {
      navigate(loginLink);
    }
  };

  if (application === undefined || (account && user === null)) {
    return <Loading className="min-h-screen" />;
  }

  // Nothing is prompted, so the visitor should never have landed here.
  if (application && !Setting.hasPromptPage(application) && requiredContact === "") {
    return (
      <AuthLayout preview={!!applicationProp} application={application}>
        <div className="space-y-4">
          <Alert variant="warning">
            <AlertDescription>{i18next.t("application:You are unexpected to see this prompt page")}</AlertDescription>
          </Alert>
          <Button className="w-full" onClick={() => finishAndJump()}>
            {i18next.t("login:Sign In")}
          </Button>
        </div>
      </AuthLayout>
    );
  }

  const update = (fields: Record<string, any>) => setUser((prev: any) => ({...prev, ...fields}));

  // finishes on the kept account: it gets the authorization code, or still has to fill in what it lacks
  const mergeAndContinue = async() => {
    const mergeRes: any = await UserBackend.mergeUser({
      type: mergeType,
      dest: mergeType === "phone" ? user.phone : user.email,
      countryCode: phoneCountryCode,
      code: mergeType === "phone" ? phoneCode : emailCode,
      keep: "other",
      oauthCode: searchParams.get("code") ?? "",
      redirectUri: searchParams.get("redirectUri") ?? "",
      state: searchParams.get("state") ?? "",
    });
    if (mergeRes.status !== "ok") {
      Setting.showMessage("error", mergeRes.msg);
      return;
    }
    Setting.showMessage("success", i18next.t("user:Accounts merged successfully"));
    if (requiredContact !== "") {
      resumeSignin();
      return;
    }

    const [owner, name] = String(mergeRes.data2).split("/");
    const userRes: any = await UserBackend.getUser(owner, name);
    if (userRes.status === "ok" && !Setting.isPromptAnswered(userRes.data, application)) {
      const nextParams = new URLSearchParams(searchParams);
      if (mergeRes.data) {
        nextParams.set("code", mergeRes.data);
      }
      setSearchParams(nextParams, {replace: true});
      setMergeType("");
      setPhoneCode("");
      setEmailCode("");
      await reload();
      return;
    }
    finishAndJump(mergeRes.data);
  };

  const submit = async() => {
    setSaving(true);
    try {
      const res: any = await UserBackend.updateUser(user.owner, user.name, {
        ...Setting.deepCopy(user),
        email: savedUser.email,
        phone: savedUser.phone,
        countryCode: savedUser.countryCode,
      });
      if (res.status !== "ok") {
        Setting.showMessage("error", res.msg);
        return;
      }
      for (const [needsCode, dest, destType, code] of [
        [emailNeedsCode, user.email, "email", emailCode],
        [phoneNeedsCode, user.phone, "phone", phoneCode],
      ]) {
        // with "Phone or Email" the other one may be left unverified
        if (!needsCode || code === "" || destType === mergeType) {
          continue;
        }
        const resetRes: any = await UserBackend.resetEmailOrPhone(dest, destType, code, phoneCountryCode);
        if (resetRes.status !== "ok") {
          Setting.showMessage("error", resetRes.msg);
          return;
        }
      }
      if (mergeType !== "") {
        await mergeAndContinue();
        return;
      }
      Setting.showMessage("success", i18next.t("general:Successfully saved"));
      if (requiredContact !== "") {
        resumeSignin();
        return;
      }
      reload();
      finishAndJump();
    } catch (error) {
      Setting.showMessage("error", `${i18next.t("general:Failed to connect to server")}: ${error}`);
    } finally {
      setSaving(false);
    }
  };

  const renderEmailField = (item: any) => (
    <div key="Email" className="space-y-2">
      <Label htmlFor="email">{item?.label || i18next.t("general:Email")}</Label>
      <Input
        id="email"
        type="email"
        autoComplete="email"
        placeholder={item?.placeholder}
        value={user?.email ?? ""}
        onChange={(e) => update({email: e.target.value})}
      />
      {emailNeedsCode ? (
        <SendCodeInput
          value={emailCode}
          onChange={setEmailCode}
          method="reset"
          destType="email"
          dest={user?.email ?? ""}
          disabled={!Setting.isValidEmail(user?.email ?? "")}
          application={application}
          applicationId={Setting.getApplicationName(application)}
        />
      ) : null}
      {mergeType === "email" ? (
        <p className="text-sm text-muted-foreground">{i18next.t("user:It already belongs to another account. Once it is verified, you continue with that account, and the account you are signed in with is merged into it and deleted.")}</p>
      ) : null}
    </div>
  );

  const renderPhoneField = (item: any) => (
    <div key="Phone" className="space-y-2">
      <Label htmlFor="phone">{item?.label || i18next.t("general:Phone")}</Label>
      <div className="flex gap-2">
        <div className="w-28 max-w-[50%] shrink-0">
          <CountryCodeSelect
            className="px-2"
            value={phoneCountryCode}
            onChange={(value) => update({countryCode: value})}
            countryCodes={application?.organizationObj?.countryCodes}
          />
        </div>
        <Input
          id="phone"
          className="min-w-0 flex-1"
          autoComplete="tel"
          placeholder={item?.placeholder}
          value={user?.phone ?? ""}
          // an account a provider created has no calling code yet
          onChange={(e) => update({phone: e.target.value, countryCode: phoneCountryCode})}
        />
      </div>
      {phoneNeedsCode ? (
        <SendCodeInput
          value={phoneCode}
          onChange={setPhoneCode}
          method="reset"
          destType="phone"
          dest={user?.phone ?? ""}
          countryCode={phoneCountryCode}
          disabled={!Setting.isValidPhone(user?.phone ?? "", phoneCountryCode)}
          application={application}
          applicationId={Setting.getApplicationName(application)}
        />
      ) : null}
      {mergeType === "phone" ? (
        <p className="text-sm text-muted-foreground">{i18next.t("user:It already belongs to another account. Once it is verified, you continue with that account, and the account you are signed in with is merged into it and deleted.")}</p>
      ) : null}
    </div>
  );

  const promptedItems = (application?.signupItems ?? []).filter((item: any) => Setting.isSignupItemPrompted(item));
  const hasPromptedProviders = (application?.providers ?? []).some((item: any) => Setting.isProviderPrompted(item));
  // "Binding providers" only fits a page that asks for nothing but third-party accounts
  const hasPromptedFields = promptedItems.some((item: any) => Setting.PromptedSignupItemFields[item.name] !== undefined) ||
    Setting.isAffiliationPrompted(application);

  return (
    <AuthLayout preview={!!applicationProp} application={application}>
      <div className="space-y-5">
        {hasPromptedFields || requiredContact !== "" ? (
          <div className="space-y-1 text-center">
            <h1 className="text-lg font-semibold">{i18next.t("application:Complete your account")}</h1>
            <p className="text-sm text-muted-foreground">{i18next.t("application:Fill in the information below to continue")}</p>
          </div>
        ) : (
          <h1 className="text-center text-lg font-semibold">{i18next.t("application:Binding providers")}</h1>
        )}

        {RequiredContactMessages[requiredContact] ? (
          <Alert>
            <AlertDescription>{i18next.t(RequiredContactMessages[requiredContact])}</AlertDescription>
          </Alert>
        ) : null}

        {hasPromptedProviders && user ? (
          <ThirdPartyLogins
            user={user}
            application={application}
            account={account}
            filter={(providerItem: any) => Setting.isProviderPrompted(providerItem)}
            onUnlinked={loadUser}
          />
        ) : null}

        {Setting.isAffiliationPrompted(application) ? (
          <div className="space-y-3">
            {affiliation.enabled ? (
              <div className="space-y-2">
                <Label>{i18next.t("user:Address")}</Label>
                <AffiliationAddressSelect
                  value={user?.address}
                  options={affiliation.addressOptions}
                  onChange={(value) => {
                    // a new address invalidates the affiliation picked under the old one
                    update({address: value, affiliation: "", score: 0});
                    affiliation.loadAffiliationOptions(value);
                  }}
                />
              </div>
            ) : null}
            <div className="space-y-2">
              <Label>{i18next.t("user:Affiliation")}</Label>
              <AffiliationField
                enabled={affiliation.enabled}
                value={user?.affiliation}
                options={affiliation.affiliationOptions}
                onChange={(name, score) =>
                  score === undefined ? update({affiliation: name}) : update({affiliation: name, score})
                }
              />
            </div>
          </div>
        ) : null}

        {promptedItems.map((item: any) => {
          if (item.name === "Country/Region") {
            return (
              <div key={item.name} className="space-y-2">
                <Label>{i18next.t("user:Country/Region")}</Label>
                <RegionSelect value={user?.region ?? ""} onChange={(value) => update({region: value})} />
              </div>
            );
          }
          if (item.name === "Display name") {
            const realName = item.rule === "Real name";
            return (
              <div key={item.name} className="space-y-2">
                <Label htmlFor="displayName">{item.label || (realName ? i18next.t("application:Real name") : i18next.t("general:Display name"))}</Label>
                <Input
                  id="displayName"
                  placeholder={item.placeholder}
                  value={user?.displayName ?? ""}
                  onChange={(e) => update({displayName: e.target.value})}
                />
                {realName && !Setting.isValidRealName(user?.displayName) ? (
                  <p className="text-xs text-destructive">{i18next.t("user:Please enter your real name")}</p>
                ) : null}
              </div>
            );
          }
          if (item.name === "Email") {
            return renderEmailField(item);
          }
          if (item.name === "Phone") {
            return renderPhoneField(item);
          }
          return null;
        })}

        {contactNeedsPhone && !promptedItems.some((item: any) => item.name === "Phone") ? renderPhoneField(undefined) : null}
        {contactNeedsEmail && !promptedItems.some((item: any) => item.name === "Email") ? renderEmailField(undefined) : null}

        <Button
          className="w-full"
          loading={saving}
          disabled={saving || !Setting.isPromptAnswered(user, application) || !contactAnswered || (emailChanged && emailCode === "") || (phoneChanged && phoneCode === "")}
          onClick={submit}
        >
          {mergeType !== "" ? i18next.t("user:Merge accounts and continue") : i18next.t("code:Submit and complete")}
        </Button>
      </div>
    </AuthLayout>
  );
}
