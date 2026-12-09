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
import {Link} from "react-router-dom";
import {Badge} from "@/components/ui/badge";
import {Button} from "@/components/ui/button";
import {Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from "@/components/ui/table";
import {PageHeader} from "@/components/crud/PageHeader";
import {Loading} from "@/components/common/Loading";
import {useRequestOrganization} from "@/hooks/use-organization";
import {CertMigrationDialog} from "@/ee/components/cert/CertMigrationDialog";
import * as CryptoInventoryBackend from "@/backend/CryptoInventoryBackend";
import * as Setting from "@/lib/setting";

function getIssueText(issue: string) {
  switch (issue) {
  case "rsa-too-short":
    return i18next.t("cert:RSA keys under 2048 bits can be broken today, replace the key");
  case "quantum-vulnerable":
    return i18next.t("cert:A large quantum computer could forge these signatures, plan a move to ML-DSA");
  case "quantum-vulnerable-256":
    return i18next.t("cert:256-bit curves are the first that a quantum computer would break, move to ML-DSA or a hybrid algorithm");
  case "quantum-vulnerable-sm2":
    return i18next.t("cert:SM2 is a 256-bit curve that a quantum computer could break, keep it where the SM algorithms are required and add a post-quantum algorithm when it is standardized");
  case "tls-certificate":
    return i18next.t("cert:Only proves the server during the handshake, the key exchange protects recorded traffic");
  case "expired":
    return i18next.t("cert:The certificate has expired");
  case "method-mismatch":
    return i18next.t("cert:The signing method does not match the key of the cert, tokens cannot be signed");
  case "plain-password":
    return i18next.t("cert:Passwords are stored in plain text");
  case "fast-hash":
    return i18next.t("cert:A fast hash can be cracked quickly when the database leaks, use bcrypt or argon2id");
  case "unknown-algorithm":
    return i18next.t("cert:Unknown algorithm");
  }
  return "";
}

function getCategoryText(category: string) {
  switch (category) {
  case "Signing key":
    return i18next.t("agent:Signing key");
  case "Token signing":
    return i18next.t("cert:Token signing");
  case "Password hashing":
    return i18next.t("cert:Password hashing");
  case "TLS certificate":
    return i18next.t("cert:TLS certificate");
  }
  return category;
}

function RiskBadge({risk}: {risk: string}) {
  const variant = risk === "High" ? "destructive" : risk === "Medium" ? "warning" : risk === "Low" ? "outline" : "secondary";
  const text = risk === "High" ? i18next.t("cert:High") : risk === "Medium" ? i18next.t("cert:Medium") : risk === "Low" ? i18next.t("cert:Low") : i18next.t("general:None");
  return <Badge variant={variant}>{text}</Badge>;
}

function QuantumBadge({value}: {value: string}) {
  switch (value) {
  case "Yes":
    return <Badge variant="success">{i18next.t("cert:Post-quantum")}</Badge>;
  case "Hybrid":
    return <Badge variant="success">{i18next.t("cert:Hybrid")}</Badge>;
  case "Symmetric":
    return <Badge variant="secondary">{i18next.t("cert:Symmetric")}</Badge>;
  }
  return <Badge variant="outline">{i18next.t("cert:Quantum-vulnerable")}</Badge>;
}

function Stat({label, value, tone}: {label: string; value: React.ReactNode; tone?: string}) {
  return (
    <div className="rounded-lg border bg-card px-4 py-3">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className={`mt-1 text-2xl font-semibold tabular-nums ${tone ?? ""}`}>{value}</div>
    </div>
  );
}

function getObjectLink(asset: any) {
  switch (asset.object) {
  case "cert":
    return `/certs/${asset.owner}/${asset.name}`;
  case "application":
    return `/applications/${asset.owner}/${asset.name}`;
  case "organization":
    return `/organizations/${asset.name}`;
  }
  return "";
}

/** The algorithms an organization relies on and how each holds up against a quantum computer, the riskiest first. */
export default function CryptoInventoryPage() {
  const organizationName = useRequestOrganization();
  const [inventory, setInventory] = React.useState<any>(null);
  const [loading, setLoading] = React.useState(false);
  const [version, setVersion] = React.useState(0);
  const [migrating, setMigrating] = React.useState("");

  React.useEffect(() => {
    if (!organizationName) {
      return;
    }
    setLoading(true);
    CryptoInventoryBackend.getCryptoInventory(organizationName).then((res: any) => {
      setLoading(false);
      if (res.status === "ok") {
        setInventory(res.data);
      } else {
        Setting.showMessage("error", res.msg);
      }
    });
  }, [organizationName, version]);

  const preferred = inventory?.cryptoPolicy ? "ML-DSA-87-ES384" : "ML-DSA-65-ES256";
  return (
    <div className="space-y-4">
      <PageHeader title={i18next.t("cert:Crypto inventory")} description={i18next.t("cert:Crypto inventory - Tooltip")} />
      {loading && !inventory ? <Loading /> : null}
      {inventory ? (
        <>
          <div className="grid grid-cols-2 gap-3 md:grid-cols-5">
            <Stat label={i18next.t("cert:Post-quantum signing keys")} value={`${inventory.quantumSafeKeys} / ${inventory.signingKeys}`} />
            <Stat label={i18next.t("cert:High")} value={inventory.high} tone="text-destructive" />
            <Stat label={i18next.t("cert:Medium")} value={inventory.medium} tone="text-warning" />
            <Stat label={i18next.t("cert:Low")} value={inventory.low} />
            <Stat label={i18next.t("cert:Crypto policy")} value={<span className="text-base">{inventory.cryptoPolicy || i18next.t("general:None")}</span>} />
          </div>
          <div className="rounded-lg border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{i18next.t("cert:Risk")}</TableHead>
                  <TableHead>{i18next.t("general:Type")}</TableHead>
                  <TableHead>{i18next.t("general:Name")}</TableHead>
                  <TableHead>{i18next.t("cert:Crypto algorithm")}</TableHead>
                  <TableHead>{i18next.t("cert:Quantum safety")}</TableHead>
                  <TableHead>CNSA 2.0</TableHead>
                  <TableHead>{i18next.t("cert:Finding")}</TableHead>
                  <TableHead />
                </TableRow>
              </TableHeader>
              <TableBody>
                {inventory.assets.map((asset: any) => {
                  const link = getObjectLink(asset);
                  return (
                    <TableRow key={`${asset.category}/${asset.owner}/${asset.name}`}>
                      <TableCell><RiskBadge risk={asset.risk} /></TableCell>
                      <TableCell className="whitespace-nowrap">{getCategoryText(asset.category)}</TableCell>
                      <TableCell>
                        {link ? <Link className="text-primary hover:underline" to={link}>{asset.name}</Link> : asset.name}
                        {asset.object === "application" && asset.usage ? <div className="text-xs text-muted-foreground">{i18next.t("general:Cert")}: {asset.usage}</div> : null}
                        {asset.count > 0 ? <div className="text-xs text-muted-foreground">{i18next.t("cert:%s users").replace("%s", asset.count)}</div> : null}
                      </TableCell>
                      <TableCell className="whitespace-nowrap">
                        {asset.algorithm}
                        {asset.keySize > 0 && asset.algorithm && !asset.algorithm.startsWith("ES") ? <span className="text-muted-foreground"> ({asset.keySize})</span> : null}
                      </TableCell>
                      <TableCell><QuantumBadge value={asset.quantumSafe} /></TableCell>
                      <TableCell>
                        {asset.category === "Signing key" || asset.category === "Token signing" ? (
                          asset.policyViolation ? <Badge variant="destructive">{i18next.t("cert:Not allowed")}</Badge> : (asset.cnsa2 ? "✓" : "-")
                        ) : null}
                      </TableCell>
                      <TableCell className="max-w-md text-sm">{getIssueText(asset.issue)}</TableCell>
                      <TableCell>
                        {asset.migratable ? (
                          <Button size="sm" variant="outline" onClick={() => setMigrating(`${asset.owner}/${asset.name}`)}>
                            {i18next.t("cert:Migrate")}
                          </Button>
                        ) : null}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </div>
        </>
      ) : null}
      {migrating ? (
        <CertMigrationDialog
          certId={migrating}
          open={!!migrating}
          preferred={preferred}
          onOpenChange={(open) => !open && setMigrating("")}
          onMigrated={() => setVersion((v) => v + 1)}
        />
      ) : null}
    </div>
  );
}
