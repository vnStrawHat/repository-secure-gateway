import type { Repository } from "@/api/types";
import { Cell, Cells, Panel } from "@/components/panel";
import { MembersEditor } from "./MembersEditor";
import { SaveBar, useRepoDraft } from "./SaveBar";

export function MembersTab({
  repo,
  all,
  canEdit,
  onSaved,
  onDirty,
}: {
  repo: Repository;
  all: Repository[];
  canEdit: boolean;
  onSaved: (r: Repository) => void;
  onDirty?: (dirty: boolean) => void;
}) {
  const d = useRepoDraft(repo, onSaved, onDirty);
  const pool = all.filter((r) => r.format === repo.format && r.name !== repo.name);
  return (
    <>
      <Panel className="border-t-0">
        <Cells grow>
          <Cell>
            <MembersEditor
              members={d.draft.members ?? []}
              onChange={(members) => d.setDraft({ ...d.draft, members })}
              pool={pool}
              errors={d.errors}
              readOnly={!canEdit}
            />
          </Cell>
        </Cells>
      </Panel>
      <SaveBar d={d} />
    </>
  );
}
