import * as React from "react";
import i18next from "i18next";
import {Button} from "@/components/ui/button";
import {Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle} from "@/components/ui/dialog";
import {Input} from "@/components/ui/input";
import {ConfirmButton} from "@/components/common/ConfirmButton";
import {TotpMfaType} from "@/components/auth/mfa/constants";
import * as Obfuscator from "@/auth/Obfuscator";
import * as MfaBackend from "@/backend/MfaBackend";
import * as Setting from "@/lib/setting";

type ProofMethod = "password" | "passcode" | "recoveryCode";

interface DisableMfaButtonProps {
  user: any;
  organization: any;
  isSelf: boolean;
  mfaItems: any[];
  onDisabled: (mfaItems: any[]) => void;
}

/**
 * Disables all MFA factors of a user. Users disabling their own MFA must prove it is
 * them with the password, an authenticator code or a recovery code; an admin resetting
 * another user's MFA (e.g. a locked-out user) is only asked to confirm.
 */
export function DisableMfaButton({user, organization, isSelf, mfaItems, onDisabled}: DisableMfaButtonProps) {
  const [open, setOpen] = React.useState(false);
  const [submitting, setSubmitting] = React.useState(false);
  const [value, setValue] = React.useState("");

  const methods: ProofMethod[] = [];
  if (user.password !== "" || user.ldap !== "") {
    methods.push("password");
  }
  if (mfaItems.some((item: any) => item.mfaType === TotpMfaType && item.enabled)) {
    methods.push("passcode");
  }
  methods.push("recoveryCode");
  const [method, setMethod] = React.useState<ProofMethod>(methods[0]);

  const labels: Record<ProofMethod, string> = {
    password: i18next.t("general:Password"),
    passcode: i18next.t("mfa:Authenticator code"),
    recoveryCode: i18next.t("mfa:Recovery code"),
  };

  const deleteMfa = (proof: Record<string, string>) => {
    setSubmitting(true);
    return MfaBackend.DeleteMfa({owner: user.owner, name: user.name, ...proof})
      .then((res: any) => {
        if (res.status === "ok") {
          Setting.showMessage("success", i18next.t("general:Successfully deleted"));
          onDisabled(res.data ?? []);
          close();
        } else {
          Setting.showMessage("error", `${i18next.t("general:Failed to delete")}: ${res.msg}`);
        }
      })
      .finally(() => setSubmitting(false));
  };

  const close = () => {
    setOpen(false);
    setValue("");
  };

  const handleOk = () => {
    let proof = value.trim();
    if (proof === "") {
      Setting.showMessage("error", i18next.t("user:Empty input!"));
      return;
    }
    if (method === "password") {
      proof = value;
      if (organization?.passwordObfuscatorType && organization.passwordObfuscatorType !== "Plain") {
        const [cipher, error] = Obfuscator.encryptByPasswordObfuscator(organization.passwordObfuscatorType, organization.passwordObfuscatorKey, proof);
        if (error) {
          Setting.showMessage("error", error);
          return;
        }
        proof = cipher;
      }
    }
    deleteMfa({[method]: proof});
  };

  if (!isSelf) {
    return (
      <ConfirmButton
        variant="destructive"
        size="sm"
        loading={submitting}
        title={`${i18next.t("general:Sure to disable")}?`}
        description={i18next.t("mfa:Multi-factor authentication")}
        onConfirm={() => deleteMfa({})}
      >
        {i18next.t("general:Disable")}
      </ConfirmButton>
    );
  }

  return (
    <>
      <Button variant="destructive" size="sm" onClick={() => setOpen(true)}>
        {i18next.t("general:Disable")}
      </Button>
      <Dialog open={open} onOpenChange={(next) => (next ? setOpen(true) : close())}>
        <DialogContent className="sm:max-w-[480px]">
          <DialogHeader>
            <DialogTitle>{i18next.t("mfa:Confirm it is you to disable multi-factor authentication")}</DialogTitle>
          </DialogHeader>
          <div className="space-y-3">
            {methods.length > 1 ? (
              <div className="flex flex-wrap gap-2">
                {methods.map((m) => (
                  <Button
                    key={m}
                    size="sm"
                    variant={m === method ? "default" : "outline"}
                    onClick={() => {
                      setMethod(m);
                      setValue("");
                    }}
                  >
                    {labels[m]}
                  </Button>
                ))}
              </div>
            ) : null}
            <Input
              type={method === "password" ? "password" : "text"}
              autoComplete={method === "password" ? "current-password" : "one-time-code"}
              inputMode={method === "passcode" ? "numeric" : undefined}
              value={value}
              placeholder={labels[method]}
              onChange={(e) => setValue(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  handleOk();
                }
              }}
            />
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={close}>{i18next.t("general:Cancel")}</Button>
            <Button variant="destructive" loading={submitting} onClick={handleOk}>{i18next.t("general:Disable")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
