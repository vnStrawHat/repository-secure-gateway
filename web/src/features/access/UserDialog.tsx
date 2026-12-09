import { Lock } from "lucide-react";
import { useState } from "react";
import { createUser, resetPassword, updateUser } from "@/api/endpoints";
import type { Role, User, UserStatus } from "@/api/types";
import { CheckList } from "@/components/CheckList";
import { Field } from "@/components/Field";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Option, SelectBox } from "@/components/SelectBox";
import { useSave } from "@/lib/useSave";
import { FormSheet } from "@/components/FormSheet";
import { FormDialog } from "./FormDialog";
import { options, passwordProblem, userBody, userDraft } from "./model";

const passwordHelp = "At least 12 characters, not starting with rsg_.";

/** Creates a local user, or edits `user`. Mounted only while open, so it starts from the user. */
export function UserDialog({
  user,
  roles,
  onClose,
  onSaved,
}: {
  user?: User;
  roles: Role[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [d, setD] = useState(() => userDraft(user));
  const { errors, failure, busy, run } = useSave();
  const set = (p: Partial<typeof d>) => setD({ ...d, ...p });
  const managed = user?.managed_roles ?? [];

  async function save() {
    if (!user && passwordProblem(d.password)) return;
    const body = userBody(d, !user);
    if (await run(() => (user ? updateUser(user.username, body) : createUser(body)))) {
      onSaved();
      onClose();
    }
  }

  return (
    <FormSheet
      title={user ? `Edit user ${user.username}` : "Create user"}
      description={
        user
          ? "Disabling a user ends their sessions and stops their tokens. Changes are audited."
          : "A local user signs in with this password and can then create their own tokens."
      }
      submit={user ? "Save" : "Create user"}
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      {!user && (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <Field label="Username" error={errors.username} help="Lowercase letters, digits, . _ @ -">
            <Input
              required
              maxLength={128}
              autoComplete="off"
              className="font-mono"
              value={d.username}
              onChange={(e) => set({ username: e.target.value })}
            />
          </Field>
          <Field
            label="Password"
            error={errors.password || (d.password && passwordProblem(d.password)) || undefined}
            help={passwordHelp}
          >
            <Input
              type="password"
              required
              autoComplete="new-password"
              value={d.password}
              onChange={(e) => set({ password: e.target.value })}
            />
          </Field>
        </div>
      )}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <Field
          label="Email"
          error={errors.email}
          help={user?.provider ? "Replaced from the sign-in provider on each sign-in." : "Optional."}
        >
          <Input type="email" maxLength={254} value={d.email} onChange={(e) => set({ email: e.target.value })} />
        </Field>
        <Field label="Status" error={errors.status}>
          <SelectBox value={d.status} onChange={(v) => set({ status: v as UserStatus })}>
            <Option value="active">Active</Option>
            <Option value="disabled">Disabled: cannot sign in</Option>
          </SelectBox>
        </Field>
      </div>
      {managed.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <span className="text-sm leading-none font-medium">Roles from sign-in provider {user?.provider}</span>
          <div className="flex flex-wrap gap-1.5">
            {managed.map((r) => (
              <Badge key={r} variant="outline" className="font-mono font-normal text-muted-foreground">
                <Lock aria-hidden="true" />
                {r}
              </Badge>
            ))}
          </div>
          <p className="text-xs text-muted-foreground">
            Set by the provider's group mapping on each sign-in (LDAP: also by the hourly recheck); they cannot be
            removed here.
          </p>
        </div>
      )}
      <CheckList
        label={managed.length ? "Other roles" : "Roles"}
        options={options(
          roles.filter((r) => !managed.includes(r.name)),
          d.roles,
        )}
        selected={d.roles}
        onChange={(r) => set({ roles: r })}
        error={errors.roles}
        empty="No roles to grant."
      />
    </FormSheet>
  );
}

/** An administrator's password reset for a local user; their sessions end. */
export function PasswordDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const [pw, setPw] = useState("");
  const { errors, failure, busy, run } = useSave();
  const problem = pw ? passwordProblem(pw) : "";

  async function save() {
    if (!problem && (await run(() => resetPassword(user.username, pw)))) onClose();
  }

  return (
    <FormDialog
      title={`Reset password of ${user.username}`}
      description="The user is signed out everywhere. Their tokens keep working; disable the user to stop them."
      submit="Reset password"
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      <Field label="New password" error={errors.password || problem || undefined} help={passwordHelp}>
        <Input type="password" required autoComplete="new-password" value={pw} onChange={(e) => setPw(e.target.value)} />
      </Field>
    </FormDialog>
  );
}
