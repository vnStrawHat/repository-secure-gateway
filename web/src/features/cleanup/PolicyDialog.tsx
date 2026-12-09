import { useState, type ReactNode } from "react";
import { createCleanup, listRepos, updateCleanup } from "@/api/endpoints";
import type { CleanupPolicy, Format } from "@/api/types";
import { CheckList } from "@/components/CheckList";
import { Field } from "@/components/Field";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Option, SelectBox } from "@/components/SelectBox";
import { FormSheet } from "@/components/FormSheet";
import { useFetch } from "@/lib/useFetch";
import { useSave } from "@/lib/useSave";
import { cn } from "@/lib/utils";
import { cleanupFormats, hasReleases, policyBody, policyDraft, repoOptions, type PolicyDraft } from "./model";

/** Creates a cleanup policy, or edits `policy` (name and format stay). */
export function PolicyDialog({
  policy,
  onClose,
  onSaved,
}: {
  policy?: CleanupPolicy;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [d, setD] = useState(() => policyDraft(policy));
  const repos = useFetch(listRepos, []);
  const { errors, failure, busy, run } = useSave();
  const set = (p: Partial<PolicyDraft>) => setD({ ...d, ...p });

  async function save() {
    const body = policyBody(d);
    if (await run(() => (policy ? updateCleanup(policy.name, body) : createCleanup(body)))) {
      onSaved();
      onClose();
    }
  }

  const days = (label: string, value: string, onChange: (v: string) => void, enabled: boolean) => (
    <Input
      aria-label={label}
      type="number"
      required={enabled}
      disabled={!enabled}
      min={1}
      max={3650}
      step={1}
      className="w-24 font-mono"
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  );

  return (
    <FormSheet
      title={policy ? `Edit cleanup policy ${policy.name}` : "Create cleanup policy"}
      description="The daily cleanup task removes, from each attached repository, the components that meet every criterion that is switched on. Changes are audited."
      submit={policy ? "Save" : "Create policy"}
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      {!policy && (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <Field label="Name" error={errors.name} help="Lowercase letters, digits, . _ -">
            <Input
              required
              maxLength={64}
              autoComplete="off"
              className="font-mono"
              value={d.name}
              onChange={(e) => set({ name: e.target.value })}
            />
          </Field>
          <Field label="Format" error={errors.format} help="Fixed once created.">
            {/* Attached repositories must share the format: changing it clears them. */}
            <SelectBox className="w-full" value={d.format} onChange={(v) => set({ format: v as Format, repositories: [] })}>
              {cleanupFormats.map((f) => (
                <Option key={f.key} value={f.key}>
                  {f.label}
                </Option>
              ))}
            </SelectBox>
          </Field>
        </div>
      )}
      <Field label="Description" error={errors.description}>
        <Input maxLength={500} value={d.description} onChange={(e) => set({ description: e.target.value })} />
      </Field>

      <fieldset className="flex min-w-0 flex-col gap-2" aria-invalid={errors.criteria ? true : undefined}>
        <legend className="mb-1.5 text-sm leading-none font-medium">Criteria</legend>
        <Criterion
          on={d.downloaded}
          onToggle={(on) => set({ downloaded: on })}
          label="Not downloaded for"
          error={errors.last_downloaded_days}
        >
          {days("Days without download", d.downloadedDays, (v) => set({ downloadedDays: v }), d.downloaded)}
          <span>days</span>
        </Criterion>
        <Criterion on={d.published} onToggle={(on) => set({ published: on })} label="Stored more than" error={errors.published_days}>
          {days("Days since stored", d.publishedDays, (v) => set({ publishedDays: v }), d.published)}
          <span>days ago</span>
        </Criterion>
        <Criterion on={d.regex} onToggle={(on) => set({ regex: on })} label="Path matches" error={errors.path_regex}>
          <Input
            required={d.regex}
            disabled={!d.regex}
            maxLength={500}
            spellCheck={false}
            aria-label="Path regular expression"
            placeholder="^/com/example/"
            className="min-w-0 flex-1 font-mono"
            value={d.pathRegex}
            onChange={(e) => set({ pathRegex: e.target.value })}
          />
        </Criterion>
        {hasReleases(d.format) && (
          <div className="flex flex-col gap-1">
            <div className="flex min-h-8 items-center gap-2 text-sm">
              <span className="shrink-0 pl-6">Release type</span>
              <SelectBox
                aria-label="Release type"
                className="w-44"
                value={d.releaseType}
                onChange={(v) => set({ releaseType: v as PolicyDraft["releaseType"] })}
              >
                <Option value="">Any</Option>
                <Option value="prerelease">Pre-releases only</Option>
                <Option value="release">Releases only</Option>
              </SelectBox>
            </div>
            {errors.release_type && <p className="text-xs text-destructive">{errors.release_type}</p>}
          </div>
        )}
        <Criterion on={d.retainOn} onToggle={(on) => set({ retainOn: on })} label="All but the newest" error={errors.retain}>
          <Input
            aria-label="Versions to keep"
            type="number"
            required={d.retainOn}
            disabled={!d.retainOn}
            min={1}
            max={1000}
            step={1}
            className="w-24 font-mono"
            value={d.retain}
            onChange={(e) => set({ retain: e.target.value })}
          />
          <span>versions of each name</span>
        </Criterion>
        <p className={cn("text-xs", errors.criteria ? "text-destructive" : "text-muted-foreground")}>
          {errors.criteria ||
            (d.format === "docker"
              ? "At least one. Each tag is a version of its image; paths look like /team/app/manifests/1.4. Pulls by digest count as downloads of the tag."
              : "At least one. Never-downloaded components count from when they were stored. Pre-releases: Maven SNAPSHOTs, semver pre-releases, PEP 440 pre and dev releases. The path is a POSIX regular expression that one of the component's file paths must match; paths start with /, e.g. /is-odd/-/is-odd-1.0.0.tgz.")}
        </p>
      </fieldset>

      <fieldset className="flex min-w-0 flex-col gap-2">
        <legend className="mb-1.5 text-sm leading-none font-medium">Always keep</legend>
        <Criterion on={d.keepOn} onToggle={(on) => set({ keepOn: on })} label="Paths matching" error={errors.keep_regex}>
          <Input
            required={d.keepOn}
            disabled={!d.keepOn}
            maxLength={500}
            spellCheck={false}
            aria-label="Keep regular expression"
            placeholder={d.format === "docker" ? "/manifests/(latest|stable)$" : "/release/"}
            className="min-w-0 flex-1 font-mono"
            value={d.keepRegex}
            onChange={(e) => set({ keepRegex: e.target.value })}
          />
        </Criterion>
      </fieldset>

      <CheckList
        label="Repositories"
        options={repoOptions(repos.data ?? [], d.format, d.repositories)}
        selected={d.repositories}
        onChange={(r) => set({ repositories: r })}
        error={errors.repositories}
        help="Hosted and proxy repositories of the policy's format. None: the policy only previews."
        empty={repos.error ? repos.error.message : "No hosted or proxy repositories of this format."}
      />
    </FormSheet>
  );
}

function Criterion({
  on,
  onToggle,
  label,
  error,
  children,
}: {
  on: boolean;
  onToggle: (on: boolean) => void;
  label: string;
  error?: string;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1">
      <div className="flex min-h-8 items-center gap-2 text-sm">
        <label className="flex shrink-0 items-center gap-2">
          <Checkbox checked={on} onCheckedChange={onToggle} />
          {label}
        </label>
        {children}
      </div>
      {error && <p className="text-xs text-destructive">{error}</p>}
    </div>
  );
}
