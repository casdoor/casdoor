// Copyright 2026 Casdoor Inc. All Rights Reserved.
//
// This file is part of the commercial and enterprise editions of Casdoor and is licensed under the Casdoor Enterprise
// License, not the Apache License 2.0. You may not use this file except in compliance with that license, see
// ee/LICENSE.

import * as React from "react";
import i18next from "i18next";
import {Alert, AlertDescription, AlertTitle} from "@/components/ui/alert";
import {Badge} from "@/components/ui/badge";
import {Button} from "@/components/ui/button";
import {Card, CardContent, CardHeader, CardTitle} from "@/components/ui/card";
import {Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from "@/components/ui/table";
import {ConfirmButton} from "@/components/common/ConfirmButton";
import {EditionNotice, getPricingUrl} from "@/components/common/EditionNotice";
import {Loading} from "@/components/common/Loading";
import {PageHeader} from "@/components/crud/PageHeader";
import * as Conf from "@/Conf";
import * as Setting from "@/lib/setting";
import * as ClusterBackend from "@/ee/backend/ClusterBackend";

const REFRESH_SECONDS = 5;

const sampleConfig = `redisEndpoint = "10.0.0.5:6379,100,password"
clusterMode = true
# optional
clusterNodeName = "node-1"
clusterDrainSeconds = 10`;

function getAgeText(time: string) {
  const seconds = Math.max(0, Math.round((Date.now() - new Date(time).getTime()) / 1000));
  if (seconds < 60) {
    return `${seconds}s`;
  }
  if (seconds < 3600) {
    return `${Math.floor(seconds / 60)}m`;
  }
  if (seconds < 86400) {
    return `${Math.floor(seconds / 3600)}h`;
  }
  return `${Math.floor(seconds / 86400)}d`;
}

function NodeState({node}: {node: any}) {
  return (
    <div className="flex flex-wrap gap-1">
      {node.isLeader ? <Badge variant="info">{i18next.t("system:Leader")}</Badge> : null}
      {node.isDraining ? (
        <Badge variant="warning">{i18next.t("system:Draining")}</Badge>
      ) : (
        <Badge variant="success">{i18next.t("system:Serving")}</Badge>
      )}
      {node.isCurrent ? <Badge variant="outline">{i18next.t("system:This node")}</Badge> : null}
    </div>
  );
}

/** The nodes of a high-availability cluster, which one runs the scheduled jobs, and draining a node for an upgrade. */
export default function ClusterPage() {
  const [status, setStatus] = React.useState<any>(null);

  const refresh = React.useCallback(() => {
    ClusterBackend.getClusterStatus().then((res: any) => {
      if (res.status === "ok") {
        setStatus(res.data);
      } else {
        Setting.showMessage("error", res.msg);
      }
    });
  }, []);

  React.useEffect(() => {
    refresh();
    const timer = window.setInterval(refresh, REFRESH_SECONDS * 1000);
    return () => window.clearInterval(timer);
  }, [refresh]);

  const setDraining = async(node: any, draining: boolean) => {
    const res: any = await ClusterBackend.setClusterNodeDraining(node.id, draining);
    if (res.status === "ok") {
      Setting.showMessage("success", draining ? i18next.t("system:The node is draining") : i18next.t("system:The node serves requests again"));
      refresh();
    } else {
      Setting.showMessage("error", res.msg);
    }
  };

  if (status === null) {
    return <Loading />;
  }

  const nodes: any[] = status.nodes ?? [];
  const serving = nodes.filter((node) => !node.isDraining).length;

  return (
    <div className="space-y-4">
      <PageHeader
        title={i18next.t("system:Cluster")}
        description={i18next.t("system:Cluster - Tooltip")}
        actions={<Button variant="outline" size="sm" onClick={refresh}>{i18next.t("general:Refresh")}</Button>}
      />
      {status.enabled ? null : <EditionNotice edition="Enterprise" />}

      {status.error ? (
        <Alert variant="destructive">
          <AlertDescription>
            {status.error}
            {status.code === "edition-required" && !Conf.HideUpgrades ? (
              <>
                {" "}
                <a href={getPricingUrl("cluster", "Enterprise")} target="_blank" rel="noreferrer" className="underline underline-offset-2">
                  {i18next.t("general:Learn more")}
                </a>
              </>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}

      {!status.enabled ? (
        <Card>
          <CardHeader className="pb-3">
            <CardTitle className="text-base">{i18next.t("system:Run Casdoor on several nodes")}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3 text-sm">
            <p className="text-muted-foreground">{i18next.t("system:Run Casdoor on several nodes - Tooltip")}</p>
            <pre className="overflow-x-auto rounded-md bg-muted p-3 font-mono text-xs">{sampleConfig}</pre>
            <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
              <li>{i18next.t("system:Only the leader node runs the scheduled jobs")}</li>
              <li>{i18next.t("system:Tickets and one-time codes are shared by all the nodes")}</li>
              <li>{i18next.t("system:A change on one node reaches the caches of the others at once")}</li>
              <li>{i18next.t("system:Point the health check of the load balancer at /api/health")}</li>
            </ul>
          </CardContent>
        </Card>
      ) : (
        <>
          <div className="grid gap-3 sm:grid-cols-4">
            <div className="rounded-lg border bg-card px-4 py-3">
              <div className="text-xs text-muted-foreground">{i18next.t("system:Cluster nodes")}</div>
              <div className="mt-1 text-2xl font-semibold tabular-nums">{nodes.length}</div>
            </div>
            <div className="rounded-lg border bg-card px-4 py-3">
              <div className="text-xs text-muted-foreground">{i18next.t("system:Serving")}</div>
              <div className="mt-1 text-2xl font-semibold tabular-nums">{serving}</div>
            </div>
            <div className="rounded-lg border bg-card px-4 py-3">
              <div className="text-xs text-muted-foreground">{i18next.t("system:Leader")}</div>
              <div className="mt-1 truncate text-lg font-semibold">
                {nodes.find((node) => node.isLeader)?.name ?? "-"}
              </div>
            </div>
            <div className="rounded-lg border bg-card px-4 py-3">
              <div className="text-xs text-muted-foreground">Redis</div>
              <div className="mt-1 truncate font-mono text-sm" title={status.redis}>{status.redis || "-"}</div>
            </div>
          </div>

          {status.versionSkew ? (
            <Alert>
              <AlertTitle>{i18next.t("system:The nodes run different versions")}</AlertTitle>
              <AlertDescription>{i18next.t("system:The nodes run different versions - Tooltip")}</AlertDescription>
            </Alert>
          ) : null}

          <Card>
            <CardContent className="p-0">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{i18next.t("general:Name")}</TableHead>
                    <TableHead>{i18next.t("general:State")}</TableHead>
                    <TableHead>{i18next.t("system:Version")}</TableHead>
                    <TableHead>{i18next.t("system:Started")}</TableHead>
                    <TableHead>{i18next.t("system:Last heartbeat")}</TableHead>
                    <TableHead className="text-right">{i18next.t("system:Memory")}</TableHead>
                    <TableHead className="text-right">{i18next.t("general:Action")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {nodes.map((node) => (
                    <TableRow key={node.id}>
                      <TableCell>
                        <div className="font-medium">{node.name}</div>
                        <div className="text-xs text-muted-foreground">{node.host}, PID {node.pid}</div>
                      </TableCell>
                      <TableCell><NodeState node={node} /></TableCell>
                      <TableCell className="font-mono text-xs">
                        {node.version || "-"}{node.commitId ? ` (${node.commitId.slice(0, 8)})` : ""}
                      </TableCell>
                      <TableCell className="text-xs">{Setting.getFormattedDate(node.startTime)}</TableCell>
                      <TableCell className="text-xs tabular-nums">{getAgeText(node.lastSeenTime)}</TableCell>
                      <TableCell className="text-right text-xs tabular-nums">{Setting.getFriendlyFileSize(node.memoryUsed)}</TableCell>
                      <TableCell className="text-right">
                        {node.isDraining ? (
                          <Button variant="outline" size="sm" onClick={() => setDraining(node, false)}>
                            {i18next.t("system:Resume")}
                          </Button>
                        ) : (
                          <ConfirmButton
                            variant="outline"
                            size="sm"
                            title={i18next.t("system:Drain this node?")}
                            description={i18next.t("system:Drain this node? - Tooltip")}
                            onConfirm={() => setDraining(node, true)}
                          >
                            {i18next.t("system:Drain")}
                          </ConfirmButton>
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </CardContent>
          </Card>
        </>
      )}
    </div>
  );
}
