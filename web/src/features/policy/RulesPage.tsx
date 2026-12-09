import { Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { Link, Navigate } from "react-router";
import { deleteRule, listRepos, listRules, updateRule } from "@/api/endpoints";
import type { PolicyRule } from "@/api/types";
import { useSession } from "@/auth/session";
import { RowAction } from "@/components/RowActions";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { PageHeader } from "@/components/PageHeader";
import { Blank, figure, Fill } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useFetch } from "@/lib/useFetch";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { repoLink } from "@/features/repositories/model";
import { actionView, conditionSummary, ruleBody, ruleDraft, scopeLabels } from "./model";
import { RuleDialog } from "./RuleDialog";

/** S10 Policy rules: conditions on advisories that block or warn. */
export function RulesPage() {
  const { can } = useSession();
  return can("policy:read") ? <Rules canEdit={can("policy:edit")} /> : <Navigate to="/repositories" replace />;
}

function Rules({ canEdit }: { canEdit: boolean }) {
  const rules = useFetch(listRules, []);
  const repos = useFetch(listRepos, []);
  // undefined: closed; null: create; a rule: edit it.
  const [editing, setEditing] = useState<PolicyRule | null>();
  const [deleting, setDeleting] = useState<PolicyRule>();
  const [failure, setFailure] = useState("");
  const rows = rules.data ?? [];
  const found = useSearch(rows, (r) => [r.name, r.repository]);

  async function toggle(r: PolicyRule, enabled: boolean) {
    setFailure("");
    try {
      await updateRule(r.id, ruleBody({ ...ruleDraft(r), enabled }));
      rules.reload();
    } catch (e) {
      setFailure((e as Error).message);
    }
  }

  const columns: Col<PolicyRule>[] = [
    { id: "name", label: "Name", fixed: true, value: (r) => r.name, className: "font-medium", cell: (r) => r.name },
    {
      id: "scope",
      label: "Scope",
      value: (r) => r.repository,
      cell: (r) =>
        r.repository ? (
          <Link to={repoLink(r.repository)} className={figure}>
            {r.repository}
          </Link>
        ) : (
          <span className="text-muted-foreground">Global</span>
        ),
    },
    { id: "applies", label: "Applies to", value: (r) => scopeLabels[r.scope ?? "packages"], className: "text-muted-foreground", cell: (r) => scopeLabels[r.scope ?? "packages"] },
    { id: "condition", label: "Condition", value: conditionSummary, className: cn(figure, "text-muted-foreground"), cell: conditionSummary },
    { id: "action", label: "Action", value: (r) => r.action, cell: (r) => <StatusBadge {...actionView(r.action)} /> },
    {
      id: "enabled",
      label: "Enabled",
      value: (r) => r.enabled,
      cell: (r) => <Switch aria-label={`Rule ${r.name} enabled`} checked={r.enabled} disabled={!canEdit} onCheckedChange={(v) => toggle(r, v)} />,
    },
  ];

  return (
    <Fill>
      <PageHeader
        title="Policy rules"
        description="Checked after malicious packages and the repository whitelist · a matching block rule refuses the download unless an exception covers it · a warn rule allows it and records it"
      />
      {(rules.error || failure) && (
        <Alert variant="destructive">
          <AlertDescription>{rules.error?.message || failure}</AlertDescription>
        </Alert>
      )}
      <DataTable
        fill
        aria-label="Rules"
        className="flex-1"
        rows={found.shown}
        columns={columns}
        rowId={(r) => String(r.id)}
        bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter rules" />}
        resetKey={found.q}
        count={found.count}
        action={
          canEdit && (
            <Button size="sm" onClick={() => setEditing(null)}>
              <Plus aria-hidden="true" />
              Create rule
            </Button>
          )
        }
        actions={
          canEdit
            ? (r) => (
                <>
                  <RowAction label="Edit" onClick={() => setEditing(r)}>
                    <Pencil aria-hidden="true" />
                  </RowAction>
                  <RowAction label="Delete" tone="danger" onClick={() => setDeleting(r)}>
                    <Trash2 aria-hidden="true" />
                  </RowAction>
                </>
              )
            : undefined
        }
        empty={
          rules.data && (rows.length === 0 ? <Blank>No rules yet: only malicious packages (and whitelists, where enabled) are blocked</Blank> : <Blank>Nothing matches the search</Blank>)
        }
      />

      {editing !== undefined && (
        <RuleDialog
          rule={editing ?? undefined}
          repos={(repos.data ?? []).filter((r) => r.type !== "group")}
          onClose={() => setEditing(undefined)}
          onSaved={rules.reload}
        />
      )}
      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(undefined)}
        title={`Delete rule ${deleting?.name ?? ""}?`}
        description="Versions it blocked or flagged are checked again without it on their next request."
        action="Delete rule"
        onConfirm={async () => {
          await deleteRule(deleting!.id);
          rules.reload();
        }}
      />
    </Fill>
  );
}
