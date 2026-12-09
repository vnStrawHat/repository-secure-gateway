import { useState } from "react";
import { createBlobStore } from "@/api/endpoints";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Option, SelectBox } from "@/components/SelectBox";
import { Switch } from "@/components/ui/switch";
import { FormSheet } from "@/components/FormSheet";
import { useSave } from "@/lib/useSave";
import { storeBody, storeDraft, type StoreDraft } from "./model";

/** Creates a file or S3 store; the server opens and checks it before saving. */
export function CreateStoreDialog({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [d, setD] = useState(storeDraft);
  const { errors, failure, busy, run } = useSave();
  const set = (p: Partial<StoreDraft>) => setD({ ...d, ...p });
  const text = (key: keyof StoreDraft, props: { mono?: boolean; required?: boolean; type?: string } = {}) => (
    <Input
      required={props.required}
      type={props.type}
      autoComplete="off"
      className={props.mono ? "font-mono" : undefined}
      value={d[key] as string}
      onChange={(e) => set({ [key]: e.target.value })}
    />
  );

  async function save() {
    if (await run(() => createBlobStore(storeBody(d)))) {
      onSaved();
      onClose();
    }
  }

  return (
    <FormSheet
      title="Create blob store"
      description="Repositories keep their files in a blob store. The store is opened and checked before it is saved."
      submit="Create blob store"
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <Field label="Name" error={errors.name} help="Lowercase letters, digits, . _ -">
          {text("name", { mono: true, required: true })}
        </Field>
        <Field label="Type" error={errors.type}>
          <SelectBox value={d.type} onChange={(v) => set({ type: v as StoreDraft["type"] })}>
            <Option value="file">File system</Option>
            <Option value="s3">S3-compatible object storage</Option>
          </SelectBox>
        </Field>
      </div>
      {d.type === "file" ? (
        <Field label="Path" help="A directory on the gateway server.">
          {text("path", { mono: true, required: true })}
        </Field>
      ) : (
        <>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <Field label="Endpoint" help="Empty for the provider's default.">
              {text("endpoint", { mono: true })}
            </Field>
            <Field label="Region">{text("region", { mono: true })}</Field>
            <Field label="Bucket">{text("bucket", { mono: true, required: true })}</Field>
            <Field label="Prefix" help="Optional key prefix inside the bucket.">
              {text("prefix", { mono: true })}
            </Field>
            <Field label="Access key">{text("access_key", { mono: true })}</Field>
            <Field label="Secret key" help="Write-only: never shown again.">
              {text("secret_key", { type: "password" })}
            </Field>
          </div>
          <div className="flex items-start gap-2.5">
            <Switch
              id="store-path-style"
              checked={d.path_style}
              onCheckedChange={(v) => set({ path_style: v })}
              className="mt-px"
            />
            <div className="flex flex-col gap-0.5">
              <Label htmlFor="store-path-style">Path-style addressing</Label>
              <span className="text-xs text-muted-foreground">Bucket in the URL path instead of the host name</span>
            </div>
          </div>
        </>
      )}
    </FormSheet>
  );
}
