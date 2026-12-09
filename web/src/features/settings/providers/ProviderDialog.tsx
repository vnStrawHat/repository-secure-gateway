import { useState } from "react";
import { createProvider, updateProvider } from "@/api/endpoints";
import type { AuthProvider, ProviderType, Role } from "@/api/types";
import { CheckList } from "@/components/CheckList";
import { Field } from "@/components/Field";
import { figure } from "@/components/panel";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Option, SelectBox } from "@/components/SelectBox";
import { Switch } from "@/components/ui/switch";
import { FormSheet } from "@/components/FormSheet";
import { options } from "@/features/access/model";
import { useSave } from "@/lib/useSave";
import { ConfigFields } from "./ConfigFields";
import { GatewayUrls } from "./GatewayUrls";
import { MappingEditor } from "./MappingEditor";
import { mappingProblem, providerBody, providerDraft, providerTypes, typeLabel, withType } from "./model";

/** Creates a sign-in provider (type chosen here), or edits `provider`. Mounted only while open. */
export function ProviderDialog({
  provider,
  position,
  roles,
  onClose,
  onSaved,
}: {
  provider?: AuthProvider;
  /** The position a new provider starts at. */
  position: number;
  roles: Role[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [d, setD] = useState(() => providerDraft(provider, position));
  const [mapError, setMapError] = useState("");
  const { errors, failure, busy, run } = useSave();
  const set = (p: Partial<typeof d>) => setD({ ...d, ...p });

  async function save() {
    const problem = mappingProblem(d.mappings);
    setMapError(problem);
    if (problem) return;
    const body = providerBody(d);
    if (await run(() => (provider ? updateProvider(provider.name, body) : createProvider(body)))) {
      onSaved();
      onClose();
    }
  }

  return (
    <FormSheet
      wide
      title={provider ? `Edit ${typeLabel(provider.type)} provider ${provider.name}` : "Add sign-in provider"}
      description={providerTypes.find((t) => t.key === d.type)?.help}
      submit={provider ? "Save" : "Add provider"}
      busy={busy}
      failure={failure}
      onSubmit={save}
      onClose={onClose}
    >
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-[1fr_1fr_8rem]">
        {provider ? (
          <div className="flex flex-col gap-1.5">
            <span className="text-sm font-medium">Name</span>
            <span className={figure}>{provider.name}</span>
          </div>
        ) : (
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
        {provider ? (
          <div className="flex flex-col gap-1.5">
            <span className="text-sm font-medium">Type</span>
            <span className="text-sm">{typeLabel(provider.type)}</span>
          </div>
        ) : (
          <Field label="Type" error={errors.type}>
            <SelectBox value={d.type} onChange={(v) => setD(withType(d, v as ProviderType))}>
              {providerTypes.map((t) => (
                <Option key={t.key} value={t.key}>
                  {t.label}
                </Option>
              ))}
            </SelectBox>
          </Field>
        )}
        <Field
          label="Order"
          error={errors.position}
          help={d.type === "ldap" ? "Lower: asked first." : "Lower: button first."}
        >
          <Input type="number" min={0} max={1000} value={d.position} onChange={(e) => set({ position: e.target.value })} />
        </Field>
      </div>
      <div className="flex items-center gap-2.5">
        <Switch id="provider-enabled" checked={d.enabled} onCheckedChange={(enabled) => set({ enabled })} />
        <Label htmlFor="provider-enabled">Enabled: users can sign in through it</Label>
      </div>
      {d.type !== "ldap" && <GatewayUrls type={d.type} name={d.name} saved={!!provider} />}

      <ConfigFields draft={d} stored={provider} errors={errors} onChange={(config) => set({ config })} />

      <h3 className="text-sm font-medium">Roles</h3>
      <p className="-mt-2 text-sm text-muted-foreground">
        Users get the default roles plus the roles of their groups. These roles are replaced on every sign-in
        {d.type === "ldap" && (
          <>
            {" "}
            and by the hourly <span className="font-mono">external-recheck</span> task
          </>
        )}
        ; roles added by hand on the Access page stay. At least one local admin always remains, so an identity provider
        outage cannot lock the gateway out.
      </p>
      <CheckList
        label="Default roles"
        options={options(roles, d.default_roles)}
        selected={d.default_roles}
        onChange={(r) => set({ default_roles: r })}
        error={errors.default_roles}
        help="Granted to every user of this provider."
        empty="No roles to grant."
      />
      <MappingEditor
        mappings={d.mappings}
        roles={roles}
        onChange={(m) => set({ mappings: m })}
        error={mapError || errors.mappings}
      />
    </FormSheet>
  );
}
