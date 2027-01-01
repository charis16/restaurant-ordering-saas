"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { Building2, LoaderCircle, Plus, Search } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { ConfirmDialog, Modal } from "@/components/platform/modal";
import {
  EmptyState,
  ErrorAlert,
  FormField,
  PRIMARY_PILL,
  PageHeader,
  Pagination,
  ROW_PILL_ERROR,
  ROW_PILL_NEUTRAL,
  ROW_PILL_TONAL,
  TenantStatusBadge,
} from "@/components/platform/platform-ui";
import { ApiError, type ApiErrorDetail } from "@/lib/api/client";
import {
  PLATFORM_PAGE_SIZE,
  createTenant,
  fetchTenants,
  updateTenant,
  type CreateTenantInput,
} from "@/lib/api/platform";
import type { AccountStatus, TenantSummary } from "@/lib/api/types";
import { formatDate } from "@/lib/format";

/** Tenant management listing with search, pagination, and actions (§3). */
export default function TenantsScreen() {
  const toast = useToast();
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const [reloadToken, setReloadToken] = useState(0);

  const [creating, setCreating] = useState(false);
  const [confirmTarget, setConfirmTarget] = useState<{
    tenant: TenantSummary;
    status: AccountStatus;
  } | null>(null);
  const [busy, setBusy] = useState(false);

  // Debounce the search box; a new search always restarts at page 1.
  useEffect(() => {
    const timer = setTimeout(() => {
      setSearch(query.trim());
      setPage(1);
    }, 300);
    return () => clearTimeout(timer);
  }, [query]);

  // Tagged result: a change to page/search/retry shows the loading state instead
  // of the previous list, without setting state synchronously in the effect.
  const scopeKey = `${page}|${search}|${reloadToken}`;
  const [loaded, setLoaded] = useState<{
    key: string;
    rows: TenantSummary[];
  } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const rows = loaded?.key === scopeKey ? loaded.rows : null;

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const tenants = await fetchTenants({ page, search });
        if (cancelled) return;
        setLoaded({ key: scopeKey, rows: tenants });
        setError(null);
      } catch (cause) {
        if (cancelled) return;
        setError(
          cause instanceof ApiError
            ? cause.message
            : "Daftar tenant tidak dapat dimuat.",
        );
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [page, search, scopeKey]);

  const searching = search.length > 0;
  const loading = rows === null && error === null;

  async function applyStatus(tenant: TenantSummary, status: AccountStatus) {
    setBusy(true);
    try {
      await updateTenant(tenant.id, { status });
      if (status === "SUSPENDED") {
        toast.success(`Tenant "${tenant.name}" ditangguhkan.`, {
          description:
            "Pengguna merchant-nya tidak dapat mengakses operasi merchant.",
        });
      } else {
        toast.success(`Tenant "${tenant.name}" diaktifkan kembali.`);
      }
      setConfirmTarget(null);
      setReloadToken((token) => token + 1);
    } catch (cause) {
      toast.error(
        cause instanceof ApiError
          ? cause.message
          : "Status tenant tidak dapat diubah.",
      );
      setConfirmTarget(null);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader
        title="Tenant"
        description="Kelola merchant tenant: buat, ubah, dan tangguhkan."
        action={
          <Button onClick={() => setCreating(true)} className={PRIMARY_PILL}>
            <Plus aria-hidden />
            Tenant baru
          </Button>
        }
      />

      <section
        aria-label="Daftar Tenant"
        className="flex flex-col gap-gutter-md rounded-md bg-card p-gutter-lg shadow-sm"
      >
        <div className="relative">
          <Search
            className="pointer-events-none absolute top-1/2 left-gutter-md size-4 -translate-y-1/2 text-muted-foreground"
            aria-hidden
          />
          <Input
            type="search"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Cari nama atau slug"
            aria-label="Cari tenant"
            className="min-h-10 rounded-full border-transparent bg-background pr-gutter-md pl-10"
          />
        </div>

        {loading ? (
          <ListSkeleton />
        ) : error ? (
          <ErrorAlert
            message={error}
            onRetry={() => setReloadToken((token) => token + 1)}
          />
        ) : rows && rows.length === 0 ? (
          <EmptyState
            icon={Building2}
            title={searching ? "Tidak ada tenant" : "Belum ada tenant"}
            description={
              searching
                ? "Tidak ada tenant yang cocok dengan pencarian Anda."
                : "Buat tenant pertama untuk mengonboarding merchant."
            }
          />
        ) : rows ? (
          <ul className="divide-y divide-border/40">
            {rows.map((tenant) => (
              <li
                key={tenant.id}
                className="flex flex-col gap-gutter-md py-gutter-md first:pt-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between"
              >
                <div className="flex min-w-0 flex-col gap-gutter-xs">
                  <span className="flex flex-wrap items-center gap-gutter-sm">
                    <Link
                      href={`/platform/tenants/${encodeURIComponent(tenant.id)}`}
                      className="truncate text-title-md text-foreground hover:text-primary"
                    >
                      {tenant.name}
                    </Link>
                    <TenantStatusBadge status={tenant.status} />
                  </span>
                  <span className="truncate text-body-sm text-muted-foreground tabular-nums">
                    {tenant.slug} · {tenant.outletCount} outlet ·{" "}
                    {tenant.memberCount} akun merchant · dibuat{" "}
                    {formatDate(tenant.createdAt)}
                  </span>
                </div>

                <div className="flex shrink-0 items-center gap-gutter-sm">
                  <Link
                    href={`/platform/tenants/${encodeURIComponent(tenant.id)}`}
                    className={ROW_PILL_NEUTRAL}
                  >
                    Detail
                  </Link>
                  {tenant.status === "ACTIVE" ? (
                    <button
                      type="button"
                      onClick={() =>
                        setConfirmTarget({ tenant, status: "SUSPENDED" })
                      }
                      className={ROW_PILL_ERROR}
                    >
                      Tangguhkan
                    </button>
                  ) : (
                    <button
                      type="button"
                      onClick={() =>
                        setConfirmTarget({ tenant, status: "ACTIVE" })
                      }
                      className={ROW_PILL_TONAL}
                    >
                      Aktifkan
                    </button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        ) : null}

        {rows && (rows.length > 0 || page > 1) ? (
          <Pagination
            page={page}
            hasNext={rows.length === PLATFORM_PAGE_SIZE}
            onPrev={() => setPage((value) => Math.max(1, value - 1))}
            onNext={() => setPage((value) => value + 1)}
          />
        ) : null}
      </section>

      {creating ? (
        <CreateTenantDialog
          onClose={() => setCreating(false)}
          onCreated={(name) => {
            setCreating(false);
            toast.success(
              `Tenant "${name}" beserta akun Merchant Admin-nya berhasil dibuat.`,
            );
            setPage(1);
            setReloadToken((token) => token + 1);
          }}
        />
      ) : null}

      <ConfirmDialog
        open={confirmTarget !== null}
        pending={busy}
        destructive={confirmTarget?.status === "SUSPENDED"}
        title={
          confirmTarget?.status === "SUSPENDED"
            ? "Tangguhkan tenant"
            : "Aktifkan tenant"
        }
        message={
          confirmTarget?.status === "SUSPENDED"
            ? `Pengguna merchant "${confirmTarget?.tenant.name}" tidak akan dapat mengakses operasi merchant sampai tenant diaktifkan kembali. Data tenant tidak dihapus.`
            : `Aktifkan kembali "${confirmTarget?.tenant.name}"? Pengguna merchant-nya akan dapat mengakses operasi merchant lagi.`
        }
        confirmLabel={
          confirmTarget?.status === "SUSPENDED" ? "Tangguhkan" : "Aktifkan"
        }
        onCancel={() => setConfirmTarget(null)}
        onConfirm={() => {
          if (confirmTarget) {
            void applyStatus(confirmTarget.tenant, confirmTarget.status);
          }
        }}
      />
    </>
  );
}

function ListSkeleton() {
  return (
    <div className="flex flex-col gap-gutter-md">
      <Skeleton className="h-12 w-full rounded-md" />
      <Skeleton className="h-12 w-full rounded-md" />
      <Skeleton className="h-12 w-full rounded-md" />
    </div>
  );
}

type TenantField = keyof CreateTenantInput;

const EMPTY_FORM: CreateTenantInput = {
  name: "",
  slug: "",
  ownerName: "",
  ownerEmail: "",
  ownerPassword: "",
};

/**
 * Creates a tenant, its first Merchant Admin, the membership, and the OWNER
 * permissions in one atomic API call. A failed creation leaves no partial data.
 * It is mounted only while open, so its form always starts blank.
 */
function CreateTenantDialog({
  onClose,
  onCreated,
}: {
  onClose: () => void;
  onCreated: (tenantName: string) => void;
}) {
  const toast = useToast();
  const [form, setForm] = useState<CreateTenantInput>(EMPTY_FORM);
  const [slugTouched, setSlugTouched] = useState(false);
  const [errors, setErrors] = useState<Partial<Record<TenantField, string>>>(
    {},
  );
  const [pending, setPending] = useState(false);

  function setField(field: TenantField, value: string) {
    setForm((previous) => {
      const next = { ...previous, [field]: value };
      if (field === "name" && !slugTouched) next.slug = slugify(value);
      return next;
    });
  }

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;

    const validation = validateTenantForm(form);
    if (Object.keys(validation).length > 0) {
      setErrors(validation);
      return;
    }

    setErrors({});
    setPending(true);
    try {
      const tenant = await createTenant(form);
      onCreated(tenant.name);
    } catch (cause) {
      if (cause instanceof ApiError) {
        const { form: formError, ...fields } = mapFieldErrors(
          cause.details,
          cause.message,
        );
        if (formError) toast.error(formError);
        setErrors(fields);
      } else {
        toast.error("Tenant tidak dapat dibuat. Coba lagi.");
      }
      setPending(false);
    }
  }

  return (
    <Modal
      open
      onClose={onClose}
      title="Tenant baru"
      description="Membuat tenant, akun Merchant Admin pertama, dan keanggotaannya sekaligus."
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
            form="create-tenant-form"
            disabled={pending}
            className="min-h-11 flex-1 rounded-full text-label-lg"
          >
            {pending ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : null}
            Buat tenant
          </Button>
        </>
      }
    >
      <form
        id="create-tenant-form"
        onSubmit={handleSubmit}
        noValidate
        className="flex flex-col gap-gutter-md"
      >
        <FormField
          label="Nama bisnis"
          htmlFor="tenant-name"
          error={errors.name}
        >
          <Input
            id="tenant-name"
            value={form.name}
            onChange={(event) => setField("name", event.target.value)}
            disabled={pending}
            aria-invalid={errors.name ? true : undefined}
            placeholder="Warung Nusantara"
          />
        </FormField>

        <FormField
          label="Slug"
          htmlFor="tenant-slug"
          error={errors.slug}
          hint="Huruf kecil, angka, dan tanda hubung."
        >
          <Input
            id="tenant-slug"
            value={form.slug}
            onChange={(event) => {
              setSlugTouched(true);
              setField("slug", event.target.value);
            }}
            disabled={pending}
            aria-invalid={errors.slug ? true : undefined}
            placeholder="warung-nusantara"
          />
        </FormField>

        <div className="flex flex-col gap-gutter-md rounded-md bg-background p-gutter-md">
          <span className="text-label-sm tracking-wide text-muted-foreground uppercase">
            Merchant Admin pertama
          </span>
          <FormField
            label="Nama"
            htmlFor="tenant-owner-name"
            error={errors.ownerName}
          >
            <Input
              id="tenant-owner-name"
              value={form.ownerName}
              onChange={(event) => setField("ownerName", event.target.value)}
              disabled={pending}
              aria-invalid={errors.ownerName ? true : undefined}
              placeholder="Budi Santoso"
            />
          </FormField>
          <FormField
            label="Email"
            htmlFor="tenant-owner-email"
            error={errors.ownerEmail}
          >
            <Input
              id="tenant-owner-email"
              type="email"
              autoComplete="off"
              value={form.ownerEmail}
              onChange={(event) => setField("ownerEmail", event.target.value)}
              disabled={pending}
              aria-invalid={errors.ownerEmail ? true : undefined}
              placeholder="owner@warung.com"
            />
          </FormField>
          <FormField
            label="Password awal"
            htmlFor="tenant-owner-password"
            error={errors.ownerPassword}
            hint="Minimal 8 karakter."
          >
            <Input
              id="tenant-owner-password"
              type="password"
              autoComplete="new-password"
              value={form.ownerPassword}
              onChange={(event) =>
                setField("ownerPassword", event.target.value)
              }
              disabled={pending}
              aria-invalid={errors.ownerPassword ? true : undefined}
            />
          </FormField>
        </div>
      </form>
    </Modal>
  );
}

function slugify(value: string): string {
  return value
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 63);
}

function validateTenantForm(
  form: CreateTenantInput,
): Partial<Record<TenantField, string>> {
  const errors: Partial<Record<TenantField, string>> = {};
  if (!form.name.trim()) errors.name = "Nama bisnis wajib diisi.";
  if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(form.slug)) {
    errors.slug = "Gunakan huruf kecil, angka, dan tanda hubung.";
  }
  if (!form.ownerName.trim()) errors.ownerName = "Nama wajib diisi.";
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(form.ownerEmail.trim())) {
    errors.ownerEmail = "Format email tidak valid.";
  }
  if (form.ownerPassword.length < 8) {
    errors.ownerPassword = "Password minimal 8 karakter.";
  }
  return errors;
}

function mapFieldErrors(
  details: ApiErrorDetail[],
  fallback: string,
): Partial<Record<TenantField | "form", string>> {
  const errors: Partial<Record<TenantField | "form", string>> = {};
  const known: TenantField[] = [
    "name",
    "slug",
    "ownerName",
    "ownerEmail",
    "ownerPassword",
  ];
  for (const detail of details) {
    if (detail.field && known.includes(detail.field as TenantField)) {
      errors[detail.field as TenantField] = detail.issue;
    }
  }
  if (Object.keys(errors).length === 0) errors.form = fallback;
  return errors;
}
