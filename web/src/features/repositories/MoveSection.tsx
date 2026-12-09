import { useEffect, useState } from "react";
import { Link } from "react-router";
import { getMove, listBlobStores, startMove } from "@/api/endpoints";
import type { Repository } from "@/api/types";
import { useSession } from "@/auth/session";
import { Field } from "@/components/Field";
import { Cell, Cells } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Option, SelectBox } from "@/components/SelectBox";
import { FormDialog } from "@/features/access/FormDialog";
import { useFetch } from "@/lib/useFetch";
import { useSave } from "@/lib/useSave";
import { moveLine } from "./model";

const POLL_MS = 3000;

/** Moving a hosted or proxy repository to another blob store (spec 028), and its progress: a row of the Settings tab's panel. */
export function MoveSection({ repo, onChanged }: { repo: Repository; onChanged: () => void }) {
  const { can } = useSession();
  const canMove = can("repositories:edit");
  const moving = repo.status === "moving";
  const [open, setOpen] = useState(false);
  if (!moving && !canMove) return null;

  return (
    <Cells>
      <Cell
        title="Storage"
        action={
          !moving && (
            <Button variant="outline" size="xs" onClick={() => setOpen(true)}>
              Move to another blob store
            </Button>
          )
        }
      >
        {moving ? (
          <Progress repo={repo} canMove={canMove} onDone={onChanged} />
        ) : (
          <p className="text-sm text-muted-foreground">
            Content is stored in <span className="font-mono">{repo.blob_store}</span>. Moving copies it to another blob
            store in the background; the repository stays usable.
          </p>
        )}
        {open && <MoveDialog repo={repo} onClose={() => setOpen(false)} onStarted={onChanged} />}
      </Cell>
    </Cells>
  );
}

/** Remaining files, refreshed until the move is done; then the repository is reloaded (status back to online). */
function Progress({ repo, canMove, onDone }: { repo: Repository; canMove: boolean; onDone: () => void }) {
  const { can } = useSession();
  const canRead = can("repositories:read");
  const progress = useFetch(() => (canRead ? getMove(repo.name) : Promise.resolve(null)), [repo.name, canRead]);
  const { failure, busy, run } = useSave();
  const p = progress.data;

  useEffect(() => {
    if (!canRead) return;
    const t = setInterval(progress.reload, POLL_MS);
    return () => clearInterval(t);
  }, [canRead, progress.reload]);
  useEffect(() => {
    if (p && !p.moving) onDone();
  }, [p]);

  const resume = () => run(async () => progress.setData(await startMove(repo.name, repo.blob_store!)));

  return (
    <div className="flex flex-col gap-3">
      <p className="text-sm" aria-live="polite">
        {p ? moveLine(p) : `Moving to ${repo.blob_store}…`}
      </p>
      <p className="text-xs text-muted-foreground">
        New uploads and cache fills already go to <span className="font-mono">{repo.blob_store}</span>; a background
        job copies the existing files.{" "}
        {can("tasks:read") && (
          <>
            Follow the job in <Link to="/tasks">Tasks</Link>.
          </>
        )}
      </p>
      {progress.error && (
        <Alert variant="destructive">
          <AlertDescription>{progress.error.message}</AlertDescription>
        </Alert>
      )}
      {canMove && (
        <div className="flex flex-wrap items-center gap-3">
          <Button variant="outline" size="sm" disabled={busy} onClick={resume}>
            Resume
          </Button>
          <span className="text-xs text-muted-foreground">
            Only when the move job failed or was interrupted (see Tasks): each click queues another job. Files already
            moved are kept.
          </span>
        </div>
      )}
      {failure && (
        <Alert variant="destructive">
          <AlertDescription>{failure}</AlertDescription>
        </Alert>
      )}
    </div>
  );
}

function MoveDialog({ repo, onClose, onStarted }: { repo: Repository; onClose: () => void; onStarted: () => void }) {
  const { can } = useSession();
  const canList = can("blobstores:read");
  const stores = useFetch(() => (canList ? listBlobStores() : Promise.resolve(null)), [canList]);
  const others = (stores.data ?? []).filter((s) => s.name !== repo.blob_store);
  const [target, setTarget] = useState("");
  const { failure, busy, run } = useSave();

  async function save() {
    if (await run(() => startMove(repo.name, target.trim()))) {
      onStarted();
      onClose();
    }
  }

  return (
    <FormDialog
      title={`Move ${repo.name} to another blob store`}
      description={
        <>
          New uploads and cache fills go to the target at once, and a background job copies the existing files. The
          repository stays usable throughout. The old copies are removed later by the{" "}
          <span className="font-mono">blob-gc</span> task, once nothing references them.
        </>
      }
      submit="Start move"
      busy={busy || !target.trim()}
      failure={failure || stores.error?.message || ""}
      onSubmit={save}
      onClose={onClose}
    >
      <Field label="Target blob store" help={`Now: ${repo.blob_store}.`}>
        {canList ? (
          <SelectBox className="w-full" required value={target} onChange={(v) => setTarget(v)}>
            <Option value="">{!stores.data ? "Loading…" : others.length ? "Choose…" : "No other blob store"}</Option>
            {others.map((s) => (
              <Option key={s.name} value={s.name}>
                {s.name} ({s.type})
              </Option>
            ))}
          </SelectBox>
        ) : (
          <Input
            required
            className="font-mono"
            autoComplete="off"
            value={target}
            onChange={(e) => setTarget(e.target.value)}
          />
        )}
      </Field>
    </FormDialog>
  );
}
