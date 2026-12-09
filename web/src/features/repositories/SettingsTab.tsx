import type { Repository } from "@/api/types";
import { Cell, Cells, Panel } from "@/components/panel";
import { cn } from "@/lib/utils";
import { MoveSection } from "./MoveSection";
import { SaveBar, useRepoDraft } from "./SaveBar";
import { SettingsForm } from "./SettingsForm";

export function SettingsTab({
  repo,
  canEdit,
  onSaved,
  onDirty,
  onReload,
}: {
  repo: Repository;
  canEdit: boolean;
  onSaved: (r: Repository) => void;
  onDirty?: (dirty: boolean) => void;
  /** After a blob store move starts or ends. */
  onReload: () => void;
}) {
  const d = useRepoDraft(repo, onSaved, onDirty);
  return (
    <>
      <Panel className="border-t-0">
        <Cells>
          <Cell title="General">
            <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
              <ReadOnly label="Name" value={repo.name} help="Fixed after creation (it is part of the URL)." mono />
              <ReadOnly label="Format · type" value={`${repo.format} · ${repo.type}`} />
              {repo.type !== "group" && <ReadOnly label="Blob store" value={repo.blob_store ?? "—"} mono />}
            </div>
          </Cell>
        </Cells>
        {repo.type !== "group" && <MoveSection repo={repo} onChanged={onReload} />}
        <Cells grow>
          {repo.type === "group" ? (
            <Cell>
              <p className="text-sm text-muted-foreground">Membership and order are edited in the Members tab.</p>
            </Cell>
          ) : (
            <Cell>
              {/* The fieldset disables the native controls; the switch and the radios are not native and take `disabled`. */}
              <fieldset disabled={!canEdit} className="contents">
                <div className="@container flex flex-col gap-4">
                  <SettingsForm value={d.draft} onChange={d.setDraft} errors={d.errors} disabled={!canEdit} />
                </div>
              </fieldset>
              {!canEdit && <p className="text-sm text-muted-foreground">You can view these settings but not change them</p>}
            </Cell>
          )}
        </Cells>
      </Panel>
      <SaveBar d={d} />
    </>
  );
}

function ReadOnly({ label, value, help, mono }: { label: string; value: string; help?: string; mono?: boolean }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <span className="text-sm font-medium">{label}</span>
      <span className={cn("flex h-8 items-center truncate rounded-lg border border-input px-2.5 text-muted-foreground", mono ? "font-mono text-xs" : "text-sm")}>
        {value}
      </span>
      {help && <span className="text-xs text-muted-foreground">{help}</span>}
    </div>
  );
}
