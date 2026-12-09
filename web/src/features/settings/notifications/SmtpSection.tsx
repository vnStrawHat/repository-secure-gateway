import { useState } from "react";
import { putSMTP, testSMTP } from "@/api/endpoints";
import type { NotificationTest, SMTPSettings } from "@/api/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Option, SelectBox } from "@/components/SelectBox";
import { useSave } from "@/lib/useSave";
import { CardRow, SettingRow, SettingsCard, SettingsGroup, usePageSave } from "../parts";

/** The form's state: the stored settings with an empty password (empty keeps the stored one). */
const draft = (m: SMTPSettings) => ({ ...m, password: "" });

/** The mail server e-mail channels send through. Mounted once loaded. */
export function SmtpSection({ initial, canEdit }: { initial: SMTPSettings; canEdit: boolean }) {
  const [stored, setStored] = useState(initial);
  const [d, setD] = useState(() => draft(initial));
  const [to, setTo] = useState("");
  const [result, setResult] = useState<NotificationTest>();
  const { errors, failure, busy, run } = useSave();
  // The test reports in its own card, apart from a refused save.
  const sending = useSave();
  const set = (p: Partial<typeof d>) => setD({ ...d, ...p });

  usePageSave("notifications/smtp", canEdit && JSON.stringify(d) !== JSON.stringify(draft(stored)), () =>
    run(async () => {
      const m = await putSMTP({
        ...d,
        host: d.host.trim(),
        port: Number(d.port),
      });
      setStored(m);
      setD(draft(m));
    }),
  );

  async function test() {
    setResult(undefined);
    await sending.run(async () => setResult(await testSMTP(to.trim())));
  }

  return (
    <SettingsGroup title="E-mail">
      <SettingsCard disabled={!canEdit}>
        {failure && (
          <CardRow>
            <Alert variant="destructive">
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          </CardRow>
        )}
        <SettingRow label="Host" error={errors.host}>
          <Input className="font-mono" autoComplete="off" placeholder="mail.example.com" value={d.host} onChange={(e) => set({ host: e.target.value })} />
        </SettingRow>
        <SettingRow label="Port" error={errors.port}>
          <Input type="number" min={1} max={65535} value={d.port} onChange={(e) => set({ port: Number(e.target.value) })} />
        </SettingRow>
        <SettingRow label="Security" error={errors.tls}>
          <SelectBox className="w-full" value={d.tls} onChange={(v) => set({ tls: v as SMTPSettings["tls"] })}>
            <Option value="starttls">STARTTLS</Option>
            <Option value="tls">TLS</Option>
            <Option value="none">None</Option>
          </SelectBox>
        </SettingRow>
        <SettingRow label="Username" error={errors.username} description="Empty: no authentication">
          <Input autoComplete="off" value={d.username} onChange={(e) => set({ username: e.target.value })} />
        </SettingRow>
        <SettingRow label="Password" error={errors.password} description={stored.password_set ? "Set · empty keeps it" : "Write-only"}>
          <Input
            type="password"
            autoComplete="new-password"
            placeholder={stored.password_set ? "••••••••" : ""}
            value={d.password}
            onChange={(e) => set({ password: e.target.value })}
          />
        </SettingRow>
        <SettingRow label="From" error={errors.from}>
          <Input autoComplete="off" placeholder="rsg@example.com" value={d.from} onChange={(e) => set({ from: e.target.value })} />
        </SettingRow>
      </SettingsCard>

      {canEdit && (
        <SettingsCard title="Test message">
          {sending.failure && (
            <CardRow>
              <Alert variant="destructive">
                <AlertDescription>{sending.failure}</AlertDescription>
              </Alert>
            </CardRow>
          )}
          <SettingRow label="Send a test message to" error={sending.errors.to}>
            <Input type="email" autoComplete="off" value={to} onChange={(e) => setTo(e.target.value)} />
          </SettingRow>
          <CardRow className="flex items-center justify-between gap-3">
            <span aria-live="polite" className="min-w-0 break-words">
              {result && (result.ok ? "Sent. Check the inbox." : `Not sent: ${result.error}`)}
            </span>
            <Button type="button" variant="outline" size="sm" disabled={busy || sending.busy || !to.trim() || !stored.host} onClick={test}>
              Send test
            </Button>
          </CardRow>
        </SettingsCard>
      )}
    </SettingsGroup>
  );
}
