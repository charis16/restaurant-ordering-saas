"use client";

import { useEffect } from "react";
import { createPortal } from "react-dom";
import { LoaderCircle, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Tooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";

/**
 * Centered modal used for platform forms and confirmations. It is the same
 * bottom-sheet-on-mobile / centered-on-desktop pattern the merchant dialogs use,
 * so the two dashboards stay visually consistent.
 */
export function Modal({
  open,
  onClose,
  title,
  description,
  badge,
  children,
  footer,
  aside,
  size = "md",
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  description?: string;
  /** Leading square badge in the title row (e.g. the table code). */
  badge?: React.ReactNode;
  children?: React.ReactNode;
  footer?: React.ReactNode;
  /** Right-aligned block in the title row (e.g. a bill total). */
  aside?: React.ReactNode;
  size?: "sm" | "md" | "lg";
}) {
  // The overlay is portalled out of the page tree so no ancestor can trap it.
  // The dashboard renders modals inside `lg:sticky` columns, and a sticky
  // element forms a stacking context: without the portal its `z-50` stays below
  // the sticky header's `z-30`, leaving the header (and its log out button)
  // above the scrim. The host is the theme scope so the iOS variables still
  // apply; surfaces without one (the platform dashboard) fall back to `<body>`.
  //
  // It is resolved per open rather than once per mount: the merchant dashboard
  // sits behind `RequireAuth`, which mounts the whole subtree — theme scope
  // included — in a single client render, so a host captured at mount time is
  // still missing and the portal silently lands on `<body>`, where the
  // `:root` palette paints primary buttons near-black.
  const host =
    open && typeof document !== "undefined"
      ? (document.querySelector<HTMLElement>(".ios-surface") ?? document.body)
      : null;

  useEffect(() => {
    if (!open) return;

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);

    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";

    return () => {
      window.removeEventListener("keydown", onKeyDown);
      document.body.style.overflow = previousOverflow;
    };
  }, [open, onClose]);

  if (!open || !host) return null;

  return createPortal(
    <div className="fixed inset-0 z-50 flex items-end justify-center sm:items-center">
      {/* The scrim is a dismissal target, not a control: `globals.css` dims every
       * hovered button, which would pulse the whole backdrop the moment the
       * pointer crosses the panel edge. */}
      <button
        type="button"
        aria-label="Tutup"
        className="absolute inset-0 bg-scrim/40 backdrop-blur-xs hover:opacity-100"
        onClick={onClose}
      />

      <div
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className={cn(
          "relative z-10 flex max-h-[90svh] w-full flex-col gap-gutter-lg overflow-hidden rounded-t-xl bg-background p-gutter-xl shadow-xl sm:rounded-xl",
          size === "sm"
            ? "sm:max-w-sm"
            : size === "lg"
              ? "sm:max-w-lg"
              : "sm:max-w-md",
        )}
      >
        {/* iOS sheet grab handle (screen 1/2). Hidden once the panel is a
         * centred dialog, where it would read as decoration. */}
        <span
          className="mx-auto h-1 w-9 shrink-0 rounded-full bg-muted-foreground/40 sm:hidden"
          aria-hidden
        />

        <div className="flex items-start gap-gutter-md">
          <div className="flex min-w-0 flex-1 items-center gap-gutter-md">
            {badge ? <span className="shrink-0">{badge}</span> : null}
            <div className="flex min-w-0 flex-1 flex-col gap-gutter-xs">
              <span className="text-headline-md text-foreground">{title}</span>
              {description ? (
                <span className="text-body-sm text-muted-foreground tabular-nums">
                  {description}
                </span>
              ) : null}
            </div>
          </div>
          {aside ? (
            <div className="flex shrink-0 flex-col items-end">{aside}</div>
          ) : null}
          <Tooltip label="Tutup">
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-label="Tutup"
              onClick={onClose}
              className="size-8 shrink-0 rounded-full bg-muted text-muted-foreground hover:bg-muted/70"
            >
              <X aria-hidden />
            </Button>
          </Tooltip>
        </div>

        {/* Focus rings are drawn outside the control, so the scroll container
         * gets a matching gutter: `p-1` leaves the room, `-m-1` cancels it so
         * the layout is unchanged. Without it `overflow-y-auto` clips a ring
         * flush against the panel edge. */}
        <div className="-m-1 flex min-h-0 flex-1 flex-col gap-gutter-lg overflow-y-auto p-1">
          {children}
        </div>

        {footer ? (
          <div className="flex items-center justify-end gap-gutter-sm">
            {footer}
          </div>
        ) : null}
      </div>
    </div>,
    host,
  );
}

/**
 * Confirmation dialog for destructive or sensitive platform actions (UI-UX.md
 * §8). It never performs the action itself; the caller supplies the handler and
 * the pending state.
 */
export function ConfirmDialog({
  open,
  title,
  message,
  confirmLabel,
  destructive,
  pending,
  onConfirm,
  onCancel,
}: {
  open: boolean;
  title: string;
  message: React.ReactNode;
  confirmLabel: string;
  destructive?: boolean;
  pending?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  return (
    <Modal
      open={open}
      onClose={onCancel}
      title={title}
      size="sm"
      footer={
        <>
          <Button
            type="button"
            variant="ghost"
            onClick={onCancel}
            disabled={pending}
          >
            Batal
          </Button>
          <Button
            type="button"
            variant={destructive ? "destructive" : "default"}
            onClick={onConfirm}
            disabled={pending}
          >
            {pending ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : null}
            {confirmLabel}
          </Button>
        </>
      }
    >
      <p className="text-sm text-muted-foreground">{message}</p>
    </Modal>
  );
}
