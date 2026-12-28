import * as React from "react";
import i18next from "i18next";
import {ChevronRight} from "lucide-react";
import {Badge} from "@/components/ui/badge";
import {Link} from "react-router-dom";
import {Button} from "@/components/ui/button";
import {Collapsible, CollapsibleContent, CollapsibleTrigger} from "@/components/ui/collapsible";
import {GridCards, type GridCardItem} from "@/components/common/GridCards";
import {Loading} from "@/components/common/Loading";
import {PageHeader} from "@/components/crud/PageHeader";
import {useAccount} from "@/hooks/use-account";
import * as ApplicationBackend from "@/backend/ApplicationBackend";
import {cn} from "@/lib/utils";

/** the antd page's generateTagColor(): a djb2 hash into a fixed palette */
const TAG_COLORS = [
  "#ff4d4f", "#f5222d", "#ff7a45", "#fa541c",
  "#ffa940", "#fa8c16", "#ffc53d", "#faad14",
  "#ffec3d", "#fadb14", "#bae637", "#a0d911",
  "#73d13d", "#52c41a", "#36cfc9", "#13c2c2",
  "#40a9ff", "#1890ff", "#f759ab", "#eb2f96",
];

function tagColor(tag: string) {
  let hash = 5381;
  for (let i = 0; i < tag.length; i++) {
    hash = (hash * 33) ^ tag.charCodeAt(i);
  }
  return TAG_COLORS[Math.abs(hash) % TAG_COLORS.length];
}

export default function AppListPage() {
  const {account} = useAccount();
  const [applications, setApplications] = React.useState<any[] | null>(null);
  const [selectedTags, setSelectedTags] = React.useState<string[]>([]);

  React.useEffect(() => {
    if (!account) {
      return;
    }
    ApplicationBackend.getApplicationsByOrganization("admin", account.owner).then((res: any) => {
      const items = [...(res.data ?? [])].sort((a: any, b: any) => a.order - b.order);
      setApplications(items);
    });
  }, [account]);

  if (applications === null) {
    return <Loading />;
  }

  const allTags = Array.from(
    new Set(applications.flatMap((application: any) => (Array.isArray(application.tags) ? application.tags : []))),
  );

  const filtered =
    selectedTags.length === 0
      ? applications
      : applications.filter((application: any) =>
        selectedTags.every((tag) => Array.isArray(application.tags) && application.tags.includes(tag)),
      );

  const toCard = (application: any): GridCardItem => ({
    // the card opens the application itself, not Casdoor's sign-in page
    link: application.homepageUrl === "<custom-url>" ? account?.homepage ?? "" : application.homepageUrl,
    name: application.displayName || application.name,
    description: application.description,
    logo: application.logo,
    tags: (Array.isArray(application.tags) ? application.tags : []).map((tag: string) => ({
      name: tag,
      color: tagColor(tag),
    })),
    isExternal: true,
  });

  // applications are already sorted by order, so a group comes where its first application would
  const groups: {name: string; applications: any[]}[] = [];
  const ungrouped: any[] = [];
  for (const application of filtered) {
    const name = (application.group ?? "").trim();
    if (name === "") {
      ungrouped.push(application);
      continue;
    }
    const group = groups.find((g) => g.name === name);
    if (group) {
      group.applications.push(application);
    } else {
      groups.push({name, applications: [application]});
    }
  }
  if (groups.length > 0 && ungrouped.length > 0) {
    groups.push({name: "", applications: ungrouped});
  }

  return (
    <div className="space-y-4">
      <PageHeader
        title={i18next.t("general:Apps")}
        actions={account?.organization?.portal?.enabled ? (
          <Button asChild variant="outline" size="sm">
            <Link to="/portal">{i18next.t("portal:Open the portal")}</Link>
          </Button>
        ) : null}
      />
      {allTags.length > 0 ? (
        <div className="flex flex-wrap gap-2">
          {allTags.map((tag) => {
            const active = selectedTags.includes(tag);
            return (
              <button
                key={tag}
                type="button"
                onClick={() =>
                  setSelectedTags((prev) => (active ? prev.filter((t) => t !== tag) : [...prev, tag]))
                }
              >
                <Badge variant={active ? "default" : "outline"} className={cn("cursor-pointer")}>
                  {tag}
                </Badge>
              </button>
            );
          })}
          {selectedTags.length > 0 ? (
            <Button variant="ghost" size="sm" className="h-6" onClick={() => setSelectedTags([])}>
              {i18next.t("forget:Reset")}
            </Button>
          ) : null}
        </div>
      ) : null}
      {groups.length === 0 ? (
        <GridCards items={filtered.map(toCard)} />
      ) : (
        groups.map((group) => (
          <Collapsible key={group.name} defaultOpen className="space-y-3">
            <CollapsibleTrigger className="group flex items-center gap-1.5 text-sm font-semibold">
              <ChevronRight className="h-4 w-4 transition-transform group-data-[state=open]:rotate-90" />
              <span>{group.name || i18next.t("application:Other apps")}</span>
              <span className="font-normal text-muted-foreground">{group.applications.length}</span>
            </CollapsibleTrigger>
            <CollapsibleContent>
              <GridCards items={group.applications.map(toCard)} />
            </CollapsibleContent>
          </Collapsible>
        ))
      )}
    </div>
  );
}
