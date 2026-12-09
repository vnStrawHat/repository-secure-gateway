import { RefreshCw, Trash2, Upload } from "lucide-react";
import { createContext, useContext, useEffect, useRef, useState, type ChangeEvent, type ReactNode, type RefObject } from "react";
import { importIntel, purgeIntelEcosystem, setIntelEcosystem, syncIntel } from "@/api/endpoints";
import type { IntelEcosystem, IntelMode } from "@/api/types";
import { RowAction } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { StatusBadge, type Tone } from "@/components/StatusBadge";
import { Switch } from "@/components/ui/switch";
import { importOutcome, isDistro, offWarning, records } from "./model";

// After "Sync now" (202) the table is refreshed once after this delay.
const syncRefreshMs = 5000;

type Note = { tone: Tone; label: string; text: string };

/** What a source's rows share; set by `SourceCard`. */
export const SourceContext = createContext<{ source: string; mode: IntelMode; canEdit: boolean; onChanged: () => void }>({
  source: "",
  mode: "online",
  canEdit: false,
  onChanged: () => {},
});

type RowState = {
  on: boolean;
  busy: boolean;
  upload?: { name: string; progress: number };
  note?: Note;
  file: RefObject<HTMLInputElement | null>;
  setOn: (enabled: boolean) => void;
  ask: (what: "off" | "purge") => void;
  sync: () => void;
  pick: (ev: ChangeEvent<HTMLInputElement>) => void;
};
const RowContext = createContext<RowState | null>(null);
const useRow = () => useContext(RowContext)!;

/** What the "Result" column says about an ecosystem. */
export function resultText(e: IntelEcosystem): string {
  return e.error
    ? e.error
    : e.enabled === false
      ? "Off: frozen; rules keep blocking by the loaded data until it is deleted."
      : e.status !== "never"
        ? "OK"
        : isDistro(e.ecosystem)
          ? `No data yet: loaded once a repository names ${e.ecosystem}. Until then its packages are served unchecked by these advisories.`
          : `No data yet: ${e.ecosystem} packages are served unchecked by these advisories until the first load.`;
}

/**
 * One source × ecosystem (specs 047, 065): the state of its row. It wraps the
 * row a `DataTable` drew and hands the row's cells its switch, its actions
 * (Sync now / Import zip, or Delete data once switched off) and, for the
 * "Result" cell, an upload's progress or the outcome of an action.
 */
export function EcosystemRow({ row: e, children }: { row: IntelEcosystem; children: ReactNode }) {
  const { source, onChanged } = useContext(SourceContext);
  const file = useRef<HTMLInputElement>(null);
  const [note, setNote] = useState<Note>();
  const [syncing, setSyncing] = useState(false);
  const [upload, setUpload] = useState<{ name: string; progress: number }>();
  const [confirm, setConfirm] = useState<"off" | "purge">();
  const on = e.enabled !== false;
  // A new load has its own result to show: the outcome of the action that led to it gives way.
  useEffect(() => setNote(undefined), [e.status, e.loaded_at, e.error]);

  async function setOn(enabled: boolean) {
    setNote(undefined);
    try {
      await setIntelEcosystem(e.ecosystem, enabled);
      if (enabled) setNote({ tone: "info", label: "On", text: `${e.ecosystem} is synced and matched again; a first load is queued when it has no data.` });
      onChanged();
    } catch (err) {
      setNote({ tone: "danger", label: "Not changed", text: (err as Error).message });
    }
  }

  async function sync() {
    setSyncing(true);
    setNote(undefined);
    try {
      await syncIntel(source, e.ecosystem);
      setNote({ tone: "info", label: "Sync started", text: "The table refreshes in a few seconds." });
      setTimeout(onChanged, syncRefreshMs);
    } catch (err) {
      setNote({ tone: "danger", label: "Sync not started", text: (err as Error).message });
    } finally {
      setSyncing(false);
    }
  }

  async function pick(ev: ChangeEvent<HTMLInputElement>) {
    const f = ev.target.files?.[0];
    ev.target.value = ""; // the same file can be picked again
    if (!f) return;
    setNote(undefined);
    setUpload({ name: f.name, progress: 0 });
    try {
      const snap = await importIntel(source, e.ecosystem, f, (progress) => setUpload({ name: f.name, progress }));
      const o = importOutcome(e.ecosystem, snap);
      setNote(o.ok ? { tone: "positive", label: "Imported", text: o.text } : { tone: "danger", label: "Import failed", text: o.text });
    } catch (err) {
      setNote({ tone: "danger", label: "Import failed", text: (err as Error).message });
    } finally {
      setUpload(undefined);
      onChanged();
    }
  }

  const busy = syncing || !!upload;
  return (
    <RowContext.Provider value={{ on, busy, upload, note, file, setOn, ask: setConfirm, sync, pick }}>
      {children}
      <ConfirmDialog
        open={confirm === "off"}
        onOpenChange={(o) => !o && setConfirm(undefined)}
        title={`Turn off ${e.ecosystem}?`}
        description={offWarning(e.ecosystem)}
        action="Turn off"
        onConfirm={async () => {
          await setIntelEcosystem(e.ecosystem, false);
          setConfirm(undefined);
          onChanged();
        }}
      />
      <ConfirmDialog
        open={confirm === "purge"}
        onOpenChange={(o) => !o && setConfirm(undefined)}
        title={`Delete ${e.ecosystem} data?`}
        description={`Deletes the ${records(e.records)} loaded ${e.ecosystem} advisories, their load history, and the findings and alerts evaluated with them; rules stop blocking by them. Turning ${e.ecosystem} on again loads and evaluates it anew.`}
        action="Delete data"
        typeToConfirm={e.ecosystem}
        onConfirm={async () => {
          await purgeIntelEcosystem(e.ecosystem);
          setConfirm(undefined);
          onChanged();
        }}
      />
    </RowContext.Provider>
  );
}

/** The "In use" cell: turning an ecosystem off asks first. */
export function InUse({ e }: { e: IntelEcosystem }) {
  const { canEdit } = useContext(SourceContext);
  const { on, busy, setOn, ask } = useRow();
  return <Switch aria-label={`Use ${e.ecosystem} advisories`} checked={on} disabled={!canEdit || busy} onCheckedChange={(v) => (v ? setOn(true) : ask("off"))} />;
}

/**
 * The "Result" cell: one line. While a file uploads, its progress; after an
 * action, its outcome; otherwise what the last load left. An error is read in
 * full, so it wraps.
 */
export function Result({ e }: { e: IntelEcosystem }) {
  const { upload, note } = useRow();
  if (upload) {
    const text = upload.progress < 1 ? `Uploading ${upload.name}: ${Math.round(upload.progress * 100)}%` : `Uploaded. Loading ${e.ecosystem} records; this can take a few minutes.`;
    return (
      <div role="status" className="flex items-center gap-2">
        <progress className="h-1 w-24 shrink-0 accent-primary" max={1} value={upload.progress} aria-label={`Upload of ${upload.name}`} />
        <span className="truncate text-muted-foreground" title={text}>
          {text}
        </span>
      </div>
    );
  }
  if (note) {
    return (
      <div role="status" className="flex items-center gap-2">
        <StatusBadge tone={note.tone} label={note.label} />
        <span className={note.tone === "danger" ? "py-1 whitespace-normal" : "truncate"} title={note.text}>
          {note.text}
        </span>
      </div>
    );
  }
  const text = resultText(e);
  return (
    <div className={e.error ? "py-1 whitespace-normal text-destructive" : "truncate text-muted-foreground"} title={text}>
      {text}
    </div>
  );
}

/** The row's actions. */
export function EcosystemActions({ e }: { e: IntelEcosystem }) {
  const { mode } = useContext(SourceContext);
  const { on, busy, file, sync, ask, pick } = useRow();
  return (
    <>
      {on && mode === "online" && (
        <RowAction label="Sync now" tone="run" disabled={busy} onClick={sync}>
          <RefreshCw aria-hidden="true" />
        </RowAction>
      )}
      {on && (
        <RowAction label="Import zip" disabled={busy} onClick={() => file.current?.click()}>
          <Upload aria-hidden="true" />
        </RowAction>
      )}
      {!on && (
        <RowAction label="Delete data" tone="danger" onClick={() => ask("purge")}>
          <Trash2 aria-hidden="true" />
        </RowAction>
      )}
      <input ref={file} type="file" accept=".zip,application/zip" hidden aria-label={`OSV export (.zip) for ${e.ecosystem}`} onChange={pick} />
    </>
  );
}
