"use client";

import { Fragment, useEffect, useState } from "react";
import { usePathname, useRouter } from "next/navigation";
import { MotionConfig, motion } from "motion/react";
import {
  Banknote,
  BarChart3,
  BookOpen,
  ClipboardList,
  LayoutDashboard,
  QrCode,
  Settings,
  Store,
  UtensilsCrossed,
  Users,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { staggerGroup } from "@/components/dashboard/motion";
import {
  ShellAccountMenu,
  ShellMark,
  ShellMobileNav,
  ShellNavItem,
  ShellSidebarBrand,
  ShellSignOutDialog,
} from "@/components/dashboard/shell-chrome";
import { Select } from "@/components/ui/select";
import { fetchOutlets } from "@/lib/api/merchant";
import { ROLE_LABELS } from "@/lib/api/types";
import { cn } from "@/lib/utils";

type NavItem = {
  href: string;
  label: string;
  icon: LucideIcon;
  available: boolean;
  mobileBar?: boolean;
  /** Lights the entry for the section's sub-pages too (`/settings/account`). */
  matchPrefix?: boolean;
};

/**
 * Merchant app shell — the iOS surface (`.ios-surface`) shared with the guest
 * ordering flow. The sections follow the approved Stitch redesign
 * (`screens/merchant-orders-redesign`, `screens/merchant-cashier`) exactly;
 * anything the redesign marks SOON renders inert so it is never mistaken for a
 * working destination.
 *
 * `mobileBar` marks the slots the redesign keeps in the floating bottom pill on
 * narrow screens.
 */
const NAV_ITEMS: NavItem[] = [
  {
    href: "/dashboard",
    label: "Overview",
    icon: LayoutDashboard,
    available: true,
    mobileBar: true,
  },
  {
    href: "/dashboard/orders",
    label: "Orders",
    icon: ClipboardList,
    available: true,
    mobileBar: true,
  },
  {
    // The till (screen 2, Cashier POS) rings up walk-in guests; the board in
    // Orders is where those orders are then confirmed and collected.
    href: "/dashboard/cashier",
    label: "Kasir",
    icon: Banknote,
    available: true,
    mobileBar: true,
  },
  {
    // The kitchen display is a shipped screen (ADR-046) whose tickets are the
    // confirmed orders from the board, so it stays beside them in the sidebar.
    href: "/dashboard/kitchen",
    label: "Dapur",
    icon: UtensilsCrossed,
    available: true,
    mobileBar: true,
  },
  {
    href: "/dashboard/reports",
    label: "Reports",
    icon: BarChart3,
    available: true,
  },
  {
    href: "/dashboard/menu",
    label: "Menu",
    icon: BookOpen,
    available: true,
    mobileBar: true,
  },
  {
    href: "/dashboard/tables",
    label: "Tables & QR",
    icon: QrCode,
    available: true,
    mobileBar: true,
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
    available: true,
  },
  {
    // Pengaturan opens the tenant's settings and holds the signed-in user's own
    // account screen (Pengaturan Akun) beneath it, so the entry stays lit for
    // the whole subtree.
    href: "/dashboard/settings",
    label: "Pengaturan",
    icon: Settings,
    available: true,
    matchPrefix: true,
  },
];

/** Bottom-bar slots, in sidebar order. */
const MOBILE_BAR_ITEMS = NAV_ITEMS.filter((item) => item.mobileBar);

/** Labels shortened so a five-slot bottom bar never truncates. */
const MOBILE_SHORT_LABELS: Record<string, string> = {
  "/dashboard/tables": "Tables",
};

/**
 * The Stitch redesign screens use a wider container with a tighter section
 * rhythm than the rest of the dashboard, which still follows the original
 * `max-w-6xl` / `gap-section` layout.
 */
const REDESIGN_ROUTES = new Set([
  "/dashboard",
  "/dashboard/orders",
  "/dashboard/cashier",
  "/dashboard/menu",
]);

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
  const [confirmingLogout, setConfirmingLogout] = useState(false);
  /** Desktop sidebar collapses to an icon rail (screen 2, Cashier POS). */
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  /**
   * The shell itself, as the account menu's portal host. Base UI would append
   * the popup to `<body>`, which sits outside `.ios-surface` and so loses the
   * iOS palette (`--card`, `--border`); the menu only opens on a click, long
   * after the first commit has set this.
   */
  const [shellHost, setShellHost] = useState<HTMLElement | null>(null);

  // The container is capped so a wide window keeps a readable column, but the
  // cap applies to the *sidebar's* width budget: collapsing the rail has to hand
  // its 176px to the content instead of turning it into margin.
  const shellWidth = cn(
    REDESIGN_ROUTES.has(pathname) ? "gap-gutter-lg" : "gap-section",
    sidebarCollapsed
      ? "max-w-none"
      : REDESIGN_ROUTES.has(pathname)
        ? "max-w-7xl"
        : "max-w-6xl",
  );
  const outletName = useActiveOutletName(activeTenantId);

  async function handleLogout() {
    setSigningOut(true);
    await logout();
    router.replace("/login");
  }

  return (
    /* One switch for the whole shell: a visitor who asks for reduced motion
       keeps every fade but loses the lifts and slides (see `motion.tsx`). */
    <MotionConfig reducedMotion="user">
      <div
        ref={setShellHost}
        className="ios-surface flex min-h-svh flex-1 bg-background text-foreground"
      >
        <aside
          className={cn(
            "hidden shrink-0 flex-col justify-between self-start border-r border-border/40 bg-sidebar transition-[width] duration-200 lg:sticky lg:top-0 lg:flex lg:min-h-svh",
            sidebarCollapsed ? "w-20" : "w-64",
          )}
        >
          <div className="flex flex-col gap-gutter-lg p-gutter-lg">
            <ShellSidebarBrand
              icon={UtensilsCrossed}
              label="Restaurant Ordering"
              collapsed={sidebarCollapsed}
              onToggle={() => setSidebarCollapsed((value) => !value)}
            />

            <NavList
              pathname={pathname}
              className="flex-col gap-gutter-xs"
              collapsed={sidebarCollapsed}
            />
          </div>

          {/* Active tenant footer (screen 1). Tenant identity lives down here so
            the brand row above can carry the platform name. */}
          {membership ? (
            <div className="border-t border-border/30 p-gutter-lg">
              <div
                className={cn(
                  "flex flex-col gap-gutter-xs px-gutter-sm",
                  sidebarCollapsed && "items-center px-0",
                )}
              >
                {!sidebarCollapsed ? (
                  <span className="text-label-sm tracking-wide text-muted-foreground uppercase">
                    Tenant Aktif
                  </span>
                ) : null}
                <div
                  className={cn(
                    "flex items-center gap-gutter-sm",
                    !sidebarCollapsed && "pt-gutter-xs",
                  )}
                >
                  <ShellMark
                    logoUrl={membership.tenantLogoUrl}
                    initials={tenantInitial(membership.tenantName)}
                    icon={UtensilsCrossed}
                    className="size-7 bg-foreground text-label-sm text-background"
                  />
                  {!sidebarCollapsed ? (
                    <span className="truncate text-title-md text-foreground">
                      {membership.tenantName}
                    </span>
                  ) : null}
                </div>
              </div>
            </div>
          ) : null}
        </aside>

        <div className="flex min-w-0 flex-1 flex-col">
          <header className="sticky top-0 z-30 border-b border-border/30 bg-background/85 px-page-margin py-gutter-md backdrop-blur-md lg:px-gutter-xl">
            <div
              className={cn(
                "mx-auto flex w-full items-center justify-between gap-gutter-md",
                shellWidth,
              )}
            >
              <div className="flex min-w-0 items-center gap-gutter-sm">
                <ShellMark icon={UtensilsCrossed} className="lg:hidden" />
                <span className="truncate text-headline-md text-foreground lg:hidden">
                  Restaurant Ordering
                </span>
                {/* The outlet leads and the section trails it: the bar answers
                  "which outlet is this" before "which screen is this". */}
                <p className="hidden min-w-0 items-center gap-gutter-sm lg:flex">
                  {outletName ? (
                    <>
                      <span className="truncate text-title-md text-foreground">
                        {outletName}
                      </span>
                      <span
                        className="shrink-0 text-body-sm text-muted-foreground"
                        aria-hidden
                      >
                        ·
                      </span>
                    </>
                  ) : null}
                  <span className="shrink-0 text-body-sm text-muted-foreground">
                    Dashboard Merchant
                  </span>
                </p>
              </div>

              <div className="flex shrink-0 items-center gap-gutter-md">
                {memberships.length > 1 ? (
                  <Select
                    aria-label="Pilih tenant aktif"
                    value={activeTenantId ?? ""}
                    onChange={(event) => setActiveTenantId(event.target.value)}
                    className="w-44"
                  >
                    {memberships.map((item) => (
                      <option key={item.tenantId} value={item.tenantId}>
                        {item.tenantName}
                      </option>
                    ))}
                  </Select>
                ) : null}

                <ShellAccountMenu
                  name={user?.name ?? ""}
                  email={user?.email}
                  avatarUrl={user?.avatarUrl}
                  subtitle={membership ? ROLE_LABELS[membership.role] : null}
                  host={shellHost}
                  onSettings={() => router.push("/dashboard/settings/account")}
                  onLogout={() => setConfirmingLogout(true)}
                />
              </div>
            </div>
          </header>

          <main className="flex min-w-0 flex-1 flex-col px-page-margin pt-gutter-xl pb-28 lg:px-gutter-xl lg:pb-gutter-xl">
            <div className={cn("mx-auto flex w-full flex-col", shellWidth)}>
              {children}
            </div>
          </main>
        </div>

        <ShellMobileNav
          ariaLabel="Navigasi mobile"
          items={MOBILE_BAR_ITEMS}
          columns={6}
          isActive={(href) => pathname === href}
          shortLabels={MOBILE_SHORT_LABELS}
        />

        <ShellSignOutDialog
          open={confirmingLogout}
          signingOut={signingOut}
          description={`Anda akan keluar dari sesi ${user?.name ?? ""}${
            user?.email ? ` (${user.email})` : ""
          }.`}
          onConfirm={() => void handleLogout()}
          onCancel={() => setConfirmingLogout(false)}
        />
      </div>
    </MotionConfig>
  );
}

function tenantInitial(name: string): string {
  return name.trim().charAt(0).toUpperCase() || "?";
}

/**
 * The top bar names the active outlet (screen 1), but the session only carries
 * tenant identity, so the outlet list is read once per active tenant. A failure
 * is not worth surfacing — the breadcrumb simply drops the suffix.
 */
function useActiveOutletName(tenantId: string | null): string | null {
  // The tenant is stored alongside the name so a switch reads as "not resolved
  // yet" without resetting state synchronously inside the effect.
  const [resolved, setResolved] = useState<{
    tenantId: string | null;
    name: string | null;
  } | null>(null);

  useEffect(() => {
    let active = true;
    fetchOutlets()
      .then((outlets) => {
        if (active) setResolved({ tenantId, name: outlets[0]?.name ?? null });
      })
      .catch(() => {
        if (active) setResolved({ tenantId, name: null });
      });
    return () => {
      active = false;
    };
  }, [tenantId]);

  return resolved?.tenantId === tenantId ? resolved.name : null;
}

function NavList({
  pathname,
  className,
  collapsed = false,
}: {
  pathname: string;
  className: string;
  /** Icon-only rail (screen 2): the label stays in the DOM for assistive tech
   * and an icon identifies itself with a hint on hover. */
  collapsed?: boolean;
}) {
  return (
    /* The rail arrives top-to-bottom: each entry takes its step of the stagger
       and the divider between the sections simply appears with them. */
    <motion.nav
      className={cn("flex", className)}
      aria-label="Navigasi dashboard"
      variants={staggerGroup(0.045, 0.1)}
      initial="hidden"
      animate="visible"
    >
      {NAV_ITEMS.map((item, index) => {
        const active =
          pathname === item.href ||
          (item.matchPrefix === true && pathname.startsWith(`${item.href}/`));

        const node = (
          <ShellNavItem
            key={item.href}
            href={item.href}
            label={item.label}
            icon={item.icon}
            active={active}
            collapsed={collapsed}
            disabled={!item.available}
            badge={item.available ? undefined : "SOON"}
          />
        );

        // The redesign rules off the shipped sections from the "SOON" group.
        const startsSoonGroup =
          index > 0 && !item.available && NAV_ITEMS[index - 1].available;

        return startsSoonGroup ? (
          <Fragment key={item.href}>
            <div
              className="my-gutter-xs border-t border-border/30"
              aria-hidden
            />
            {node}
          </Fragment>
        ) : (
          node
        );
      })}
    </motion.nav>
  );
}
