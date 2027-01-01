"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  ArrowLeft,
  LoaderCircle,
  Pencil,
  ScrollText,
  Store,
  UsersRound,
} from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { Pill, type PillTone } from "@/components/dashboard/pill";
import { ConfirmDialog, Modal } from "@/components/platform/modal";
import {
  AccountStatusBadge,
  EmptyState,
  ErrorAlert,
  FormField,
  ROW_PILL_ERROR,
  ROW_PILL_NEUTRAL,
  ROW_PILL_TONAL,
  TenantStatusBadge,
  auditActionLabel,
} from "@/components/platform/platform-ui";
import { ApiError } from "@/lib/api/client";
import {
  fetchTenant,
  fetchTenantAuditLogs,
  updateTenant,
} from "@/lib/api/platform";
import {
  OUTLET_STATUS_LABELS,
  ROLE_LABELS,
  type AuditEntry,
  type AccountStatus,
  type OutletStatus,
  type TenantDetail,
} from "@/lib/api/types";
import { formatDate, formatDateTime } from "@/lib/format";

/**
 * Tenant detail (§3): business information, status, merchant accounts, outlets,
 * creation date, audit history, and the edit/status actions.
 */
export default function TenantDetailScreen() {
  const params = useParams<{ tenantId: string }>();
  const tenantId = typeof params?.tenantId === "string" ? params.tenantId : "";
  const toast = useToast();

  const [reloadToken, setReloadToken] = useState(0);

  const [editing, setEditing] = useState(false);
  const [confirmStatus, setConfirmStatus] = useState<AccountStatus | null>(
    null,
  );
  const [busy, setBusy] = useState(false);

  // Tagged result keyed by tenant/retry, so a status change shows the loading
  // state instead of stale data and no state is set synchronously in an effect.
  const scopeKey = `${tenantId}|${reloadToken}`;
  const [loaded, setLoaded] = useState<{
    key: string;
    detail: TenantDetail;
    audit: AuditEntry[];
  } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const data = loaded?.key === scopeKey ? loaded : null;
  const loading = tenantId !== "" && data === null && error === null;

  useEffect(() => {
    if (!tenantId) return;
    let cancelled = false;
    void (async () => {
      try {
        const [detail, audit] = await Promise.all([
          fetchTenant(tenantId),
          fetchTenantAuditLogs(tenantId, { page: 1 }),
        ]);
        if (cancelled) return;
        setLoaded({ key: scopeKey, detail, audit });
        setError(null);
      } catch (cause) {
        if (cancelled) return;
        setError(
          cause instanceof ApiError
            ? cause.message
            : "Detail tenant tidak dapat dimuat.",
        );
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [tenantId, scopeKey]);

  async function applyStatus(status: AccountStatus) {
    if (!data) return;
    setBusy(true);
    try {
      await updateTenant(data.detail.tenant.id, { status });
      if (status === "SUSPENDED") {
        toast.success("Tenant ditangguhkan", {
          description:
            "Pengguna merchant-nya tidak dapat mengakses operasi merchant.",
        });
      } else {
        toast.success("Tenant diaktifkan kembali.");
      }
      setConfirmStatus(null);
      setReloadToken((token) => token + 1);
    } catch (cause) {
      toast.error(
        cause instanceof ApiError
          ? cause.message
          : "Status tenant tidak dapat diubah.",
      );
      setConfirmStatus(null);
    } finally {
      setBusy(false);
    }
  }

  if (!tenantId) {
    return (
      <div className="flex flex-col gap-gutter-md">
        <BackLink />
        <ErrorAlert message="Tenant tidak valid." />
      </div>
    );
  }

  if (loading) {
    return (
      <div className="flex flex-col gap-gutter-md">
        <Skeleton className="h-9 w-64 rounded-md" />
        <Skeleton className="h-32 w-full rounded-md" />
        <Skeleton className="h-48 w-full rounded-md" />
      </div>
    );
  }

  if (error || !data) {
    return (
      <div className="flex flex-col gap-gutter-md">
        <BackLink />
        <ErrorAlert
          message={error ?? "Detail tenant tidak dapat dimuat."}
          onRetry={() => setReloadToken((token) => token + 1)}
        />
      </div>
    );
  }

  const { tenant, outlets, members } = data.detail;

  return (
    <>
      <section
        aria-label="Judul Tenant"
        className="flex flex-col gap-gutter-md"
      >
        <BackLink />

        <div className="flex flex-col gap-gutter-md sm:flex-row sm:items-center sm:justify-between">
          <div className="flex flex-col gap-gutter-xs">
            <h1 className="text-display-lg-mobile text-balance text-foreground lg:text-display-lg">
              {tenant.name}
            </h1>
            <p className="text-body-md text-muted-foreground tabular-nums">
              Slug {tenant.slug} · dibuat {formatDate(tenant.createdAt)}
            </p>
          </div>

          <div className="flex shrink-0 items-center gap-gutter-sm">
            <button
              type="button"
              onClick={() => setEditing(true)}
              className={ROW_PILL_NEUTRAL}
            >
              <Pencil className="size-4" aria-hidden />
              Ubah
            </button>
            {tenant.status === "ACTIVE" ? (
              <button
                type="button"
                onClick={() => setConfirmStatus("SUSPENDED")}
                className={ROW_PILL_ERROR}
              >
                Tangguhkan
              </button>
            ) : (
              <button
                type="button"
                onClick={() => setConfirmStatus("ACTIVE")}
                className={ROW_PILL_TONAL}
              >
                Aktifkan
              </button>
            )}
          </div>
        </div>
      </section>

      <section
        aria-label="Ringkasan Tenant"
        className="grid grid-cols-1 gap-gutter-md sm:grid-cols-3"
      >
        <div className="flex flex-col items-start gap-gutter-xs rounded-md bg-card p-gutter-lg shadow-sm">
          <span className="text-label-sm tracking-wide text-muted-foreground uppercase">
            Status
          </span>
          <TenantStatusBadge status={tenant.status} />
        </div>
        <div className="flex flex-col gap-gutter-xs rounded-md bg-card p-gutter-lg shadow-sm">
          <span className="text-label-sm tracking-wide text-muted-foreground uppercase">
            Outlet
          </span>
          <span className="text-headline-lg text-foreground tabular-nums">
            {tenant.outletCount}
          </span>
        </div>
        <div className="flex flex-col gap-gutter-xs rounded-md bg-card p-gutter-lg shadow-sm">
          <span className="text-label-sm tracking-wide text-muted-foreground uppercase">
            Akun Merchant
          </span>
          <span className="text-headline-lg text-foreground tabular-nums">
            {tenant.memberCount}
          </span>
        </div>
      </section>

      <section
        aria-label="Daftar Outlet"
        className="flex flex-col gap-gutter-sm rounded-md bg-card p-gutter-lg shadow-sm"
      >
        <h2 className="text-headline-md text-foreground">Outlet</h2>
        {outlets.length === 0 ? (
          <EmptyState
            icon={Store}
            title="Belum ada outlet"
            description="Outlet dibuat oleh pemilik tenant dari dashboard merchant."
          />
        ) : (
          <ul className="flex flex-col divide-y divide-border/40">
            {outlets.map((outlet) => (
              <li
                key={outlet.id}
                className="flex items-center justify-between gap-gutter-md py-gutter-sm first:pt-0 last:pb-0"
              >
                <span className="flex min-w-0 flex-col gap-gutter-xs">
                  <span className="truncate text-title-md text-foreground">
                    {outlet.name}
                  </span>
                  <span className="truncate text-body-sm text-muted-foreground">
                    {outlet.slug}
                  </span>
                </span>
                <Pill tone={outletTone(outlet.status)}>
                  {OUTLET_STATUS_LABELS[outlet.status]}
                </Pill>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section
        aria-label="Daftar Akun Merchant"
        className="flex flex-col gap-gutter-sm rounded-md bg-card p-gutter-lg shadow-sm"
      >
        <h2 className="text-headline-md text-foreground">Akun merchant</h2>
        {members.length === 0 ? (
          <EmptyState
            icon={UsersRound}
            title="Belum ada akun merchant"
            description="Tambahkan akun merchant untuk tenant ini."
          />
        ) : (
          <ul className="flex flex-col divide-y divide-border/40">
            {members.map((member) => (
              <li
                key={member.userId}
                className="flex flex-col gap-gutter-xs py-gutter-sm first:pt-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between"
              >
                <span className="flex min-w-0 flex-col gap-gutter-xs">
                  <span className="truncate text-title-md text-foreground">
                    {member.name}
                  </span>
                  <span className="truncate text-body-sm text-muted-foreground">
                    {member.email}
                  </span>
                </span>
                <span className="flex shrink-0 items-center gap-gutter-xs">
                  <Pill tone="neutral">{ROLE_LABELS[member.role]}</Pill>
                  <AccountStatusBadge status={member.userStatus} />
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section
        aria-label="Riwayat Audit Tenant"
        className="flex flex-col gap-gutter-md rounded-md bg-card p-gutter-lg shadow-sm"
      >
        <h2 className="text-headline-md text-foreground">Riwayat audit</h2>
        {data.audit.length === 0 ? (
          <EmptyState
            icon={ScrollText}
            title="Belum ada riwayat"
            description="Perubahan tenant akan tercatat di sini."
          />
        ) : (
          <ul className="flex flex-col divide-y divide-border/40">
            {data.audit.map((entry) => (
              <li
                key={entry.id}
                className="flex items-start justify-between gap-gutter-md py-gutter-sm first:pt-0 last:pb-0"
              >
                <span className="flex min-w-0 flex-col gap-gutter-xs">
                  <span className="truncate text-title-md text-foreground">
                    {auditActionLabel(entry.action)}
                  </span>
                  <span className="truncate text-body-sm text-muted-foreground">
                    {entry.actorEmail || "Sistem"}
                  </span>
                </span>
                <span className="shrink-0 text-body-sm text-muted-foreground tabular-nums">
                  {formatDateTime(entry.createdAt)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>

      {editing ? (
        <EditTenantDialog
          tenantId={tenant.id}
          initialName={tenant.name}
          onClose={() => setEditing(false)}
          onSaved={(name) => {
            setEditing(false);
            toast.success(`Nama tenant diubah ke "${name}".`);
            setReloadToken((token) => token + 1);
          }}
        />
      ) : null}

      <ConfirmDialog
        open={confirmStatus !== null}
        pending={busy}
        destructive={confirmStatus === "SUSPENDED"}
        title={
          confirmStatus === "SUSPENDED"
            ? "Tangguhkan tenant"
            : "Aktifkan tenant"
        }
        message={
          confirmStatus === "SUSPENDED"
            ? `Pengguna merchant "${tenant.name}" tidak akan dapat mengakses operasi merchant sampai tenant diaktifkan kembali. Data tenant tidak dihapus.`
            : `Aktifkan kembali "${tenant.name}"? Pengguna merchant-nya akan dapat mengakses operasi merchant lagi.`
        }
        confirmLabel={confirmStatus === "SUSPENDED" ? "Tangguhkan" : "Aktifkan"}
        onCancel={() => setConfirmStatus(null)}
        onConfirm={() => {
          if (confirmStatus) void applyStatus(confirmStatus);
        }}
      />
    </>
  );
}

/** Outlet statuses use the tonal/neutral pair from the platform design. */
function outletTone(status: OutletStatus): PillTone {
  return status === "ACTIVE" ? "tonal" : "neutral";
}

function BackLink() {
  return (
    <Link
      href="/platform/tenants"
      className="inline-flex w-fit items-center gap-gutter-xs text-label-md text-primary outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      <ArrowLeft className="size-4" aria-hidden />
      Kembali ke daftar tenant
    </Link>
  );
}

/**
 * Edits the tenant's business name. The slug is immutable. It is mounted only
 * while open, so it always starts from the current name.
 */
function EditTenantDialog({
  tenantId,
  initialName,
  onClose,
  onSaved,
}: {
  tenantId: string;
  initialName: string;
  onClose: () => void;
  onSaved: (name: string) => void;
}) {
  const toast = useToast();
  const [name, setName] = useState(initialName);
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;

    const trimmed = name.trim();
    if (!trimmed) {
      setError("Nama bisnis wajib diisi.");
      return;
    }
    if (trimmed === initialName) {
      onClose();
      return;
    }

    setError(null);
    setPending(true);
    try {
      const updated = await updateTenant(tenantId, { name: trimmed });
      onSaved(updated.name);
    } catch (cause) {
      toast.error(
        cause instanceof ApiError
          ? cause.message
          : "Perubahan tidak dapat disimpan.",
      );
      setPending(false);
    }
  }

  return (
    <Modal
      open
      onClose={onClose}
      title="Ubah tenant"
      description="Ubah nama bisnis tenant. Slug bersifat tetap."
      footer={
        <>
          <Button
            type="button"
            variant="ghost"
            onClick={onClose}
            disabled={pending}
            className="min-h-11 flex-1 rounded-full bg-card text-label-lg text-foreground shadow-sm hover:bg-muted"
          >
            Batal
          </Button>
          <Button
            type="submit"
            form="edit-tenant-form"
            disabled={pending}
            className="min-h-11 flex-1 rounded-full text-label-lg"
          >
            {pending ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : null}
            Simpan
          </Button>
        </>
      }
    >
      <form
        id="edit-tenant-form"
        onSubmit={handleSubmit}
        noValidate
        className="flex flex-col gap-gutter-md"
      >
        <FormField
          label="Nama bisnis"
          htmlFor="edit-tenant-name"
          error={error ?? undefined}
        >
          <Input
            id="edit-tenant-name"
            value={name}
            onChange={(event) => setName(event.target.value)}
            disabled={pending}
            aria-invalid={error ? true : undefined}
          />
        </FormField>
      </form>
    </Modal>
  );
}
