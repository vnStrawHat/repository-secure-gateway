import type { ComponentVersion, ComponentView } from "@/api/types";
import { Blank, Cell, Cells, Facts, figure, Panel, rowLink, stack } from "@/components/panel";
import { SideSheet } from "@/components/SideSheet";
import { StatusBadge } from "@/components/StatusBadge";
import { decisionView, rangeText, severityView } from "@/features/components/model";
import { day } from "@/lib/dates";
import { cn } from "@/lib/utils";

type PackageAdvisory = NonNullable<ComponentView["advisories"]>[number];

const mono = "font-mono text-xs";

/**
 * What is known of one advisory of a package (spec 070): its summary in full,
 * its facts, the versions it affects and those that fix it, and the stored
 * versions it affects with their decisions. Picking
 * a version there closes the sheet. Mounted only while open.
 */
export function AdvisorySheet({
  a,
  pkg,
  versions,
  onPick,
  onClose,
}: {
  a: PackageAdvisory;
  pkg: string;
  versions: ComponentVersion[];
  onPick: (version: string) => void;
  onClose: () => void;
}) {
  const hit = versions.filter((v) => (a.versions ?? []).includes(v.version));
  const ranges = a.ranges ?? [];
  const fixed = [...new Set(ranges.map((r) => r.fixed).filter(Boolean))];
  return (
    <SideSheet title={<span className="font-mono">{a.id}</span>} description={`Advisory for ${pkg}`} flush onClose={onClose}>
      {/* Edge to edge, as a page's panel is (spec 064): three titled cells. */}
      <Panel className="border-t-0">
        {/* The cells keep their own height; the last takes what the sheet has left. */}
        <Cells grow className={stack}>
          <Cell title="Summary">
            <p className="text-sm break-words">{a.summary || "The source gives no summary."}</p>
          </Cell>
          {/* No rule between the rows: the cells' own heads are the sheet's only lines. */}
          <Cell title="Details" flush body="py-1 [&_dl>div]:border-0">
            <Facts
              rows={[
                ["Kind", a.kind === "malicious" ? "Malicious package" : "Vulnerability"],
                ["Severity", <StatusBadge {...severityView(a)} />],
                ["CVSS", <span className={mono}>{a.cvss == null ? "—" : a.cvss.toFixed(1)}</span>],
                ["Published", <span className={mono}>{day(a.published)}</span>],
                ["Aliases", <span className={cn(mono, "break-all")}>{(a.aliases ?? []).join(", ") || "—"}</span>],
                [
                  "Affected versions",
                  <ul className={cn(mono, "flex flex-col gap-0.5")}>
                    {ranges.map((r, i) => (
                      <li key={i}>{rangeText(r)}</li>
                    ))}
                    {/* Without ranges an advisory names its versions one by one; beside ranges the list repeats them. */}
                    {ranges.length === 0 && <li className="font-sans">{a.listed > 0 ? `${a.listed.toLocaleString("en-US")} versions, named one by one` : "—"}</li>}
                  </ul>,
                ],
                ["Fixed in", fixed.length > 0 ? <span className={cn(mono, "break-all")}>{fixed.join(", ")}</span> : a.has_fix ? "Available" : "No fix"],
              ]}
            />
          </Cell>
          <Cell title="Stored versions affected" flush>
            {hit.length === 0 ? (
              <Blank>None of the stored versions</Blank>
            ) : (
              <ul className="py-1 text-sm">
                {hit.map((v) => (
                  <li key={`${v.repository}
${v.version}`} className="flex min-h-8 items-center justify-between gap-4 px-4 py-1">
                    <button type="button" className={cn(figure, rowLink)} onClick={() => onPick(v.version)}>
                      {v.version}
                    </button>
                    <StatusBadge {...decisionView(v.action)} />
                  </li>
                ))}
              </ul>
            )}
          </Cell>
        </Cells>
      </Panel>
    </SideSheet>
  );
}
