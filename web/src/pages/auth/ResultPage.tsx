import * as React from "react";
import i18next from "i18next";
import {CheckCircle2, Clock} from "lucide-react";
import {useLocation, useParams} from "react-router-dom";
import {Button} from "@/components/ui/button";
import {Loading} from "@/components/common/Loading";
import {AuthLayout} from "@/components/auth/AuthLayout";
import {useAccount} from "@/hooks/use-account";
import {authConfig} from "@/auth/Auth";
import * as ApplicationBackend from "@/backend/ApplicationBackend";
import * as Setting from "@/lib/setting";

export default function ResultPage() {
  const params = useParams();
  const location = useLocation();
  const {account} = useAccount();
  const [application, setApplication] = React.useState<any>(undefined);
  const username = (location.state as any)?.username ?? "";
  const pendingApproval = (location.state as any)?.pendingApproval === true;

  const applicationName = params.applicationName ?? authConfig.appName;

  React.useEffect(() => {
    ApplicationBackend.getApplication("admin", applicationName)
      .then((res: any) => {
        setApplication(res.status === "ok" ? res.data : null);
      })
      .catch(() => setApplication(null));
  }, [applicationName]);

  if (application === undefined) {
    return <Loading className="min-h-screen" />;
  }

  // the stored URL carries the OAuth params; without one, back to the application
  const signinUrl = Setting.getStoredSigninUrl(application) ||
    (application && authConfig.appName !== application.name
      ? Setting.getLoginLink(application)
      : (account ? "/" : "/login"));

  return (
    <AuthLayout application={application}>
      <div className="space-y-4 text-center">
        {pendingApproval ? (
          <>
            <Clock className="mx-auto h-12 w-12 text-warning" />
            <h1 className="text-xl font-semibold">{i18next.t("signup:Your account has been created!")}</h1>
            <p className="text-sm text-muted-foreground">{i18next.t("signup:You can sign in after the administrator approves your account")}</p>
          </>
        ) : (
          <>
            <CheckCircle2 className="mx-auto h-12 w-12 text-success" />
            <h1 className="text-xl font-semibold">{i18next.t("signup:Your account has been created!")}</h1>
            <p className="text-sm text-muted-foreground">{i18next.t("signup:Please click the below button to sign in")}</p>
          </>
        )}
        {username ? <p className="text-sm font-medium">{username}</p> : null}
        <Button className="w-full" onClick={() => Setting.goToLink(signinUrl)}>
          {i18next.t("login:Sign In")}
        </Button>
      </div>
    </AuthLayout>
  );
}
