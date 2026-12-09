import { useState } from "react";
import { testProvider } from "@/api/endpoints";
import type { AuthProvider, ProviderTest } from "@/api/types";
import { Field } from "@/components/Field";
import { StatusBadge } from "@/components/StatusBadge";
import { Input } from "@/components/ui/input";
import { FormDialog } from "@/features/access/FormDialog";
import { useSave } from "@/lib/useSave";

const list = (xs: string[]) => (xs.length ? xs.join(", ") : <span className="text-muted-foreground">none</span>);

/**
 * Tests a provider's saved settings, optionally looking a user up (and checking
 * their password). Nothing is provisioned; the password lives only in this dialog.
 */
export function TestDialog({ provider, onClose }: { provider: AuthProvider; onClose: () => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [result, setResult] = useState<ProviderTest>();
  const { failure, busy, run } = useSave();

  async function test() {
    setResult(undefined);
    const u = username.trim();
    await run(async () => setResult(await testProvider(provider.name, u, u ? password : "")));
  }

  return (
    <FormDialog
      wide
      title={`Test sign-in provider ${provider.name}`}
      description="Connects with the saved settings. Give a username to look the user up and see the roles they would get; add their password to check it too. No user is created."
      submit={busy ? "Testing…" : "Run test"}
      busy={busy}
      failure={failure}
      onSubmit={test}
      onClose={onClose}
    >
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <Field label="Username" help="Optional.">
          <Input autoComplete="off" className="font-mono" value={username} onChange={(e) => setUsername(e.target.value)} />
        </Field>
        <Field label="Password" help="Optional; never stored.">
          <Input
            type="password"
            autoComplete="new-password"
            disabled={!username.trim()}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
      </div>
      {result && (
        <div className="flex flex-col gap-3" aria-live="polite">
          <ol className="flex flex-col gap-1.5">
            {result.steps.map((s, i) => (
              <li key={i} className="flex items-start gap-2 text-sm">
                <StatusBadge tone={s.ok ? "positive" : "danger"} label={s.ok ? "OK" : "Failed"} />
                <span className="min-w-0">
                  <span className="font-medium">{s.step}</span>
                  {s.detail && <span className="break-words text-muted-foreground">: {s.detail}</span>}
                </span>
              </li>
            ))}
          </ol>
          {result.user && (
            <dl className="grid grid-cols-[max-content_1fr] items-baseline gap-x-4 gap-y-1 rounded-md border px-3 py-2 text-sm">
              <dt className="text-muted-foreground">DN</dt>
              <dd className="font-mono text-xs break-all">{result.user.dn}</dd>
              <dt className="text-muted-foreground">Email</dt>
              <dd>{result.user.email || "—"}</dd>
              <dt className="text-muted-foreground">Groups</dt>
              <dd className="font-mono text-xs">{list(result.user.groups)}</dd>
              <dt className="text-muted-foreground">Roles granted</dt>
              <dd className="font-mono text-xs">{list(result.user.roles)}</dd>
            </dl>
          )}
        </div>
      )}
    </FormDialog>
  );
}
