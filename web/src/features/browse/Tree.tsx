import { ChevronRight } from "lucide-react";
import { useEffect, useState } from "react";
import { getTree } from "@/api/endpoints";
import type { TreeNode } from "@/api/types";
import { bytes } from "@/lib/bytes";
import { textLink } from "@/components/panel";
import { StatusBadge } from "@/components/StatusBadge";
import { ScrollArea } from "@/components/ui/scroll-area";
import { decisionView } from "@/features/components/model";
import { reveal } from "@/lib/reveal";
import { cn } from "@/lib/utils";
import { childQuery, contains, nodeKey, nodeSel, sameSel, type Sel } from "./model";

type Props = {
  repo: string;
  filter: string;
  sel: Sel;
  onPick: (s: Sel) => void;
  /** A plain list of one level (a version's files in the detail column): no room kept for a chevron. */
  flat?: boolean;
};

const line = "flex h-7 items-center text-xs";

/** The repository as a lazy tree: namespaces and bare names → names → versions → files. */
export function Tree(props: Props) {
  return (
    // Scrolls by itself, with the kit's scrollbar: in its cell from lg, where the page is as tall as the window;
    // in a box of its own above the details below that (the height is the viewport's: a percentage has nothing to hold on to there).
    // The content is no wider than the box, so a long name is cut short instead of scrolling sideways.
    <ScrollArea className="lg:min-h-0 lg:flex-1 [&_[data-slot=scroll-area-content]]:min-w-0! [&>[data-slot=scroll-area-viewport]]:max-h-[calc(100vh-12rem)] lg:[&>[data-slot=scroll-area-viewport]]:max-h-none">
      <div className="py-1">
        <Children {...props} parent={null} depth={0} />
      </div>
    </ScrollArea>
  );
}

/** The children of `parent` (null = root), 100 per request with "Show more". */
export function Children({ parent, depth, ...props }: Props & { parent: TreeNode | null; depth: number }) {
  const [nodes, setNodes] = useState<TreeNode[]>([]);
  const [total, setTotal] = useState<number>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function load(offset: number) {
    setBusy(true);
    setError("");
    try {
      const page = await getTree(props.repo, { ...childQuery(parent, props.filter), offset: String(offset) });
      setNodes((n) => [...(offset ? n : []), ...(page.nodes ?? [])]);
      setTotal(page.total);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  // Mounted once per expansion (and per filter, keyed by the page): load the first page.
  useEffect(() => {
    load(0);
  }, []);

  // Lines without a chevron start where the labels of this level do.
  const pad = { paddingLeft: `${props.flat ? 16 : depth * 16 + 32}px` };
  const left = (total ?? 0) - nodes.length;
  return (
    <ul>
      {nodes.map((n) => (
        <Item key={nodeKey(n)} node={n} depth={depth} {...props} />
      ))}
      {error && (
        <li style={pad} className={cn(line, "h-auto min-h-7 pr-4 text-destructive")}>
          {error}
        </li>
      )}
      {total === 0 && (
        <li style={pad} className={cn(line, "pr-4 text-muted-foreground")}>
          {depth === 0 && props.filter ? `No name matches "${props.filter}".` : "Nothing stored."}
        </li>
      )}
      {total === undefined && !error && (
        <li style={pad} className={cn(line, "text-muted-foreground")}>
          Loading…
        </li>
      )}
      {left > 0 && (
        <li style={pad} className={line}>
          <button
            type="button"
            disabled={busy}
            onClick={() => load(nodes.length)}
            className={cn(textLink, "disabled:opacity-50")}
          >
            Show more ({left.toLocaleString("en-US")} left)
          </button>
        </li>
      )}
    </ul>
  );
}

function Item({ node, depth, ...props }: Props & { node: TreeNode; depth: number }) {
  // Opens when the selection lies below it: on load, and at each new selection, which the detail column may make
  // while this branch is closed (spec 068). Closing it by hand holds until the selection changes.
  const inside = contains(node, props.sel);
  const [open, setOpen] = useState(inside);
  const { namespace, name, version, path } = props.sel;
  useEffect(() => {
    if (inside) setOpen(true);
  }, [inside, namespace, name, version, path]);
  const selected = sameSel(nodeSel(node), props.sel);
  const expandable = node.level !== "file" && node.count > 0;
  return (
    <li>
      <div
        ref={selected ? reveal : undefined}
        style={{ paddingLeft: `${props.flat ? 16 : depth * 16 + 8}px` }}
        className={cn("flex h-7 items-center gap-1 pr-4", selected ? "bg-(--primary-ink,var(--primary))/10 text-(--primary-ink,var(--primary))" : "hover:bg-muted/50")}
      >
        {expandable ? (
          <button
            type="button"
            aria-expanded={open}
            aria-label={`${open ? "Collapse" : "Expand"} ${node.label}`}
            onClick={() => setOpen(!open)}
            className="inline-flex size-5 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:text-foreground"
          >
            <ChevronRight aria-hidden="true" className={cn("size-4 transition-transform", open && "rotate-90")} />
          </button>
        ) : (
          !props.flat && <span className="size-5 shrink-0" />
        )}
        <button
          type="button"
          aria-current={selected || undefined}
          onClick={() => props.onPick(nodeSel(node))}
          onDoubleClick={() => expandable && setOpen(!open)}
          className={cn("min-w-0 flex-1 truncate text-left font-mono text-xs", selected && "font-medium")}
          title={node.path || node.label}
        >
          {node.label}
        </button>
        {node.action && <StatusBadge {...decisionView(node.action)} />}
        <span className="min-w-5 shrink-0 text-right font-mono text-xs text-muted-foreground tabular-nums">
          {node.level === "file" ? bytes(node.size ?? 0) : node.count.toLocaleString("en-US")}
        </span>
      </div>
      {open && expandable && <Children {...props} parent={node} depth={depth + 1} />}
    </li>
  );
}
