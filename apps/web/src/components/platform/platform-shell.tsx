"use client";

import { useState } from "react";
import { usePathname, useRouter } from "next/navigation";
import { MotionConfig, motion } from "motion/react";
import {
  Building2,
  ScrollText,
  Settings,
  ShieldCheck,
  UsersRound,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { usePlatformBranding } from "@/components/branding/platform-brand";
import { staggerGroup } from "@/components/dashboard/motion";
import {
  ShellAccountMenu,
  ShellMark,
  ShellMobileNav,
  ShellNavItem,
  ShellSidebarBrand,
  ShellSignOutDialog,
  accountInitials,
} from "@/components/dashboard/shell-chrome";
import { cn } from "@/lib/utils";

/**
 * Platform Admin shell (UI-UX.md §3) on the same iOS surface (`.ios-surface`) as
 * the merchant dashboard: a translucent top bar, a collapsible sticky sidebar,
 * and a floating bottom pill nav on mobile. It renders the shared shell chrome
 * so both dashboards stay visually identical while platform administration
 * never exposes merchant menu, cart, or order operations (SECURITY.md §3).
 */
const NAV_ITEMS: { href: string; label: string; icon: LucideIcon }[] = [
  { href: "/platform", label: "Overview", icon: ShieldCheck },
  { href: "/platform/tenants", label: "Tenant", icon: Building2 },
  {
    href: "/platform/merchant-accounts",
    label: "Akun Merchant",
    icon: UsersRound,
  },
  { href: "/platform/audit-logs", label: "Audit Log", icon: ScrollText },
  { href: "/platform/settings", label: "Settings", icon: Settings },
];

/** Shorter labels for the mobile nav pills. */
const MOBILE_SHORT_LABELS: Record<string, string> = {
  "/platform/merchant-accounts": "Merchant",
  "/platform/audit-logs": "Audit",
  "/platform/settings": "Setelan",
};

export function PlatformShell({ children }: { children: React.ReactNode }) {
  const { user, logout } = useSession();
  const branding = usePlatformBranding();
  const pathname = usePathname();
  const router = useRouter();
  const [signingOut, setSigningOut] = useState(false);
  const [confirmingLogout, setConfirmingLogout] = useState(false);
  /** Desktop sidebar collapses to an icon rail, matching the merchant shell. */
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  /**
   * The shell itself, as the account menu's portal host, so the popup inherits
   * the `.ios-surface` palette instead of being appended to `<body>`.
   */
  const [shellHost, setShellHost] = useState<HTMLElement | null>(null);

  // Collapsing the rail hands its width to the content instead of turning it
  // into margin.
  const shellWidth = cn(
    "gap-section",
    sidebarCollapsed ? "max-w-none" : "max-w-6xl",
  );

  async function handleLogout() {
    setSigningOut(true);
    await logout();
    router.replace("/login");
  }

  return (
    /* One switch for the whole shell, matching the merchant dashboard: a
       visitor who asks for reduced motion keeps every fade but loses the
       lifts and slides (see `components/dashboard/motion.tsx`). */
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
              logoUrl={branding.logoUrl}
              icon={ShieldCheck}
              label={branding.appName}
              collapsed={sidebarCollapsed}
              onToggle={() => setSidebarCollapsed((value) => !value)}
            />

            <NavList
              pathname={pathname}
              className="flex-col gap-gutter-xs"
              collapsed={sidebarCollapsed}
            />
          </div>

          <div className="border-t border-border/30 p-gutter-lg">
            <div
              className={cn(
                "flex flex-col gap-gutter-xs px-gutter-sm",
                sidebarCollapsed && "items-center px-0",
              )}
            >
              {!sidebarCollapsed ? (
                <span className="text-label-sm tracking-wide text-muted-foreground uppercase">
                  Masuk Sebagai
                </span>
              ) : null}
              <div
                className={cn(
                  "flex items-center gap-gutter-sm",
                  !sidebarCollapsed && "pt-gutter-xs",
                )}
              >
                <ShellMark
                  logoUrl={user?.avatarUrl}
                  initials={user ? accountInitials(user.name) : undefined}
                  icon={ShieldCheck}
                  className="size-7 bg-foreground text-label-sm text-background"
                />
                {!sidebarCollapsed ? (
                  <span className="truncate text-title-md text-foreground">
                    {user?.name}
                  </span>
                ) : null}
              </div>
            </div>
          </div>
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
                <ShellMark
                  logoUrl={branding.logoUrl}
                  icon={ShieldCheck}
                  className="lg:hidden"
                />
                <span className="truncate text-headline-md text-foreground lg:hidden">
                  {branding.appName}
                </span>
                <span className="hidden text-body-sm text-muted-foreground lg:inline">
                  Dashboard Platform
                </span>
              </div>

              <ShellAccountMenu
                name={user?.name ?? ""}
                email={user?.email}
                avatarUrl={user?.avatarUrl}
                subtitle="Platform Admin"
                host={shellHost}
                onSettings={() => router.push("/platform/settings")}
                onLogout={() => setConfirmingLogout(true)}
              />
            </div>
          </header>

          <main className="flex min-w-0 flex-1 flex-col px-page-margin pt-gutter-xl pb-28 lg:px-gutter-xl lg:pb-gutter-xl">
            <div className={cn("mx-auto flex w-full flex-col", shellWidth)}>
              {children}
            </div>
          </main>
        </div>

        <ShellMobileNav
          ariaLabel="Navigasi platform"
          items={NAV_ITEMS}
          columns={5}
          isActive={(href) => isActiveHref(pathname, href)}
          shortLabels={MOBILE_SHORT_LABELS}
        />

        <ShellSignOutDialog
          open={confirmingLogout}
          signingOut={signingOut}
          description={`Anda akan keluar dari sesi Platform Admin${
            user?.email ? ` (${user.email})` : ""
          }.`}
          onConfirm={() => void handleLogout()}
          onCancel={() => setConfirmingLogout(false)}
        />
      </div>
    </MotionConfig>
  );
}

function isActiveHref(pathname: string, href: string): boolean {
  return href === "/platform"
    ? pathname === "/platform"
    : pathname === href || pathname.startsWith(`${href}/`);
}

function NavList({
  pathname,
  className,
  collapsed = false,
}: {
  pathname: string;
  className: string;
  collapsed?: boolean;
}) {
  return (
    /* The rail arrives top-to-bottom, matching the merchant dashboard: each
       entry takes its step of the stagger the shell hands down. */
    <motion.nav
      className={cn("flex", className)}
      aria-label="Navigasi platform"
      variants={staggerGroup(0.045, 0.1)}
      initial="hidden"
      animate="visible"
    >
      {NAV_ITEMS.map((item) => (
        <ShellNavItem
          key={item.href}
          href={item.href}
          label={item.label}
          icon={item.icon}
          active={isActiveHref(pathname, item.href)}
          collapsed={collapsed}
        />
      ))}
    </motion.nav>
  );
}
