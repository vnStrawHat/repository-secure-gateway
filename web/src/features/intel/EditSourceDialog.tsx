import { useState } from "react";
import { ApiError } from "@/api/client";
import { updateIntelSource } from "@/api/endpoints";
import type { IntelMode, IntelSource } from "@/api/types";
import { Field } from "@/components/Field";
import { FormSheet } from "@/components/FormSheet";
import { Input } from "@/components/ui/input";
import { Option, SelectBox } from "@/components/SelectBox";

/** Edits mode, schedule and base URL of one source. Mounted only while open, so it starts from the source. */
export function EditSourceDialog({
  source,
  onClose,
  onSaved,
}: {
  source: IntelSource;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [mode, setMode] = useState<IntelMode>(source.mode);
  const [schedule, setSchedule] = useState(source.schedule);
  const [baseURL, setBaseURL] = useState(source.base_url);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);

  async function save() {
    setBusy(true);
    setFailure("");
    setErrors({});
    try {
      await updateIntelSource(source.name, { mode, schedule: schedule.trim(), base_url: baseURL.trim() });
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
      title={`Edit source ${source.name}`}
      description="Changes apply to every ecosystem of this source and are audited."
      submit="Save"
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      <Field
        label="Mode"
        error={errors.mode}
        help="Online: the gateway downloads on the schedule. Import: an administrator uploads files (air-gapped)."
      >
        <SelectBox value={mode} onChange={(v) => setMode(v as IntelMode)}>
          <Option value="online">Online sync</Option>
          <Option value="import">Import only</Option>
        </SelectBox>
      </Field>
      <Field label="Schedule" error={errors.schedule} help="Cron expression in server time, e.g. 0 4 * * * (daily at 04:00).">
        <Input className="font-mono" autoComplete="off" value={schedule} onChange={(e) => setSchedule(e.target.value)} />
      </Field>
      <Field label="Base URL" error={errors.base_url} help="Files are fetched from <base URL>/<Ecosystem>/all.zip.">
        <Input
          type="url"
          className="font-mono"
          autoComplete="off"
          placeholder="https://intel.example.com/data"
          value={baseURL}
          onChange={(e) => setBaseURL(e.target.value)}
        />
      </Field>
    </FormSheet>
  );
}
