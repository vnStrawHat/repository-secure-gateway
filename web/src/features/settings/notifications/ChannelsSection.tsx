import { FlaskConical, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { channelDeliveries, createChannel, deleteChannel, listChannels, testChannel, updateChannel } from "@/api/endpoints";
import type { NotificationChannel, NotificationDelivery, NotificationTest } from "@/api/types";
import { ActionsHead, RowAction, RowActions } from "@/components/RowActions";
import { CheckList } from "@/components/CheckList";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Field } from "@/components/Field";
import { Blank, figure } from "@/components/panel";
import { StatusBadge, type Tone } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Option, SelectBox } from "@/components/SelectBox";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableFrame, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { FormSheet } from "@/components/FormSheet";
import { stamp } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { useSave } from "@/lib/useSave";
import { cn } from "@/lib/utils";
import { SettingsGroup } from "../parts";
import { channelBody, channelDraft, channelTarget, commonEvents, newSecret } from "./model";

const tones: Record<NotificationDelivery["status"], Tone> = {
  delivered: "positive",
  pending: "warning",
  failed: "danger",
};

function DeliveryBadge({ d }: { d?: NotificationDelivery }) {
  if (!d) return <span className="text-muted-foreground">—</span>;
  return <StatusBadge tone={tones[d.status]} label={`${d.status} · ${stamp(d.created_at)}`} />;
}

const listOrEmpty = () => listChannels().then((l) => l ?? []);

/** Webhooks and e-mail lists that receive gateway events (spec 038). */
export function ChannelsSection({ canEdit }: { canEdit: boolean }) {
  const channels = useFetch(listOrEmpty, []);
  // undefined: closed; null: create; a channel: edit it.
  const [editing, setEditing] = useState<NotificationChannel | null>();
  const [deleting, setDeleting] = useState<NotificationChannel>();
  const [showing, setShowing] = useState<NotificationChannel>();
  const [tests, setTests] = useState<Record<string, NotificationTest | "busy">>({});

  async function test(name: string) {
    setTests((t) => ({ ...t, [name]: "busy" }));
    try {
      const r = await testChannel(name);
      setTests((t) => ({ ...t, [name]: r }));
    } catch (e) {
      setTests((t) => ({
        ...t,
        [name]: { ok: false, error: (e as Error).message },
      }));
    }
  }

  return (
    <>
      <SettingsGroup
        title="Channels"
        action={
          canEdit && (
            <Button variant="outline" size="xs" onClick={() => setEditing(null)}>
              <Plus aria-hidden="true" />
              Create channel
            </Button>
          )
        }
      >
        {channels.error && (
          <Alert variant="destructive" className="m-4 w-auto">
            <AlertDescription>{channels.error.message}</AlertDescription>
          </Alert>
        )}
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Sends to</TableHead>
                <TableHead>Events</TableHead>
                <TableHead>Last delivery</TableHead>
                <ActionsHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {channels.data?.map((c) => {
                const t = tests[c.name];
                return (
                  <TableRow key={c.name}>
                    <TableCell>
                      <span className="inline-flex items-center gap-2">
                        <span className={cn(figure, "font-medium")}>{c.name}</span>
                        {!c.enabled && <StatusBadge tone="neutral" label="Disabled" />}
                      </span>
                    </TableCell>
                    <TableCell className={cn(figure, "max-w-72 truncate")} title={channelTarget(c)}>
                      {c.kind === "email" ? "E-mail: " : ""}
                      {channelTarget(c)}
                    </TableCell>
                    <TableCell className={cn(figure, "whitespace-normal")}>{c.events.join(", ")}</TableCell>
                    <TableCell>
                      <button type="button" className="cursor-pointer" onClick={() => setShowing(c)} aria-label={`Deliveries of ${c.name}`}>
                        <DeliveryBadge d={c.last_delivery} />
                      </button>
                    </TableCell>
                    <RowActions>
                      {t && t !== "busy" && (
                        <span aria-live="polite" className="mr-1 text-xs text-muted-foreground">
                          {t.ok ? `OK${t.status ? ` (${t.status})` : ""}` : t.error}
                        </span>
                      )}
                      {canEdit && (
                        <>
                          <RowAction label="Test" tone="run" disabled={t === "busy"} onClick={() => test(c.name)}>
                            <FlaskConical aria-hidden="true" />
                          </RowAction>
                          <RowAction label="Edit" onClick={() => setEditing(c)}>
                            <Pencil aria-hidden="true" />
                          </RowAction>
                          <RowAction label="Delete" tone="danger" onClick={() => setDeleting(c)}>
                            <Trash2 aria-hidden="true" />
                          </RowAction>
                        </>
                      )}
                    </RowActions>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
          {channels.data?.length === 0 && <Blank>No channels · create a webhook for CI or chat, or an e-mail list</Blank>}
      </SettingsGroup>

      {editing !== undefined && (
        <ChannelDialog channel={editing ?? undefined} onClose={() => setEditing(undefined)} onSaved={channels.reload} />
      )}
      {showing && <DeliveriesDialog channel={showing.name} onClose={() => setShowing(undefined)} />}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete channel ${deleting?.name ?? ""}?`}
        description="Its pending deliveries and delivery history go with it."
        action="Delete channel"
        onConfirm={async () => {
          await deleteChannel(deleting!.name);
          channels.reload();
        }}
      />
    </>
  );
}

function ChannelDialog({ channel, onClose, onSaved }: { channel?: NotificationChannel; onClose: () => void; onSaved: () => void }) {
  const [d, setD] = useState(() => channelDraft(channel));
  const { errors, failure, busy, run } = useSave();
  const set = (p: Partial<typeof d>) => setD({ ...d, ...p });

  async function save() {
    const body = channelBody(d);
    if (await run(() => (channel ? updateChannel(channel.name, body) : createChannel(body)))) {
      onSaved();
      onClose();
    }
  }

  return (
    <FormSheet
      wide
      title={channel ? `Edit channel ${channel.name}` : "Create notification channel"}
      description="The channel receives every event matching its patterns. Changes are audited."
      submit={channel ? "Save" : "Create channel"}
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        {!channel && (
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
        {!channel && (
          <Field label="Kind" error={errors.kind}>
            <SelectBox value={d.kind} onChange={(v) => set({ kind: v as typeof d.kind })}>
              <Option value="webhook">Webhook</Option>
              <Option value="email">E-mail</Option>
            </SelectBox>
          </Field>
        )}
      </div>
      {d.kind === "webhook" ? (
        <>
          <Field label="URL" error={errors.url} help="Receives a signed JSON POST. Redirects are not followed; the outbound proxy applies.">
            <Input
              required
              className="font-mono"
              autoComplete="off"
              placeholder="https://ci.example.com/hooks/rsg"
              value={d.url}
              onChange={(e) => set({ url: e.target.value })}
            />
          </Field>
          <Field
            label="Secret"
            error={errors.secret}
            help={
              channel?.secret_set
                ? "Set. Type or generate to replace; empty keeps it. Shown only now: copy it to the receiver."
                : "16 to 200 characters; the receiver checks X-Rsg-Signature with it. Copy it now: it is never shown again."
            }
          >
            <div className="flex gap-2">
              <Input
                className="font-mono"
                autoComplete="off"
                spellCheck={false}
                placeholder={channel?.secret_set ? "••••••••" : ""}
                value={d.secret}
                onChange={(e) => set({ secret: e.target.value })}
              />
              <Button type="button" variant="outline" onClick={() => set({ secret: newSecret() })}>
                Generate
              </Button>
            </div>
          </Field>
        </>
      ) : (
        <Field label="Recipients" error={errors.recipients} help="One address per line, at most 20. The mail server is set under E-mail on this page.">
          <Textarea
            rows={3}
            className="font-mono text-xs"
            value={d.recipients}
            onChange={(e) => set({ recipients: e.target.value })}
          />
        </Field>
      )}
      <CheckList label="Events" options={commonEvents} selected={d.events} onChange={(events) => set({ events })} error={errors.events} />
      <Field
        label="Other patterns"
        help="One per line; * matches any characters, e.g. repository.* or user.*. Any audit action can be used."
      >
        <Textarea rows={2} className="font-mono text-xs" value={d.other} onChange={(e) => set({ other: e.target.value })} />
      </Field>
      <div className="flex items-start gap-2.5">
        <Switch id="chan-enabled" checked={d.enabled} onCheckedChange={(enabled) => set({ enabled })} className="mt-px" />
        <div className="flex flex-col gap-0.5">
          <Label htmlFor="chan-enabled">Enabled</Label>
          <span className="text-xs text-muted-foreground">Disabling drops the channel's pending deliveries</span>
        </div>
      </div>
    </FormSheet>
  );
}

function DeliveriesDialog({ channel, onClose }: { channel: string; onClose: () => void }) {
  const list = useFetch(() => channelDeliveries(channel), [channel]);
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>Deliveries of {channel}</DialogTitle>
          <DialogDescription>The last 100, newest first. Deliveries are kept for 30 days.</DialogDescription>
        </DialogHeader>
        {list.error && (
          <Alert variant="destructive">
            <AlertDescription>{list.error.message}</AlertDescription>
          </Alert>
        )}
        <TableFrame>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Event</TableHead>
                <TableHead>Status</TableHead>
                <TableHead className="text-right">Attempts</TableHead>
                <TableHead>Result</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {list.data?.map((d) => (
                <TableRow key={d.id}>
                  <TableCell className={figure}>{d.event}</TableCell>
                  <TableCell>
                    <DeliveryBadge d={d} />
                  </TableCell>
                  <TableCell className={cn(figure, "text-right")}>{d.attempts}</TableCell>
                  <TableCell className="text-xs whitespace-normal text-muted-foreground">
                    {d.last_error || (d.last_status ? `HTTP ${d.last_status}` : "—")}
                    {d.status === "pending" && d.attempts > 0 && ` · next try ${stamp(d.next_attempt_at)}`}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {list.data?.length === 0 && <Blank>Nothing sent yet</Blank>}
        </TableFrame>
      </DialogContent>
    </Dialog>
  );
}
