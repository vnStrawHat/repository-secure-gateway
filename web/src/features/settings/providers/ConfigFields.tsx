import type { FieldErrors } from "@/api/client";
import type { AuthProvider } from "@/api/types";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { callbackUrls, configFields, isLdaps, type ConfigDraft, type ConfigField, type ProviderDraft } from "./model";

/** The type's settings, grouped under their headings. */
export function ConfigFields({
  draft,
  stored,
  errors,
  onChange,
}: {
  draft: ProviderDraft;
  stored?: AuthProvider;
  errors: FieldErrors;
  onChange: (c: ConfigDraft) => void;
}) {
  const c = draft.config;
  const setC = (k: string, v: string | boolean) => onChange({ ...c, [k]: v });
  const groups: ConfigField[][] = [];
  for (const f of configFields[draft.type]) {
    if (f.heading || groups.length === 0) groups.push([]);
    groups[groups.length - 1].push(f);
  }

  function control(f: ConfigField) {
    const err = errors[`config.${f.key}`];
    const value = String(c[f.key] ?? "");
    if (f.kind === "bool") {
      // StartTLS is the only switch; ldaps:// is already encrypted.
      const off = f.key === "start_tls" && isLdaps(c.url);
      return (
        <div key={f.key} className="flex items-center gap-2.5 sm:col-span-2">
          <Switch id={`cfg-${f.key}`} checked={c[f.key] === true && !off} disabled={off} onCheckedChange={(v) => setC(f.key, v)} />
          <Label htmlFor={`cfg-${f.key}`}>
            {f.label} {off && <span className="font-normal text-muted-foreground">(ldaps:// is already encrypted)</span>}
          </Label>
          {err && <span className="text-xs text-destructive">{err}</span>}
        </div>
      );
    }
    if (f.kind === "xml")
      return (
        <Field key={f.key} label={f.label} error={err} help={f.help} className="sm:col-span-2">
          <Textarea
            required={f.required}
            rows={6}
            spellCheck={false}
            className="max-h-72 font-mono text-xs"
            placeholder={f.placeholder}
            value={value}
            onChange={(e) => setC(f.key, e.target.value)}
          />
        </Field>
      );
    const isSet = stored?.config[`${f.key}_set`] === true;
    const help =
      f.kind === "secret" ? (isSet ? "Stored. Leave empty to keep it." : "Write-only: never shown again.") : f.help;
    const placeholder =
      f.key === "display_name"
        ? draft.name || "the provider name"
        : f.key === "sp_entity_id"
          ? callbackUrls(window.location.origin, "saml", draft.name).metadata
          : f.kind === "secret" && isSet
            ? "••••••••"
            : f.placeholder;
    return (
      <Field key={f.key} label={f.label} error={err} help={help}>
        <Input
          type={f.kind === "secret" ? "password" : f.kind === "seconds" ? "number" : "text"}
          {...(f.kind === "seconds" ? { min: 1, max: 120 } : {})}
          required={f.required}
          autoComplete={f.kind === "secret" ? "new-password" : "off"}
          className={f.kind === "secret" || f.key === "display_name" ? undefined : "font-mono"}
          placeholder={placeholder}
          value={value}
          onChange={(e) => setC(f.key, e.target.value)}
        />
      </Field>
    );
  }

  return groups.map((g) => (
    <div key={g[0].key} className="flex flex-col gap-3">
      {g[0].heading && <h3 className="text-sm font-medium">{g[0].heading}</h3>}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">{g.map(control)}</div>
    </div>
  ));
}
