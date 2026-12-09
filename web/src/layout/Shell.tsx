import { House, Moon, Sun } from "lucide-react";
import { Fragment, Suspense, useState, type CSSProperties } from "react";
import { Link, Outlet, useLocation } from "react-router";
import { CrumbsContext, type Crumb } from "@/components/PageHeader";
import { Breadcrumb, BreadcrumbItem, BreadcrumbLink, BreadcrumbList, BreadcrumbPage, BreadcrumbSeparator } from "@/components/ui/breadcrumb";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import { SidebarInset, SidebarProvider, SidebarTrigger } from "@/components/ui/sidebar";
import { getTheme, setTheme } from "@/lib/theme";
import { navItemAt, Sidebar } from "./Sidebar";
import { TopSearch } from "./TopSearch";

/**
 * The frame (spec 055): a 224px sidebar that collapses to a 48px rail, a 48px
 * header with the breadcrumb, and the page, which runs edge to edge.
 */
export function Shell() {
  const { pathname } = useLocation();
  // A detail page sets its own crumbs (PageHeader); otherwise the navigation names the page.
  const [pageCrumbs, setPageCrumbs] = useState<Crumb[] | null>(null);
  const item = navItemAt(pathname);
  const crumbs = pageCrumbs ?? (item ? [{ label: item.label }] : []);

  return (
    <SidebarProvider
      defaultOpen={!document.cookie.includes("sidebar_state=false")}
      style={{ "--sidebar-width": "14rem", "--sidebar-width-icon": "3rem" } as CSSProperties}
    >
      <Sidebar />
      <SidebarInset className="min-w-0">
        {/* As tall as the sidebar's header, so the two lines meet */}
        <header className="sticky top-0 z-20 flex h-12 shrink-0 items-center gap-2 border-b bg-background/95 px-4 backdrop-blur">
          <SidebarTrigger className="-ml-1 md:hidden" />
          <Separator orientation="vertical" className="mr-1 h-4! self-center! md:hidden" />
          <Breadcrumb className="min-w-0">
            <BreadcrumbList className="flex-nowrap">
              <BreadcrumbItem>
                <BreadcrumbLink render={<Link to="/" />} className="flex items-center gap-2">
                  <House className="size-4" />
                  <span className="max-sm:sr-only">Secure Gateway</span>
                </BreadcrumbLink>
              </BreadcrumbItem>
              {crumbs.map((c, i) => (
                <Fragment key={i}>
                  <BreadcrumbSeparator> / </BreadcrumbSeparator>
                  <BreadcrumbItem className="min-w-0">
                    {c.to ? <BreadcrumbLink render={<Link to={c.to} />}>{c.label}</BreadcrumbLink> : <BreadcrumbPage className="truncate">{c.label}</BreadcrumbPage>}
                  </BreadcrumbItem>
                </Fragment>
              ))}
            </BreadcrumbList>
          </Breadcrumb>
          <div className="ml-auto flex items-center gap-2">
            <TopSearch />
            <ThemeSwitch />
          </div>
        </header>
        {/* A page is a title, then a panel or a list; an alert placed directly in it gets the page's padding */}
        <div className="flex min-w-0 flex-1 flex-col [&>[data-slot=alert]]:mx-4 [&>[data-slot=alert]]:mb-4 [&>[data-slot=alert]]:w-auto [&>[data-slot=alert]:first-child]:mt-4">
          <CrumbsContext.Provider value={setPageCrumbs}>
            {/* Pages load lazily (App.tsx); the frame stays while one loads. */}
            <Suspense fallback={null}>
              <Outlet />
            </Suspense>
          </CrumbsContext.Provider>
        </div>
      </SidebarInset>
    </SidebarProvider>
  );
}

function ThemeSwitch() {
  const [theme, set] = useState(getTheme);
  const other = theme === "dark" ? "light" : "dark";
  return (
    <Button
      variant="ghost"
      size="icon-sm"
      aria-label={`Switch to ${other} theme`}
      onClick={() => {
        setTheme(other);
        set(other);
      }}
    >
      {other === "light" ? <Sun /> : <Moon />}
    </Button>
  );
}
