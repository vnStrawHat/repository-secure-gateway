import { createContext, useContext, useEffect, type ReactNode } from "react";

/** A breadcrumb item after the home crumb; the last one is the page in view. */
export type Crumb = { label: string; to?: string };

/** Set by the shell: a page hands its crumbs to the header's breadcrumb. */
export const CrumbsContext = createContext<(crumbs: Crumb[] | null) => void>(() => {});

/**
 * The title of a page: padded, above content that runs edge to edge. The
 * description is one line of facts. `crumbs` replaces the breadcrumb the shell
 * derives from the navigation (a detail page names its parent and itself).
 */
export function PageHeader({
  title,
  description,
  crumbs,
  actions,
}: {
  title: ReactNode;
  description?: ReactNode;
  crumbs?: Crumb[];
  actions?: ReactNode;
}) {
  const setCrumbs = useContext(CrumbsContext);
  const key = JSON.stringify(crumbs ?? null);
  useEffect(() => {
    setCrumbs(JSON.parse(key));
    return () => setCrumbs(null);
  }, [key, setCrumbs]);

  return (
    <header className="flex flex-wrap items-end justify-between gap-3 p-4">
      <div className="flex min-w-0 flex-1 basis-80 flex-col gap-1">
        <h1 className="text-2xl font-medium">{title}</h1>
        {description && <div className="text-sm text-muted-foreground">{description}</div>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </header>
  );
}
