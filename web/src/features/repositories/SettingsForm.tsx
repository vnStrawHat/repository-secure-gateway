import { useId, type ReactNode } from "react";
import type { HostedConfig, ProxyConfig, Repository } from "@/api/types";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Option, SelectBox } from "@/components/SelectBox";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { listSigningKeys } from "@/api/endpoints";
import { useFetch } from "@/lib/useFetch";
import { intelEcosystems, keyKind, signed, versionPolicies, writePolicies } from "./model";

type Props = {
  value: Repository;
  onChange: (r: Repository) => void;
  errors: Record<string, string>;
  /** Read-only. The switch and the radios are not native controls, so a `fieldset disabled` around the form does not reach them. */
  disabled?: boolean;
};

/** A titled group of settings (spec 059); groups are ruled apart. */
export function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-3 border-t pt-4 first:border-t-0 first:pt-0">
      <h3 className="text-sm font-medium">{title}</h3>
      {children}
    </section>
  );
}

/**
 * Repository settings (anonymous access, proxy upstream, hosted publishing), shared by create and Settings:
 * a run of groups. Their columns follow the width of the `@container` around them, not of the window.
 */
export function SettingsForm({ value, onChange, errors, disabled }: Props) {
  return (
    <>
      <Group title="Access">
      <div className="flex items-start gap-2.5">
        <Switch
          id="repo-anonymous"
          checked={value.anonymous ?? false}
          disabled={disabled}
          onCheckedChange={(v) => onChange({ ...value, anonymous: v })}
          className="mt-px"
        />
        <div className="flex flex-col gap-0.5">
          <Label htmlFor="repo-anonymous">Anonymous access</Label>
          <span className="text-xs text-muted-foreground">
            {value.type === "group"
              ? "Anyone who can reach the gateway may browse and download through this group, from every member, without signing in."
              : "Anyone who can reach the gateway may browse and download from this repository without signing in."}
          </span>
        </div>
      </div>
      </Group>
      {value.type === "proxy" && value.proxy && (
        <ProxyFields p={value.proxy} set={(p) => onChange({ ...value, proxy: { ...value.proxy!, ...p } })} errors={errors} />
      )}
      {value.type === "hosted" && value.hosted && (
        <HostedFields
          h={value.hosted}
          maven={value.format === "maven"}
          disabled={disabled}
          set={(h) => onChange({ ...value, hosted: { ...value.hosted!, ...h } })}
          errors={errors}
        />
      )}
      {signed(value.format) && (
        <SigningFields
          s={value.signing ?? { key: "" }}
          kind={keyKind(value.format)}
          proxy={value.type === "proxy"}
          checkMode={value.format === "yum" && value.type === "proxy"}
          set={(sg) => onChange({ ...value, signing: { ...(value.signing ?? { key: "" }), ...sg } })}
          errors={errors}
        />
      )}
      {intelEcosystems(value.format).length > 0 && value.type !== "group" && (
        <IntelFields
          i={value.intel ?? { ecosystem: intelEcosystems(value.format)[0], release: "" }}
          ecosystems={intelEcosystems(value.format)}
          set={(i) => onChange({ ...value, intel: { ...(value.intel ?? { ecosystem: intelEcosystems(value.format)[0], release: "" }), ...i } })}
          errors={errors}
        />
      )}
      {value.apt && value.type !== "proxy" && (
        <AptFields
          a={value.apt}
          hosted={value.type === "hosted"}
          set={(a) => onChange({ ...value, apt: { ...value.apt!, ...a } })}
          errors={errors}
        />
      )}
    </>
  );
}

/** Advisories for OS packages (spec 044): the distribution release the repository serves. */
function IntelFields({
  i,
  ecosystems,
  set,
  errors,
}: {
  i: NonNullable<Repository["intel"]>;
  ecosystems: string[];
  set: (i: Partial<NonNullable<Repository["intel"]>>) => void;
  errors: Record<string, string>;
}) {
  const example = { Alpine: "v3.20", Debian: "12", Ubuntu: "24.04:LTS", "Red Hat": "enterprise_linux:9" }[i.ecosystem] ?? "9";
  return (
    <Group title="Advisories">
    <div className="grid grid-cols-1 gap-4 @lg:grid-cols-2">
      <Field label="Advisories from" error={errors["intel.ecosystem"] ?? errors["intel"]}>
        <SelectBox className="w-full" value={i.ecosystem} onChange={(v) => set({ ecosystem: v })}>
          {ecosystems.map((e) => (
            <Option key={e} value={e}>
              {e}
            </Option>
          ))}
        </SelectBox>
      </Field>
      <Field
        label="Release"
        error={errors["intel.release"]}
        help={`The release the packages are built for, as the advisories name it, e.g. ${example}. Empty: no advisories apply.`}
      >
        <Input className="font-mono" value={i.release} placeholder={example} onChange={(e) => set({ release: e.target.value })} />
      </Field>
    </div>
    </Group>
  );
}

/** apt (spec 042): the suite a hosted repository serves and the architectures its indexes list. */
function AptFields({
  a,
  hosted,
  set,
  errors,
}: {
  a: NonNullable<Repository["apt"]>;
  hosted: boolean;
  set: (a: Partial<NonNullable<Repository["apt"]>>) => void;
  errors: Record<string, string>;
}) {
  const archError =
    errors["apt.architectures"] ?? Object.entries(errors).find(([k]) => k.startsWith("apt.architectures["))?.[1];
  return (
    <Group title="Package index">
    <div className="grid grid-cols-1 gap-4 @lg:grid-cols-2">
      {hosted && (
        <Field label="Distribution" error={errors["apt.distribution"]} help="The suite clients name in sources.list, e.g. stable.">
          <Input className="font-mono" value={a.distribution ?? ""} onChange={(e) => set({ distribution: e.target.value })} />
        </Field>
      )}
      <Field
        label="Architectures"
        error={archError}
        help="Space separated, e.g. amd64 arm64. Packages for all architectures are listed in each."
      >
        <Input
          className="font-mono"
          value={a.architectures.join(" ")}
          onChange={(e) => set({ architectures: e.target.value.split(/\s+/) })}
        />
      </Field>
    </div>
    </Group>
  );
}

/** Index signing (spec 041): the gateway's key, and for a proxy the keys the upstream index must verify with. */
function SigningFields({
  s,
  kind,
  proxy,
  checkMode,
  set,
  errors,
}: {
  s: NonNullable<Repository["signing"]>;
  kind: "rsa" | "openpgp";
  proxy: boolean;
  checkMode?: boolean;
  set: (s: Partial<NonNullable<Repository["signing"]>>) => void;
  errors: Record<string, string>;
}) {
  const keys = useFetch(() => listSigningKeys(), []);
  const upstreamError =
    errors["signing.upstream_keys"] ?? Object.entries(errors).find(([k]) => k.startsWith("signing.upstream_keys["))?.[1];
  return (
    <Group title="Signing">
    <div className="grid grid-cols-1 gap-4 @lg:grid-cols-2">
      <Field
        label="Signing key"
        error={errors["signing.key"]}
        help="Signs the index clients download. Clients trust its public key. Manage keys in Settings."
      >
        {keys.data ? (
          <SelectBox className="w-full" value={s.key} onChange={(v) => set({ key: v })}>
            <Option value="">Choose…</Option>
            {keys.data
              .filter((k) => k.kind === kind)
              .map((k) => (
                <Option key={k.name} value={k.name}>
                  {k.name}
                </Option>
              ))}
          </SelectBox>
        ) : (
          <Input className="font-mono" value={s.key} onChange={(e) => set({ key: e.target.value.trim() })} />
        )}
      </Field>
      {proxy && (
        <Field
          label={kind === "openpgp" ? "Upstream public keys (armored OpenPGP)" : "Upstream public keys (PEM)"}
          error={upstreamError}
          help="The upstream index must verify with one of these before anything from it is served."
        >
          <Textarea
            className="min-h-28 font-mono text-xs md:text-xs"
            placeholder={kind === "openpgp" ? "-----BEGIN PGP PUBLIC KEY BLOCK-----" : "-----BEGIN PUBLIC KEY-----"}
            value={(s.upstream_keys ?? []).join("\n")}
            onChange={(e) => set({ upstream_keys: [e.target.value] })}
          />
        </Field>
      )}
      {checkMode && (
        <Field
          label="Upstream check"
          error={errors["signing.upstream_check"]}
          help="Signed repomd.xml for upstreams that sign it; each package's signature for upstreams that sign only their packages."
        >
          <SelectBox
            className="w-full"
            value={s.upstream_check ?? "repodata"}
            onChange={(v) => set({ upstream_check: v as "repodata" | "packages" })}
          >
            <Option value="repodata">Signed repomd.xml</Option>
            <Option value="packages">Each package's signature</Option>
          </SelectBox>
        </Field>
      )}
    </div>
    </Group>
  );
}

const minutes = (s: string) => (s === "" ? 0 : Number(s));

function ProxyFields({
  p,
  set,
  errors,
}: {
  p: ProxyConfig;
  set: (p: Partial<ProxyConfig>) => void;
  errors: Record<string, string>;
}) {
  const pf = p.path_filter;
  const patternsError =
    errors["proxy.path_filter.patterns"] ??
    Object.entries(errors).find(([k]) => k.startsWith("proxy.path_filter.patterns["))?.[1];
  return (
    <>
      <Group title="Upstream">
        <Field label="URL" error={errors["proxy.url"]} help="The registry this repository caches.">
          <Input
            className="font-mono"
            placeholder="https://registry.example.com/"
            value={p.url}
            onChange={(e) => set({ url: e.target.value })}
          />
        </Field>
        <div className="grid grid-cols-1 gap-4 @lg:grid-cols-2">
          <Field label="Username" error={errors["proxy.username"]} help="Empty: no credentials.">
            <Input autoComplete="off" value={p.username ?? ""} onChange={(e) => set({ username: e.target.value })} />
          </Field>
          <Field
            label="Password"
            error={errors["proxy.password"]}
            help={p.password_set ? "Set. Type to replace; empty keeps it." : "Write-only: never shown again."}
          >
            <Input
              type="password"
              autoComplete="new-password"
              placeholder={p.password_set ? "••••••••" : ""}
              value={p.password ?? ""}
              onChange={(e) => set({ password: e.target.value })}
            />
          </Field>
        </div>
      </Group>
      <Group title="Cache">
      <div className="grid grid-cols-1 gap-4 @lg:grid-cols-3">
        <Field label="Artifact TTL (minutes)" error={errors["proxy.content_ttl_minutes"]} help="-1: never recheck.">
          <Input
            type="number"
            min={-1}
            value={p.content_ttl_minutes}
            onChange={(e) => set({ content_ttl_minutes: minutes(e.target.value) })}
          />
        </Field>
        <Field label="Metadata TTL (minutes)" error={errors["proxy.metadata_ttl_minutes"]}>
          <Input
            type="number"
            min={-1}
            value={p.metadata_ttl_minutes}
            onChange={(e) => set({ metadata_ttl_minutes: minutes(e.target.value) })}
          />
        </Field>
        <Field label="Not-found TTL (minutes)" error={errors["proxy.negative_ttl_minutes"]}>
          <Input
            type="number"
            min={-1}
            value={p.negative_ttl_minutes}
            onChange={(e) => set({ negative_ttl_minutes: minutes(e.target.value) })}
          />
        </Field>
      </div>
      </Group>
      <Group title="Path filter">
      <div className="grid grid-cols-1 gap-4 @lg:grid-cols-2">
        <Field
          label="Mode"
          error={errors["proxy.path_filter.mode"]}
          help="Stops internal names from being requested upstream."
        >
          <SelectBox
            className="w-full"
            value={pf?.mode ?? ""}
            onChange={(v) => {
              const mode = v as "" | "allow" | "block";
              set({ path_filter: mode ? { mode, patterns: pf?.patterns ?? [] } : undefined });
            }}
          >
            <Option value="">None: request every path</Option>
            <Option value="allow">Allow only matching paths</Option>
            <Option value="block">Block matching paths</Option>
          </SelectBox>
        </Field>
        {pf && (
          <Field
            label="Patterns, one per line"
            error={patternsError}
            help="Paths inside the repository: * stays in one segment, ** crosses segments."
          >
            <Textarea
              className="min-h-20 font-mono text-xs md:text-xs"
              value={pf.patterns.join("\n")}
              onChange={(e) => set({ path_filter: { ...pf, patterns: e.target.value.split("\n") } })}
            />
          </Field>
        )}
      </div>
      </Group>
    </>
  );
}

function HostedFields({
  h,
  maven,
  disabled,
  set,
  errors,
}: {
  h: HostedConfig;
  maven: boolean;
  disabled?: boolean;
  set: (h: Partial<HostedConfig>) => void;
  errors: Record<string, string>;
}) {
  return (
    <Group title="Publishing">
    <div className="grid grid-cols-1 gap-4 @lg:grid-cols-2">
      <Radios
        legend="Overwrite policy"
        name="write_policy"
        options={writePolicies}
        value={h.write_policy}
        onChange={(v) => set({ write_policy: v })}
        disabled={disabled}
        error={errors["hosted.write_policy"]}
      />
      {maven && (
        <Radios
          legend="Version policy"
          name="version_policy"
          options={versionPolicies}
          value={h.version_policy ?? "release"}
          onChange={(v) => set({ version_policy: v })}
          disabled={disabled}
          error={errors["hosted.version_policy"]}
        />
      )}
    </div>
    </Group>
  );
}

function Radios<T extends string>(props: {
  legend: string;
  name: string;
  options: { key: T; label: string }[];
  value: T;
  onChange: (v: T) => void;
  disabled?: boolean;
  error?: string;
}) {
  const id = useId();
  return (
    <div className="flex flex-col gap-2">
      <span id={id} className="text-sm font-medium">
        {props.legend}
      </span>
      <RadioGroup
        aria-labelledby={id}
        name={props.name}
        value={props.value}
        disabled={props.disabled}
        onValueChange={(v) => props.onChange(v as T)}
      >
        {props.options.map((o) => (
          <label key={o.key} className="flex items-center gap-2 text-sm">
            <RadioGroupItem value={o.key} />
            {o.label}
          </label>
        ))}
      </RadioGroup>
      {props.error && <p className="text-xs text-destructive">{props.error}</p>}
    </div>
  );
}
