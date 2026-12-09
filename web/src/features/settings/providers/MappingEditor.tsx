import { Plus, X } from "lucide-react";
import type { GroupMapping, Role } from "@/api/types";
import { CheckList } from "@/components/CheckList";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { options } from "@/features/access/model";

/** Directory group → roles, one row per group. Group names match case-insensitively on the server. */
export function MappingEditor({
  mappings,
  roles,
  onChange,
  error,
}: {
  mappings: GroupMapping[];
  roles: Role[];
  onChange: (next: GroupMapping[]) => void;
  error?: string;
}) {
  const set = (i: number, p: Partial<GroupMapping>) => onChange(mappings.map((m, j) => (j === i ? { ...m, ...p } : m)));
  return (
    <fieldset className="flex min-w-0 flex-col gap-2" aria-invalid={error ? true : undefined}>
      <legend className="mb-1.5 text-sm leading-none font-medium">Group mappings</legend>
      {mappings.length === 0 && (
        <p className="text-sm text-muted-foreground">No mappings: users get the default roles only</p>
      )}
      {mappings.map((m, i) => (
        <div key={i} className="flex flex-col gap-2 rounded-md border px-2.5 py-2">
          <div className="flex items-center gap-2">
            <Input
              aria-label={`Group ${i + 1}`}
              placeholder="Group name, e.g. developers"
              maxLength={256}
              className="font-mono"
              value={m.group}
              onChange={(e) => set(i, { group: e.target.value })}
            />
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={`Remove group ${m.group || i + 1}`}
              onClick={() => onChange(mappings.filter((_, j) => j !== i))}
            >
              <X aria-hidden="true" />
            </Button>
          </div>
          <CheckList
            inline
            label={<span className="font-normal text-muted-foreground">Roles granted to members</span>}
            // Names only: role descriptions would crowd a row.
            options={options(roles, m.roles).map(({ value }) => ({ value }))}
            selected={m.roles}
            onChange={(r) => set(i, { roles: r })}
            empty="No roles to grant."
          />
        </div>
      ))}
      <div>
        <Button type="button" variant="outline" size="xs" onClick={() => onChange([...mappings, { group: "", roles: [] }])}>
          <Plus aria-hidden="true" />
          Add group
        </Button>
      </div>
      {error && <p className="text-xs text-destructive">{error}</p>}
    </fieldset>
  );
}
