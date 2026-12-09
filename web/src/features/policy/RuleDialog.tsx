import { useState } from "react";
import { ApiError } from "@/api/client";
import { createRule, updateRule } from "@/api/endpoints";
import type { FixFilter, PolicyRule, Repository, RuleAction, RuleScope, Severity } from "@/api/types";
import { Field } from "@/components/Field";
import { FormSheet } from "@/components/FormSheet";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Option, SelectBox } from "@/components/SelectBox";
import { Switch } from "@/components/ui/switch";
import { fixLabels, ruleBody, ruleDraft, scopeLabels, severities } from "./model";

/** Creates a rule, or edits `rule`. Mounted only while open, so it starts from the rule. */
export function RuleDialog({
  rule,
  repos,
  onClose,
  onSaved,
}: {
  rule?: PolicyRule;
  repos: Repository[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [d, setD] = useState(() => ruleDraft(rule));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [failure, setFailure] = useState("");
  const [busy, setBusy] = useState(false);
  const set = (p: Partial<typeof d>) => setD({ ...d, ...p });

  async function save() {
    setBusy(true);
    setFailure("");
    setErrors({});
    try {
      await (rule ? updateRule(rule.id, ruleBody(d)) : createRule(ruleBody(d)));
      onSaved();
      onClose();
    } catch (err) {
      const a = err as ApiError;
      if (a.status === 409) setErrors({ name: a.message });
      else {
        setFailure(a.message);
        setErrors(a.fields ?? {});
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <FormSheet
      title={rule ? `Edit rule ${rule.name}` : "Create rule"}
      description="An advisory matches when its severity or its CVSS score reaches a threshold. Changes are audited."
      submit={rule ? "Save" : "Create rule"}
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      <Field label="Name" error={errors.name}>
        <Input required maxLength={100} autoComplete="off" value={d.name} onChange={(e) => set({ name: e.target.value })} />
      </Field>
      <Field label="Scope" error={errors.repository} help="Global rules apply to every proxy and hosted repository.">
        <SelectBox value={d.repository} onChange={(v) => set({ repository: v })}>
          <Option value="">Global</Option>
          {d.repository && !repos.some((r) => r.name === d.repository) && (
            <Option value={d.repository}>{d.repository}</Option>
          )}
          {repos.map((r) => (
            <Option key={r.name} value={r.name}>
              {r.name} ({r.format})
            </Option>
          ))}
        </SelectBox>
      </Field>
      <Field
        label="Applies to"
        error={errors.scope}
        help={
          d.scope === "packages"
            ? "Package downloads of every format; Docker image pulls are not checked by this rule."
            : "Image pulls are checked against the image's scan findings. Base images carry many advisories without a fix, so image rules usually want Fix: Fix available."
        }
      >
        <SelectBox value={d.scope} onChange={(v) => set({ scope: v as RuleScope })}>
          {(Object.keys(scopeLabels) as RuleScope[]).map((k) => (
            <Option key={k} value={k}>
              {scopeLabels[k]}
            </Option>
          ))}
        </SelectBox>
      </Field>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <Field label="Severity at least" error={errors.min_severity}>
          <SelectBox value={d.min_severity} onChange={(v) => set({ min_severity: v as Severity | "" })}>
            <Option value="">Not used</Option>
            {severities.map((s) => (
              <Option key={s} value={s}>
                {s}
              </Option>
            ))}
          </SelectBox>
        </Field>
        <Field label="or CVSS at least" error={errors.min_cvss} help="0.0 to 10.0; empty: not used.">
          <Input
            type="number"
            min={0}
            max={10}
            step={0.1}
            className="font-mono"
            value={d.min_cvss}
            onChange={(e) => set({ min_cvss: e.target.value })}
          />
        </Field>
        <Field label="Fix" error={errors.fix}>
          <SelectBox value={d.fix} onChange={(v) => set({ fix: v as FixFilter })}>
            {(Object.keys(fixLabels) as FixFilter[]).map((k) => (
              <Option key={k} value={k}>
                {fixLabels[k]}
              </Option>
            ))}
          </SelectBox>
        </Field>
        <Field label="Action" error={errors.action}>
          <SelectBox value={d.action} onChange={(v) => set({ action: v as RuleAction })}>
            <Option value="block">Block: refuse the download</Option>
            <Option value="warn">Warn: allow and record it</Option>
          </SelectBox>
        </Field>
      </div>
      <Toggle
        id="rule-unknown"
        label="Include UNKNOWN severity"
        help="Advisories without a score in the source meet the severity threshold too."
        checked={d.include_unknown}
        onChange={(v) => set({ include_unknown: v })}
      />
      <Toggle id="rule-enabled" label="Enabled" checked={d.enabled} onChange={(v) => set({ enabled: v })} />
    </FormSheet>
  );
}

function Toggle({
  id,
  label,
  help,
  checked,
  onChange,
}: {
  id: string;
  label: string;
  help?: string;
  checked: boolean;
  onChange: (v: boolean) => void;
}) {
  return (
    <div className="flex items-start gap-2.5">
      <Switch id={id} checked={checked} onCheckedChange={onChange} className="mt-px" />
      <div className="flex flex-col gap-0.5">
        <Label htmlFor={id}>{label}</Label>
        {help && <span className="text-xs text-muted-foreground">{help}</span>}
      </div>
    </div>
  );
}
