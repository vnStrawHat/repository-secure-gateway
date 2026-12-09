import { useState } from "react";
import { putOutbound } from "@/api/endpoints";
import type { Outbound } from "@/api/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { useSave } from "@/lib/useSave";
import { outboundBody, outboundDraft } from "./model";
import { CardRow, SettingRow, SettingsCard, SettingsGroup, usePageSave } from "./parts";

/** Outbound connections to upstreams and intel sources: proxy and extra trusted CAs. Mounted once loaded. */
export function OutboundSection({ initial, canEdit }: { initial: Outbound; canEdit: boolean }) {
  const [stored, setStored] = useState(initial);
  const [d, setD] = useState(() => outboundDraft(initial));
  const { errors, failure, run } = useSave();
  const set = (p: Partial<typeof d>) => setD({ ...d, ...p });

  usePageSave("general/outbound", canEdit && JSON.stringify(d) !== JSON.stringify(outboundDraft(stored)), () =>
    run(async () => {
      const o = await putOutbound(outboundBody(d));
      setStored(o);
      setD(outboundDraft(o));
    }),
  );

  return (
    <SettingsGroup title="Outbound connections">
      <SettingsCard disabled={!canEdit}>
        {failure && (
          <CardRow>
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          </CardRow>
        )}
        <SettingRow label="Proxy URL" error={errors.proxy_url} description="Empty connects directly">
          <Input className="font-mono" autoComplete="off" placeholder="http://proxy.example.com:3128" value={d.proxy_url} onChange={(e) => set({ proxy_url: e.target.value })} />
        </SettingRow>
        {/* The names keep a browser from offering the gateway's own sign-in here. */}
        <SettingRow label="Proxy username" error={errors.username} description="Empty: no authentication">
          <Input name="proxy-username" autoComplete="off" value={d.username} onChange={(e) => set({ username: e.target.value })} />
        </SettingRow>
        <SettingRow
          label="Proxy password"
          error={errors.password}
          description={stored.password_set ? "Set · empty keeps it" : "Write-only"}
        >
          <Input
            name="proxy-password"
            type="password"
            autoComplete="new-password"
            placeholder={stored.password_set ? "••••••••" : ""}
            value={d.password}
            onChange={(e) => set({ password: e.target.value })}
          />
        </SettingRow>
        <SettingRow label="No proxy for" error={errors.no_proxy} description="One host, domain or CIDR per line">
          <Textarea className="font-mono" rows={3} value={d.no_proxy} onChange={(e) => set({ no_proxy: e.target.value })} />
        </SettingRow>
        <SettingRow label="Extra trusted CAs" error={errors.ca_pem} description="PEM, besides the system's">
          <Textarea
            className="max-h-64 font-mono text-xs"
            rows={4}
            placeholder="-----BEGIN CERTIFICATE-----"
            value={d.ca_pem}
            onChange={(e) => set({ ca_pem: e.target.value })}
          />
        </SettingRow>
      </SettingsCard>
    </SettingsGroup>
  );
}
