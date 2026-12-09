import { Pencil, Play, RefreshCw } from "lucide-react";
import { useState } from "react";
import { Link, Navigate, useSearchParams } from "react-router";
import type { ApiError } from "@/api/client";
import { listTasks, runTask } from "@/api/endpoints";
import type { Task } from "@/api/types";
import { useSession } from "@/auth/session";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { PageHeader } from "@/components/PageHeader";
import { Blank, figure, Fill, pageTabs, tabBody, TabHead } from "@/components/panel";
import { RowAction } from "@/components/RowActions";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ago, stamp } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { useSearch } from "@/lib/useSearch";
import { cn } from "@/lib/utils";
import { EditTaskDialog } from "./EditTaskDialog";
import { JobsSection } from "./JobsSection";
import { cronText, editable, jobStatusView, tasksTab } from "./model";

const columns: Col<Task>[] = [
  {
    id: "name",
    label: "Name",
    fixed: true,
    value: (t) => t.name,
    className: figure,
    cell: (t) => (
      <>
        <span className="font-medium">{t.name}</span>
        {t.type !== t.name && <span className="ml-2 text-muted-foreground">{t.type}</span>}
      </>
    ),
  },
  {
    id: "schedule",
    label: "Schedule",
    value: (t) => t.schedule,
    cell: (t) => (
      <>
        <span className={figure}>{t.schedule}</span>
        {cronText(t.schedule) && <span className="ml-2 text-muted-foreground">{cronText(t.schedule)} (server time)</span>}
      </>
    ),
  },
  {
    id: "next-run",
    label: "Next run",
    // A disabled task has no next run: it sorts last.
    value: (t) => (t.enabled ? t.next_run_at : null),
    className: cn(figure, "text-muted-foreground"),
    cell: (t) => (t.enabled ? stamp(t.next_run_at) : "disabled"),
  },
  {
    id: "last-job",
    label: "Last job",
    value: (t) => t.last?.finished_at,
    cell: (t) =>
      t.last ? (
        <span className="inline-flex items-center gap-2">
          <StatusBadge {...jobStatusView(t.last.status)} />
          <span className={cn(figure, "text-muted-foreground")}>{ago(t.last.finished_at, Date.now(), "")}</span>
        </span>
      ) : (
        <span className="text-muted-foreground">never run</span>
      ),
  },
];

/** S17 Tasks and jobs: two tabs, the schedules (editable, Run now) and the job history with logs and cancel. */
export function TasksPage() {
  const { can } = useSession();
  return can("tasks:read") ? <Tasks canRun={can("tasks:edit")} /> : <Navigate to="/" replace />;
}

function Tasks({ canRun }: { canRun: boolean }) {
  const [params, setParams] = useSearchParams();
  const tasks = useFetch(listTasks, []);
  // Bumped to reload the job history (after Run now or Refresh).
  const [tick, setTick] = useState(0);
  const [note, setNote] = useState<{ ok: boolean; text: string; task?: string }>();
  const [editing, setEditing] = useState<Task>();
  const rows = tasks.data ?? [];
  const found = useSearch(rows, (t) => [t.name, t.type, t.schedule]);
  const tab = tasksTab(params);
  const refresh = () => {
    tasks.reload();
    setTick((t) => t + 1);
  };

  // The job filters belong to the job history: leaving it drops them.
  function show(next: string) {
    const p = new URLSearchParams(params);
    for (const k of ["tab", "task", "status"]) p.delete(k);
    if (next === "jobs") p.set("tab", "jobs");
    setParams(p, { replace: true });
  }

  async function run(t: Task) {
    setNote(undefined);
    try {
      const { id } = await runTask(t.name);
      setNote({ ok: true, text: `Job ${id} of ${t.name} is queued`, task: t.name });
    } catch (e) {
      const err = e as ApiError;
      setNote({ ok: false, text: err.status === 409 ? `${t.name} is already queued or running` : err.message });
    }
    refresh();
  }

  // The data table's action slot is already at the right; the job history's bar needs `ml-auto`.
  const refreshButton = (className?: string) => (
    <Button className={className} variant="outline" size="sm" onClick={refresh}>
      <RefreshCw aria-hidden="true" />
      Refresh
    </Button>
  );
  return (
    <Fill>
      <PageHeader
        title="Tasks"
        description={`${rows.length} scheduled`}
      />
      {(tasks.error || note) && (
        <Alert variant={note?.ok ? "default" : "destructive"}>
          <AlertDescription>
            {tasks.error?.message || note?.text}
            {note?.task && (
              <>
                {" · "}
                <Link to={`/tasks?${new URLSearchParams({ tab: "jobs", task: note.task })}`}>Job history</Link>
              </>
            )}
          </AlertDescription>
        </Alert>
      )}
      <Tabs value={tab} onValueChange={show} className="min-h-0 flex-1 gap-0">
        <TabsList variant="line" className={pageTabs} aria-label="Task sections">
          <TabsTrigger value="schedules">Schedules</TabsTrigger>
          <TabsTrigger value="jobs">Job history</TabsTrigger>
        </TabsList>
        <TabsContent value="schedules" className={tabBody}>
          <TabHead title="Schedules">Cron expressions in server time, kept across restarts · Run now queues a job at once</TabHead>
          <DataTable
            fill
            aria-label="Tasks"
            className="flex-1 border-t-0"
            rows={found.shown}
            columns={columns}
            rowId={(t) => t.name}
            bar={<ListSearch value={found.q} onChange={found.setQ} label="Filter tasks" />}
            resetKey={found.q}
            count={found.count}
            action={refreshButton()}
            actions={
              canRun
                ? (t) => (
                    <>
                      {editable(t.name) && (
                        <RowAction label="Edit" onClick={() => setEditing(t)}>
                          <Pencil aria-hidden="true" />
                        </RowAction>
                      )}
                      <RowAction label="Run now" tone="run" onClick={() => run(t)}>
                        <Play aria-hidden="true" />
                      </RowAction>
                    </>
                  )
                : undefined
            }
            empty={tasks.data && (rows.length === 0 ? <Blank>No scheduled tasks</Blank> : <Blank>Nothing matches the search</Blank>)}
          />
        </TabsContent>
        <TabsContent value="jobs" className={tabBody}>
          <TabHead title="Job history">The runs of every task, newest first · select a job for its times, error and log</TabHead>
          <JobsSection tasks={rows.map((t) => t.name)} tick={tick} canCancel={canRun} action={refreshButton("ml-auto")} />
        </TabsContent>
      </Tabs>
      {editing && <EditTaskDialog task={editing} onClose={() => setEditing(undefined)} onSaved={refresh} />}
    </Fill>
  );
}
