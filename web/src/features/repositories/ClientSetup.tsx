import { Link } from "react-router";
import type { Repository } from "@/api/types";
import { useMe } from "@/auth/session";
import { CopyButton } from "@/components/CopyButton";
import { Cell } from "@/components/panel";
import { snippet } from "./snippets";

/** A cell with the client configuration for a repository, ready to copy. */
export function ClientSetup({ repo }: { repo: Pick<Repository, "name" | "format" | "type"> }) {
  const me = useMe();
  const s = snippet(repo, me.username);
  return (
    <Cell title="Client setup" note={<span className="font-mono text-xs">{s.file}</span>} action={<CopyButton text={s.text} ariaLabel="Copy client setup" />}>
      <pre className="overflow-x-auto rounded-lg border bg-background p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap">{s.text}</pre>
      <p className="text-sm text-muted-foreground">
        Replace &lt;YOUR_TOKEN&gt; with a user token: command-line clients sign in with a token, not a password · <Link to="/tokens">My tokens</Link>
      </p>
    </Cell>
  );
}
