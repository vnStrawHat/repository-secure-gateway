import { useState } from "react";
import { ApiError } from "@/api/client";
import { createException, listRepos } from "@/api/endpoints";
import type { Repository } from "@/api/types";
import { Field } from "@/components/Field";
import { FormSheet } from "@/components/FormSheet";
import { Input } from "@/components/ui/input";
import { Option, SelectBox } from "@/components/SelectBox";
import { Textarea } from "@/components/ui/textarea";
import { day } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { formats, hasPolicy } from "../repositories/model";
import { exceptionBody, exceptionDraft, type ExceptionDraft } from "./model";

/**
 * "Add exception" on the screen that shows the package (spec 071): the form as
 * a sheet over it, prefilled. Mounted only while open; `onSaved` reloads what
 * the exception may have changed.
 */
export function AddException({ prefill, onClose, onSaved }: { prefill: Record<string, string>; onClose: () => void; onSaved: () => void }) {
  const repos = useFetch(listRepos, []);
  return (
    <ExceptionDialog
      initial={exceptionDraft(new URLSearchParams(prefill))}
      repos={(repos.data ?? []).filter((r) => r.type !== "group")}
      onClose={onClose}
      onSaved={onSaved}
    />
  );
}

/** Creates an exception from `initial` (empty, or prefilled by another screen). Mounted only while open. */
export function ExceptionDialog({
  initial,
  repos,
  onClose,
  onSaved,
}: {
  initial: ExceptionDraft;
  repos: Repository[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [d, setD] = useState(initial);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);
  const set = (p: Partial<ExceptionDraft>) => setD({ ...d, ...p });
  const scoped = repos.find((r) => r.name === d.repository);

  async function save() {
    setBusy(true);
    setFailure("");
    setErrors({});
    try {
      // A repository fixes the format, whatever the prefill said.
      await createException(exceptionBody(scoped ? { ...d, format: scoped.format } : d));
      onSaved();
      onClose();
    } catch (err) {
      setFailure((err as ApiError).message);
      setErrors((err as ApiError).fields ?? {});
    } finally {
      setBusy(false);
    }
  }

  return (
    <FormSheet
      title="Add exception"
      description="Lets matching versions through a malicious flag or a policy rule until it expires. You are recorded as the approver; the exception is audited."
      submit="Add exception"
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <Field label="Repository" error={errors.repository} help="Empty: every repository of the format.">
          <SelectBox
            value={d.repository}
            onChange={(v) => {
              const r = repos.find((x) => x.name === v);
              set({ repository: v, ...(r ? { format: r.format } : {}) });
            }}
          >
            <Option value="">All repositories</Option>
            {/* Keep a prefilled name selectable even before the list arrives. */}
            {d.repository && !scoped && <Option value={d.repository}>{d.repository}</Option>}
            {repos.map((r) => (
              <Option key={r.name} value={r.name}>
                {r.name} ({r.format})
              </Option>
            ))}
          </SelectBox>
        </Field>
        <Field label="Format" error={errors.format}>
          <SelectBox value={scoped?.format ?? d.format} disabled={!!scoped} onChange={(v) => set({ format: v })}>
            {formats.filter((f) => hasPolicy(f.key)).map((f) => (
              <Option key={f.key} value={f.key}>
                {f.label}
              </Option>
            ))}
          </SelectBox>
        </Field>
      </div>
      <Field
        label="Package"
        error={errors.package}
        help="Package key; * matches any run of characters. Maven group:artifact, npm @scope/name, Docker image name."
      >
        <Input
          required
          className="font-mono"
          autoComplete="off"
          placeholder="com.example:demo-*"
          value={d.package}
          onChange={(e) => set({ package: e.target.value })}
        />
      </Field>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <Field
          label="Versions"
          error={errors.versions}
          help={
            (scoped?.format ?? d.format) === "docker"
              ? "Tag pattern such as 3.*; empty: all tags. Not used for image scan findings: those match image and advisory only (a pull by digest has no tag)."
              : "Such as >=1.2.0, <2.0.0; empty: all versions."
          }
        >
          <Input className="font-mono" autoComplete="off" value={d.versions} onChange={(e) => set({ versions: e.target.value })} />
        </Field>
        <Field label="Advisory" error={errors.advisory_id} help="Empty: any advisory.">
          <Input
            className="font-mono"
            autoComplete="off"
            placeholder="Any"
            value={d.advisory_id}
            onChange={(e) => set({ advisory_id: e.target.value })}
          />
        </Field>
      </div>
      <Field label="Reason" error={errors.reason}>
        <Textarea required rows={3} value={d.reason} onChange={(e) => set({ reason: e.target.value })} />
      </Field>
      <Field label="Expires" error={errors.expires_at} help="Optional; the exception stops matching after the end of this day.">
        <Input type="date" min={day(new Date().toISOString())} className="w-48" value={d.expires} onChange={(e) => set({ expires: e.target.value })} />
      </Field>
    </FormSheet>
  );
}
