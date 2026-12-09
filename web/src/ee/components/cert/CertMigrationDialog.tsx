// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

import * as React from "react";
import i18next from "i18next";
import {Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle} from "@/components/ui/dialog";
import {Button} from "@/components/ui/button";
import {Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from "@/components/ui/table";
import {SelectField} from "@/components/common/SelectField";
import {EditionNotice} from "@/components/common/EditionNotice";
import * as CertMigrationBackend from "@/ee/backend/CertMigrationBackend";
import * as Setting from "@/lib/setting";

/** the algorithms a cert can move to, the hybrid ones first as they keep a classical signature too */
const TARGETS = [
  "ML-DSA-65-ES256", "ML-DSA-87-ES384", "ML-DSA-44-ES256", "ML-DSA-65-ES384", "ML-DSA-44-Ed25519",
  "ML-DSA-44", "ML-DSA-65", "ML-DSA-87",
  "ES384", "RS384", "PS384",
];

interface Props {
  /** the cert id, owner/name */
  certId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onMigrated: () => void;
  preferred?: string;
}

/** Plans and applies moving a token signing cert, and the applications signing with it, to another algorithm. */
export function CertMigrationDialog({certId, open, onOpenChange, onMigrated, preferred}: Props) {
  const [algorithm, setAlgorithm] = React.useState(preferred || TARGETS[0]);
  const [plan, setPlan] = React.useState<any>(null);
  const [loading, setLoading] = React.useState(false);

  React.useEffect(() => {
    if (!open) {
      return;
    }
    setPlan(null);
    CertMigrationBackend.migrateCert(certId, algorithm, true).then((res: any) => {
      if (res.status === "ok") {
        setPlan(res.data);
      } else {
        setPlan({error: res.msg});
      }
    });
  }, [open, certId, algorithm]);

  const apply = () => {
    setLoading(true);
    CertMigrationBackend.migrateCert(certId, algorithm, false).then((res: any) => {
      setLoading(false);
      if (res.status === "ok") {
        Setting.showMessage("success", i18next.t("cert:The cert has been migrated"));
        onOpenChange(false);
        onMigrated();
      } else {
        Setting.showMessage("error", res.msg);
      }
    });
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{i18next.t("cert:Migrate to another algorithm")}: {certId}</DialogTitle>
          <DialogDescription>{i18next.t("cert:Migrate to another algorithm - Tooltip")}</DialogDescription>
        </DialogHeader>
        <EditionNotice />
        <div className="space-y-3 text-sm">
          <div className="flex items-center gap-2">
            <span className="w-28 text-muted-foreground">{i18next.t("cert:New algorithm")}</span>
            <SelectField className="w-64" value={algorithm} onChange={(v) => setAlgorithm(v)} options={TARGETS.map((item) => ({id: item, name: item}))} />
          </div>
          {plan?.error ? <p className="text-destructive">{plan.error}</p> : null}
          {plan && !plan.error ? (
            <>
              <p>
                {i18next.t("cert:The new key gets the key ID")} <code>{plan.keyId}</code>, {i18next.t("cert:the old key stays in the JWKS as")} <code>{plan.previousKeyId}</code>.
              </p>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{i18next.t("general:Application")}</TableHead>
                    <TableHead>{i18next.t("general:Organization")}</TableHead>
                    <TableHead>{i18next.t("cert:Signing method")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {plan.applications.length === 0 ? (
                    <TableRow><TableCell colSpan={3} className="text-muted-foreground">{i18next.t("cert:No application signs with this cert")}</TableCell></TableRow>
                  ) : plan.applications.map((item: any) => (
                    <TableRow key={`${item.owner}/${item.name}`}>
                      <TableCell>{item.name}</TableCell>
                      <TableCell>{item.organization}</TableCell>
                      <TableCell>{item.fromMethod} → {item.toMethod}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
              <p className="text-warning">{i18next.t("cert:The applications that verify these tokens must support the new algorithm")}</p>
            </>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>{i18next.t("general:Cancel")}</Button>
          <Button disabled={!plan || plan.error} loading={loading} onClick={apply}>{i18next.t("cert:Migrate")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
