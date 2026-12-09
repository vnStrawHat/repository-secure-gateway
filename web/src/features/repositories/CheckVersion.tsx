import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router";
import type { Repository } from "@/api/types";
import { Field } from "@/components/Field";
import { Cell } from "@/components/panel";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { componentLink, namespaceLabel, splitCoordinate } from "../components/model";

const placeholders: Record<string, { ns?: string; name: string; version: string }> = {
  maven: { ns: "com.example", name: "demo-core", version: "1.4.2" },
  npm: { ns: "@demo", name: "colorkit", version: "2.4.0" },
  pypi: { name: "demo-utils", version: "0.9.1" },
  go: { name: "example.com/demo/mod", version: "v1.2.3" },
  docker: { name: "library/demo", version: "3.1" },
  helm: { name: "demo-app", version: "1.2.0" },
  apk: { ns: "openssl", name: "libssl3", version: "3.3.2-r0" },
  apt: { ns: "openssl", name: "libssl3", version: "3.0.15-1~deb12u1" },
  yum: { ns: "x86_64", name: "openssl-libs", version: "1:3.0.7-27.el9" },
};

const nsHelp: Record<string, string> = {
  npm: "Empty for unscoped packages.",
  apk: "Advisories name it. Empty: the package name.",
  apt: "Advisories name it. Empty: the package name.",
};

/** Opens the component screen with one version preselected: its decision and why. */
export function CheckVersion({ repo }: { repo: Repository }) {
  const navigate = useNavigate();
  const [ns, setNs] = useState("");
  const [name, setName] = useState("");
  const [version, setVersion] = useState("");
  const nsLabel = namespaceLabel(repo.format);
  const ph = placeholders[repo.format] ?? { name: "", version: "" };

  function submit(e: FormEvent) {
    e.preventDefault();
    const c = splitCoordinate(repo.format, ns, name);
    navigate(componentLink(repo.name, c.namespace, c.name, version.trim()));
  }

  return (
    <Cell title="Check a version">
      <form onSubmit={submit} className="grid grid-cols-1 items-start gap-3 md:grid-cols-[1fr_1fr_160px_auto]">
        {nsLabel && (
          <Field label={nsLabel} help={nsHelp[repo.format]}>
            <Input className="font-mono" autoComplete="off" placeholder={ph.ns} value={ns} onChange={(e) => setNs(e.target.value)} />
          </Field>
        )}
        <Field label={repo.format === "docker" ? "Image" : repo.format === "go" ? "Module" : "Name"} className={nsLabel ? "" : "md:col-span-2"}>
          <Input required className="font-mono" autoComplete="off" placeholder={ph.name} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label={repo.format === "docker" ? "Tag" : "Version"}>
          <Input className="font-mono" autoComplete="off" placeholder={ph.version} value={version} onChange={(e) => setVersion(e.target.value)} />
        </Field>
        <Button type="submit" variant="outline" className="md:mt-5.5">
          Check
        </Button>
      </form>
    </Cell>
  );
}
