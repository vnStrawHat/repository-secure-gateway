import { useState } from "react";
import { createRole, updateRole } from "@/api/endpoints";
import type { Privilege, Role } from "@/api/types";
import { CheckList } from "@/components/CheckList";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { useSave } from "@/lib/useSave";
import { FormSheet } from "@/components/FormSheet";
import { linksLocked, options, roleBody, roleDraft } from "./model";

/** Creates a role, or edits `role`. Mounted only while open, so it starts from the role. */
export function RoleDialog({
  role,
  roles,
  privileges,
  onClose,
  onSaved,
}: {
  role?: Role;
  roles: Role[];
  privileges: Privilege[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [d, setD] = useState(() => roleDraft(role));
  const { errors, failure, busy, run } = useSave();
  const set = (p: Partial<typeof d>) => setD({ ...d, ...p });
  // The admin role's links are shown but sent back unchanged: the server compares them.
  const locked = linksLocked(role);

  async function save() {
    const body = roleBody(d);
    if (await run(() => (role ? updateRole(role.name, body) : createRole(body)))) {
      onSaved();
      onClose();
    }
  }

  return (
    <FormSheet
      title={role ? `Edit role ${role.name}` : "Create role"}
      description="A role grants its privileges and everything its child roles grant. Changes apply on the next request and are audited."
      submit={role ? "Save" : "Create role"}
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      {!role && (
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
      <Field label="Description" error={errors.description}>
        <Input maxLength={500} value={d.description} onChange={(e) => set({ description: e.target.value })} />
      </Field>
      <CheckList
        label="Child roles"
        options={options(roles, d.children, role?.name)}
        selected={d.children}
        onChange={(c) => set({ children: c })}
        disabled={locked}
        help={locked ? "The built-in admin role always grants everything: its links cannot change." : undefined}
        error={errors.children}
        empty="No other roles."
      />
      <CheckList
        label="Privileges"
        options={options(privileges, d.privileges)}
        selected={d.privileges}
        onChange={(p) => set({ privileges: p })}
        disabled={locked}
        error={errors.privileges}
        empty="No privileges yet."
      />
    </FormSheet>
  );
}
