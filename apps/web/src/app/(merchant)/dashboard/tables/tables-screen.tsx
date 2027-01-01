"use client";

import { Suspense, useCallback, useEffect, useRef, useState } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { QRCodeCanvas } from "qrcode.react";
import {
  LoaderCircle,
  MapPin,
  Pencil,
  Plus,
  Power,
  PowerOff,
  Printer,
  RefreshCw,
  Save,
  Store,
  X,
} from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { Modal } from "@/components/platform/modal";
import { TablesPanel } from "@/components/tables/tables-panel";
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip } from "@/components/ui/tooltip";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  createLocation,
  decideInvitation,
  fetchLocations,
  fetchPendingInvitations,
  fetchTables,
  updateLocation,
} from "@/lib/api/merchant";
import {
  LOCATION_TYPE_LABELS,
  type Location,
  type LocationType,
  type PendingInvitation,
  type Table,
} from "@/lib/api/types";
import { formatDateTime } from "@/lib/format";
import {
  customerQrUrl,
  printTableQrCards,
  qrCardFromCanvas,
  readTableQrToken,
  type QrCard,
} from "@/lib/table-qr";
import { cn } from "@/lib/utils";

/**
 * Tables & QR (UNIFIED §7). The hierarchy is Platform → Location → Table → QR:
 * a table belongs to an ordering location, owns exactly one QR, and is shared
 * by every restaurant assigned to that location. Restaurants are added through
 * the cross-tenant consent flow (ADR-029). Buttons are hidden by permission,
 * but the API is the only authority.
 */

const LOCATION_TYPES: LocationType[] = ["TABLE", "AREA", "COUNTER"];

type ManagerData = {
  locations: Location[];
  pending: PendingInvitation[];
};

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

export default function TablesPage() {
  return (
    <Suspense fallback={<PageSkeleton />}>
      <TablesPageContent />
    </Suspense>
  );
}

function TablesPageContent() {
  const { activeTenantId, membership, can } = useSession();
  const canView = can("location:view");
  const canManage = can("location:manage");
  const canDecide = can("location:outlet:decide");
  const canTransfer = can("session:transfer");
  const canForceClose = can("session:force_close");

  const router = useRouter();
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const requestedId = searchParams.get("location");

  const [loaded, setLoaded] = useState<{
    key: string;
    data: ManagerData;
  } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [reloadToken, setReloadToken] = useState(0);

  const scopeKey = `${activeTenantId ?? ""}|${canView}|${canDecide}`;

  // Tagged by scope so switching tenant shows the loading state, while a
  // refresh keeps the current lists visible instead of flashing a skeleton.
  const data = loaded?.key === scopeKey ? loaded.data : null;
  const initialLoading = data === null && error === null;

  useEffect(() => {
    if (!activeTenantId || !canView) return;

    let cancelled = false;
    const key = scopeKey;

    void (async () => {
      try {
        const locations = await fetchLocations();
        const pending = canDecide ? await fetchPendingInvitations() : [];
        if (cancelled) return;
        setLoaded({ key, data: { locations, pending } });
        setError(null);
      } catch (cause) {
        if (cancelled) return;
        setError(messageOf(cause, "Data lokasi tidak dapat dimuat."));
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [scopeKey, activeTenantId, canView, canDecide, reloadToken]);

  const refresh = useCallback(() => setReloadToken((token) => token + 1), []);

  const selectLocation = useCallback(
    (locationId: string) => {
      const params = new URLSearchParams(searchParams.toString());
      params.set("location", locationId);
      router.replace(`${pathname}?${params.toString()}`);
    },
    [pathname, router, searchParams],
  );

  const handleCreated = useCallback(
    (created: Location) => {
      setLoaded((previous) =>
        previous && previous.key === scopeKey
          ? {
              ...previous,
              data: {
                ...previous.data,
                locations: [...previous.data.locations, created].sort((a, b) =>
                  a.label.localeCompare(b.label),
                ),
              },
            }
          : previous,
      );
      selectLocation(created.id);
      refresh();
    },
    [refresh, scopeKey, selectLocation],
  );

  if (!activeTenantId || !membership) {
    return <NoTenantState />;
  }

  if (!canView) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>Akses lokasi diperlukan</CardTitle>
        </CardHeader>
        <CardContent className="text-sm text-muted-foreground">
          Peran Anda tidak memiliki izin untuk melihat lokasi. Minta owner atau
          manager tenant memberikan akses.
        </CardContent>
      </Card>
    );
  }

  const locations = data?.locations ?? [];
  const selectedId =
    requestedId && locations.some((item) => item.id === requestedId)
      ? requestedId
      : (locations[0]?.id ?? null);
  const selected = locations.find((item) => item.id === selectedId) ?? null;

  return (
    <div className="flex flex-col gap-8">
      <header className="flex flex-col gap-1">
        <h1 className="font-heading text-2xl font-semibold tracking-tight">
          Tables &amp; QR
        </h1>
        <p className="text-sm text-muted-foreground">
          Kelola meja dan kode QR per lokasi. Satu QR meja menampilkan seluruh
          restoran yang aktif di lokasi tersebut.
        </p>
      </header>

      {data && canDecide && data.pending.length > 0 ? (
        <PendingInvitationsCard
          invitations={data.pending}
          onChanged={refresh}
        />
      ) : null}

      {error && data ? (
        <Alert variant="destructive">
          <AlertTitle>Sebagian data gagal dimuat</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      {initialLoading ? <PageSkeleton /> : null}

      {data === null && error ? (
        <Alert variant="destructive">
          <AlertTitle>Gagal memuat lokasi</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            <span>{error}</span>
            <Button variant="outline" size="sm" onClick={refresh}>
              <RefreshCw aria-hidden />
              Coba lagi
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {data ? (
        <>
          <section className="flex flex-col gap-4">
            <h2 className="text-sm font-medium tracking-wide text-muted-foreground uppercase">
              Lokasi
            </h2>

            <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
              {canManage ? (
                <CreateLocationForm onCreate={handleCreated} />
              ) : null}

              {locations.map((location) => (
                <LocationCard
                  key={location.id}
                  location={location}
                  selected={location.id === selectedId}
                  canManage={canManage}
                  onSelect={() => selectLocation(location.id)}
                  onChanged={refresh}
                />
              ))}
            </div>
          </section>

          {selected ? (
            <TablesPanel
              key={`tables-${selected.id}`}
              location={selected}
              canManage={canManage}
              canTransfer={canTransfer}
              canForceClose={canForceClose}
            />
          ) : (
            <Card>
              <CardContent className="flex flex-col items-start gap-1 p-6">
                <MapPin className="size-5 text-muted-foreground" aria-hidden />
                <p className="text-sm font-medium">Belum ada lokasi</p>
                <p className="text-sm text-muted-foreground">
                  {canManage
                    ? "Tambahkan lokasi pertama untuk membuat meja dan QR."
                    : "Minta owner atau manager untuk menambahkan lokasi."}
                </p>
              </CardContent>
            </Card>
          )}
        </>
      ) : null}
    </div>
  );
}

/**
 * One ordering location. Selecting it drives the tables panel below, while the
 * icon row keeps its management in one place: rename/retype, print every table
 * QR stored on this device, and toggle the location active.
 */
function LocationCard({
  location,
  selected,
  canManage,
  onSelect,
  onChanged,
}: {
  location: Location;
  selected: boolean;
  canManage: boolean;
  onSelect: () => void;
  onChanged: () => void;
}) {
  const toast = useToast();

  const [editing, setEditing] = useState(false);
  const [editLabel, setEditLabel] = useState(location.label);
  const [editType, setEditType] = useState<LocationType>(location.type);
  const [savingEdit, setSavingEdit] = useState(false);
  const [editError, setEditError] = useState<string | null>(null);
  const [togglingActive, setTogglingActive] = useState(false);

  /** Queued table QRs waiting on their hidden canvases to draw, then printed. */
  const [printing, setPrinting] = useState(false);
  const [printQueue, setPrintQueue] = useState<
    { table: Table; token: string }[] | null
  >(null);
  const printCanvases = useRef<Map<string, HTMLCanvasElement>>(new Map());

  function openEdit() {
    setEditLabel(location.label);
    setEditType(location.type);
    setEditError(null);
    setEditing(true);
  }

  async function handleSaveEdit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const trimmed = editLabel.trim();
    if (!trimmed) {
      setEditError("Nama lokasi wajib diisi.");
      return;
    }

    setSavingEdit(true);
    setEditError(null);
    try {
      await updateLocation(location.id, { label: trimmed, type: editType });
      setEditing(false);
      onChanged();
    } catch (cause) {
      setEditError(messageOf(cause, "Perubahan tidak dapat disimpan."));
    } finally {
      setSavingEdit(false);
    }
  }

  async function handleToggleActive() {
    setTogglingActive(true);
    try {
      await updateLocation(location.id, { isActive: !location.isActive });
      onChanged();
    } catch (cause) {
      toast.error(messageOf(cause, "Status lokasi tidak dapat diubah."));
    } finally {
      setTogglingActive(false);
    }
  }

  /**
   * Prints every table QR of this location at once. The raw tokens only ever
   * live on the device that generated them (ADR-021), so the queue is built
   * from local storage and rendered to real canvases before printing.
   */
  async function handlePrintAll() {
    setPrinting(true);
    try {
      const tables = await fetchTables(location.id);
      const queue = tables.flatMap((table) => {
        if (table.qrStatus === "REVOKED") return [];
        const token = readTableQrToken(table.id);
        return token ? [{ table, token }] : [];
      });

      if (queue.length === 0) {
        toast.warning(
          "Tidak ada QR tersimpan di perangkat ini untuk lokasi ini. Regenerate QR meja untuk mencetaknya.",
        );
        return;
      }

      printCanvases.current.clear();
      setPrintQueue(queue);
    } catch (cause) {
      toast.error(messageOf(cause, "Barcode lokasi tidak dapat dimuat."));
    } finally {
      setPrinting(false);
    }
  }

  // Runs after the hidden canvases below have drawn (a child's effects run
  // before its parent's), so each card is built from a real rendered QR. The
  // queue is dropped on the next tick — after printing starts — so the hidden
  // canvases do not linger in memory.
  useEffect(() => {
    if (!printQueue) return;

    const cards = printQueue
      .map(({ table }) => {
        const canvas = printCanvases.current.get(table.id);
        return canvas
          ? qrCardFromCanvas(canvas, location.label, table.name)
          : null;
      })
      .filter((card): card is QrCard => card !== null);

    if (cards.length > 0) printTableQrCards(cards);

    const timer = window.setTimeout(() => setPrintQueue(null), 0);
    return () => window.clearTimeout(timer);
  }, [printQueue, location.label]);

  return (
    <>
      <div
        className={cn(
          "flex flex-col gap-3 rounded-xl border bg-card p-4 transition-colors",
          selected
            ? "border-primary ring-1 ring-primary/40"
            : "hover:border-foreground/20 hover:bg-muted/40",
        )}
      >
        <button
          type="button"
          onClick={onSelect}
          aria-pressed={selected}
          aria-label={`Pilih lokasi ${location.label}`}
          className="flex flex-col gap-2 rounded-lg text-left outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
        >
          <span className="flex items-center justify-between gap-2">
            <span className="truncate text-sm font-medium">
              {location.label}
            </span>
            {location.isActive ? (
              <Badge variant="secondary">Aktif</Badge>
            ) : (
              <Badge variant="outline">Nonaktif</Badge>
            )}
          </span>
          <span className="text-xs text-muted-foreground">
            {LOCATION_TYPE_LABELS[location.type]}
          </span>
        </button>

        {canManage ? (
          <div className="flex items-center justify-end gap-0.5">
            <Tooltip label="Ubah lokasi">
              <Button
                type="button"
                size="icon-xs"
                variant="ghost"
                aria-label="Ubah lokasi"
                onClick={openEdit}
              >
                <Pencil aria-hidden />
              </Button>
            </Tooltip>
            <Tooltip label="Cetak semua barcode">
              <Button
                type="button"
                size="icon-xs"
                variant="ghost"
                aria-label="Cetak semua barcode"
                disabled={printing}
                onClick={() => void handlePrintAll()}
              >
                {printing ? (
                  <LoaderCircle className="animate-spin" aria-hidden />
                ) : (
                  <Printer aria-hidden />
                )}
              </Button>
            </Tooltip>
            <Tooltip
              label={
                location.isActive ? "Nonaktifkan lokasi" : "Aktifkan lokasi"
              }
            >
              <Button
                type="button"
                size="icon-xs"
                variant="ghost"
                aria-label={
                  location.isActive ? "Nonaktifkan lokasi" : "Aktifkan lokasi"
                }
                disabled={togglingActive}
                onClick={() => void handleToggleActive()}
              >
                {togglingActive ? (
                  <LoaderCircle className="animate-spin" aria-hidden />
                ) : location.isActive ? (
                  <PowerOff aria-hidden />
                ) : (
                  <Power aria-hidden />
                )}
              </Button>
            </Tooltip>
          </div>
        ) : null}
      </div>

      {/* Hidden render farm: one canvas per queued token, drawn only while a
          print run is pending. */}
      <div className="hidden" aria-hidden>
        {printQueue?.map(({ table, token }) => (
          <QRCodeCanvas
            key={table.id}
            value={customerQrUrl(token)}
            size={512}
            level="M"
            marginSize={4}
            ref={(element) => {
              if (element) printCanvases.current.set(table.id, element);
              else printCanvases.current.delete(table.id);
            }}
          />
        ))}
      </div>

      <Modal
        open={editing}
        onClose={() => {
          if (!savingEdit) setEditing(false);
        }}
        title="Ubah lokasi"
        description={location.label}
        size="sm"
        footer={
          <>
            <Button
              type="button"
              variant="ghost"
              disabled={savingEdit}
              onClick={() => setEditing(false)}
            >
              Batal
            </Button>
            <Button
              type="submit"
              form={`edit-location-${location.id}`}
              className="rounded-full"
              disabled={savingEdit}
            >
              {savingEdit ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : null}
              Simpan
            </Button>
          </>
        }
      >
        <form
          id={`edit-location-${location.id}`}
          onSubmit={handleSaveEdit}
          className="flex flex-col gap-4"
        >
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`edit-location-label-${location.id}`}>Nama</Label>
            <Input
              id={`edit-location-label-${location.id}`}
              value={editLabel}
              disabled={savingEdit}
              maxLength={120}
              onChange={(event) => setEditLabel(event.target.value)}
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`edit-location-type-${location.id}`}>Tipe</Label>
            <Select
              id={`edit-location-type-${location.id}`}
              value={editType}
              disabled={savingEdit}
              onChange={(event) =>
                setEditType(event.target.value as LocationType)
              }
            >
              {LOCATION_TYPES.map((value) => (
                <option key={value} value={value}>
                  {LOCATION_TYPE_LABELS[value]}
                </option>
              ))}
            </Select>
          </div>

          {editError ? (
            <p className="text-xs text-destructive">{editError}</p>
          ) : null}
        </form>
      </Modal>
    </>
  );
}

function CreateLocationForm({
  onCreate,
}: {
  onCreate: (created: Location) => void;
}) {
  const [open, setOpen] = useState(false);
  const [type, setType] = useState<LocationType>("TABLE");
  const [label, setLabel] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const toast = useToast();

  function close() {
    setOpen(false);
    setLabel("");
    setType("TABLE");
    setError(null);
  }

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const trimmed = label.trim();
    if (!trimmed) {
      setError("Nama lokasi wajib diisi.");
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const created = await createLocation({ type, label: trimmed });
      close();
      onCreate(created);
    } catch (cause) {
      toast.error(messageOf(cause, "Lokasi tidak dapat dibuat."));
    } finally {
      setSubmitting(false);
    }
  }

  if (!open) {
    return (
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="flex min-h-24 flex-col items-center justify-center gap-1.5 rounded-xl border border-dashed border-primary/40 p-4 text-sm text-primary transition-colors outline-none hover:border-primary/70 focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        <Plus className="size-4" aria-hidden />
        Tambah lokasi
      </button>
    );
  }

  return (
    <form
      onSubmit={handleSubmit}
      className="flex flex-col gap-3 rounded-xl border bg-card p-4"
    >
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm font-medium">Lokasi baru</span>
        <Tooltip label="Tutup">
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label="Tutup"
            onClick={close}
          >
            <X aria-hidden />
          </Button>
        </Tooltip>
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="new-location-type">Tipe</Label>
        <Select
          id="new-location-type"
          value={type}
          disabled={submitting}
          onChange={(event) => setType(event.target.value as LocationType)}
        >
          {LOCATION_TYPES.map((value) => (
            <option key={value} value={value}>
              {LOCATION_TYPE_LABELS[value]}
            </option>
          ))}
        </Select>
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="new-location-label">Nama</Label>
        <Input
          id="new-location-label"
          value={label}
          disabled={submitting}
          maxLength={120}
          placeholder="Food Court XYZ"
          onChange={(event) => setLabel(event.target.value)}
        />
      </div>

      {error ? <p className="text-xs text-destructive">{error}</p> : null}

      <Button
        type="submit"
        size="sm"
        className="rounded-full"
        disabled={submitting}
      >
        {submitting ? (
          <LoaderCircle className="animate-spin" aria-hidden />
        ) : (
          <Save aria-hidden />
        )}
        Simpan
      </Button>
    </form>
  );
}

function PendingInvitationsCard({
  invitations,
  onChanged,
}: {
  invitations: PendingInvitation[];
  onChanged: () => void;
}) {
  const [busyId, setBusyId] = useState<string | null>(null);
  const toast = useToast();

  async function decide(id: string, decision: "approve" | "reject") {
    setBusyId(id);
    try {
      await decideInvitation(id, decision);
      onChanged();
    } catch (cause) {
      toast.error(messageOf(cause, "Undangan tidak dapat diproses."));
    } finally {
      setBusyId(null);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Undangan untuk restoran Anda</CardTitle>
        <CardDescription>
          Satu outlet Anda diundang bergabung ke lokasi ini. Hanya lokasi yang
          Anda setujui akan tampil ke pelanggan.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        <ul className="flex flex-col divide-y">
          {invitations.map((invitation) => (
            <li
              key={invitation.id}
              className="flex flex-col gap-2 py-3 first:pt-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between"
            >
              <div className="flex min-w-0 flex-col gap-0.5">
                <span className="flex flex-wrap items-center gap-2">
                  <span className="truncate text-sm font-medium">
                    {invitation.locationLabel}
                  </span>
                  <Badge variant="outline">
                    {LOCATION_TYPE_LABELS[invitation.locationType]}
                  </Badge>
                </span>
                <span className="truncate text-xs text-muted-foreground">
                  Outlet: {invitation.outletName}
                  {invitation.expiresAt
                    ? ` · berlaku hingga ${formatDateTime(invitation.expiresAt)}`
                    : ""}
                </span>
              </div>

              <div className="flex shrink-0 items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  className="rounded-full"
                  disabled={busyId === invitation.id}
                  onClick={() => void decide(invitation.id, "approve")}
                >
                  {busyId === invitation.id ? (
                    <LoaderCircle className="animate-spin" aria-hidden />
                  ) : null}
                  Terima
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="rounded-full"
                  disabled={busyId === invitation.id}
                  onClick={() => void decide(invitation.id, "reject")}
                >
                  Tolak
                </Button>
              </div>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  );
}

function PageSkeleton() {
  return (
    <div className="flex flex-col gap-8">
      <div className="flex flex-col gap-2">
        <Skeleton className="h-7 w-40" />
        <Skeleton className="h-4 w-80" />
      </div>
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        <Skeleton className="h-24 w-full rounded-xl" />
        <Skeleton className="h-24 w-full rounded-xl" />
        <Skeleton className="h-24 w-full rounded-xl" />
      </div>
      <Skeleton className="h-72 w-full rounded-xl" />
    </div>
  );
}

function NoTenantState() {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Tidak ada tenant aktif</CardTitle>
      </CardHeader>
      <CardContent className="flex items-center gap-2 text-sm text-muted-foreground">
        <Store className="size-4" aria-hidden />
        Pilih tenant aktif terlebih dahulu untuk mengelola lokasi dan meja.
      </CardContent>
    </Card>
  );
}
