import { useState } from "react";
import { createToken } from "@/api/endpoints";
import { Field } from "@/components/Field";
import { FormSheet } from "@/components/FormSheet";
import { Input } from "@/components/ui/input";
import { useSave } from "@/lib/useSave";

/**
 * Creates a token (spec 064). The value exists only in the server's answer:
 * on success the sheet closes and hands it to the page, which shows it once.
 * Mounted only while open.
 */
export function CreateTokenSheet({ onClose, onCreated }: { onClose: () => void; onCreated: (token: { name: string; value: string }) => void }) {
  const [name, setName] = useState("");
  const [days, setDays] = useState("90");
  const { errors, failure, busy, run } = useSave();

  async function create() {
    let value = "";
    if (await run(async () => (value = (await createToken(name.trim(), Number(days) || 0)).token))) {
      onCreated({ name: name.trim(), value });
      onClose();
    }
  }

  return (
    <FormSheet
      title="Create token"
      description="It has the same access as your account, no more. The token is shown once, after it is created."
      submit="Create token"
      busy={busy}
      failure={failure}
      onSubmit={create}
      onClose={onClose}
    >
      <Field label="Name" error={errors.name}>
        <Input required maxLength={100} autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label="Expires after (days)" error={errors.expires_days} help="0: never expires.">
        <Input type="number" min={0} required value={days} onChange={(e) => setDays(e.target.value)} />
      </Field>
    </FormSheet>
  );
}
