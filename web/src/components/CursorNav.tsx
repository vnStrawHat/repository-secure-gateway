import { Button } from "@/components/ui/button";

/** Newer/Older buttons for id-cursor lists (useCursor), for a ListFrame's pager. `full`: the page held a whole limit, so older rows may exist. */
export function CursorNav({
  newest,
  full,
  onNewer,
  onOlder,
}: {
  newest: boolean;
  full: boolean;
  onNewer: () => void;
  onOlder: () => void;
}) {
  return (
    <nav aria-label="Pages" className="flex items-center gap-2">
      <Button variant="outline" size="sm" disabled={newest} onClick={onNewer}>
        Newer
      </Button>
      <Button variant="outline" size="sm" disabled={!full} onClick={onOlder}>
        Older
      </Button>
    </nav>
  );
}
