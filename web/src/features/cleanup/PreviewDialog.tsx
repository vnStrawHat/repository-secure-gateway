import { Link } from "react-router";
import { previewCleanup } from "@/api/endpoints";
import type { CleanupPolicy } from "@/api/types";
import { figure, rowLink } from "@/components/panel";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Table, TableBody, TableCell, TableFrame, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { bytes } from "@/lib/bytes";
import { day } from "@/lib/dates";
import { useFetch } from "@/lib/useFetch";
import { cn } from "@/lib/utils";
import { componentLink, packageName } from "@/features/components/model";
import { criteriaText } from "./model";

/** Dry run: what the policy would remove from one repository now. Mounted only while open. */
export function PreviewDialog({
  policy,
  repository: repo,
  onClose,
}: {
  policy: CleanupPolicy;
  repository: string;
  onClose: () => void;
}) {
  const preview = useFetch(() => previewCleanup(policy.name, repo), [policy.name, repo]);
  const p = preview.data;
  const sample = p?.sample ?? [];

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>Preview {policy.name}</DialogTitle>
          <DialogDescription>
            What the next cleanup run would remove now: {criteriaText(policy)}. Nothing is deleted here.
          </DialogDescription>
        </DialogHeader>
        {preview.error && (
          <Alert variant="destructive">
            <AlertDescription>{preview.error.message}</AlertDescription>
          </Alert>
        )}
        {!p && !preview.error && <p className="text-sm text-muted-foreground">Loading…</p>}
        {p && (
          <>
            <p className="text-sm">
              <span className="font-mono">{repo}</span>: <span className="font-medium tabular-nums">{p.components.toLocaleString("en-US")}</span>{" "}
              {p.components === 1 ? "component" : "components"}, {bytes(p.bytes)}.
              {p.components > sample.length && ` The first ${sample.length} by name:`}
            </p>
            {sample.length > 0 && (
              <TableFrame>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Component</TableHead>
                      <TableHead>Version</TableHead>
                      <TableHead>Stored</TableHead>
                      <TableHead>Last downloaded</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {sample.map((c) => (
                      <TableRow key={`${c.namespace}/${c.name}/${c.version}`}>
                        <TableCell>
                          <Link to={componentLink(repo, c.namespace, c.name, c.version)} className={cn(figure, rowLink)}>
                            {packageName(policy.format, c.namespace, c.name)}
                          </Link>
                        </TableCell>
                        <TableCell className={figure}>{c.version}</TableCell>
                        <TableCell className={cn(figure, "text-muted-foreground")}>{day(c.created_at)}</TableCell>
                        <TableCell className={cn(figure, "text-muted-foreground")}>{day(c.last_downloaded, "never")}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TableFrame>
            )}
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
