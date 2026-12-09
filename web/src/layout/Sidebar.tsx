import {
  Biohazard,
  BookOpen,
  Boxes,
  CalendarClock,
  ChartColumn,
  ChevronRight,
  DatabaseZap,
  Eraser,
  FolderTree,
  HardDrive,
  LayoutDashboard,
  ListChecks,
  Package,
  ScrollText,
  Search,
  Settings,
  Shield,
  ShieldCheck,
  SlidersHorizontal,
  UserCog,
  type LucideIcon,
} from "lucide-react";
import { Fragment, useEffect } from "react";
import { Link, useLocation } from "react-router";
import { useSession } from "@/auth/session";
import { Logo, LogoFull } from "@/components/Logo";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Kbd } from "@/components/ui/kbd";
import {
  Sidebar as SidebarRoot,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  SidebarSeparator,
  SidebarTrigger,
  useSidebar,
} from "@/components/ui/sidebar";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { UserMenu } from "./UserMenu";

/** perm: the system permissions of which one is needed to see the item. */
export type NavItem = { to: string; label: string; icon: LucideIcon; perm?: string[] };
type Section = { label: string; icon: LucideIcon; items: NavItem[] };

// On its own at the top, then the sections (spec 055 "Navigation").
const overview: NavItem = { to: "/overview", label: "Overview", icon: LayoutDashboard, perm: ["policy:read"] };

const allSections: Section[] = [
  {
    label: "Artifacts",
    icon: Package,
    items: [
      { to: "/search", label: "Search", icon: Search },
      { to: "/browse", label: "Browse", icon: FolderTree },
      { to: "/repositories", label: "Repositories", icon: Boxes },
    ],
  },
  {
    label: "Security",
    icon: Shield,
    items: [
      { to: "/intel", label: "Intel sources", perm: ["intel:read"], icon: DatabaseZap },
      { to: "/policy/rules", label: "Policy rules", perm: ["policy:read"], icon: ListChecks },
      { to: "/policy/exceptions", label: "Exceptions", perm: ["policy:read"], icon: ShieldCheck },
      { to: "/risk", label: "Risk overview", perm: ["policy:read"], icon: ChartColumn },
      { to: "/malware", label: "Malware exposure", perm: ["policy:read"], icon: Biohazard },
    ],
  },
  {
    label: "Administration",
    icon: SlidersHorizontal,
    items: [
      { to: "/access", label: "Access", perm: ["users:read", "roles:read"], icon: UserCog },
      { to: "/settings", label: "Settings", perm: ["settings:read", "users:read"], icon: Settings },
      { to: "/tasks", label: "Tasks", perm: ["tasks:read"], icon: CalendarClock },
      { to: "/audit", label: "Audit log", perm: ["audit:read"], icon: ScrollText },
      { to: "/blob-stores", label: "Blob stores", perm: ["blobstores:read"], icon: HardDrive },
      { to: "/cleanup", label: "Cleanup policies", perm: ["repositories:read"], icon: Eraser },
      { to: "/api-reference", label: "API reference", icon: BookOpen },
    ],
  },
];

const under = (path: string, to: string) => path === to || path.startsWith(to + "/");
const isActive = (path: string, it: NavItem) => under(path, it.to);

/** The navigation a user may see: the page on its own (if any), then the sections that have items. */
export function useNav() {
  const { can } = useSession();
  const allowed = (it: NavItem) => !it.perm || it.perm.some(can);
  return {
    home: allowed(overview) ? overview : undefined,
    sections: allSections.map((s) => ({ ...s, items: s.items.filter(allowed) })).filter((s) => s.items.length > 0),
  };
}

/** The navigation item a path belongs to, for the breadcrumb. */
export function navItemAt(path: string): NavItem | undefined {
  return [overview, ...allSections.flatMap((s) => s.items)].find((it) => isActive(path, it));
}

// Collapsed to its rail: 28px buttons, centred in a 48px rail.
const rail = {
  pad: "group-data-[collapsible=icon]:items-center group-data-[collapsible=icon]:px-1.5 group-data-[collapsible=icon]:py-1",
  button: "group-data-[collapsible=icon]:size-7! group-data-[collapsible=icon]:p-1.5!",
};
// A row of the open sidebar: quiet until hovered; the active page in the primary colour.
const row = "gap-2 px-2 text-muted-foreground hover:bg-muted hover:text-foreground data-active:bg-(--primary-ink,var(--primary))/10 data-active:text-(--primary-ink,var(--primary))";

export function Sidebar() {
  const { pathname } = useLocation();
  const { home, sections } = useNav();
  // On a phone the sidebar is a sheet over the page: picking a page closes it.
  const { setOpenMobile } = useSidebar();
  useEffect(() => setOpenMobile(false), [pathname, setOpenMobile]);

  return (
    <SidebarRoot collapsible="icon">
      {/* 47px and its separator, open or on the rail: the separator is the page header's 48th pixel */}
      <SidebarHeader className={cn(rail.pad, "h-[47px] justify-center py-0 group-data-[collapsible=icon]:py-0")}>
        <Link to="/" aria-label="Repository Secure Gateway" data-slot="sidebar-brand" className="flex h-8 w-full min-w-0 items-center text-foreground group-data-[collapsible=icon]:w-auto">
          <LogoFull className="group-data-[collapsible=icon]:hidden" />
          <Logo className="hidden group-data-[collapsible=icon]:block" />
        </Link>
      </SidebarHeader>
      <SidebarSeparator className="mx-0" />

      <SidebarContent>
        {/* Open: sections that fold away, their pages on a line from the section icon */}
        <SidebarGroup className="group-data-[collapsible=icon]:hidden">
          <nav aria-label="Main">
            <SidebarMenu className="gap-0.5">
              {home && (
                <SidebarMenuItem>
                  <SidebarMenuButton isActive={isActive(pathname, home)} render={<Link to={home.to} />} className={cn(row, "h-8 rounded-lg font-medium")}>
                    <home.icon />
                    <span>{home.label}</span>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              )}
              {sections.map((section) => (
                <Collapsible key={section.label} defaultOpen render={<SidebarMenuItem />}>
                  <CollapsibleTrigger render={<SidebarMenuButton className={cn(row, "h-8 rounded-lg font-medium data-panel-open:text-foreground")} />}>
                    <section.icon />
                    <span>{section.label}</span>
                    <ChevronRight className="ml-auto size-3.5! transition-transform duration-200 group-data-panel-open/menu-button:rotate-90" />
                  </CollapsibleTrigger>
                  <CollapsibleContent className="h-(--collapsible-panel-height) overflow-hidden transition-[height] duration-200 ease-out data-ending-style:h-0 data-starting-style:h-0">
                    <SidebarMenuSub className="mx-0 ml-[14.5px] gap-0 border-border py-0 pr-0 pb-0.5 pl-2">
                      {section.items.map((item) => (
                        <SidebarMenuSubItem key={item.to}>
                          <SidebarMenuSubButton
                            isActive={isActive(pathname, item)}
                            render={<Link to={item.to} />}
                            className={cn(row, "h-7 data-active:font-medium [&>svg]:size-3.5 [&>svg]:text-current")}
                          >
                            <item.icon />
                            <span className="flex-1">{item.label}</span>
                          </SidebarMenuSubButton>
                        </SidebarMenuSubItem>
                      ))}
                    </SidebarMenuSub>
                  </CollapsibleContent>
                </Collapsible>
              ))}
            </SidebarMenu>
          </nav>
        </SidebarGroup>

        {/* On the rail: every page as an icon, the sections set apart by separators */}
        {[...(home ? [{ label: home.label, items: [home] }] : []), ...sections].map((section, i) => (
          <Fragment key={section.label}>
            {i > 0 && <SidebarSeparator className="hidden group-data-[collapsible=icon]:block" />}
            <SidebarGroup className="hidden px-1.5 py-1.5 group-data-[collapsible=icon]:flex">
              <SidebarMenu className="items-center gap-0.5">
                {section.items.map((item) => (
                  <SidebarMenuItem key={item.to}>
                    <SidebarMenuButton tooltip={item.label} isActive={isActive(pathname, item)} className={rail.button} render={<Link to={item.to} />}>
                      <item.icon />
                      <span>{item.label}</span>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                ))}
              </SidebarMenu>
            </SidebarGroup>
          </Fragment>
        ))}
      </SidebarContent>

      <SidebarFooter className={rail.pad}>
        <UserMenu />
      </SidebarFooter>
      {/* 40px under its separator: the separator meets the upper rule of a list's foot at the window's bottom (spec 066) */}
      <SidebarSeparator className="mx-0" />
      <SidebarFooter className={cn("items-end", rail.pad, "h-10 justify-center py-0 group-data-[collapsible=icon]:py-0")}>
        <Tooltip>
          <TooltipTrigger render={<SidebarTrigger className="text-muted-foreground" />} />
          <TooltipContent side="right">
            Toggle sidebar <Kbd>Ctrl B</Kbd>
          </TooltipContent>
        </Tooltip>
      </SidebarFooter>
    </SidebarRoot>
  );
}
