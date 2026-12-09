import { listBlobStores, listRepos } from "@/api/endpoints";
import type { Repository } from "@/api/types";
import { useSession } from "@/auth/session";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { Option, SelectBox } from "@/components/SelectBox";
import { useFetch } from "@/lib/useFetch";
import { MembersEditor } from "./MembersEditor";
import { Group, SettingsForm } from "./SettingsForm";
import { repoUrl } from "./model";

/** Step 3 of creating a repository: every field of the new repository. */
export function DraftFields({
  draft,
  onChange,
  errors,
}: {
  draft: Repository;
  onChange: (r: Repository) => void;
  errors: Record<string, string>;
}) {
  const { can } = useSession();
  const canListStores = can("blobstores:read");
  const stores = useFetch(() => (canListStores ? listBlobStores() : Promise.resolve([])), [canListStores]);
  const repos = useFetch(() => (draft.type === "group" ? listRepos() : Promise.resolve([])), [draft.type]);
  const pool = (repos.data ?? []).filter((r) => r.format === draft.format && r.name !== draft.name);

  return (
    <div className="@container flex flex-col gap-4">
      <Group title="Repository">
      <div className="grid grid-cols-1 gap-4 @lg:grid-cols-2">
        <Field label="Name" error={errors.name} help={`URL: ${repoUrl(draft.name || "<name>")}`}>
          <Input
            className="font-mono"
            autoFocus
            autoComplete="off"
            value={draft.name}
            onChange={(e) => onChange({ ...draft, name: e.target.value.trim() })}
          />
        </Field>
        {draft.type !== "group" && (
          <Field
            label="Blob store"
            error={errors.blob_store}
            help="Fixed after creation. Identical content is stored once per blob store."
          >
            {canListStores && stores.data ? (
              <SelectBox className="w-full" value={draft.blob_store} onChange={(v) => onChange({ ...draft, blob_store: v })}>
                {!stores.data.some((s) => s.name === draft.blob_store) && (
                  <Option value={draft.blob_store ?? ""}>{draft.blob_store || "Choose…"}</Option>
                )}
                {stores.data.map((s) => (
                  <Option key={s.name} value={s.name}>
                    {s.name} ({s.type})
                  </Option>
                ))}
              </SelectBox>
            ) : (
              <Input
                className="font-mono"
                value={draft.blob_store ?? ""}
                onChange={(e) => onChange({ ...draft, blob_store: e.target.value.trim() })}
              />
            )}
          </Field>
        )}
      </div>
      </Group>
      <SettingsForm value={draft} onChange={onChange} errors={errors} />
      {draft.type === "group" && (
        <Group title="Members, in lookup order">
          <p className="text-xs text-muted-foreground">
            Repositories of the same format. The first member that has a file serves it.
          </p>
          <MembersEditor
            members={draft.members ?? []}
            onChange={(members) => onChange({ ...draft, members })}
            pool={pool}
            errors={errors}
          />
        </Group>
      )}
    </div>
  );
}
