"use client";

import * as React from "react";
import {
  CheckCircle2,
  CircleAlert,
  Info,
  TriangleAlert,
  X,
  type LucideIcon,
} from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * A lightweight, dependency-free toast system (DESIGN-SYSTEM.md §3 "Toast:
 * brief and non-blocking; do not hide critical errors too quickly"). Mount
 * `<ToastProvider>` once at the app root and call `useToast()` anywhere below
 * it to surface action-level success, error, warning, and info feedback.
 *
 * Field-level validation stays inline next to its input; toasts are for
 * outcomes the user cannot see at the field (submit failures, saved changes,
 * network errors).
 */
export type ToastTone = "success" | "error" | "warning" | "info";

/** An inline button on the right of a toast: "Urungkan", "Coba lagi". */
export interface ToastAction {
  label: string;
  /** Runs first; the toast dismisses itself right after. */
  onClick: () => void;
}

export interface ToastOptions {
  /** Secondary line under the title, e.g. the recovery hint. */
  description?: string;
  /** Milliseconds before auto-dismiss; 0 keeps the toast until dismissed. */
  duration?: number;
  /** Optional inline action, e.g. undoing a destructive change. */
  action?: ToastAction;
}

export interface ToastContextValue {
  show: (tone: ToastTone, title: string, options?: ToastOptions) => string;
  success: (title: string, options?: ToastOptions) => string;
  error: (title: string, options?: ToastOptions) => string;
  warning: (title: string, options?: ToastOptions) => string;
  info: (title: string, options?: ToastOptions) => string;
  dismiss: (id?: string) => void;
}

interface ToastRecord {
  id: string;
  tone: ToastTone;
  title: string;
  description?: string;
  action?: ToastAction;
  duration: number;
}

interface ToneStyle {
  icon: LucideIcon;
  /** Card surface + text, taken from the iOS semantic containers. */
  containerClassName: string;
  /** Leading icon accent, one step bolder than the copy. */
  iconClassName: string;
  /** Critical tones interrupt assistive tech; others announce politely. */
  assertive: boolean;
}

const TONE_STYLES: Record<ToastTone, ToneStyle> = {
  success: {
    icon: CheckCircle2,
    containerClassName: "bg-success-container text-on-success-container",
    iconClassName: "text-success",
    assertive: false,
  },
  error: {
    icon: CircleAlert,
    containerClassName: "bg-error-container text-on-error-container",
    iconClassName: "text-destructive",
    assertive: true,
  },
  warning: {
    icon: TriangleAlert,
    containerClassName: "bg-warning-container text-on-warning-container",
    iconClassName: "text-warning",
    assertive: false,
  },
  info: {
    icon: Info,
    containerClassName: "bg-secondary-container text-on-secondary-container",
    iconClassName: "text-primary",
    assertive: false,
  },
};

const DEFAULT_DURATION: Record<ToastTone, number> = {
  success: 4000,
  info: 4000,
  warning: 6000,
  error: 7000,
};

const ToastContext = React.createContext<ToastContextValue | null>(null);

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [toasts, setToasts] = React.useState<ToastRecord[]>([]);
  const timers = React.useRef(new Map<string, ReturnType<typeof setTimeout>>());
  const durations = React.useRef(new Map<string, number>());

  const clearTimer = React.useCallback((id: string) => {
    const timer = timers.current.get(id);
    if (timer !== undefined) {
      clearTimeout(timer);
      timers.current.delete(id);
    }
  }, []);

  const dismiss = React.useCallback(
    (id?: string) => {
      setToasts((current) => {
        if (id === undefined) {
          for (const timer of timers.current.values()) clearTimeout(timer);
          timers.current.clear();
          durations.current.clear();
          return [];
        }
        clearTimer(id);
        durations.current.delete(id);
        return current.filter((toast) => toast.id !== id);
      });
    },
    [clearTimer],
  );

  const show = React.useCallback(
    (tone: ToastTone, title: string, options?: ToastOptions) => {
      const id = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
      const duration = options?.duration ?? DEFAULT_DURATION[tone];
      setToasts((current) => [
        ...current,
        {
          id,
          tone,
          title,
          description: options?.description,
          action: options?.action,
          duration,
        },
      ]);
      durations.current.set(id, duration);
      if (duration > 0) {
        timers.current.set(
          id,
          setTimeout(() => dismiss(id), duration),
        );
      }
      return id;
    },
    [dismiss],
  );

  // Hovering or focusing a toast holds it open so it can be read at leisure.
  const hold = React.useCallback((id: string) => clearTimer(id), [clearTimer]);
  const release = React.useCallback(
    (id: string) => {
      const duration = durations.current.get(id) ?? 0;
      if (duration > 0) {
        timers.current.set(
          id,
          setTimeout(() => dismiss(id), duration),
        );
      }
    },
    [dismiss],
  );

  React.useEffect(() => {
    const active = timers.current;
    return () => {
      for (const timer of active.values()) clearTimeout(timer);
      active.clear();
    };
  }, []);

  const value = React.useMemo<ToastContextValue>(
    () => ({
      show,
      success: (title, options) => show("success", title, options),
      error: (title, options) => show("error", title, options),
      warning: (title, options) => show("warning", title, options),
      info: (title, options) => show("info", title, options),
      dismiss,
    }),
    [show, dismiss],
  );

  return (
    <ToastContext.Provider value={value}>
      {children}
      <ToastViewport
        toasts={toasts}
        onDismiss={dismiss}
        onHold={hold}
        onRelease={release}
      />
    </ToastContext.Provider>
  );
}

export function useToast(): ToastContextValue {
  const context = React.useContext(ToastContext);
  if (!context) {
    throw new Error("useToast must be used within a ToastProvider");
  }
  return context;
}

function ToastViewport({
  toasts,
  onDismiss,
  onHold,
  onRelease,
}: {
  toasts: ToastRecord[];
  onDismiss: (id: string) => void;
  onHold: (id: string) => void;
  onRelease: (id: string) => void;
}) {
  if (toasts.length === 0) return null;

  return (
    // `.ios-surface` so the semantic tones below resolve to the iOS palette
    // (card white, iOS blue, the container tints) rather than the shadcn greys.
    <div className="ios-surface pointer-events-none fixed inset-x-0 top-0 z-[100] flex flex-col items-center gap-gutter-sm p-gutter-lg sm:items-end sm:p-gutter-xl">
      {toasts.map((toast) => (
        <ToastItem
          key={toast.id}
          toast={toast}
          onDismiss={onDismiss}
          onHold={onHold}
          onRelease={onRelease}
        />
      ))}
    </div>
  );
}

function ToastItem({
  toast,
  onDismiss,
  onHold,
  onRelease,
}: {
  toast: ToastRecord;
  onDismiss: (id: string) => void;
  onHold: (id: string) => void;
  onRelease: (id: string) => void;
}) {
  const {
    icon: Icon,
    containerClassName,
    iconClassName,
    assertive,
  } = TONE_STYLES[toast.tone];
  // One line reads as a pill; a description needs the roomier multi-line shape.
  const multiline = Boolean(toast.description);

  return (
    <div
      role={assertive ? "alert" : "status"}
      aria-live={assertive ? "assertive" : "polite"}
      onMouseEnter={() => onHold(toast.id)}
      onMouseLeave={() => onRelease(toast.id)}
      onFocus={() => onHold(toast.id)}
      onBlur={() => onRelease(toast.id)}
      className={cn(
        "pointer-events-auto flex w-full max-w-md gap-gutter-sm px-gutter-md py-gutter-sm shadow-md",
        multiline ? "items-start rounded-md" : "items-center rounded-full",
        "animate-in duration-300 ease-surface-enter fade-in slide-in-from-top-2.5 zoom-in-97 motion-reduce:animate-none",
        containerClassName,
      )}
    >
      <Icon
        className={cn("size-5 shrink-0", multiline && "mt-0.5", iconClassName)}
        aria-hidden
      />
      <div className="flex min-w-0 flex-1 flex-col">
        <p
          className={cn(
            "min-w-0",
            multiline ? "text-title-md" : "truncate text-body-md",
          )}
        >
          {toast.title}
        </p>
        {toast.description ? (
          <p className="text-body-sm text-pretty opacity-90">
            {toast.description}
          </p>
        ) : null}
      </div>
      <div className="flex shrink-0 items-center gap-gutter-xs">
        {toast.action ? (
          <button
            type="button"
            onClick={() => {
              toast.action?.onClick();
              onDismiss(toast.id);
            }}
            className="rounded-full bg-foreground/10 px-gutter-sm py-gutter-xs text-label-md transition-opacity hover:opacity-80 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
          >
            {toast.action.label}
          </button>
        ) : null}
        <button
          type="button"
          onClick={() => onDismiss(toast.id)}
          aria-label="Tutup notifikasi"
          className="flex size-7 shrink-0 items-center justify-center rounded-full opacity-75 transition-opacity hover:opacity-100 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
        >
          <X className="size-4" aria-hidden />
        </button>
      </div>
    </div>
  );
}
