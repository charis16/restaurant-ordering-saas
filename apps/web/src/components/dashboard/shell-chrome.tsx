"use client";

import Link from "next/link";
import { Menu } from "@base-ui/react/menu";
import { AnimatePresence, motion } from "motion/react";
import {
  ChevronDown,
  ChevronRight,
  LoaderCircle,
  LogOut,
  Settings,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";

import {
  ENTER_EASE,
  fadeSlideUp,
  staggerGroup,
} from "@/components/dashboard/motion";
import { Button } from "@/components/ui/button";
import { Tooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";

/**
 * The chrome the merchant and the platform dashboards share: brand row, sidebar
 * rail, account chip, sign-out sheet and the mobile pill bar. Both shells render
 * these pieces rather than their own copies, so the two dashboards cannot drift
 * apart visually again.
 */

/**
 * The highlight is one element that glides between entries, so each rail needs
 * its own shared-layout id. A shell mounts its rail and its bottom bar together
 * (the rail is hidden, not unmounted, on a phone), and the two shells never
 * mount at once, so one id per rail is enough.
 */
const NAV_INDICATOR = "shell-nav-indicator";
const MOBILE_INDICATOR = "shell-mobile-indicator";

/** The popup response both Base UI surfaces share: a short fade-and-scale. */
const POPUP_MOTION =
  "origin-[var(--transform-origin)] transition-[scale,opacity] duration-100 ease-state-change data-[ending-style]:scale-95 data-[ending-style]:opacity-0 data-[starting-style]:scale-95 data-[starting-style]:opacity-0";

/**
 * A nav entry is a link, which Motion cannot animate as-is; wrapping the router
 * component once keeps the rail's own mark-up (a plain `<Link>` with its
 * classes) and lets it take its step of the rail's stagger.
 */
const MotionLink = motion.create(Link);

/** Up to two initials from the first two words, e.g. "Merchant QA A" → "MQ". */
export function accountInitials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0) return "?";
  return words
    .slice(0, 2)
    .map((word) => word.charAt(0))
    .join("")
    .toUpperCase();
}

/** The round brand mark: the uploaded logo, initials, or the shell's glyph. */
export function ShellMark({
  logoUrl,
  initials,
  icon: Icon,
  className,
}: {
  logoUrl?: string;
  initials?: string;
  icon: LucideIcon;
  className?: string;
}) {
  return (
    <span
      className={cn(
        "flex size-8 shrink-0 items-center justify-center overflow-hidden rounded-full bg-primary text-primary-foreground",
        className,
      )}
    >
      {logoUrl ? (
        /* The storage host is unknown at build time, so a plain <img> is used
           instead of next/image. */
        /* eslint-disable-next-line @next/next/no-img-element */
        <img src={logoUrl} alt="" className="size-full object-cover" />
      ) : initials ? (
        <span className="text-label-md">{initials}</span>
      ) : (
        <Icon className="size-4" aria-hidden />
      )}
    </span>
  );
}

/** The sidebar's brand row: the mark, the app name and the rail toggle. */
export function ShellSidebarBrand({
  logoUrl,
  initials,
  icon,
  label,
  collapsed,
  onToggle,
}: {
  logoUrl?: string;
  initials?: string;
  icon: LucideIcon;
  label: string;
  collapsed: boolean;
  onToggle: () => void;
}) {
  return (
    <div
      className={cn(
        "flex items-center gap-gutter-sm px-gutter-sm py-gutter-xs",
        collapsed ? "flex-col" : "justify-between",
      )}
    >
      <div className="flex min-w-0 items-center gap-gutter-md">
        <ShellMark logoUrl={logoUrl} initials={initials} icon={icon} />
        {collapsed ? null : (
          <span className="truncate text-headline-md text-foreground">
            {label}
          </span>
        )}
      </div>

      <button
        type="button"
        aria-label={collapsed ? "Buka sidebar" : "Tutup sidebar"}
        aria-expanded={!collapsed}
        title="Buka / tutup sidebar"
        onClick={onToggle}
        className="inline-flex size-8 shrink-0 items-center justify-center rounded-full border border-border/40 bg-card text-muted-foreground shadow-sm transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
      >
        <ChevronRight
          className={cn(
            "size-4 transition-transform duration-200",
            !collapsed && "rotate-180",
          )}
          aria-hidden
        />
      </button>
    </div>
  );
}

/**
 * One sidebar destination. Collapsed, the rail keeps the label for assistive
 * tech and names the icon with a hint on hover; an unavailable entry renders
 * inert with a badge instead of a link that goes nowhere.
 */
export function ShellNavItem({
  href,
  label,
  icon: Icon,
  active,
  collapsed,
  disabled = false,
  badge,
}: {
  href: string;
  label: string;
  icon: LucideIcon;
  active: boolean;
  collapsed: boolean;
  disabled?: boolean;
  badge?: string;
}) {
  const itemClass = cn(
    "relative isolate flex min-h-10 shrink-0 items-center gap-gutter-md rounded-md px-gutter-md py-gutter-sm transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
    collapsed && "justify-center gap-0 px-0",
  );

  const element = disabled ? (
    <motion.span
      variants={fadeSlideUp}
      aria-disabled="true"
      className={cn(itemClass, "text-body-md text-muted-foreground")}
    >
      <Icon className="size-5 shrink-0" aria-hidden />
      {collapsed ? (
        <span className="sr-only">{label}</span>
      ) : (
        <>
          <span className="truncate">{label}</span>
          {badge ? (
            <span className="ml-auto rounded-full bg-muted px-gutter-sm py-gutter-xs text-label-sm">
              {badge}
            </span>
          ) : null}
        </>
      )}
    </motion.span>
  ) : (
    <MotionLink
      variants={fadeSlideUp}
      href={href}
      aria-current={active ? "page" : undefined}
      className={cn(
        itemClass,
        active
          ? "text-label-lg text-primary"
          : "text-body-md text-foreground hover:bg-muted/60",
      )}
    >
      {/* One highlight for the whole rail, so moving between sections reads as
          the pill travelling rather than a blink on and off. */}
      {active ? (
        <motion.span
          layoutId={NAV_INDICATOR}
          transition={{ duration: 0.25, ease: ENTER_EASE }}
          className="absolute inset-0 -z-10 rounded-md bg-card shadow-sm"
          aria-hidden
        />
      ) : null}
      <Icon
        className={cn(
          "size-5 shrink-0",
          active ? "text-primary" : "text-muted-foreground",
        )}
        aria-hidden
      />
      <span className={cn("truncate", collapsed && "sr-only")}>{label}</span>
    </MotionLink>
  );

  // A rail of bare icons names itself on hover, so the destination is never a
  // guess. The hint sits beside the rail, clear of the icons.
  return collapsed ? (
    <Tooltip side="right" label={label}>
      {element}
    </Tooltip>
  ) : (
    element
  );
}

/**
 * The account chip in the top bar: the signed-in user's photo or initials, name
 * and role, with a chevron that marks the whole chip as the menu's trigger. The
 * menu holds the identity the bar no longer spells out (the email) plus the two
 * account actions — Pengaturan and Keluar.
 */
export function ShellAccountMenu({
  name,
  email,
  avatarUrl,
  subtitle,
  host,
  onSettings,
  onLogout,
}: {
  name: string;
  email?: string;
  avatarUrl?: string;
  /** The line under the name — the tenant role, or the platform role. */
  subtitle?: string | null;
  /** Portal host, so the popup inherits the `.ios-surface` palette. */
  host: HTMLElement | null;
  onSettings: () => void;
  onLogout: () => void;
}) {
  return (
    <Menu.Root>
      <Menu.Trigger
        aria-label="Menu akun"
        className="group flex shrink-0 items-center gap-gutter-sm rounded-full text-left transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
      >
        <span className="flex size-9 shrink-0 items-center justify-center overflow-hidden rounded-full bg-secondary text-label-md text-primary">
          {avatarUrl ? (
            /* eslint-disable-next-line @next/next/no-img-element */
            <img src={avatarUrl} alt="" className="size-full object-cover" />
          ) : (
            accountInitials(name)
          )}
        </span>
        {/* On a phone the chip keeps only its avatar and chevron; the menu
            names the user in full. */}
        <span className="hidden min-w-0 flex-col sm:flex">
          <span className="truncate text-title-md text-foreground">{name}</span>
          {subtitle ? (
            <span className="truncate text-label-md text-primary">
              {subtitle}
            </span>
          ) : null}
        </span>
        <ChevronDown
          className="size-4 shrink-0 text-muted-foreground transition-transform duration-200 group-data-[popup-open]:rotate-180"
          aria-hidden
        />
      </Menu.Trigger>

      <Menu.Portal container={host}>
        <Menu.Positioner
          side="bottom"
          align="end"
          sideOffset={8}
          className="z-50"
        >
          <Menu.Popup
            className={cn(
              "flex w-64 flex-col gap-gutter-xs rounded-xl border border-border/40 bg-card p-gutter-sm text-foreground shadow-xl outline-none",
              POPUP_MOTION,
            )}
          >
            <div className="flex min-w-0 flex-col gap-gutter-xs px-gutter-sm py-gutter-xs">
              <span className="truncate text-title-md text-foreground">
                {name}
              </span>
              {email ? (
                <span className="truncate text-body-sm text-muted-foreground">
                  {email}
                </span>
              ) : null}
            </div>

            <Menu.Separator className="h-px shrink-0 bg-border/40" />

            <Menu.Item
              onClick={onSettings}
              className="flex min-h-10 cursor-pointer items-center gap-gutter-sm rounded-md bg-secondary px-gutter-sm text-body-md text-primary outline-none select-none data-[highlighted]:bg-secondary/70"
            >
              <Settings className="size-4 shrink-0" aria-hidden />
              Pengaturan
            </Menu.Item>

            <Menu.Separator className="h-px shrink-0 bg-border/40" />

            <Menu.Item
              onClick={onLogout}
              className="flex min-h-10 cursor-pointer items-center gap-gutter-sm rounded-md px-gutter-sm text-body-md text-destructive outline-none select-none data-[highlighted]:bg-muted/60"
            >
              <LogOut className="size-4 shrink-0" aria-hidden />
              Keluar
            </Menu.Item>
          </Menu.Popup>
        </Menu.Positioner>
      </Menu.Portal>
    </Menu.Root>
  );
}

/** Bottom-sheet-on-mobile / centred dialog confirming sign-out. */
export function ShellSignOutDialog({
  open,
  signingOut,
  description,
  onConfirm,
  onCancel,
}: {
  open: boolean;
  signingOut: boolean;
  description: string;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <AnimatePresence>
      {open ? (
        <motion.div
          key="sign-out"
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          exit={{ opacity: 0 }}
          transition={{ duration: 0.2, ease: ENTER_EASE }}
          className="fixed inset-0 z-50 flex items-end justify-center sm:items-center sm:p-gutter-lg"
        >
          {/* Kept out of the global button hover dim, so the backdrop holds one
           * brightness as the pointer crosses the panel edge. */}
          <button
            type="button"
            aria-label="Tutup dialog keluar"
            className="absolute inset-0 bg-scrim/40 backdrop-blur-xs hover:opacity-100"
            onClick={() => {
              if (!signingOut) onCancel();
            }}
          />

          <motion.div
            role="dialog"
            aria-modal="true"
            aria-label="Keluar dari akun?"
            initial={{ y: 24, scale: 0.98 }}
            animate={{ y: 0, scale: 1 }}
            exit={{ y: 16, scale: 0.98 }}
            transition={{ duration: 0.28, ease: ENTER_EASE }}
            className="relative z-10 flex w-full flex-col gap-gutter-lg rounded-t-xl bg-background p-gutter-xl shadow-xl sm:max-w-sm sm:rounded-xl"
          >
            <span
              className="mx-auto h-1 w-9 rounded-full bg-muted sm:hidden"
              aria-hidden
            />

            <div className="flex flex-col gap-gutter-xs text-center sm:text-left">
              <h2 className="text-headline-md text-foreground">
                Keluar dari akun?
              </h2>
              <p className="text-body-md text-muted-foreground">
                {description}
              </p>
            </div>

            <div className="flex flex-col-reverse gap-gutter-sm sm:flex-row-reverse">
              <Button
                type="button"
                size="lg"
                disabled={signingOut}
                onClick={onConfirm}
                className="min-h-11 flex-1 rounded-full bg-destructive px-gutter-lg text-label-lg text-white hover:bg-destructive/90"
              >
                {signingOut ? (
                  <LoaderCircle className="animate-spin" aria-hidden />
                ) : null}
                Keluar
              </Button>
              <Button
                type="button"
                size="lg"
                variant="ghost"
                disabled={signingOut}
                onClick={onCancel}
                className="min-h-11 flex-1 rounded-full bg-card px-gutter-lg text-label-lg text-foreground shadow-sm hover:bg-muted"
              >
                Batal
              </Button>
            </div>
          </motion.div>
        </motion.div>
      ) : null}
    </AnimatePresence>
  );
}

/**
 * Floating bottom pill navigation for narrow screens (iOS style). The slot count
 * differs per shell, so it is passed as a literal class to keep both in the
 * Tailwind source.
 */
export function ShellMobileNav({
  ariaLabel,
  items,
  columns,
  isActive,
  shortLabels,
}: {
  ariaLabel: string;
  items: { href: string; label: string; icon: LucideIcon }[];
  columns: 5 | 6;
  isActive: (href: string) => boolean;
  shortLabels?: Record<string, string>;
}) {
  return (
    <motion.nav
      aria-label={ariaLabel}
      variants={staggerGroup(0.05, 0.15)}
      initial="hidden"
      animate="visible"
      className={cn(
        "fixed right-page-margin bottom-gutter-lg left-page-margin z-40 grid gap-gutter-xs rounded-full border border-border/40 bg-card/90 p-gutter-xs shadow-xl backdrop-blur-md lg:hidden",
        columns === 6 ? "grid-cols-6" : "grid-cols-5",
      )}
    >
      {items.map((item) => {
        const active = isActive(item.href);

        return (
          <motion.div key={item.href} variants={fadeSlideUp} className="grid">
            <Link
              href={item.href}
              aria-current={active ? "page" : undefined}
              className={cn(
                "relative isolate flex min-h-12 flex-col items-center justify-center gap-gutter-xs rounded-full px-gutter-xs py-gutter-xs transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
                active
                  ? "text-label-sm text-primary"
                  : "text-label-sm text-muted-foreground",
              )}
            >
              {active ? (
                <motion.span
                  layoutId={MOBILE_INDICATOR}
                  transition={{ duration: 0.25, ease: ENTER_EASE }}
                  className="absolute inset-0 -z-10 rounded-full bg-secondary"
                  aria-hidden
                />
              ) : null}
              <item.icon className="size-5 shrink-0" aria-hidden />
              <span className="truncate">
                {shortLabels?.[item.href] ?? item.label}
              </span>
            </Link>
          </motion.div>
        );
      })}
    </motion.nav>
  );
}
