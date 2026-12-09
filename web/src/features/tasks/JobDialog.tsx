import { StatusBadge } from "@/components/StatusBadge";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { JobView, useJob } from "./JobView";
import { jobStatusView } from "./model";

/** One job in a dialog (a repository's rebuild job); the job history shows the same view beside its list. Mounted only while open. */
export function JobDialog({ id, canCancel, onClose }: { id: number; canCancel: boolean; onClose: () => void }) {
  const job = useJob(id);
  const j = job.j;
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] gap-0 overflow-y-auto p-0 sm:max-w-3xl">
        <DialogHeader className="border-b p-4">
          <DialogTitle className="flex items-center gap-2.5">
            Job #{id}
            {j && <StatusBadge {...jobStatusView(j.status)} />}
          </DialogTitle>
          <DialogDescription>{j ? (j.task ?? j.type) : "Loading…"}</DialogDescription>
        </DialogHeader>
        <JobView job={job} canCancel={canCancel} />
      </DialogContent>
    </Dialog>
  );
}
