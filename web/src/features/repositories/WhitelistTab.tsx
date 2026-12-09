import { Plus, TriangleAlert, X } from "lucide-react";
import { useEffect, useState } from "react";
import { ApiError } from "@/api/client";
import { getWhitelist, putWhitelist } from "@/api/endpoints";
import type { Repository, Whitelist, WhitelistEntry } from "@/api/types";
import { ActionsHead, RowAction, RowActions } from "@/components/RowActions";
import { Blank, Cell, Cells, figure, Panel } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useFetch } from "@/lib/useFetch";
import { sameWhitelist, whitelistBody } from "./model";
import { SaveBar } from "./SaveBar";

/** Whitelist of a proxy or hosted repository, replaced as a whole on save. */
export function WhitelistTab({ repo, canEdit, onSaved }: { repo: Repository; canEdit: boolean; onSaved: () => void }) {
  const saved = useFetch(() => getWhitelist(repo.name), [repo.name]);
  const [draft, setDraft] = useState<Whitelist>({ enabled: false, entries: [] });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (saved.data) setDraft(whitelistBody(saved.data));
    setErrors({});
    setFailure("");
  }, [saved.data]);

  if (saved.error) {
    return (
      <Alert variant="destructive" className="m-4 w-auto">
        <AlertDescription>{saved.error.message}</AlertDescription>
      </Alert>
    );
  }
  if (!saved.data) return null;

  const entries = draft.entries ?? [];
  const docker = repo.format === "docker";
  // Adding or removing a row shifts the indexes the field errors refer to.
  const setEntries = (e: WhitelistEntry[], keepErrors = false) => {
    setDraft({ ...draft, entries: e });
    if (!keepErrors) setErrors({});
  };
  const edit = (i: number, p: Partial<WhitelistEntry>) =>
    setEntries(entries.map((e, j) => (j === i ? { ...e, ...p } : e)), true);

  async function save() {
    const body = whitelistBody(draft);
    setDraft(body);
    setBusy(true);
    setFailure("");
    setErrors({});
    try {
      saved.setData((await putWhitelist(repo.name, body)) ?? body);
      onSaved();
    } catch (e) {
      setFailure((e as ApiError).message);
      setErrors((e as ApiError).fields ?? {});
    } finally {
      setBusy(false);
    }
  }

  function discard() {
    setDraft(whitelistBody(saved.data!));
    setErrors({});
    setFailure("");
  }

  return (
    <>
      <Panel className="border-t-0">
        <Cells>
          <Cell
            title={<span id="wl-h">Whitelist is {draft.enabled ? "on" : "off"}</span>}
            action={
              <Switch
                aria-labelledby="wl-h"
                checked={draft.enabled}
                disabled={!canEdit}
                onCheckedChange={(enabled) => setDraft({ ...draft, enabled })}
              />
            }
          >
            <p className="text-sm text-muted-foreground">
              {draft.enabled
                ? "Default deny: only packages that match an entry are served. Malicious versions stay blocked even when listed."
                : "Every package passes this check; malicious packages and policy rules still apply."}
            </p>
            {canEdit && draft.enabled && !saved.data.enabled && (
              <Alert className="border-amber-500/50 *:[svg]:text-amber-500">
                <TriangleAlert aria-hidden="true" />
                <AlertDescription>
                  Once saved, every package without a matching entry is blocked in this repository
                  {entries.length === 0 ? ", which is everything: add entries first" : ""}.
                </AlertDescription>
              </Alert>
            )}
          </Cell>
        </Cells>
        <Cells grow>
          <Cell
            title="Entries"
            action={
              canEdit && (
                <Button variant="outline" size="xs" onClick={() => setEntries([...entries, { package: "", versions: "" }])}>
                  <Plus aria-hidden="true" />
                  Add entry
                </Button>
              )
            }
            flush
          >
            <p className="border-b px-4 py-2 text-sm text-muted-foreground">
              {docker
                ? "Image pattern (* matches anything) and an optional tag pattern such as 3.*."
                : "Package pattern (* matches anything, such as com.example:* or @demo/*) and an optional version range such as >=1.2.0, <2.0.0."}
            </p>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{docker ? "Image pattern" : "Package pattern"}</TableHead>
                  <TableHead>{docker ? "Tags" : "Versions"}</TableHead>
                  {canEdit && (
                    <ActionsHead />
                  )}
                </TableRow>
              </TableHeader>
              <TableBody>
                {entries.map((e, i) => (
                  <TableRow key={i}>
                    <TableCell className={canEdit ? "py-0.5 align-top" : undefined}>
                      <EntryField
                        label={`Entry ${i + 1} package`}
                        value={e.package}
                        error={errors[`entries[${i}].package`] ?? errors[`entries[${i}]`]}
                        readOnly={!canEdit}
                        onChange={(v) => edit(i, { package: v })}
                      />
                    </TableCell>
                    <TableCell className={canEdit ? "py-0.5 align-top" : undefined}>
                      <EntryField
                        label={`Entry ${i + 1} versions`}
                        value={e.versions}
                        placeholder="all"
                        error={errors[`entries[${i}].versions`]}
                        readOnly={!canEdit}
                        onChange={(v) => edit(i, { versions: v })}
                      />
                    </TableCell>
                    {canEdit && (
                      <RowActions className="py-1 align-top">
                        <RowAction label="Remove" tone="danger" onClick={() => setEntries(entries.filter((_, j) => j !== i))}>
                          <X aria-hidden="true" />
                        </RowAction>
                      </RowActions>
                    )}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            {entries.length === 0 && <Blank>No entries</Blank>}
            {errors.entries && <p className="border-t px-4 py-2 text-xs text-destructive">{errors.entries}</p>}
            {!canEdit && <p className="border-t px-4 py-2 text-sm text-muted-foreground">You can view the whitelist but not change it.</p>}
          </Cell>
        </Cells>
      </Panel>
      <SaveBar
        d={{ failure, busy, save, discard, dirty: canEdit && !sameWhitelist(draft, saved.data) }}
      />
    </>
  );
}

/** One value of an entry: an input in the row, or its text when the whitelist is read-only. */
function EntryField({
  label,
  value,
  placeholder,
  error,
  readOnly,
  onChange,
}: {
  label: string;
  value: string;
  placeholder?: string;
  error?: string;
  readOnly: boolean;
  onChange: (v: string) => void;
}) {
  if (readOnly) return <span className={figure}>{value || placeholder}</span>;
  return (
    <div className="flex flex-col gap-1">
      <Input
        aria-label={label}
        aria-invalid={error ? true : undefined}
        className="h-7 font-mono text-xs md:text-xs"
        autoComplete="off"
        placeholder={placeholder}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
      {error && <p className="text-xs whitespace-normal text-destructive">{error}</p>}
    </div>
  );
}
