import { useState, type ReactNode } from "react";
import { useSearchParams } from "react-router";
import { listJobs } from "@/api/endpoints";
import type { Job } from "@/api/types";
import { CursorNav } from "@/components/CursorNav";
import { DataTable, type Col } from "@/components/DataTable";
import { ListSearch } from "@/components/ListSearch";
import { Blank, figure, rowLink } from "@/components/panel";
import { Option, SelectBox } from "@/components/SelectBox";
import { StatusBadge } from "@/components/StatusBadge";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { stamp } from "@/lib/dates";
import { useCursor } from "@/lib/useCursor";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { JobView, useJob } from "./JobView";
import { duration, jobStatuses, jobStatusView } from "./model";

const limit = 50;

/**
 * The job history tab: the list at the left, the selected job at the right
 * (under it below lg). The task and status filters are in the URL; the search
 * is sent to the server; Newer/Older page by job id. `action` ends the toolbar.
 */
export function JobsSection({ tasks, tick, canCancel, action }: { tasks: string[]; tick: number; canCancel: boolean; action?: ReactNode }) {
  const [params, setParams] = useSearchParams();
  const task = params.get("task") ?? "";
  const status = params.get("status") ?? "";
  const [q, setQ] = useState("");

  function set(key: string, value: string) {
    const p = new URLSearchParams(params);
    if (value) p.set(key, value);
    else p.delete(key);
    setParams(p, { replace: true });
  }

  // A new filter or search starts at the newest page.
  const cursor = useCursor(`${task}\n${status}\n${q.trim()}`);
  const jobs = useFetch(
    () => listJobs({ task, status, q: q.trim(), before: cursor.before, limit: String(limit) }),
    [task, status, q.trim(), cursor.before, tick],
  );
  const rows = jobs.data ?? [];
  // A job of another page is not in `rows`: paging and filtering clear the selection by themselves.
  const [picked, setPicked] = useState<number>();
  const job = rows.find((j) => j.id === picked);

  const columns: Col<Job>[] = [
    {
      id: "job",
      label: "Job",
      fixed: true,
      cell: (j) => (
        // The row's click, for the keyboard.
        <button type="button" aria-label={`Details of job ${j.id}`} className={cn(figure, rowLink)} onClick={() => setPicked(j.id)}>
          #{j.id}
        </button>
      ),
    },
    { id: "task", label: "Task", className: figure, cell: (j) => j.task ?? <span className="text-muted-foreground">{j.type}</span> },
    { id: "status", label: "Status", cell: (j) => <StatusBadge {...jobStatusView(j.status)} /> },
    { id: "queued", label: "Queued", className: cn(figure, "text-muted-foreground"), cell: (j) => stamp(j.run_at) },
    {
      id: "duration",
      label: "Duration",
      className: cn(figure, "text-muted-foreground"),
      cell: (j) => (j.status === "running" ? "running" : duration(j.started_at, j.finished_at)),
    },
    // Takes the width that is left, so the list never scrolls sideways beside the job.
    { id: "error", label: "Error", className: "w-full max-w-0 truncate text-destructive", title: (j) => j.error ?? undefined, cell: (j) => j.error },
  ];

  return (
    <>
      {jobs.error && (
        // The frame has no rule of its own above its toolbar here: the alert's band closes on one.
        <div className="border-b">
          <Alert variant="destructive" className="m-4 w-auto">
            <AlertDescription>{jobs.error.message}</AlertDescription>
          </Alert>
        </div>
      )}
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <DataTable
          fill
          aria-label="Job history"
          className="min-w-0 flex-1 border-t-0"
          rows={rows}
          columns={columns}
          rowId={(j) => String(j.id)}
          // The server pages and searches: a sort would order one page only.
          sort={false}
          pageSize={0}
          rowProps={(j) => ({
            "aria-selected": j.id === picked,
            className: cn("cursor-pointer", j.id === picked && "bg-(--primary-ink,var(--primary))/10 hover:bg-(--primary-ink,var(--primary))/10"),
            onClick: () => setPicked(j.id),
          })}
          bar={
            <>
              <ListSearch value={q} onChange={setQ} label="Search jobs" />
              <SelectBox size="sm" aria-label="Task" value={task} onChange={(v) => set("task", v)}>
                <Option value="">All tasks</Option>
                {[...new Set([...tasks, ...(task ? [task] : [])])].map((t) => (
                  <Option key={t} value={t}>
                    {t}
                  </Option>
                ))}
              </SelectBox>
              <SelectBox size="sm" aria-label="Status" value={status} onChange={(v) => set("status", v)}>
                <Option value="">All statuses</Option>
                {jobStatuses.map((s) => (
                  <Option key={s} value={s}>
                    {jobStatusView(s).label}
                  </Option>
                ))}
              </SelectBox>
            </>
          }
          action={action}
          note="Newest first · click a job for its log"
          pager={<CursorNav newest={cursor.newest} full={rows.length === limit} onNewer={cursor.newer} onOlder={() => cursor.older(rows[rows.length - 1].id)} />}
          empty={jobs.data && <Blank>{cursor.newest ? "No jobs match these filters" : "No older jobs"}</Blank>}
        />
        <aside aria-label="Job details" className="flex min-h-0 shrink-0 flex-col border-t bg-(--panel) lg:w-80 lg:border-t-0 lg:border-l xl:w-96 2xl:w-md">
          {job ? <JobPane key={job.id} id={job.id} canCancel={canCancel} onChanged={jobs.reload} /> : <JobHead />}
          {!job && <Blank>Select a job to see its log</Blank>}
        </aside>
      </div>
    </>
  );
}

function JobHead({ id, status }: { id?: number; status?: string }) {
  return (
    <h2 className="flex h-10 shrink-0 items-center gap-2 border-b bg-muted/30 px-4 text-sm font-medium">
      Job {id !== undefined && <span className={cn(figure, "font-normal text-muted-foreground")}>#{id}</span>}
      {status && <StatusBadge {...jobStatusView(status)} />}
    </h2>
  );
}

/** Keyed by the job: another job starts from its own state. */
function JobPane({ id, canCancel, onChanged }: { id: number; canCancel: boolean; onChanged: () => void }) {
  const job = useJob(id, onChanged);
  return (
    <>
      <JobHead id={id} status={job.j?.status} />
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        <JobView job={job} canCancel={canCancel} />
      </div>
    </>
  );
}
