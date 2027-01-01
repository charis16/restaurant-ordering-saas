"use client";

import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { QRCodeCanvas, QRCodeSVG } from "qrcode.react";
import {
  ArrowRightLeft,
  Ban,
  Download,
  Eye,
  FileText,
  LoaderCircle,
  Pencil,
  Plus,
  Power,
  PowerOff,
  Printer,
  RefreshCw,
  Search,
  ShieldOff,
  TriangleAlert,
  Users,
  X,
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select } from "@/components/ui/select";
import { Tooltip } from "@/components/ui/tooltip";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  createTable,
  fetchTables,
  forceCloseTableSession,
  regenerateTableQR,
  revokeTableQR,
  transferTableSession,
  updateTable,
} from "@/lib/api/merchant";
import {
  TABLE_QR_STATUS_LABELS,
  type Location,
  type Table,
} from "@/lib/api/types";
import { formatDateTime } from "@/lib/format";
import {
  clearTableQrToken,
  customerQrUrl,
  downloadCanvasPng,
  downloadTableQrPdf,
  filePart,
  printTableQrCards,
  qrCardFromCanvas,
  readTableQrToken,
  storeTableQrToken,
  type QrCard,
} from "@/lib/table-qr";
import { cn } from "@/lib/utils";

/**
 * Tables and their QR codes for one ordering location (Platform → Location →
 * Table → QR). A table is shared by every restaurant assigned to the location,
 * so it owns exactly one QR and a QR never belongs to a single restaurant.
 *
 * The raw QR token is only ever returned once, by create/regenerate (ADR-021),
 * so the browser keeps it per device (see lib/table-qr). Everything else comes
 * from the API, which stays the only authority; the buttons here are gated by
 * `canManage` for clarity but re-checked server-side.
 */

type Props = {
  location: Location;
  canManage: boolean;
  canTransfer: boolean;
  canForceClose: boolean;
};

type StatusFilter = "ALL" | "ACTIVE" | "REVOKED";

const MAX_TABLE_NAME_LENGTH = 60;

/** Server-enforced ceiling for a transfer or closure reason (apps/api). */
const MAX_SESSION_REASON_LENGTH = 500;

/** Shared styling for the reason field, matching the orders rejection note. */
const REASON_FIELD_CLASS =
  "w-full resize-none rounded-lg border border-input bg-transparent px-2.5 py-1.5 text-base outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/30 disabled:opacity-50 md:text-sm";

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

/** A transfer refused because the destination table is already occupied (409). */
function isDestinationOccupied(cause: unknown): boolean {
  return (
    cause instanceof ApiError &&
    (cause.code === "DESTINATION_TABLE_OCCUPIED" || cause.status === 409)
  );
}

/**
 * The browser origin is only available client-side. Reading it through
 * `useSyncExternalStore` (with an empty server snapshot) keeps the QR URLs and
 * the render farm out of the server render, so markup always hydrates cleanly.
 */
const subscribeToOrigin = () => () => {};
const getOriginSnapshot = () => window.location.origin;
const getOriginServerSnapshot = () => "";

export function TablesPanel({
  location,
  canManage,
  canTransfer,
  canForceClose,
}: Props) {
  const [loaded, setLoaded] = useState<{
    key: string;
    tables: Table[];
  } | null>(null);
  const [failure, setFailure] = useState<{
    key: string;
    message: string;
  } | null>(null);
  const [reloadToken, setReloadToken] = useState(0);

  /** Raw QR tokens this device holds, keyed by table id (ADR-021). */
  const [tokens, setTokens] = useState<Record<string, string>>({});
  const [actionError, setActionError] = useState<string | null>(null);

  /** Dining-session dialogs (ADR-030): the source table while moving, or the
      table whose session is being force-closed. Null means the dialog is shut. */
  const [viewing, setViewing] = useState<Table | null>(null);
  const [moving, setMoving] = useState<Table | null>(null);
  const [transferBusy, setTransferBusy] = useState(false);
  const [transferFailure, setTransferFailure] = useState<{
    conflict: boolean;
    message: string;
  } | null>(null);
  const [forcing, setForcing] = useState<Table | null>(null);
  const [forceBusy, setForceBusy] = useState(false);
  const [forceError, setForceError] = useState<string | null>(null);

  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("ALL");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [busyId, setBusyId] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<{
    id: string;
    action: "regenerate" | "revoke";
  } | null>(null);
  const [renaming, setRenaming] = useState<{
    id: string;
    value: string;
    saving: boolean;
  } | null>(null);

  /** Hidden, high-resolution canvases used to export PNG/PDF and print. */
  const canvases = useRef<Map<string, HTMLCanvasElement>>(new Map());

  const toast = useToast();

  const scopeKey = location.id;
  const origin = useSyncExternalStore(
    subscribeToOrigin,
    getOriginSnapshot,
    getOriginServerSnapshot,
  );

  useEffect(() => {
    let cancelled = false;
    const key = scopeKey;

    void (async () => {
      try {
        const rows = await fetchTables(location.id);
        if (cancelled) return;

        const held: Record<string, string> = {};
        for (const table of rows) {
          if (table.qrStatus === "REVOKED") {
            clearTableQrToken(table.id);
            continue;
          }
          const stored = readTableQrToken(table.id);
          if (stored) held[table.id] = stored;
        }
        setTokens(held);
        setLoaded({ key, tables: rows });
        setFailure(null);
      } catch (cause) {
        if (cancelled) return;
        setFailure({
          key,
          message: messageOf(cause, "Daftar meja tidak dapat dimuat."),
        });
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [location.id, scopeKey, reloadToken]);

  const refresh = useCallback(() => setReloadToken((token) => token + 1), []);

  const loadedTables = loaded?.key === scopeKey ? loaded.tables : null;
  const tables = useMemo(() => loadedTables ?? [], [loadedTables]);
  const error = failure?.key === scopeKey ? failure.message : null;
  const loading = loadedTables === null && error === null;
  const tableById = useMemo(
    () => new Map(tables.map((table) => [table.id, table])),
    [tables],
  );

  // Selection is kept raw and narrowed to tables that still exist, so a refresh
  // or a removal can never leave a stale id in the batch actions.
  const selectedIds = useMemo(
    () =>
      new Set(
        tables.filter((table) => selected.has(table.id)).map((t) => t.id),
      ),
    [tables, selected],
  );

  const visible = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return tables.filter(
      (table) =>
        (statusFilter === "ALL" || table.qrStatus === statusFilter) &&
        (needle === "" || table.name.toLowerCase().includes(needle)),
    );
  }, [tables, query, statusFilter]);

  const allVisibleSelected =
    visible.length > 0 && visible.every((table) => selectedIds.has(table.id));

  function cardFor(table: Table): QrCard | null {
    const token = tokens[table.id];
    const canvas = canvases.current.get(table.id);
    if (!token || !canvas) return null;
    return qrCardFromCanvas(canvas, location.label, table.name);
  }

  function fileNameFor(table: Table, extension: string): string {
    return `${filePart(location.label)}-${filePart(table.name)}.${extension}`;
  }

  function handleDownloadPng(table: Table) {
    const canvas = canvases.current.get(table.id);
    if (!canvas) return;
    void downloadCanvasPng(canvas, fileNameFor(table, "png"));
  }

  function handleDownloadPdf(table: Table) {
    const card = cardFor(table);
    if (card) downloadTableQrPdf([card], fileNameFor(table, "pdf"));
  }

  function handlePrint(table: Table) {
    const card = cardFor(table);
    if (card) printTableQrCards([card]);
  }

  function handlePrintSelected() {
    const cards = visible
      .filter((table) => selectedIds.has(table.id))
      .map((table) => cardFor(table))
      .filter((card): card is QrCard => card !== null);

    if (cards.length > 0) printTableQrCards(cards);
    else if (selectedIds.size > 0) {
      toast.warning(
        "QR meja terpilih tidak tersedia di perangkat ini. Regenerate QR untuk mencetaknya.",
      );
    }
  }

  async function handleRegenerate(table: Table) {
    setBusyId(table.id);
    try {
      const qr = await regenerateTableQR(location.id, table.id);
      if (qr.qrToken) {
        storeTableQrToken(table.id, qr.qrToken);
        setTokens((previous) => ({ ...previous, [table.id]: qr.qrToken! }));
      }
      setConfirm(null);
      refresh();
    } catch (cause) {
      toast.error(messageOf(cause, "QR tidak dapat dibuat ulang."));
    } finally {
      setBusyId(null);
    }
  }

  async function handleRevoke(table: Table) {
    setBusyId(table.id);
    try {
      await revokeTableQR(location.id, table.id);
      clearTableQrToken(table.id);
      setTokens((previous) => {
        const next = { ...previous };
        delete next[table.id];
        return next;
      });
      setConfirm(null);
      refresh();
    } catch (cause) {
      toast.error(messageOf(cause, "QR tidak dapat dicabut."));
    } finally {
      setBusyId(null);
    }
  }

  async function handleToggleActive(table: Table) {
    setBusyId(table.id);
    try {
      await updateTable(location.id, table.id, { isActive: !table.isActive });
      refresh();
    } catch (cause) {
      toast.error(messageOf(cause, "Status meja tidak dapat diubah."));
    } finally {
      setBusyId(null);
    }
  }

  async function handleRename() {
    if (!renaming) return;
    const name = renaming.value.trim();
    if (!name) {
      setActionError("Nama meja wajib diisi.");
      return;
    }
    if (name === tableById.get(renaming.id)?.name) {
      setRenaming(null);
      return;
    }

    setRenaming({ ...renaming, saving: true });
    setActionError(null);
    try {
      await updateTable(location.id, renaming.id, { name });
      setRenaming(null);
      refresh();
    } catch (cause) {
      toast.error(messageOf(cause, "Nama meja tidak dapat disimpan."));
      setRenaming((previous) =>
        previous ? { ...previous, saving: false } : previous,
      );
    }
  }

  function openTransfer(table: Table) {
    setTransferFailure(null);
    setMoving(table);
  }

  function openForceClose(table: Table) {
    setForceError(null);
    setForcing(table);
  }

  async function handleTransfer(destinationTableId: string, reason: string) {
    const source = moving;
    if (!source?.sessionId) return;

    setTransferBusy(true);
    setTransferFailure(null);
    try {
      await transferTableSession(location.id, source.sessionId, {
        destinationTableId,
        reason: reason.trim(),
      });
      setMoving(null);
      toast.success(
        `Sesi dari ${source.name} dipindahkan ke ${
          tableById.get(destinationTableId)?.name ?? "meja tujuan"
        }. Pesanan dan keranjang tidak berubah.`,
      );
      refresh();
    } catch (cause) {
      setTransferFailure({
        conflict: isDestinationOccupied(cause),
        message: messageOf(
          cause,
          "Sesi tidak dapat dipindahkan ke meja tujuan.",
        ),
      });
    } finally {
      setTransferBusy(false);
    }
  }

  async function handleForceClose(reason: string) {
    const target = forcing;
    if (!target?.sessionId) return;

    setForceBusy(true);
    setForceError(null);
    try {
      await forceCloseTableSession(location.id, target.sessionId, {
        reason: reason.trim(),
      });
      setForcing(null);
      toast.success(
        `Sesi di ${target.name} ditutup. Pesanan yang ada tetap tersimpan di riwayat.`,
      );
      refresh();
    } catch (cause) {
      setForceError(messageOf(cause, "Sesi tidak dapat ditutup paksa."));
    } finally {
      setForceBusy(false);
    }
  }

  function toggleSelected(id: string) {
    setSelected((previous) => {
      const next = new Set(previous);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  function toggleAllVisible() {
    setSelected((previous) => {
      const next = new Set(previous);
      if (allVisibleSelected) visible.forEach((table) => next.delete(table.id));
      else visible.forEach((table) => next.add(table.id));
      return next;
    });
  }

  return (
    <Card className="overflow-visible">
      <CardHeader>
        <CardTitle>Meja &amp; QR</CardTitle>
        <CardDescription>
          Setiap meja punya satu QR untuk seluruh restoran di lokasi ini.
          Pelanggan cukup memindai QR meja untuk melihat semua menu.
        </CardDescription>
      </CardHeader>

      <CardContent className="flex flex-col gap-4">
        {actionError ? (
          <Alert variant="destructive">
            <AlertTitle>Tindakan gagal</AlertTitle>
            <AlertDescription className="flex items-center justify-between gap-3">
              <span>{actionError}</span>
              <Tooltip label="Tutup">
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-xs"
                  aria-label="Tutup"
                  onClick={() => setActionError(null)}
                >
                  <X aria-hidden />
                </Button>
              </Tooltip>
            </AlertDescription>
          </Alert>
        ) : null}

        {/* Search + filter bar. On phones it sticks just under the app header so
         * the search stays reachable while the table list scrolls; from lg it
         * is a plain row again. */}
        <div className="sticky top-[61px] z-20 flex flex-col gap-3 bg-card py-3 sm:flex-row sm:items-center sm:justify-between lg:static lg:bg-transparent lg:py-0">
          <div className="flex flex-1 items-center gap-2">
            <div className="relative flex-1 sm:max-w-64">
              <Search
                className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground"
                aria-hidden
              />
              <Input
                value={query}
                disabled={tables.length === 0}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Cari meja…"
                aria-label="Cari meja"
                className="pl-8"
              />
            </div>

            <Select
              value={statusFilter}
              disabled={tables.length === 0}
              onChange={(event) =>
                setStatusFilter(event.target.value as StatusFilter)
              }
              aria-label="Filter status QR"
            >
              <option value="ALL">Semua QR</option>
              <option value="ACTIVE">QR aktif</option>
              <option value="REVOKED">QR dicabut</option>
            </Select>
          </div>

          <div className="flex items-center gap-2">
            {selectedIds.size > 0 ? (
              <>
                <span className="text-xs text-muted-foreground">
                  {selectedIds.size} dipilih
                </span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={handlePrintSelected}
                >
                  <Printer aria-hidden />
                  Cetak terpilih
                </Button>
              </>
            ) : tables.length > 0 ? (
              <label className="flex items-center gap-2 text-xs text-muted-foreground">
                <input
                  type="checkbox"
                  className="size-4 accent-primary"
                  checked={allVisibleSelected}
                  onChange={toggleAllVisible}
                />
                Pilih semua
              </label>
            ) : null}
          </div>
        </div>

        {canManage ? (
          <CreateTableForm
            locationId={location.id}
            onCreated={(created) => {
              if (created.qrToken) {
                storeTableQrToken(created.id, created.qrToken);
              }
              refresh();
            }}
          />
        ) : null}

        {loading ? (
          <p className="flex items-center gap-2 rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
            <LoaderCircle className="size-4 animate-spin" aria-hidden />
            Memuat meja…
          </p>
        ) : null}

        {error ? (
          <Alert variant="destructive">
            <AlertTitle>Gagal memuat meja</AlertTitle>
            <AlertDescription className="flex flex-col items-start gap-3">
              <span>{error}</span>
              <Button variant="outline" size="sm" onClick={refresh}>
                <RefreshCw aria-hidden />
                Coba lagi
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}

        {loadedTables !== null && tables.length === 0 ? (
          <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
            {canManage
              ? "Belum ada meja. Tambahkan meja pertama untuk membuat QR."
              : "Belum ada meja di lokasi ini."}
          </p>
        ) : null}

        {!error && tables.length > 0 && visible.length === 0 ? (
          <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
            Tidak ada meja yang cocok dengan filter.
          </p>
        ) : null}

        {visible.length > 0 ? (
          <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {visible.map((table) => {
              const token = tokens[table.id];
              return (
                <TableCard
                  key={table.id}
                  table={table}
                  qrValue={origin && token ? customerQrUrl(token) : null}
                  selected={selectedIds.has(table.id)}
                  busy={busyId === table.id}
                  canManage={canManage}
                  canTransfer={canTransfer}
                  canForceClose={canForceClose}
                  onViewSession={() => setViewing(table)}
                  onAskTransfer={() => openTransfer(table)}
                  onAskForceClose={() => openForceClose(table)}
                  confirming={
                    confirm?.id === table.id ? confirm.action : undefined
                  }
                  renaming={renaming?.id === table.id ? renaming : null}
                  onToggleSelected={() => toggleSelected(table.id)}
                  onDownloadPng={() => handleDownloadPng(table)}
                  onDownloadPdf={() => handleDownloadPdf(table)}
                  onPrint={() => handlePrint(table)}
                  onAskRegenerate={() =>
                    setConfirm({ id: table.id, action: "regenerate" })
                  }
                  onAskRevoke={() =>
                    setConfirm({ id: table.id, action: "revoke" })
                  }
                  onCancelConfirm={() => setConfirm(null)}
                  onConfirmRegenerate={() => void handleRegenerate(table)}
                  onConfirmRevoke={() => void handleRevoke(table)}
                  onToggleActive={() => void handleToggleActive(table)}
                  onStartRename={() =>
                    setRenaming({
                      id: table.id,
                      value: table.name,
                      saving: false,
                    })
                  }
                  onRenameChange={(value) =>
                    setRenaming((previous) =>
                      previous ? { ...previous, value } : previous,
                    )
                  }
                  onRenameCancel={() => setRenaming(null)}
                  onRenameSave={() => void handleRename()}
                />
              );
            })}
          </ul>
        ) : null}
      </CardContent>

      {viewing ? (
        <SessionDetailDialog table={viewing} onClose={() => setViewing(null)} />
      ) : null}

      {moving ? (
        <TransferSessionDialog
          source={moving}
          tables={tables}
          busy={transferBusy}
          failure={transferFailure}
          onClose={() => {
            if (!transferBusy) setMoving(null);
          }}
          onConfirm={(destinationTableId, reason) =>
            void handleTransfer(destinationTableId, reason)
          }
        />
      ) : null}

      {forcing ? (
        <ForceCloseSessionDialog
          table={forcing}
          busy={forceBusy}
          error={forceError}
          onClose={() => {
            if (!forceBusy) setForcing(null);
          }}
          onConfirm={(reason) => void handleForceClose(reason)}
        />
      ) : null}

      {/* High-resolution render farm: one canvas per table that has a token, so
          exports and printing always use the real QR, not the small preview. */}
      <div className="hidden" aria-hidden>
        {origin
          ? tables.map((table) => {
              const token = tokens[table.id];
              if (!token) return null;
              return (
                <QRCodeCanvas
                  key={table.id}
                  value={customerQrUrl(token)}
                  size={512}
                  level="M"
                  marginSize={4}
                  ref={(element) => {
                    if (element) canvases.current.set(table.id, element);
                    else canvases.current.delete(table.id);
                  }}
                />
              );
            })
          : null}
      </div>
    </Card>
  );
}

type TableCardProps = {
  table: Table;
  qrValue: string | null;
  selected: boolean;
  busy: boolean;
  canManage: boolean;
  canTransfer: boolean;
  canForceClose: boolean;
  onViewSession: () => void;
  onAskTransfer: () => void;
  onAskForceClose: () => void;
  confirming?: "regenerate" | "revoke";
  renaming: { id: string; value: string; saving: boolean } | null;
  onToggleSelected: () => void;
  onDownloadPng: () => void;
  onDownloadPdf: () => void;
  onPrint: () => void;
  onAskRegenerate: () => void;
  onAskRevoke: () => void;
  onCancelConfirm: () => void;
  onConfirmRegenerate: () => void;
  onConfirmRevoke: () => void;
  onToggleActive: () => void;
  onStartRename: () => void;
  onRenameChange: (value: string) => void;
  onRenameCancel: () => void;
  onRenameSave: () => void;
};

function TableCard({
  table,
  qrValue,
  selected,
  busy,
  canManage,
  canTransfer,
  canForceClose,
  onViewSession,
  onAskTransfer,
  onAskForceClose,
  confirming,
  renaming,
  onToggleSelected,
  onDownloadPng,
  onDownloadPdf,
  onPrint,
  onAskRegenerate,
  onAskRevoke,
  onCancelConfirm,
  onConfirmRegenerate,
  onConfirmRevoke,
  onToggleActive,
  onStartRename,
  onRenameChange,
  onRenameCancel,
  onRenameSave,
}: TableCardProps) {
  const qrActive = table.qrStatus === "ACTIVE";

  return (
    <li
      className={cn(
        "flex flex-col gap-3 rounded-xl border bg-card p-4 transition-colors",
        selected && "border-primary ring-1 ring-primary/40",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <input
            type="checkbox"
            className="size-4 shrink-0 accent-primary"
            checked={selected}
            onChange={onToggleSelected}
            aria-label={`Pilih ${table.name}`}
          />
          {renaming ? (
            <Input
              value={renaming.value}
              autoFocus
              disabled={renaming.saving}
              maxLength={MAX_TABLE_NAME_LENGTH}
              onChange={(event) => onRenameChange(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") onRenameSave();
                if (event.key === "Escape") onRenameCancel();
              }}
              aria-label="Nama meja"
              className="h-7"
            />
          ) : (
            <span className="truncate text-sm font-medium">{table.name}</span>
          )}
        </div>

        <div className="flex shrink-0 flex-col items-end gap-1">
          <Badge variant={qrActive ? "secondary" : "destructive"}>
            {TABLE_QR_STATUS_LABELS[table.qrStatus]}
          </Badge>
          {!table.isActive ? <Badge variant="outline">Nonaktif</Badge> : null}
        </div>
      </div>

      <div className="flex items-center justify-center rounded-lg border bg-white p-3">
        {qrValue ? (
          <QRCodeSVG value={qrValue} size={104} level="M" marginSize={2} />
        ) : (
          <div className="flex h-[104px] flex-col items-center justify-center gap-1.5 px-2 text-center">
            <TriangleAlert
              className="size-4 text-muted-foreground"
              aria-hidden
            />
            <p className="text-xs text-muted-foreground">
              {qrActive ? "QR dibuat di perangkat lain." : "QR sudah dicabut."}
            </p>
          </div>
        )}
      </div>

      {renaming ? (
        <div className="flex items-center gap-2">
          <Button
            type="button"
            size="xs"
            disabled={renaming.saving}
            onClick={onRenameSave}
          >
            {renaming.saving ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : null}
            Simpan
          </Button>
          <Button
            type="button"
            size="xs"
            variant="ghost"
            disabled={renaming.saving}
            onClick={onRenameCancel}
          >
            Batal
          </Button>
        </div>
      ) : (
        <>
          {table.sessionId ? (
            <div className="flex flex-col gap-2 rounded-lg border bg-muted/30 p-2.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-medium">Sesi aktif</span>
                {table.participantCount > 0 ? (
                  <span className="flex items-center gap-1 text-xs text-muted-foreground">
                    <Users className="size-3.5" aria-hidden />
                    {table.participantCount} peserta
                  </span>
                ) : null}
              </div>

              <span className="text-xs text-muted-foreground">
                {table.sessionStartedAt
                  ? `Mulai ${formatDateTime(table.sessionStartedAt)}`
                  : "Sesi sedang berjalan"}
                {table.sessionExpiresAt
                  ? ` · berakhir ${formatDateTime(table.sessionExpiresAt)}`
                  : ""}
              </span>

              {canTransfer || canForceClose ? (
                <div className="flex flex-wrap items-center gap-1.5">
                  <Button
                    type="button"
                    size="xs"
                    variant="ghost"
                    disabled={busy}
                    onClick={onViewSession}
                  >
                    <Eye aria-hidden />
                    Lihat sesi
                  </Button>
                  {canTransfer ? (
                    <Button
                      type="button"
                      size="xs"
                      variant="outline"
                      disabled={busy}
                      onClick={onAskTransfer}
                    >
                      <ArrowRightLeft aria-hidden />
                      Pindahkan meja
                    </Button>
                  ) : null}
                  {canForceClose ? (
                    <Button
                      type="button"
                      size="xs"
                      variant="destructive"
                      disabled={busy}
                      onClick={onAskForceClose}
                    >
                      <Ban aria-hidden />
                      Tutup paksa
                    </Button>
                  ) : null}
                </div>
              ) : null}
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">
              Tersedia — belum ada sesi aktif.
            </p>
          )}

          {confirming ? (
            <div className="flex flex-wrap items-center gap-2 rounded-lg border border-destructive/40 bg-destructive/5 px-2 py-1.5 text-xs">
              <span>
                {confirming === "regenerate"
                  ? "QR lama langsung tidak berlaku."
                  : "QR ini akan berhenti berfungsi."}
              </span>
              <Button
                type="button"
                size="xs"
                variant="destructive"
                disabled={busy}
                onClick={
                  confirming === "regenerate"
                    ? onConfirmRegenerate
                    : onConfirmRevoke
                }
              >
                {busy ? (
                  <LoaderCircle className="animate-spin" aria-hidden />
                ) : null}
                {confirming === "regenerate" ? "Ya, regenerate" : "Ya, cabut"}
              </Button>
              <Button
                type="button"
                size="xs"
                variant="ghost"
                disabled={busy}
                onClick={onCancelConfirm}
              >
                Batal
              </Button>
            </div>
          ) : (
            <div className="flex flex-wrap items-center gap-1.5">
              <Button
                type="button"
                size="xs"
                variant="outline"
                disabled={!qrValue}
                onClick={onDownloadPng}
              >
                <Download aria-hidden />
                PNG
              </Button>
              <Button
                type="button"
                size="xs"
                variant="outline"
                disabled={!qrValue}
                onClick={onDownloadPdf}
              >
                <FileText aria-hidden />
                PDF
              </Button>
              <Button
                type="button"
                size="xs"
                variant="outline"
                disabled={!qrValue}
                onClick={onPrint}
              >
                <Printer aria-hidden />
                Cetak
              </Button>

              {canManage ? (
                <>
                  <Tooltip label="Ubah nama meja">
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      disabled={busy}
                      aria-label="Ubah nama meja"
                      onClick={onStartRename}
                    >
                      <Pencil aria-hidden />
                    </Button>
                  </Tooltip>
                  <Tooltip
                    label={
                      table.isActive ? "Nonaktifkan meja" : "Aktifkan meja"
                    }
                  >
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      disabled={busy}
                      aria-label={
                        table.isActive ? "Nonaktifkan meja" : "Aktifkan meja"
                      }
                      onClick={onToggleActive}
                    >
                      {busy ? (
                        <LoaderCircle className="animate-spin" aria-hidden />
                      ) : table.isActive ? (
                        <PowerOff aria-hidden />
                      ) : (
                        <Power aria-hidden />
                      )}
                    </Button>
                  </Tooltip>
                  <Tooltip label="Regenerate QR">
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      disabled={busy}
                      aria-label="Regenerate QR"
                      onClick={onAskRegenerate}
                    >
                      <RefreshCw aria-hidden />
                    </Button>
                  </Tooltip>
                  {qrActive ? (
                    <Tooltip label="Cabut QR">
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        disabled={busy}
                        aria-label="Cabut QR"
                        onClick={onAskRevoke}
                      >
                        <ShieldOff aria-hidden />
                      </Button>
                    </Tooltip>
                  ) : null}
                </>
              ) : null}
            </div>
          )}
        </>
      )}
    </li>
  );
}

/**
 * Read-only summary of a table's active dining session (ADR-030). Everything is
 * derived from the table row the dashboard already holds, so opening it makes no
 * request; closing or moving the session stays a separate, explicit action.
 */
function SessionDetailDialog({
  table,
  onClose,
}: {
  table: Table;
  onClose: () => void;
}) {
  return (
    <Modal
      open
      onClose={onClose}
      title="Detail sesi"
      description={table.name}
      size="sm"
      footer={
        <Button type="button" variant="ghost" onClick={onClose}>
          Tutup
        </Button>
      }
    >
      <dl className="grid grid-cols-[auto_1fr] items-baseline gap-x-4 gap-y-2 text-sm">
        <dt className="text-muted-foreground">Status</dt>
        <dd>Aktif</dd>
        <dt className="text-muted-foreground">Meja</dt>
        <dd className="truncate">{table.name}</dd>
        <dt className="text-muted-foreground">Mulai</dt>
        <dd>
          {table.sessionStartedAt
            ? formatDateTime(table.sessionStartedAt)
            : "—"}
        </dd>
        <dt className="text-muted-foreground">Berakhir</dt>
        <dd>
          {table.sessionExpiresAt
            ? formatDateTime(table.sessionExpiresAt)
            : "—"}
        </dd>
        <dt className="text-muted-foreground">Peserta</dt>
        <dd>
          {table.participantCount > 0
            ? `${table.participantCount} perangkat aktif`
            : "Belum ada peserta"}
        </dd>
        <dt className="text-muted-foreground">ID sesi</dt>
        <dd className="truncate font-mono text-xs text-muted-foreground">
          {table.sessionId}
        </dd>
      </dl>
    </Modal>
  );
}

/**
 * Move an ACTIVE session to another table of the same location (ADR-030). Only
 * this location's tables are offered, so a transfer can never cross locations;
 * tables that already have an ACTIVE session, or that are inactive, cannot be
 * picked. The API re-checks everything and answers a conflict with 409.
 */
function TransferSessionDialog({
  source,
  tables,
  busy,
  failure,
  onClose,
  onConfirm,
}: {
  source: Table;
  tables: Table[];
  busy: boolean;
  failure: { conflict: boolean; message: string } | null;
  onClose: () => void;
  onConfirm: (destinationTableId: string, reason: string) => void;
}) {
  const [destinationId, setDestinationId] = useState("");
  const [reason, setReason] = useState("");

  const destinations = tables.filter((table) => table.id !== source.id);

  return (
    <Modal
      open
      onClose={onClose}
      title="Pindahkan sesi meja"
      description={`Sesi aktif di ${source.name}`}
      footer={
        <>
          <Button
            type="button"
            variant="ghost"
            disabled={busy}
            onClick={onClose}
          >
            Batal
          </Button>
          <Button
            type="button"
            disabled={busy || destinationId === ""}
            onClick={() => onConfirm(destinationId, reason)}
          >
            {busy ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : null}
            Pindahkan sesi
          </Button>
        </>
      }
    >
      <p className="text-sm text-muted-foreground">
        Sesi berpindah ke meja lain di lokasi ini tanpa membuat sesi baru.
        Identitas peserta, keranjang, dan pesanan pelanggan tetap sama.
      </p>

      {failure ? (
        <Alert variant="destructive">
          <AlertTitle>
            {failure.conflict ? "Meja tujuan tidak tersedia" : "Tindakan gagal"}
          </AlertTitle>
          <AlertDescription>
            {failure.message}
            {failure.conflict
              ? " Tutup paksa sesi di meja tujuan terlebih dahulu, lalu ulangi pemindahan."
              : ""}
          </AlertDescription>
        </Alert>
      ) : null}

      {destinations.length === 0 ? (
        <p className="rounded-lg border border-dashed p-3 text-sm text-muted-foreground">
          Tidak ada meja lain di lokasi ini.
        </p>
      ) : (
        <div className="flex flex-col gap-1.5">
          <span className="text-xs font-medium text-muted-foreground">
            Meja tujuan
          </span>
          <ul className="flex flex-col gap-2">
            {destinations.map((table) => {
              const occupied = Boolean(table.sessionId);
              const disabled = occupied || !table.isActive;
              const note = !table.isActive
                ? "Meja nonaktif"
                : occupied
                  ? "Ada sesi aktif"
                  : "Tersedia";
              return (
                <li key={table.id}>
                  <button
                    type="button"
                    disabled={disabled}
                    aria-pressed={destinationId === table.id}
                    onClick={() => setDestinationId(table.id)}
                    className={cn(
                      "flex w-full items-center justify-between gap-3 rounded-lg border px-3 py-2 text-left transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
                      destinationId === table.id
                        ? "border-primary ring-1 ring-primary/40"
                        : "hover:border-foreground/20",
                      disabled && "cursor-not-allowed opacity-60",
                    )}
                  >
                    <span className="truncate text-sm font-medium">
                      {table.name}
                    </span>
                    <Badge variant={disabled ? "outline" : "secondary"}>
                      {note}
                    </Badge>
                  </button>
                </li>
              );
            })}
          </ul>
        </div>
      )}

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="transfer-reason">Alasan (opsional)</Label>
        <textarea
          id="transfer-reason"
          value={reason}
          rows={2}
          maxLength={MAX_SESSION_REASON_LENGTH}
          disabled={busy}
          placeholder="Mis. pelanggan pindah ke meja yang lebih besar"
          onChange={(event) => setReason(event.target.value)}
          className={REASON_FIELD_CLASS}
        />
      </div>
    </Modal>
  );
}

/**
 * Force-close an ACTIVE session a staff member has confirmed is empty. It is
 * deliberately guarded: a warning, a required reason, and an explicit
 * confirmation checkbox. Orders are never auto-cancelled and the history stays
 * (ADR-030).
 */
function ForceCloseSessionDialog({
  table,
  busy,
  error,
  onClose,
  onConfirm,
}: {
  table: Table;
  busy: boolean;
  error: string | null;
  onClose: () => void;
  onConfirm: (reason: string) => void;
}) {
  const [reason, setReason] = useState("");
  const [confirmed, setConfirmed] = useState(false);

  const ready = confirmed && reason.trim() !== "" && !busy;

  return (
    <Modal
      open
      onClose={onClose}
      title="Tutup paksa sesi"
      description={table.name}
      size="sm"
      footer={
        <>
          <Button
            type="button"
            variant="ghost"
            disabled={busy}
            onClick={onClose}
          >
            Batal
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={!ready}
            onClick={() => onConfirm(reason)}
          >
            {busy ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : null}
            Tutup paksa sesi
          </Button>
        </>
      }
    >
      <Alert variant="destructive">
        <AlertTitle>Sesi akan tidak berlaku</AlertTitle>
        <AlertDescription>
          Akses semua perangkat pada sesi ini langsung dicabut dan sesinya tidak
          dapat dipakai lagi. Pesanan yang sudah dibuat tetap tersimpan di
          riwayat transaksi dan tidak dibatalkan otomatis.
        </AlertDescription>
      </Alert>

      {error ? (
        <Alert variant="destructive">
          <AlertTitle>Tindakan gagal</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="force-close-reason">Alasan penutupan (wajib)</Label>
        <textarea
          id="force-close-reason"
          value={reason}
          rows={2}
          maxLength={MAX_SESSION_REASON_LENGTH}
          disabled={busy}
          placeholder="Mis. pelanggan sudah pergi dan meja kosong"
          onChange={(event) => setReason(event.target.value)}
          className={REASON_FIELD_CLASS}
        />
      </div>

      <label className="flex items-start gap-2 text-sm">
        <input
          type="checkbox"
          checked={confirmed}
          disabled={busy}
          onChange={(event) => setConfirmed(event.target.checked)}
          className="mt-0.5 size-4 shrink-0 accent-primary"
        />
        <span>
          Saya sudah memastikan meja ini benar-benar kosong dan tidak ada
          pelanggan yang masih memakai sesinya.
        </span>
      </label>
    </Modal>
  );
}

function CreateTableForm({
  locationId,
  onCreated,
}: {
  locationId: string;
  onCreated: (created: { id: string; qrToken?: string }) => void;
}) {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  function close() {
    setOpen(false);
    setName("");
    setError(null);
  }

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const trimmed = name.trim();
    if (!trimmed) {
      setError("Nama meja wajib diisi.");
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const created = await createTable(locationId, { name: trimmed });
      close();
      onCreated(created);
    } catch (cause) {
      setError(messageOf(cause, "Meja tidak dapat dibuat."));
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
        Tambah meja
      </button>
    );
  }

  return (
    <form
      onSubmit={handleSubmit}
      className="flex flex-col gap-3 rounded-xl border bg-card p-4"
    >
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm font-medium">Meja baru</span>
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
        <Label htmlFor="new-table-name">Nama meja</Label>
        <Input
          id="new-table-name"
          value={name}
          disabled={submitting}
          maxLength={MAX_TABLE_NAME_LENGTH}
          placeholder="Meja 05"
          onChange={(event) => setName(event.target.value)}
        />
      </div>

      {error ? <p className="text-xs text-destructive">{error}</p> : null}

      <Button type="submit" size="sm" disabled={submitting}>
        {submitting ? (
          <LoaderCircle className="animate-spin" aria-hidden />
        ) : null}
        Simpan
      </Button>
    </form>
  );
}
