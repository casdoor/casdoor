import * as React from "react";
import i18next from "i18next";
import {ArrowRight, ArrowUpRight, CheckCircle2, Circle, X} from "lucide-react";
import {Link} from "react-router-dom";
import {Button} from "@/components/ui/button";
import {Card, CardContent, CardHeader, CardTitle} from "@/components/ui/card";
import * as ApplicationBackend from "@/backend/ApplicationBackend";
import * as OrganizationBackend from "@/backend/OrganizationBackend";

const hiddenKey = "dashboardGetStartedHidden";

// the callback a new application starts with, which no real app uses
const placeholderRedirectUris = ["http://localhost:9000/callback"];

function isHidden() {
  try {
    return localStorage.getItem(hiddenKey) === "true";
  } catch {
    return false;
  }
}

function hide() {
  try {
    localStorage.setItem(hiddenKey, "true");
  } catch {
    // only a convenience
  }
}

function hasRealCallback(application: any) {
  const uris: string[] = Array.isArray(application?.redirectUris) ? application.redirectUris : [];
  return uris.some((uri) => uri.trim() !== "" && !placeholderRedirectUris.includes(uri.trim()));
}

/**
 * What to do first in a Casdoor that only has its built-in organization: a new admin found only statistics of zeros
 * here, went through the menu one page after another and left (2026-12-25). Each step is checked from the data, and
 * the card goes away once there is an organization and an application with a real callback.
 */
export function GetStartedCard({organizationCount, applicationCount, onShownChange}: {
  organizationCount: number;
  applicationCount: number;
  onShownChange?: (shown: boolean) => void;
}) {
  const [hidden, setHidden] = React.useState(isHidden);
  const [state, setState] = React.useState<{organization: boolean; application: boolean} | null>(null);
  // a Casdoor with more than a few of them is past its first steps, the lists are not read at all
  const fresh = organizationCount <= 3 && applicationCount <= 5;

  React.useEffect(() => {
    if (hidden || !fresh) {
      return;
    }
    Promise.all([
      OrganizationBackend.getOrganizationNames("admin"),
      ApplicationBackend.getApplications("admin", 1, 20),
    ]).then(([organizations, applications]) => {
      if (organizations?.status !== "ok" || applications?.status !== "ok") {
        return;
      }
      const ownOrganizations = (organizations.data ?? []).filter((item: any) => item.name !== "built-in");
      const ownApplications = (applications.data ?? []).filter((item: any) => item.organization !== "built-in");
      setState({
        organization: ownOrganizations.length > 0,
        application: ownApplications.some(hasRealCallback),
      });
    }).catch(() => {
      // the card is only a help
    });
  }, [hidden, fresh]);

  const shown = !hidden && fresh && state !== null && !(state.organization && state.application);
  React.useEffect(() => {
    onShownChange?.(shown);
  }, [shown, onShownChange]);

  if (!shown || !state) {
    return null;
  }

  const steps = [
    {
      key: "organization",
      done: state.organization,
      title: i18next.t("home:Create an organization for your users"),
      text: i18next.t("home:get-started-organization-hint"),
      action: <Button size="sm" asChild><Link to="/organizations">{i18next.t("home:Create organization")}<ArrowRight /></Link></Button>,
    },
    {
      key: "application",
      done: state.application,
      title: i18next.t("home:Add an application with your app's callback URL"),
      text: i18next.t("home:get-started-application-hint"),
      action: <Button size="sm" variant={state.organization ? "default" : "outline"} asChild><Link to="/applications">{i18next.t("home:Add application")}<ArrowRight /></Link></Button>,
    },
    {
      key: "connect",
      done: false,
      title: i18next.t("home:Connect your app"),
      text: i18next.t("home:get-started-connect-hint"),
      action: (
        <Button size="sm" variant="outline" asChild>
          <a href="https://casdoor.ai/docs/how-to-connect/overview" target="_blank" rel="noreferrer">{i18next.t("home:Integration guides")}<ArrowUpRight /></a>
        </Button>
      ),
    },
  ];
  const doneCount = steps.filter((step) => step.done).length;

  return (
    <Card>
      <CardHeader className="flex flex-row items-start justify-between gap-4 space-y-0">
        <div className="space-y-1">
          <CardTitle className="text-base">{i18next.t("home:Get started")}</CardTitle>
          <p className="text-sm text-muted-foreground">{i18next.t("home:%s of %d done").replace("%s", String(doneCount)).replace("%d", String(steps.length))}</p>
        </div>
        <button
          type="button"
          onClick={() => {
            hide();
            setHidden(true);
          }}
          className="rounded-md p-1 text-muted-foreground hover:bg-accent hover:text-foreground"
          aria-label={i18next.t("general:Close")}
        >
          <X className="h-4 w-4" />
        </button>
      </CardHeader>
      <CardContent className="space-y-4">
        <ol className="space-y-4">
          {steps.map((step) => (
            <li key={step.key} className="flex flex-col gap-3 sm:flex-row sm:items-center">
              <div className="flex min-w-0 flex-1 gap-3">
                {step.done ? <CheckCircle2 className="mt-0.5 h-5 w-5 shrink-0 text-green-600" /> : <Circle className="mt-0.5 h-5 w-5 shrink-0 text-muted-foreground/50" />}
                <div className="min-w-0">
                  <div className={step.done ? "text-sm font-medium text-muted-foreground line-through" : "text-sm font-medium"}>{step.title}</div>
                  {step.done ? null : <p className="mt-0.5 text-sm text-muted-foreground">{step.text}</p>}
                </div>
              </div>
              {step.done ? null : <div className="shrink-0 pl-8 sm:pl-0">{step.action}</div>}
            </li>
          ))}
        </ol>
        <p className="border-t pt-3 text-sm text-muted-foreground">
          {i18next.t("home:Moving from Auth0, Keycloak or Okta?")}{" "}
          <Link to="/migrations" className="underline underline-offset-4 hover:text-foreground">{i18next.t("home:Import users and applications")}</Link>
        </p>
      </CardContent>
    </Card>
  );
}
