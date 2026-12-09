import { KeyRound, LogOut, UserRoundKey } from "lucide-react";
import { useState } from "react";
import { useNavigate } from "react-router";
import { useMe, useSession } from "@/auth/session";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { SidebarMenuButton, useSidebar } from "@/components/ui/sidebar";
import { ChangePasswordDialog } from "@/features/account/ChangePasswordDialog";

/** The user's row at the foot of the sidebar; its menu opens beside the sidebar. */
export function UserMenu() {
  const me = useMe();
  const { signOut } = useSession();
  const { isMobile } = useSidebar();
  const navigate = useNavigate();
  const [pwOpen, setPwOpen] = useState(false);

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={<SidebarMenuButton className="data-popup-open:bg-sidebar-accent group-data-[collapsible=icon]:size-7! group-data-[collapsible=icon]:p-0.5!" />}
        >
          <Avatar size="sm">
            <AvatarFallback>{me.username.slice(0, 2).toUpperCase()}</AvatarFallback>
          </Avatar>
          <span className="truncate font-medium">{me.username}</span>
        </DropdownMenuTrigger>
        <DropdownMenuContent side={isMobile ? "top" : "right"} align="end" sideOffset={12} className="w-56">
          <DropdownMenuGroup>
            <DropdownMenuLabel>Signed in as {me.username}</DropdownMenuLabel>
            <DropdownMenuItem onClick={() => navigate("/tokens")}>
              <UserRoundKey />
              My tokens
            </DropdownMenuItem>
            {/* Users of a sign-in provider have no password here. */}
            {me.source === "local" && (
              <DropdownMenuItem onClick={() => setPwOpen(true)}>
                <KeyRound />
                Change password
              </DropdownMenuItem>
            )}
          </DropdownMenuGroup>
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onClick={() => signOut().then(() => navigate("/sign-in"))}>
            <LogOut />
            Sign out
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <ChangePasswordDialog open={pwOpen} onOpenChange={setPwOpen} />
    </>
  );
}
