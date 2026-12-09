import { useState, type ReactNode } from "react";
import { Link } from "react-router";
import { putScanner } from "@/api/endpoints";
import type { ScannerDB, ScannerStatus } from "@/api/types";
import { useSession } from "@/auth/session";
import { figure } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { stamp } from "@/lib/dates";
import { useSave } from "@/lib/useSave";
import { cn } from "@/lib/utils";
import { scannerBody, syncView } from "./model";
import { CardRow, SettingRow, SettingsCard, SettingsGroup, usePageSave } from "./parts";

const refHelp = "<registry>/<repository>:<tag>";

// Dates in a sentence: mono like every figure, but free to wrap in a narrow card.
// Mono like a figure, but free to wrap: these lines are longer than the card on a narrow page.
const dates = "font-mono text-xs tabular-nums text-muted-foreground";

/** The image scanner (spec 031): where its databases come from, and their state. Mounted once loaded. */
export function ScannerSection({ initial, canEdit }: { initial: ScannerStatus; canEdit: boolean }) {
  const { can } = useSession();
  const [status, setStatus] = useState(initial);
  const [d, setD] = useState(() => scannerBody(initial));
  const { errors, failure, run } = useSave();
  const s = status.last_sync;

  usePageSave("scanner/scanner", canEdit && JSON.stringify(d) !== JSON.stringify(scannerBody(status)), () =>
    run(async () => {
      const next = await putScanner(scannerBody(d));
      setStatus(next);
      setD(scannerBody(next));
    }),
  );

  return (
    <SettingsGroup
      title="Databases"
      action={
        can("tasks:read") && (
          <Button variant="outline" size="xs" nativeButton={false} render={<Link to="/tasks" />}>
            Run scanner-db-sync in Tasks
          </Button>
        )
      }
    >
      <SettingsCard disabled={!canEdit}>
        {failure && (
          <CardRow>
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          </CardRow>
        )}
        <SettingRow label="Vulnerability database" error={errors.db_repository} description={refHelp}>
          <Input className="font-mono" autoComplete="off" value={d.db_repository} onChange={(e) => setD({ ...d, db_repository: e.target.value })} />
        </SettingRow>
        <SettingRow label="Java database" error={errors.java_db_repository} description="For jar files inside images">
          <Input
            className="font-mono"
            autoComplete="off"
            value={d.java_db_repository}
            onChange={(e) => setD({ ...d, java_db_repository: e.target.value })}
          />
        </SettingRow>
      </SettingsCard>

      <SettingsCard title="Status">
        <dl className="contents">
          <Row label="Scanner">
            {status.trivy.error ? (
              <span className="text-destructive">{status.trivy.error}</span>
            ) : (
              <span className={cn(figure, "whitespace-normal break-all")}>
                {status.trivy.path}
                {status.trivy.version && <span className="text-muted-foreground"> · version {status.trivy.version}</span>}
              </span>
            )}
          </Row>
          <Row label="Vulnerability database">
            <Db db={status.db} />
          </Row>
          <Row label="Java database">
            <Db db={status.java_db} />
          </Row>
          <Row label="Last sync">
            <span className="inline-flex flex-wrap items-center gap-2">
              <StatusBadge {...syncView(s.status)} />
              {s.at && <span className={dates}>{stamp(s.at)}</span>}
            </span>
            {s.error && <span className="mt-1 block break-words text-destructive">{s.error}</span>}
          </Row>
        </dl>
      </SettingsCard>
    </SettingsGroup>
  );
}

function Db({ db }: { db: ScannerDB }) {
  if (!db) return <span className="text-muted-foreground">Not downloaded yet</span>;
  return (
    <span className={dates}>
      Published {stamp(db.UpdatedAt)} · downloaded {stamp(db.DownloadedAt)}
      {db.NextUpdate && <> · next expected {stamp(db.NextUpdate)}</>}
    </span>
  );
}

/** A fact of the status card: laid out like a setting, its value where the control would be. */
function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <CardRow className="flex flex-col gap-x-8 gap-y-1 @xl:flex-row @xl:items-baseline">
      <dt className="min-w-0 flex-1 font-medium">{label}</dt>
      <dd className="min-w-0 shrink-0 [overflow-wrap:anywhere] @xl:w-1/3">{children}</dd>
    </CardRow>
  );
}
