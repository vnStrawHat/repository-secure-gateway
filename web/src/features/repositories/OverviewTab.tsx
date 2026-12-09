import type { Repository } from "@/api/types";
import { Cell, Cells, Panel } from "@/components/panel";
import { CheckVersion } from "./CheckVersion";
import { ClientSetup } from "./ClientSetup";
import { MembersEditor } from "./MembersEditor";
import { hasPolicy } from "./model";
import { Summary } from "./Summary";

/** One column (spec 064): the configuration, a version check, the client setup; a group's members last. */
export function OverviewTab({ repo, all }: { repo: Repository; all: Repository[] }) {
  const group = repo.type === "group";
  const containers = all.filter((g) => g.type === "group" && g.members?.includes(repo.name)).map((g) => g.name);
  return (
    <Panel className="border-t-0">
      <Cells>
        <Summary repo={repo} groups={group ? undefined : containers} />
      </Cells>
      {hasPolicy(repo.format) && (
        <Cells>
          <CheckVersion repo={repo} />
        </Cells>
      )}
      <Cells grow={!group}>
        <ClientSetup repo={repo} />
      </Cells>
      {group && (
        <Cells grow>
          <Cell title="Members" note="in lookup order">
            <MembersEditor members={repo.members ?? []} onChange={() => {}} pool={all} errors={{}} readOnly />
          </Cell>
        </Cells>
      )}
    </Panel>
  );
}
