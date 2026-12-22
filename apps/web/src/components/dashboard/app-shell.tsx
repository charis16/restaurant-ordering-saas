"use client";

import { useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import {
  BookOpen,
  ClipboardList,
  LayoutDashboard,
  LoaderCircle,
  LogOut,
  QrCode,
  Settings,
  ShieldCheck,
  Store,
  Users,
  UtensilsCrossed,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { Button } from "@/components/ui/button";
import { ROLE_LABELS } from "@/lib/api/types";
import { cn } from "@/lib/utils";

/**
 * Merchant app shell. Sections are listed in the order defined by UI-UX.md §3;
 * everything beyond Overview ships in a later phase and is rendered inert so
 * it is never mistaken for a working destination.
 */
const NAV_ITEMS: {
  href: string;
  label: string;
  icon: LucideIcon;
  available: boolean;
}[] = [
  {
    href: "/dashboard",
    label: "Overview",
    icon: LayoutDashboard,
    available: true,
  },
  {
    href: "/dashboard/orders",
    label: "Orders",
    icon: ClipboardList,
    available: false,
  },
  { href: "/dashboard/menu", label: "Menu", icon: BookOpen, available: false },
  {
    href: "/dashboard/tables",
    label: "Tables & QR",
    icon: QrCode,
    available: false,
  },
  {
    href: "/dashboard/outlets",
    label: "Outlets",
    icon: Store,
    available: false,
  },
  {
    href: "/dashboard/staff",
    label: "Staff & access",
    icon: Users,
    available: false,
  },
  {
    href: "/dashboard/settings",
    label: "Settings",
    icon: Settings,
    available: false,
  },
];

export function AppShell({ children }: { children: React.ReactNode }) {
  const {
    user,
    membership,
    memberships,
    activeTenantId,
    setActiveTenantId,
    logout,
  } = useSession();
  const pathname = usePathname();
  const router = useRouter();
  const [signingOut, setSigningOut] = useState(false);

  async function handleLogout() {
    setSigningOut(true);
    await logout();
    router.replace("/login");
  }

  return (
    <div className="flex min-h-svh flex-1 flex-col bg-muted/40 md:flex-row">
      <aside className="hidden w-60 shrink-0 flex-col border-r bg-background md:flex">
        <div className="flex h-14 items-center gap-2 border-b px-4">
          <span className="flex size-7 items-center justify-center rounded-md bg-primary text-primary-foreground">
            <UtensilsCrossed className="size-3.5" aria-hidden />
          </span>
          <span className="text-sm font-medium">Restaurant Ordering</span>
        </div>

        <NavList pathname={pathname} className="flex-col gap-0.5 p-3" />

        <div className="mt-auto flex flex-col gap-1 border-t p-3">
          <span className="px-2 text-xs font-medium tracking-wide text-muted-foreground uppercase">
            Tenant aktif
          </span>
          {membership ? (
            <>
              <span className="truncate px-2 text-sm font-medium">
                {membership.tenantName}
              </span>
              <span className="flex items-center gap-1.5 px-2 text-xs text-muted-foreground">
                <ShieldCheck className="size-3.5" aria-hidden />
                {ROLE_LABELS[membership.role]}
              </span>
            </>
          ) : (
            <span className="px-2 text-sm text-muted-foreground">
              Tidak ada tenant
            </span>
          )}
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-10 flex h-14 items-center gap-3 border-b bg-background px-4">
          <span className="flex items-center gap-2 md:hidden">
            <span className="flex size-7 items-center justify-center rounded-md bg-primary text-primary-foreground">
              <UtensilsCrossed className="size-3.5" aria-hidden />
            </span>
          </span>

          {memberships.length > 1 ? (
            <select
              aria-label="Pilih tenant aktif"
              value={activeTenantId ?? ""}
              onChange={(event) => setActiveTenantId(event.target.value)}
              className="h-8 max-w-48 rounded-lg border border-input bg-background px-2 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50"
            >
              {memberships.map((item) => (
                <option key={item.tenantId} value={item.tenantId}>
                  {item.tenantName}
                </option>
              ))}
            </select>
          ) : membership ? (
            <span className="truncate text-sm font-medium md:hidden">
              {membership.tenantName}
            </span>
          ) : null}

          <div className="ml-auto flex items-center gap-3">
            <span className="hidden min-w-0 flex-col items-end sm:flex">
              <span className="truncate text-sm font-medium">{user?.name}</span>
              <span className="truncate text-xs text-muted-foreground">
                {user?.email}
              </span>
            </span>
            <Button
              variant="outline"
              size="sm"
              onClick={handleLogout}
              disabled={signingOut}
            >
              {signingOut ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : (
                <LogOut aria-hidden />
              )}
              Keluar
            </Button>
          </div>
        </header>

        <NavList
          pathname={pathname}
          className="flex-row gap-1 overflow-x-auto border-b bg-background p-2 md:hidden"
        />

        <main className="flex min-w-0 flex-1 flex-col gap-6 px-4 py-6 md:px-8">
          {children}
        </main>
      </div>
    </div>
  );
}

function NavList({
  pathname,
  className,
}: {
  pathname: string;
  className: string;
}) {
  return (
    <nav className={cn("flex", className)} aria-label="Navigasi dashboard">
      {NAV_ITEMS.map((item) =>
        item.available ? (
          <Link
            key={item.href}
            href={item.href}
            aria-current={pathname === item.href ? "page" : undefined}
            className="flex shrink-0 items-center gap-2 rounded-lg px-2 py-1.5 text-sm font-medium text-muted-foreground transition-colors outline-none hover:bg-muted hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-muted aria-[current=page]:text-foreground"
          >
            <item.icon className="size-4" aria-hidden />
            {item.label}
          </Link>
        ) : (
          <span
            key={item.href}
            aria-disabled="true"
            className="flex shrink-0 items-center gap-2 rounded-lg px-2 py-1.5 text-sm text-muted-foreground/60"
          >
            <item.icon className="size-4" aria-hidden />
            {item.label}
            <span className="rounded-full border px-1.5 py-0.5 text-[10px] tracking-wide uppercase">
              Soon
            </span>
          </span>
        ),
      )}
    </nav>
  );
}
