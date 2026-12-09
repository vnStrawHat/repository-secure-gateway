import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";
import { Navigate, useLocation } from "react-router";
import { onUnauthorized } from "@/api/client";
import { getMe, signOut as apiSignOut } from "@/api/endpoints";
import type { Me } from "@/api/types";

type Session = {
  /** The signed-in user; null when signed out (or anonymous). */
  me: Me | null;
  loading: boolean;
  reload: () => Promise<void>;
  signOut: () => Promise<void>;
  /** System permission such as "repositories:edit". */
  can: (perm: string) => boolean;
};

const Ctx = createContext<Session | null>(null);

// ponytail: servers before M8 send no `system`; treat the built-in "admin"
// user as allowed until they do. Drop the fallback once every server has it.
function hasSystem(me: Me | null, perm: string) {
  if (!me) return false;
  return me.system ? me.system.includes(perm) : me.username === "admin";
}

export function SessionProvider({ children }: { children: ReactNode }) {
  const [me, setMe] = useState<Me | null>(null);
  const [loading, setLoading] = useState(true);

  const reload = useCallback(async () => {
    try {
      const m = await getMe();
      setMe(m.anonymous ? null : m);
    } catch {
      setMe(null);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    onUnauthorized(() => setMe(null));
    reload();
  }, [reload]);

  const signOut = useCallback(async () => {
    await apiSignOut().catch(() => {});
    setMe(null);
  }, []);

  const can = useCallback((perm: string) => hasSystem(me, perm), [me]);

  return <Ctx.Provider value={{ me, loading, reload, signOut, can }}>{children}</Ctx.Provider>;
}

export function useSession(): Session {
  const s = useContext(Ctx);
  if (!s) throw new Error("useSession outside SessionProvider");
  return s;
}

/** The signed-in user; only for screens under RequireAuth. */
export function useMe(): Me {
  return useSession().me!;
}

/** Renders children when signed in; otherwise goes to sign-in, keeping the target. */
export function RequireAuth({ children }: { children: ReactNode }) {
  const { me, loading } = useSession();
  const loc = useLocation();
  if (loading) return null;
  if (!me) {
    const next = encodeURIComponent(loc.pathname + loc.search);
    return <Navigate to={`/sign-in?next=${next}`} replace />;
  }
  return children;
}

/**
 * safeNext keeps only same-origin paths ("/x", never "//host" or "/\host").
 * Without one it is "/": the catch-all route picks the landing page once the
 * session (and so the user's permissions) is loaded.
 */
export function safeNext(next: string | null): string {
  return next && /^\/(?![/\\])/.test(next) ? next : "/";
}
