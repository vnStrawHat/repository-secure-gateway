import { useEffect, useState } from "react";
import { ApiError } from "@/api/client";
import { updateRepo } from "@/api/endpoints";
import type { Repository } from "@/api/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { sameBody, toBody } from "./model";

/** An editable copy of a repository, saved with PUT of the whole repository. */
export function useRepoDraft(repo: Repository, onSaved: (r: Repository) => void, onDirty?: (dirty: boolean) => void) {
  const [draft, setDraft] = useState(repo);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    setDraft(repo);
    setErrors({});
    setFailure("");
  }, [repo]);

  async function save() {
    setBusy(true);
    setFailure("");
    try {
      onSaved(await updateRepo(repo.name, toBody(draft)));
    } catch (e) {
      const err = e as ApiError;
      setFailure(err.message);
      setErrors(err.fields ?? {});
    } finally {
      setBusy(false);
    }
  }

  function discard() {
    setDraft(repo);
    setErrors({});
    setFailure("");
  }

  const dirty = !sameBody(draft, repo);
  // The sheet around the tab asks before it closes on unsaved changes.
  useEffect(() => {
    onDirty?.(dirty);
    return () => onDirty?.(false);
  }, [dirty, onDirty]);

  return { draft, setDraft, errors, failure, busy, dirty, save, discard };
}

/** The Save / Discard bar of a tab, stuck to the bottom of the page under the tab's panel; the server's refusal stays with it. */
export function SaveBar({
  d,
}: {
  d: { failure: string; dirty: boolean; busy: boolean; save: () => void; discard: () => void };
}) {
  if (!d.failure && !d.dirty) return null;
  return (
    <div className="sticky bottom-0 z-10 border-t bg-card">
      {d.failure && (
        <Alert variant="destructive" className="m-4 w-auto">
          <AlertDescription>{d.failure}</AlertDescription>
        </Alert>
      )}
      {d.dirty && (
        <div role="region" aria-label="Unsaved changes" className="flex h-10 items-center justify-between gap-3 px-4">
          <span className="min-w-0 truncate font-mono text-xs text-muted-foreground">Unsaved changes · saving is recorded in the audit log</span>
          <div className="flex shrink-0 gap-2">
            <Button variant="outline" size="sm" onClick={d.discard} disabled={d.busy}>
              Discard
            </Button>
            <Button size="sm" onClick={d.save} disabled={d.busy}>
              Save changes
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
