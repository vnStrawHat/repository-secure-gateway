import { Download, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { createSigningKey, deleteSigningKey, listSigningKeys } from "@/api/endpoints";
import type { SigningKey } from "@/api/types";
import { ActionsHead, RowAction, RowActions } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Field } from "@/components/Field";
import { Blank, figure } from "@/components/panel";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Option, SelectBox } from "@/components/SelectBox";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { FormSheet } from "@/components/FormSheet";
import { useFetch } from "@/lib/useFetch";
import { useSave } from "@/lib/useSave";
import { cn } from "@/lib/utils";
import { SettingsGroup } from "./parts";

function download(k: SigningKey) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([k.public_pem], { type: "text/plain" }));
  a.download = k.kind === "openpgp" ? `${k.name}.asc` : `${k.name}.rsa.pub`;
  a.click();
  URL.revokeObjectURL(a.href);
}

/** Index signing keys (spec 041): clients trust the public part; the private part never leaves the gateway. */
export function SigningKeysSection({ canEdit }: { canEdit: boolean }) {
  const keys = useFetch(() => listSigningKeys(), []);
  const [creating, setCreating] = useState(false);
  const [deleting, setDeleting] = useState<SigningKey>();
  const list = keys.data ?? [];

  return (
    <>
      <SettingsGroup
        title="Keys"
        action={
          canEdit && (
            <Button variant="outline" size="xs" onClick={() => setCreating(true)}>
              <Plus aria-hidden="true" />
              Add key
            </Button>
          )
        }
      >
          <Table aria-label="Signing keys">
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Kind</TableHead>
                <TableHead>Fingerprint (SHA-256)</TableHead>
                <TableHead>Used by</TableHead>
                <TableHead>Created</TableHead>
                <ActionsHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {list.map((k) => (
                <TableRow key={k.name}>
                  <TableCell className={cn(figure, "font-medium")}>{k.name}</TableCell>
                  <TableCell>{k.kind === "openpgp" ? "OpenPGP" : "RSA"}</TableCell>
                  <TableCell className={figure} title={k.fingerprint}>
                    {k.fingerprint.slice(0, 16)}…
                  </TableCell>
                  <TableCell className={cn(figure, "whitespace-normal")}>{k.repositories.join(", ") || "—"}</TableCell>
                  <TableCell className={cn(figure, "text-muted-foreground")}>{new Date(k.created_at).toLocaleDateString()}</TableCell>
                  <RowActions>
                    <RowAction label="Public key" onClick={() => download(k)}>
                      <Download aria-hidden="true" />
                    </RowAction>
                    {canEdit && (
                      <RowAction label="Delete" tone="danger" onClick={() => setDeleting(k)}>
                        <Trash2 aria-hidden="true" />
                      </RowAction>
                    )}
                  </RowActions>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {keys.data && list.length === 0 && <Blank>No signing keys · Alpine and Debian repositories need one</Blank>}
      </SettingsGroup>

      {creating && <KeyDialog onClose={() => setCreating(false)} onSaved={keys.reload} />}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete signing key ${deleting?.name ?? ""}?`}
        description="Only a key no repository signs with can be deleted. The private key cannot be recovered."
        action="Delete key"
        onConfirm={async () => {
          await deleteSigningKey(deleting!.name);
          keys.reload();
        }}
      />
    </>
  );
}

function KeyDialog({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState("");
  const [kind, setKind] = useState<SigningKey["kind"]>("openpgp");
  const [pem, setPem] = useState("");
  const { errors, failure, busy, run } = useSave();

  async function save() {
    const body = { name: name.trim(), kind, ...(pem.trim() ? { private_pem: pem } : {}) };
    if (await run(() => createSigningKey(body))) {
      onSaved();
      onClose();
    }
  }

  return (
    <FormSheet
      title="Add signing key"
      description="Leave the private key empty to generate a 4096-bit RSA key. The private key is encrypted at rest and never shown again. Audited."
      submit="Add key"
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      <Field label="Name" error={errors.name} help="Lowercase letters, digits, . _ -">
        <Input required maxLength={64} autoComplete="off" className="font-mono" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label="Kind" error={errors.kind}>
        <SelectBox value={kind} onChange={(v) => setKind(v as SigningKey["kind"])}>
          <Option value="openpgp">OpenPGP: Debian and Ubuntu (apt), RPM (yum)</Option>
          <Option value="rsa">RSA: Alpine (apk)</Option>
        </SelectBox>
      </Field>
      <Field
        label="Private key to import (optional)"
        error={errors.private_pem}
        help={kind === "openpgp" ? "Armored OpenPGP private key without a passphrase." : "PEM, RSA 2048 bits or more."}
      >
        <Textarea
          className="min-h-28 font-mono text-xs"
          autoComplete="off"
          spellCheck={false}
          placeholder={kind === "openpgp" ? "-----BEGIN PGP PRIVATE KEY BLOCK-----" : "-----BEGIN PRIVATE KEY-----"}
          value={pem}
          onChange={(e) => setPem(e.target.value)}
        />
      </Field>
    </FormSheet>
  );
}
