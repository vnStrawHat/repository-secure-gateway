import { useId, useState } from "react";
import type { ApiError } from "@/api/client";
import { updateTask } from "@/api/endpoints";
import type { Task } from "@/api/types";
import { Field } from "@/components/Field";
import { FormSheet } from "@/components/FormSheet";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { cronText } from "./model";

/** Edits a task's schedule and enabled flag. Mounted only while open. */
export function EditTaskDialog({ task, onClose, onSaved }: { task: Task; onClose: () => void; onSaved: () => void }) {
  const [schedule, setSchedule] = useState(task.schedule);
  const [enabled, setEnabled] = useState(task.enabled);
  const [error, setError] = useState<{ field?: string; text: string }>();
  const [busy, setBusy] = useState(false);
  const switchId = useId();

  async function save() {
    setBusy(true);
    setError(undefined);
    try {
      await updateTask(task.name, { schedule: schedule.trim(), enabled });
      onSaved();
      onClose();
    } catch (err) {
      const a = err as ApiError;
      setError(a.fields?.schedule ? { field: a.fields.schedule, text: "" } : { text: a.message });
    } finally {
      setBusy(false);
    }
  }

  const words = cronText(schedule);
  return (
    <FormSheet
      title={`Edit ${task.name}`}
      description="The schedule is kept across restarts. Changes are audited."
      submit="Save"
      busy={busy}
      failure={error?.text ?? ""}
      onSubmit={save}
      onClose={onClose}
    >
      <Field
        label="Schedule"
        error={error?.field}
        help={words ? `${words} (server time)` : "Cron: minute hour day-of-month month day-of-week, server time."}
      >
        <Input required autoComplete="off" className="font-mono" value={schedule} onChange={(e) => setSchedule(e.target.value)} />
      </Field>
      <div className="flex items-center gap-2.5">
        <Switch id={switchId} checked={enabled} onCheckedChange={setEnabled} />
        <Label htmlFor={switchId}>Enabled</Label>
      </div>
    </FormSheet>
  );
}
