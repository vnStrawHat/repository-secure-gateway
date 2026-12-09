import { useState } from "react";
import { cancelJob, getJob } from "@/api/endpoints";
import { Facts, figure } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { stamp } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { cancellable, duration } from "./model";

/** One job with its log, and its Cancel. `onChanged` runs after a cancel request. */
export function useJob(id: number, onChanged?: () => void) {
  const job = useFetch(() => getJob(id), [id]);
  const [note, setNote] = useState("");

  async function cancel() {
    setNote("");
    try {
      await cancelJob(id);
      setNote("Cancel requested. A running job stops within a few seconds.");
    } catch (e) {
      setNote((e as Error).message);
    }
    job.reload();
    onChanged?.();
  }
  return { j: job.data, error: job.error, note, cancel };
}

/** The body of a job, in the job dialog and beside the job history: Cancel, times, error, log. */
export function JobView({ job, canCancel }: { job: ReturnType<typeof useJob>; canCancel: boolean }) {
  const { j, error, note, cancel } = job;
  const mono = (s: string) => <span className={figure}>{s}</span>;
  return (
    <>
      {(note || error || (j && canCancel && cancellable(j))) && (
        <div className="flex flex-col gap-3 border-b p-4">
          {j && canCancel && cancellable(j) && (
            <div>
              <Button variant="outline" size="sm" onClick={cancel}>
                Cancel job
              </Button>
            </div>
          )}
          {note && (
            <Alert>
              <AlertDescription>{note}</AlertDescription>
            </Alert>
          )}
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error.message}</AlertDescription>
            </Alert>
          )}
        </div>
      )}
      {j && (
        <>
          <div className="border-b">
            <Facts
              rows={[
                ["Task", mono(j.task ?? "—")],
                ["Type", mono(j.type)],
                ["Queued", mono(stamp(j.run_at))],
                ["Started", mono(stamp(j.started_at))],
                ["Finished", mono(stamp(j.finished_at))],
                ["Duration", mono(j.status === "running" ? "running" : duration(j.started_at, j.finished_at))],
              ]}
            />
          </div>
          <div className="flex min-w-0 flex-col gap-3 p-4">
            {j.error && (
              <Alert variant="destructive">
                <AlertDescription className="font-mono text-xs break-words whitespace-pre-wrap">{j.error}</AlertDescription>
              </Alert>
            )}
            <h3 className="text-sm font-medium">Log</h3>
            {j.log ? (
              <pre className="overflow-x-auto rounded-lg border bg-background p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap">{j.log}</pre>
            ) : (
              <p className="text-sm text-muted-foreground">No log</p>
            )}
          </div>
        </>
      )}
    </>
  );
}
