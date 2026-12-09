import { useState } from "react";
import { createPrivilege, listScopes, updatePrivilege } from "@/api/endpoints";
import type { Privilege, PrivilegeType } from "@/api/types";
import { CheckList } from "@/components/CheckList";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { Option, SelectBox } from "@/components/SelectBox";
import { useFetch } from "@/lib/useFetch";
import { useSave } from "@/lib/useSave";
import { FormSheet } from "@/components/FormSheet";
import { PathsField } from "./PathsField";
import {
  actionsFor,
  areas,
  options,
  privilegeBody,
  privilegeDraft,
  privilegeFormats,
  privilegeTypes,
  withType,
} from "./model";

/** Creates a privilege, or edits `privilege` (never a built-in one). The fields follow the type. */
export function PrivilegeDialog({
  privilege,
  onClose,
  onSaved,
}: {
  privilege?: Privilege;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [d, setD] = useState(() => privilegeDraft(privilege));
  const scopes = useFetch(listScopes, []);
  const { errors, failure, busy, run } = useSave();
  const set = (p: Partial<typeof d>) => setD({ ...d, ...p });

  async function save() {
    const body = privilegeBody(d);
    if (await run(() => (privilege ? updatePrivilege(privilege.name, body) : createPrivilege(body)))) {
      onSaved();
      onClose();
    }
  }

  const repoFields = (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <Field label="Repository" error={errors.repo} help="A name or pattern: * matches anything, e.g. npm-*.">
        <Input required maxLength={200} className="font-mono" value={d.repo} onChange={(e) => set({ repo: e.target.value })} />
      </Field>
      <Field label="Format" error={errors.format}>
        <SelectBox value={d.format} onChange={(v) => set({ format: v })}>
          {privilegeFormats.map((f) => (
            <Option key={f} value={f}>
              {f === "*" ? "Any format" : f}
            </Option>
          ))}
        </SelectBox>
      </Field>
    </div>
  );

  return (
    <FormSheet
      title={privilege ? `Edit privilege ${privilege.name}` : "Create privilege"}
      description="Roles that hold the privilege grant it to their users. Changes apply on the next request and are audited."
      submit={privilege ? "Save" : "Create privilege"}
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        {!privilege && (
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
        )}
        <Field label="Type" error={errors.type}>
          <SelectBox value={d.type} onChange={(v) => setD(withType(d, v as PrivilegeType))}>
            {privilegeTypes.map((t) => (
              <Option key={t.key} value={t.key}>
                {t.label}
              </Option>
            ))}
          </SelectBox>
        </Field>
      </div>
      <Field label="Description" error={errors.description}>
        <Input maxLength={500} value={d.description} onChange={(e) => set({ description: e.target.value })} />
      </Field>
      {(d.type === "repo" || d.type === "repo-admin") && repoFields}
      {d.type === "repo" && (
        <>
          <PathsField
            format={d.format}
            lines={d.paths}
            error={errors.paths}
            empty={d.scopes.length ? "No patterns here: only the scopes' patterns apply." : "No patterns: the whole repository is granted."}
            help="Optional. One pattern per line; with no paths and no scopes the whole repository is granted."
            onChange={(paths) => set({ paths })}
          />
          <CheckList
            label="Scopes"
            options={options((scopes.data ?? []).map((s) => ({ name: s.name, description: s.description })), d.scopes)}
            selected={d.scopes}
            onChange={(sc) => set({ scopes: sc })}
            error={errors.scopes}
            help="Shared content scopes; their patterns add to the paths above. Editing a scope changes every privilege that uses it."
            empty={scopes.error ? scopes.error.message : "No content scopes yet."}
          />
        </>
      )}
      {d.type === "system" && (
        <Field label="Area" error={errors.area}>
          <SelectBox value={d.area} onChange={(v) => set({ area: v })}>
            {areas.map((a) => (
              <Option key={a} value={a}>
                {a === "*" ? "Every area" : a}
              </Option>
            ))}
          </SelectBox>
        </Field>
      )}
      {d.type === "wildcard" ? (
        <Field
          label="Pattern"
          error={errors.pattern}
          help="Matches system:<area>:<action> or <type>:<format>:<repository>:<action>, e.g. repo:npm:*:read."
        >
          <Input required maxLength={200} className="font-mono" value={d.pattern} onChange={(e) => set({ pattern: e.target.value })} />
        </Field>
      ) : (
        <CheckList
          inline
          label="Actions"
          options={actionsFor(d.type).map((a) => ({ value: a, hint: a === "*" ? "all" : undefined }))}
          selected={d.actions}
          onChange={(a) => set({ actions: a })}
          error={errors.actions}
        />
      )}
    </FormSheet>
  );
}
