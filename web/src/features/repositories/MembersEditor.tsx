import { ArrowDown, ArrowUp, X } from "lucide-react";
import { Link } from "react-router";
import type { Repository } from "@/api/types";
import { ActionsHead, RowAction, RowActions } from "@/components/RowActions";
import { Blank, figure, rowLink } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Button } from "@/components/ui/button";
import { Option, SelectBox } from "@/components/SelectBox";
import { Table, TableBody, TableCell, TableFrame, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { cn } from "@/lib/utils";
import { repoLink, stateOf } from "./model";

/**
 * Ordered group members: move up/down, add, remove. `pool` holds the
 * repositories that may be members (same format, not the group itself).
 */
export function MembersEditor({
  members,
  onChange,
  pool,
  errors,
  readOnly,
}: {
  members: string[];
  onChange: (m: string[]) => void;
  pool: Repository[];
  errors: Record<string, string>;
  readOnly?: boolean;
}) {
  const byName = new Map(pool.map((r) => [r.name, r]));
  const addable = pool.filter((r) => !members.includes(r.name));

  function move(i: number, d: -1 | 1) {
    const m = [...members];
    [m[i], m[i + d]] = [m[i + d], m[i]];
    onChange(m);
  }

  return (
    <div className="flex flex-col gap-3">
      {!readOnly && (
        <SelectBox
          className="w-72 max-w-full"
          aria-label="Add member"
          value=""
          disabled={addable.length === 0}
          onChange={(v) => v && onChange([...members, v])}
        >
          <Option value="">{addable.length ? "Add member…" : "No more repositories to add"}</Option>
          {addable.map((r) => (
            <Option key={r.name} value={r.name}>
              {r.name} ({r.type})
            </Option>
          ))}
        </SelectBox>
      )}
      <TableFrame>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-10">#</TableHead>
              <TableHead>Member</TableHead>
              <TableHead>Type</TableHead>
              <TableHead>State</TableHead>
              {!readOnly && (
                <ActionsHead />
              )}
            </TableRow>
          </TableHeader>
          <TableBody>
            {members.map((name, i) => {
              const r = byName.get(name);
              const st = stateOf(r?.status);
              const err = errors[`members[${i}]`];
              return (
                <TableRow key={name}>
                  <TableCell className={cn(figure, "text-muted-foreground")}>{i + 1}</TableCell>
                  <TableCell>
                    <Link to={repoLink(name)} className={cn(figure, rowLink)}>
                      {name}
                    </Link>
                    {err && <p className="pb-1 text-xs whitespace-normal text-destructive">{err}</p>}
                  </TableCell>
                  <TableCell className="text-muted-foreground">{r?.type ?? "—"}</TableCell>
                  <TableCell>{r && <StatusBadge {...st} />}</TableCell>
                  {!readOnly && (
                    <RowActions>
                      <Button variant="outline" size="icon-xs" aria-label={`Move ${name} up`} disabled={i === 0} onClick={() => move(i, -1)}>
                        <ArrowUp />
                      </Button>
                      <Button
                        variant="outline"
                        size="icon-xs"
                        aria-label={`Move ${name} down`}
                        disabled={i === members.length - 1}
                        onClick={() => move(i, 1)}
                      >
                        <ArrowDown />
                      </Button>
                      <RowAction label="Remove" tone="danger" onClick={() => onChange(members.filter((m) => m !== name))}>
                        <X aria-hidden="true" />
                      </RowAction>
                    </RowActions>
                  )}
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
        {members.length === 0 && <Blank>No members yet: the group serves nothing until one is added</Blank>}
      </TableFrame>
      {errors.members && <p className="text-xs text-destructive">{errors.members}</p>}
    </div>
  );
}
