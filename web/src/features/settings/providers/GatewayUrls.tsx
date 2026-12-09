import { CopyButton } from "@/components/CopyButton";
import { callbackUrls } from "./model";

function Row({ label, url }: { label: string; url: string }) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <span className="text-xs text-muted-foreground">{label}</span>
      <div className="flex items-center gap-2">
        <code className="min-w-0 flex-1 truncate font-mono text-xs" title={url}>
          {url}
        </code>
        <CopyButton text={url} ariaLabel={`Copy ${label}`} />
      </div>
    </div>
  );
}

/** The gateway URLs to register at the identity provider. */
export function GatewayUrls({ type, name, saved }: { type: "oidc" | "saml"; name: string; saved: boolean }) {
  const u = callbackUrls(window.location.origin, type, name);
  return (
    <div className="flex flex-col gap-2 rounded-md border bg-muted/40 px-3 py-2.5">
      <span className="text-sm font-medium">Register at the identity provider</span>
      {type === "oidc" ? (
        <Row label="Redirect URI" url={u.redirect} />
      ) : (
        <>
          <Row label="Assertion consumer service (ACS) URL" url={u.acs} />
          <p className="text-xs text-muted-foreground">
            Gateway metadata:{" "}
            {saved ? (
              <a href={u.metadata} target="_blank" rel="noreferrer" className="font-mono">
                {u.metadata}
              </a>
            ) : (
              <span className="font-mono">{u.metadata}</span>
            )}{" "}
            (served once the provider is saved and enabled).
          </p>
        </>
      )}
    </div>
  );
}
