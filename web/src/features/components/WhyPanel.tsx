import { Link } from "react-router";
import { checkPolicy } from "@/api/endpoints";
import type { ComponentVersion } from "@/api/types";
import { gate } from "@/components/gate";
import { Cell, textLink } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { repoLink } from "@/features/repositories/model";
import { checkTitles, nextStep, severityView, stepView } from "./model";

const verdicts: Record<string, string> = { allow: "allowed", warn: "allowed with a warning", block: "blocked" };
// The verdict takes the colour of its decision; allowed is the text colour.
const inks: Record<string, string> = { warn: "text-amber-700 dark:text-amber-500", block: "text-destructive" };

/**
 * Why one version gets its decision: the checks in evaluation order, the
 * reasons and the next step. The parent keys it by repository and version,
 * so it never shows the previous version's result while loading.
 */
export function WhyPanel({
  repository,
  namespace,
  name,
  version,
  versions,
  canEditPolicy,
  title,
  next: advise = true,
  onExcept,
}: {
  /** A head for the cell, where it is one column among titled ones (Browse). */
  title?: string;
  repository: string;
  namespace: string;
  name: string;
  version: string;
  versions: ComponentVersion[];
  canEditPolicy: boolean;
  /** The next step under a decision that is not "allowed"; Browse leaves it out (spec 070). */
  next?: boolean;
  /** Opens the exception form for this version (spec 071). */
  onExcept?: () => void;
}) {
  const check = useFetch(() => checkPolicy({ repository, namespace, name, version }), []);
  const c = check.data;
  const stored = versions.some((v) => v.version === version);

  if (!c) {
    return (
      <Cell title={title} aria-label={`Why ${version}`}>
        {check.error ? (
          <Alert variant="destructive">
            <AlertDescription>{check.error.message}</AlertDescription>
          </Alert>
        ) : (
          <p className="text-sm text-muted-foreground">Checking {version}…</p>
        )}
      </Cell>
    );
  }

  const next = nextStep(c, versions, version);
  const reasons = c.reasons ?? [];
  const advisories = c.advisories ?? [];
  const verdict = verdicts[c.action] ?? c.action;
  return (
    <Cell title={title} aria-label={`Why ${version} is ${verdict}`}>
      <div className={cn("flex flex-col gap-1 pl-3", gate(c.action))}>
        <h2 className={cn("text-2xl font-medium first-letter:uppercase", inks[c.action])}>{verdict}</h2>
        <p className="text-sm text-muted-foreground">
          <span className="font-mono text-xs text-foreground">{version}</span> in <span className="font-mono text-xs">{repository}</span>
          {!stored && " · not stored yet, this is the decision a client would get"}
        </p>
      </div>

      <ol aria-label="Checks in evaluation order" className="flex flex-col">
        {(c.steps ?? []).map((s, i) => (
          <li key={i} className={cn("grid grid-cols-[1.5rem_1fr] gap-2 py-2 pl-3", gate(s.result))}>
            <span className="font-mono text-xs leading-5 text-muted-foreground">{i + 1}</span>
            <div className="flex min-w-0 flex-col gap-1">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-sm font-medium">{checkTitles[s.check] ?? s.check}</span>
                <StatusBadge {...stepView(s.result)} />
              </div>
              {s.detail && <p className="text-xs break-words text-muted-foreground">{s.detail}</p>}
            </div>
          </li>
        ))}
      </ol>

      {reasons.length > 0 && (
        <div className="flex flex-col gap-1">
          <h3 className="text-sm font-medium">Reasons</h3>
          <ul className="flex list-disc flex-col gap-0.5 pl-5 font-mono text-xs">
            {reasons.map((r, i) => (
              <li key={i}>{r}</li>
            ))}
          </ul>
        </div>
      )}

      {advisories.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <h3 className="text-sm font-medium">Advisories for this version</h3>
          <ul className="flex flex-col gap-1">
            {advisories.map((a) => (
              <li key={a.id} className="flex flex-wrap items-center gap-2 text-xs">
                <span className="font-mono">{a.id}</span>
                <StatusBadge {...severityView(a)} />
                <span className="min-w-0 text-muted-foreground">{a.summary}</span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {advise && c.action !== "allow" && (
        <div className="flex flex-col gap-1.5 rounded-lg border bg-background p-3 text-sm">
          <h3 className="font-medium">Next step</h3>
          {next.use ? (
            <p>
              Use <span className="font-mono text-xs font-medium">{next.use}</span>, the newest allowed version in this repository.
            </p>
          ) : (
            <p>No version stored in this repository is allowed.</p>
          )}
          {next.remedy === "whitelist" && (
            <p className="text-muted-foreground">
              Need this package? A repository administrator can add a whitelist entry for it.{" "}
              {canEditPolicy && <Link to={repoLink(repository, "whitelist")}>Open the whitelist →</Link>}
            </p>
          )}
          {next.remedy === "exception" &&
            (canEditPolicy ? (
              onExcept && (
                <button type="button" className={cn(textLink, "self-start")} onClick={onExcept}>
                  Add exception for {version}
                </button>
              )
            ) : (
              <p className="text-muted-foreground">
                Need exactly this version? Ask a security administrator for an exception, with an expiry date.
              </p>
            ))}
        </div>
      )}
    </Cell>
  );
}
