import * as React from "react";
import i18next from "i18next";
import {SelectField} from "@/components/common/SelectField";
import * as IntegrationBackend from "@/backend/IntegrationBackend";
import {getActionKind, parseBundle} from "@/lib/integration";

const NONE = "__none__";

/**
 * Picks an action of one kind installed in the organization from the Marketplace, or none when allowNone is set.
 * sharedFromBuiltIn also lists the ones installed in built-in, which the backend runs for any organization that
 * doesn't have its own (the import actions).
 */
export function ActionSelect({owner, kind, value, onChange, allowNone, sharedFromBuiltIn}: {owner: string; kind: string; value?: string; onChange: (value: string) => void; allowNone?: boolean; sharedFromBuiltIn?: boolean}) {
  const [actions, setActions] = React.useState<any[]>([]);
  React.useEffect(() => {
    if (!owner) {
      return;
    }
    const owners = sharedFromBuiltIn && owner !== "built-in" ? [owner, "built-in"] : [owner];
    Promise.all(owners.map((o) => IntegrationBackend.getIntegrations(o).catch(() => null))).then((results: any[]) => {
      const seen = new Set<string>();
      const list: any[] = [];
      for (const res of results) {
        if (res?.status !== "ok") {
          continue;
        }
        for (const integration of res.data ?? []) {
          if (integration.type === "action" && (integration.kind || getActionKind(parseBundle(integration.bundle))) === kind && !seen.has(integration.name)) {
            seen.add(integration.name);
            list.push(integration);
          }
        }
      }
      setActions(list);
    });
  }, [owner, kind, sharedFromBuiltIn]);

  return (
    <SelectField
      value={allowNone && !value ? NONE : value ?? ""}
      onChange={(v) => onChange(v === NONE ? "" : v)}
      options={[
        ...(allowNone ? [{id: NONE, name: i18next.t("general:None")}] : []),
        ...actions.map((integration: any) => ({id: integration.name, name: `${integration.displayName} (${integration.name})`})),
      ]}
    />
  );
}
