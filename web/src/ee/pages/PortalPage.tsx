// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

import i18next from "i18next";
import {Link, useNavigate} from "react-router-dom";
import {ChevronDown, LayoutDashboard, LogOut, Settings} from "lucide-react";
import {Avatar, AvatarFallback, AvatarImage} from "@/components/ui/avatar";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {EditionNotice, useFeatureMissing} from "@/components/common/EditionNotice";
import {LanguageSelect} from "@/components/common/LanguageSelect";
import {ThemeToggle} from "@/components/common/ThemeToggle";
import {PortalView} from "@/ee/components/portal/PortalView";
import {useAccount} from "@/hooks/use-account";
import {useLanguage} from "@/hooks/use-language";
import {useLogout} from "@/hooks/use-logout";
import {isDelegatedAdmin} from "@/ee/lib/delegated-admin";
import {isWidgetVisible} from "@/lib/nav";
import * as Setting from "@/lib/setting";

// the same translations of the organization's portal texts as the backend applies to the portal's content
function translatePortalText(text: string, portal: any, language: string): string {
  const translation = (portal?.translations ?? []).find((item: any) => item?.language === language && item.text === text && item.translation);
  return translation?.translation ?? text;
}

/** The portal as a page of its own, also for the users of an organization that disables the console. */
export default function PortalPage() {
  const {account} = useAccount();
  const navigate = useNavigate();
  const logout = useLogout();
  const isMissing = useFeatureMissing("portal");
  const language = useLanguage();

  if (!account) {
    return null;
  }

  const consoleAllowed = !account.organization?.disableConsole || Setting.isLocalAdminUser(account) || isDelegatedAdmin(account);
  const avatarUrl = Setting.getEffectiveAvatarUrl(account);
  const title = translatePortalText(account.organization?.portal?.title || account.organization?.displayName || account.owner, account.organization?.portal, language);
  const logo = account.organization?.logo;

  return (
    <div className="min-h-screen bg-background">
      <header className="sticky top-0 z-30 border-b bg-background/95 backdrop-blur supports-[backdrop-filter]:bg-background/80">
        <div className="mx-auto flex h-14 max-w-6xl items-center gap-3 px-4">
          {logo ? <img src={logo} alt="" className="h-7 max-w-[140px] object-contain" /> : null}
          <h1 className="truncate text-base font-semibold">{title}</h1>
          <div className="ml-auto flex items-center gap-1.5">
            {isWidgetVisible(account, "language") && <LanguageSelect languages={account.organization?.languages} />}
            {isWidgetVisible(account, "theme") && <ThemeToggle />}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <button type="button" className="ml-1 flex items-center gap-2 rounded-md p-1 hover:bg-accent">
                  <Avatar className="h-8 w-8">
                    {avatarUrl ? <AvatarImage src={avatarUrl} alt={account.name} /> : null}
                    <AvatarFallback style={{backgroundColor: Setting.getAvatarColor(account.name), color: "#fff"}}>
                      {(account.name || "?").charAt(0).toUpperCase()}
                    </AvatarFallback>
                  </Avatar>
                  <span className="hidden max-w-[160px] truncate text-sm md:inline">{account.displayName || account.name}</span>
                  <ChevronDown className="h-3.5 w-3.5 opacity-60" />
                </button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-56">
                <DropdownMenuLabel className="truncate font-normal">
                  <div className="text-sm font-medium">{account.displayName || account.name}</div>
                  <div className="truncate text-xs text-muted-foreground">
                    {account.owner}/{account.name}
                  </div>
                </DropdownMenuLabel>
                <DropdownMenuSeparator />
                {consoleAllowed ? (
                  <>
                    <DropdownMenuItem onSelect={() => navigate("/account")}>
                      <Settings />
                      {i18next.t("account:My Account")}
                    </DropdownMenuItem>
                    <DropdownMenuItem onSelect={() => navigate(Setting.isLocalAdminUser(account) ? "/" : "/apps")}>
                      <LayoutDashboard />
                      {i18next.t("portal:Console")}
                    </DropdownMenuItem>
                  </>
                ) : null}
                <DropdownMenuItem onSelect={logout}>
                  <LogOut />
                  {i18next.t("account:Logout")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </div>
      </header>
      <main className="mx-auto max-w-6xl px-4 py-6">
        {isMissing ? (
          <div className="py-16 text-center">
            <p className="text-muted-foreground">{i18next.t("portal:The workbench portal needs the commercial edition of Casdoor")}</p>
            {Setting.isLocalAdminUser(account) ? <EditionNotice /> : null}
            {consoleAllowed ? (
              <Link to="/apps" className="mt-4 inline-block text-sm underline underline-offset-2">
                {i18next.t("general:Apps")}
              </Link>
            ) : null}
          </div>
        ) : (
          <PortalView account={account} showTodos={consoleAllowed} />
        )}
      </main>
    </div>
  );
}
