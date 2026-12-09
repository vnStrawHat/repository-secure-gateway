import { KeyRound } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Navigate, useNavigate, useSearchParams } from "react-router";
import { getAuthMethods, signIn } from "@/api/endpoints";
import { Logo } from "@/components/Logo";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Field, FieldDescription, FieldGroup, FieldLabel, FieldSeparator } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { safeNext, useSession } from "./session";

export function SignInPage() {
  const { me, loading, reload } = useSession();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  // A failed provider sign-in comes back here with ?error=.
  const [error, setError] = useState(params.get("error") ?? "");
  const [busy, setBusy] = useState(false);
  const [show, setShow] = useState(false);
  const [forgot, setForgot] = useState(false);
  const next = safeNext(params.get("next"));
  const methods = useFetch(getAuthMethods, []).data?.providers ?? [];

  if (loading) return null;
  if (me) return <Navigate to={next} replace />;

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await signIn(username, password);
      await reload();
      navigate(next, { replace: true });
    } catch (err) {
      setError((err as Error).message);
      setBusy(false);
    }
  }

  // The kit's login block, row for row (spec 059). Each of its controls does something the gateway has:
  // "Show password" for its "remember", an answer for "Forgot password?", a line on how accounts are made.
  return (
    <main className="relative flex min-h-screen items-center justify-center bg-muted bg-[radial-gradient(color-mix(in_oklab,var(--foreground)_18%,transparent)_1px,transparent_1px)] bg-size-[20px_20px] dark:bg-background">
      <div className="mx-auto w-full max-w-lg px-4 py-10 sm:px-0 md:py-20">
        <Card className="relative max-w-lg rounded-xl px-6 py-8 sm:p-12">
          <CardHeader className="gap-6 p-0 text-center">
            <Logo className="mx-auto size-10" />
            <div className="flex flex-col gap-1">
              <CardTitle className="text-2xl font-medium text-card-foreground">
                <h1 id="sign-in-title">Sign in to Secure Gateway</h1>
              </CardTitle>
              <CardDescription className="truncate text-sm font-normal text-muted-foreground">
                Use your account on <span className="font-mono text-xs">{window.location.host}</span>
              </CardDescription>
            </div>
          </CardHeader>
          <CardContent className="p-0">
            <form onSubmit={submit} aria-labelledby="sign-in-title">
              <FieldGroup className="gap-6">
                {error && (
                  <Alert variant="destructive">
                    <AlertDescription>{error}</AlertDescription>
                  </Alert>
                )}
                {methods.length > 0 && (
                  <>
                    {/* Two columns from md, as in the block; a long name is cut and kept in the title. */}
                    <Field className={cn("grid gap-3", methods.length > 1 && "md:grid-cols-2 md:gap-6")}>
                      {/* Plain links: the provider flow is a full page navigation, not a fetch. */}
                      {methods.map((m) => (
                        <Button
                          key={m.name}
                          variant="outline"
                          className="min-w-0 gap-2 rounded-lg text-card-foreground dark:bg-background"
                          aria-label={`Sign in with ${m.display_name}`}
                          title={`Sign in with ${m.display_name}`}
                          nativeButton={false}
                          render={<a href={`${m.start}?${new URLSearchParams({ return: next })}`} />}
                        >
                          <KeyRound aria-hidden="true" />
                          <span className="truncate">{m.display_name}</span>
                        </Button>
                      ))}
                    </Field>
                    <FieldSeparator className="bg-transparent text-sm text-muted-foreground *:data-[slot=field-separator-content]:bg-card">
                      <span className="px-4">or sign in with</span>
                    </FieldSeparator>
                  </>
                )}
                <div className="flex flex-col gap-4">
                  <Field className="gap-1.5">
                    <FieldLabel htmlFor="username" className="text-sm font-normal text-muted-foreground">
                      Username
                    </FieldLabel>
                    <Input id="username" autoComplete="username" autoFocus required placeholder="Your username" className="dark:bg-background" value={username} onChange={(e) => setUsername(e.target.value)} />
                  </Field>
                  <Field className="gap-1.5">
                    <FieldLabel htmlFor="password" className="text-sm font-normal text-muted-foreground">
                      Password
                    </FieldLabel>
                    <Input id="password" type={show ? "text" : "password"} autoComplete="current-password" required placeholder="Enter your password" className="dark:bg-background" value={password} onChange={(e) => setPassword(e.target.value)} />
                  </Field>
                </div>
                <div className="flex flex-col gap-2">
                  <Field className="flex w-full flex-row items-center justify-between">
                    <div className="flex items-center gap-3">
                      <Checkbox id="show-password" checked={show} onCheckedChange={(v) => setShow(v === true)} className="cursor-pointer" />
                      <FieldLabel htmlFor="show-password" className="cursor-pointer text-sm font-normal">
                        Show password
                      </FieldLabel>
                    </div>
                    <button
                      type="button"
                      aria-expanded={forgot}
                      aria-controls="forgot-password"
                      className="text-end text-sm font-medium text-card-foreground underline-offset-3 hover:underline"
                      onClick={() => setForgot(!forgot)}
                    >
                      Forgot password?
                    </button>
                  </Field>
                  {forgot && (
                    <p id="forgot-password" className="text-sm text-muted-foreground">
                      A gateway administrator can reset a local password. An account of a sign-in provider keeps its password there.
                    </p>
                  )}
                </div>
                <Field className="gap-4">
                  <Button type="submit" size="lg" className="rounded-lg" disabled={busy}>
                    {busy ? "Signing in…" : "Sign in"}
                  </Button>
                  <FieldDescription className="text-center text-sm font-normal text-muted-foreground">
                    No account yet? <span className="font-medium text-card-foreground">Ask a gateway administrator</span>
                  </FieldDescription>
                </Field>
              </FieldGroup>
            </form>
          </CardContent>
        </Card>
      </div>
    </main>
  );
}
