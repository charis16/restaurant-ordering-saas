"use client";

import { useCallback, useEffect, useState } from "react";
import {
  Check,
  ChevronDown,
  LoaderCircle,
  Mail,
  ShieldOff,
  UserMinus,
  UserPlus,
} from "lucide-react";

import { Modal } from "@/components/platform/modal";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  decideInvitation,
  fetchLocationInvitations,
  inviteOutlet,
  revokeInvitation,
} from "@/lib/api/merchant";
import {
  LOCATION_OUTLET_STATUS_LABELS,
  type Location,
  type LocationInvitation,
  type LocationOutletStatus,
  type Outlet,
} from "@/lib/api/types";
import { formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";

type Props = {
  location: Location;
  /** Outlets the caller's tenant may invite to this location. */
  outlets: Outlet[];
  activeTenantId: string | null;
  canInvite: boolean;
  canDecide: boolean;
  canRevoke: boolean;
  onChanged: () => void;
};

type ListState =
  | { status: "loading" }
  | { status: "ready"; invitations: LocationInvitation[] }
  | { status: "error"; message: string };

function statusVariant(
  status: LocationOutletStatus,
): "default" | "secondary" | "outline" | "destructive" {
  switch (status) {
    case "ACTIVE":
      return "default";
    case "INVITED":
      return "secondary";
    case "REVOKED":
      return "destructive";
    default:
      return "outline";
  }
}

/** One location's assigned restaurants and their consent lifecycle (ADR-029). */
export function LocationDetail({
  location,
  outlets,
  activeTenantId,
  canInvite,
  canDecide,
  canRevoke,
  onChanged,
}: Props) {
  const [loaded, setLoaded] = useState<{
    key: string;
    state: ListState;
  } | null>(null);
  const [reloadToken, setReloadToken] = useState(0);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [inviteOutletId, setInviteOutletId] = useState("");
  const [inviting, setInviting] = useState(false);
  const [pickerOpen, setPickerOpen] = useState(false);
  const toast = useToast();

  // Tagged by location so switching shows the loading state instead of the
  // previous location's list, while a refresh keeps the current list visible.
  const state: ListState | { status: "loading" } =
    loaded?.key === location.id ? loaded.state : { status: "loading" };

  useEffect(() => {
    let cancelled = false;
    const key = location.id;

    void (async () => {
      try {
        const invitations = await fetchLocationInvitations(location.id);
        if (!cancelled) {
          setLoaded({ key, state: { status: "ready", invitations } });
        }
      } catch (cause) {
        if (!cancelled) {
          setLoaded({
            key,
            state: {
              status: "error",
              message:
                cause instanceof ApiError
                  ? cause.message
                  : "Daftar outlet tidak dapat dimuat.",
            },
          });
        }
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [location.id, reloadToken]);

  const refresh = useCallback(() => setReloadToken((token) => token + 1), []);

  async function runAction(id: string, action: () => Promise<unknown>) {
    setBusyId(id);
    try {
      await action();
      refresh();
      onChanged();
    } catch (cause) {
      toast.error(
        cause instanceof ApiError
          ? cause.message
          : "Tindakan tidak dapat diselesaikan.",
      );
    } finally {
      setBusyId(null);
    }
  }

  async function handleInvite() {
    if (!inviteOutletId) return;
    setInviting(true);
    try {
      await inviteOutlet(location.id, { outletId: inviteOutletId });
      setInviteOutletId("");
      refresh();
      onChanged();
    } catch (cause) {
      toast.error(
        cause instanceof ApiError ? cause.message : "Gagal mengundang outlet.",
      );
    } finally {
      setInviting(false);
    }
  }

  const invitations = state.status === "ready" ? state.invitations : [];
  const inProgress = new Set(
    invitations
      .filter((row) => row.status === "INVITED" || row.status === "ACTIVE")
      .map((row) => row.outletId),
  );
  const invitable = outlets.filter((outlet) => !inProgress.has(outlet.id));
  const selectedOutletName = invitable.find(
    (outlet) => outlet.id === inviteOutletId,
  )?.name;

  return (
    <Card>
      <CardHeader>
        <CardTitle>Restoran di lokasi ini</CardTitle>
        <CardDescription>
          Menambah restoran selalu melalui persetujuan pemilik outlet; hanya
          status aktif yang tampil ke pelanggan.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {state.status === "loading" ? (
          <p className="flex items-center gap-2 rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
            <LoaderCircle className="size-4 animate-spin" aria-hidden />
            Memuat daftar outlet…
          </p>
        ) : null}

        {state.status === "error" ? (
          <Alert variant="destructive">
            <AlertTitle>Gagal memuat daftar outlet</AlertTitle>
            <AlertDescription>{state.message}</AlertDescription>
          </Alert>
        ) : null}

        {state.status === "ready" && invitations.length === 0 ? (
          <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
            Belum ada restoran diundang ke lokasi ini.
          </p>
        ) : null}

        {invitations.length > 0 ? (
          <ul className="flex flex-col divide-y">
            {invitations.map((row) => (
              <li
                key={row.id}
                className="flex items-start justify-between gap-3 py-3 first:pt-0 last:pb-0"
              >
                <div className="flex min-w-0 flex-col gap-1">
                  <span className="flex flex-wrap items-center gap-2">
                    <span className="truncate text-sm font-medium">
                      {row.outletName ?? row.outletId}
                    </span>
                    <Badge variant={statusVariant(row.status)}>
                      {LOCATION_OUTLET_STATUS_LABELS[row.status]}
                    </Badge>
                  </span>
                  <span className="truncate text-xs text-muted-foreground">
                    {row.tenantName ?? row.tenantSlug ?? "—"}
                  </span>
                  {row.expiresAt && row.status === "INVITED" ? (
                    <span className="text-xs text-muted-foreground">
                      Berlaku hingga {formatDateTime(row.expiresAt)}
                    </span>
                  ) : null}
                  {row.decisionReason ? (
                    <span className="text-xs text-muted-foreground">
                      Alasan: {row.decisionReason}
                    </span>
                  ) : null}
                </div>

                <div className="flex shrink-0 items-center gap-1">
                  {canDecide &&
                  row.status === "ACTIVE" &&
                  row.tenantId === activeTenantId ? (
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      disabled={busyId === row.id}
                      onClick={() =>
                        void runAction(row.id, () =>
                          decideInvitation(row.id, "remove"),
                        )
                      }
                    >
                      {busyId === row.id ? (
                        <LoaderCircle className="animate-spin" aria-hidden />
                      ) : (
                        <UserMinus aria-hidden />
                      )}
                      Lepas
                    </Button>
                  ) : null}

                  {canRevoke &&
                  (row.status === "INVITED" || row.status === "ACTIVE") ? (
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      disabled={busyId === row.id}
                      onClick={() =>
                        void runAction(row.id, () => revokeInvitation(row.id))
                      }
                    >
                      {busyId === row.id ? (
                        <LoaderCircle className="animate-spin" aria-hidden />
                      ) : (
                        <ShieldOff aria-hidden />
                      )}
                      Cabut
                    </Button>
                  ) : null}
                </div>
              </li>
            ))}
          </ul>
        ) : null}

        {canInvite ? (
          invitable.length > 0 ? (
            <div className="flex flex-col gap-2 rounded-lg border p-3">
              <label
                htmlFor="invite-outlet"
                className="text-xs font-medium tracking-wide text-muted-foreground uppercase"
              >
                Undang outlet
              </label>
              <div className="flex flex-col gap-2 sm:flex-row">
                {/* A picker button instead of a native <select>: the OS-drawn
                 * select popup is positioned by the browser (and misplaces
                 * itself under device emulation / DPR scaling), whereas this
                 * sheet stays anchored and matches the iOS surfaces. */}
                <div className="flex-1">
                  <button
                    id="invite-outlet"
                    type="button"
                    disabled={inviting}
                    aria-haspopup="dialog"
                    onClick={() => setPickerOpen(true)}
                    className="flex h-8 w-full min-w-0 items-center justify-between gap-2 rounded-lg border border-input bg-background py-1 pr-2.5 pl-2.5 text-left text-base transition-colors outline-none focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/30 disabled:cursor-not-allowed disabled:opacity-50 md:text-sm"
                  >
                    <span
                      className={cn(
                        "truncate",
                        !inviteOutletId && "text-muted-foreground",
                      )}
                    >
                      {selectedOutletName ?? "Pilih outlet…"}
                    </span>
                    <ChevronDown
                      className="size-3.5 shrink-0 text-muted-foreground"
                      aria-hidden
                    />
                  </button>
                </div>
                <Button
                  type="button"
                  size="sm"
                  disabled={inviting || !inviteOutletId}
                  onClick={() => void handleInvite()}
                >
                  {inviting ? (
                    <LoaderCircle className="animate-spin" aria-hidden />
                  ) : (
                    <UserPlus aria-hidden />
                  )}
                  Undang
                </Button>
              </div>
            </div>
          ) : (
            <p className="flex items-center gap-2 rounded-lg border border-dashed p-3 text-xs text-muted-foreground">
              <Mail className="size-3.5 shrink-0" aria-hidden />
              Semua outlet Anda sudah diundang atau aktif di lokasi ini.
            </p>
          )
        ) : null}

        <Modal
          open={pickerOpen}
          onClose={() => setPickerOpen(false)}
          title="Pilih outlet"
          size="sm"
        >
          <ul className="flex flex-col gap-1">
            {invitable.map((outlet) => {
              const selected = outlet.id === inviteOutletId;
              return (
                <li key={outlet.id}>
                  <button
                    type="button"
                    aria-pressed={selected}
                    onClick={() => {
                      setInviteOutletId(outlet.id);
                      setPickerOpen(false);
                    }}
                    className={cn(
                      "flex w-full items-center justify-between gap-3 rounded-md px-3 py-2.5 text-left text-sm transition-colors outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50",
                      selected && "bg-secondary font-medium",
                    )}
                  >
                    <span className="truncate">{outlet.name}</span>
                    <Check
                      className={cn(
                        "size-4 shrink-0 text-primary",
                        !selected && "invisible",
                      )}
                      aria-hidden
                    />
                  </button>
                </li>
              );
            })}
          </ul>
        </Modal>
      </CardContent>
    </Card>
  );
}
