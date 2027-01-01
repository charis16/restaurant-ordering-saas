"use client";

import { useEffect, useState } from "react";
import { KeyRound, LoaderCircle, Plus, Search, UsersRound } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { Pill } from "@/components/dashboard/pill";
import { ConfirmDialog, Modal } from "@/components/platform/modal";
import {
  AccountStatusBadge,
  EmptyState,
  ErrorAlert,
  FormField,
  PRIMARY_PILL,
  PageHeader,
  Pagination,
  ROW_PILL_ERROR,
  ROW_PILL_NEUTRAL,
  ROW_PILL_TONAL,
} from "@/components/platform/platform-ui";
import { ApiError, type ApiErrorDetail } from "@/lib/api/client";
import {
  PLATFORM_PAGE_SIZE,
  createMerchantAccount,
  fetchMerchantAccount,
  fetchMerchantAccounts,
  fetchTenants,
  resetMerchantPassword,
  updateMerchantAccountStatus,
  type CreateMerchantAccountInput,
} from "@/lib/api/platform";
import {
  ROLE_LABELS,
  type AccountStatus,
  type MembershipRole,
  type MerchantAccount,
  type MerchantAccountDetail,
} from "@/lib/api/types";
import { formatDate } from "@/lib/format";

/**
 * Merchant account management across tenants (§4). Every row is one tenant
 * membership, so a merchant account is never global and can never grant access
 * to another tenant. Passwords and hashes are never read back from the API.
 */
export default function MerchantAccountsScreen() {
  const toast = useToast();
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const [reloadToken, setReloadToken] = useState(0);

  const [creating, setCreating] = useState(false);
  const [detailId, setDetailId] = useState<string | null>(null);
  const [confirmTarget, setConfirmTarget] = useState<{
    account: MerchantAccount;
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
    rows: MerchantAccount[];
  } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const rows = loaded?.key === scopeKey ? loaded.rows : null;

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const accounts = await fetchMerchantAccounts({ page, search });
        if (cancelled) return;
        setLoaded({ key: scopeKey, rows: accounts });
        setError(null);
      } catch (cause) {
        if (cancelled) return;
        setError(
          cause instanceof ApiError
            ? cause.message
            : "Daftar akun merchant tidak dapat dimuat.",
        );
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [page, search, scopeKey]);

  const searching = search.length > 0;
  const loading = rows === null && error === null;

  async function applyStatus(account: MerchantAccount, status: AccountStatus) {
    setBusy(true);
    try {
      await updateMerchantAccountStatus(account.userId, status);
      if (status === "SUSPENDED") {
        toast.success(`Akun ${account.email} dinonaktifkan.`, {
          description: "Akun ini tidak dapat masuk sampai diaktifkan kembali.",
        });
      } else {
        toast.success(`Akun ${account.email} diaktifkan kembali.`);
      }
      setConfirmTarget(null);
      setReloadToken((token) => token + 1);
    } catch (cause) {
      toast.error(
        cause instanceof ApiError
          ? cause.message
          : "Status akun tidak dapat diubah.",
      );
      setConfirmTarget(null);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader
        title="Akun Merchant"
        description="Kelola akun merchant di seluruh tenant."
        action={
          <Button onClick={() => setCreating(true)} className={PRIMARY_PILL}>
            <Plus aria-hidden />
            Akun baru
          </Button>
        }
      />

      <section
        aria-label="Daftar Akun Merchant"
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
            placeholder="Cari nama atau email"
            aria-label="Cari akun merchant"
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
            icon={UsersRound}
            title={searching ? "Tidak ada akun" : "Belum ada akun merchant"}
            description={
              searching
                ? "Tidak ada akun yang cocok dengan pencarian Anda."
                : "Buat akun merchant untuk salah satu tenant."
            }
          />
        ) : rows ? (
          <ul className="flex flex-col divide-y divide-border/40">
            {rows.map((account) => (
              <li
                key={`${account.userId}-${account.tenantId}`}
                className="flex flex-col gap-gutter-md py-gutter-md first:pt-0 last:pb-0 md:flex-row md:items-center md:justify-between"
              >
                <div className="flex min-w-0 flex-col gap-gutter-xs">
                  <span className="flex flex-wrap items-center gap-gutter-sm">
                    <span className="truncate text-title-md text-foreground">
                      {account.name}
                    </span>
                    <AccountStatusBadge status={account.userStatus} />
                    <Pill tone="neutral">{ROLE_LABELS[account.role]}</Pill>
                  </span>
                  <span className="truncate text-body-sm text-muted-foreground tabular-nums">
                    {account.email} · {account.tenantName} · dibuat{" "}
                    {formatDate(account.createdAt)}
                  </span>
                </div>

                <div className="flex shrink-0 items-center gap-gutter-sm">
                  <button
                    type="button"
                    onClick={() => setDetailId(account.userId)}
                    className={ROW_PILL_NEUTRAL}
                  >
                    Detail
                  </button>
                  {account.userStatus === "ACTIVE" ? (
                    <button
                      type="button"
                      onClick={() =>
                        setConfirmTarget({ account, status: "SUSPENDED" })
                      }
                      className={ROW_PILL_ERROR}
                    >
                      Nonaktifkan
                    </button>
                  ) : (
                    <button
                      type="button"
                      onClick={() =>
                        setConfirmTarget({ account, status: "ACTIVE" })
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
        <CreateAccountDialog
          onClose={() => setCreating(false)}
          onCreated={(email, tenantName) => {
            setCreating(false);
            toast.success(
              `Akun merchant ${email} ditambahkan ke tenant "${tenantName}".`,
            );
            setPage(1);
            setReloadToken((token) => token + 1);
          }}
        />
      ) : null}

      {detailId ? (
        <AccountDetailDialog
          userId={detailId}
          onClose={() => setDetailId(null)}
          onReset={(email) =>
            toast.success(
              `Password akun ${email} berhasil direset dan sesi lamanya dicabut.`,
            )
          }
        />
      ) : null}

      <ConfirmDialog
        open={confirmTarget !== null}
        pending={busy}
        destructive={confirmTarget?.status === "SUSPENDED"}
        title={
          confirmTarget?.status === "SUSPENDED"
            ? "Nonaktifkan akun"
            : "Aktifkan akun"
        }
        message={
          confirmTarget?.status === "SUSPENDED"
            ? `Akun "${confirmTarget?.account.email}" tidak akan dapat masuk sampai diaktifkan kembali.`
            : `Aktifkan kembali "${confirmTarget?.account.email}"?`
        }
        confirmLabel={
          confirmTarget?.status === "SUSPENDED" ? "Nonaktifkan" : "Aktifkan"
        }
        onCancel={() => setConfirmTarget(null)}
        onConfirm={() => {
          if (confirmTarget) {
            void applyStatus(confirmTarget.account, confirmTarget.status);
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

type TenantOption = { id: string; name: string };

type AccountField = keyof CreateMerchantAccountInput;

const EMPTY_FORM: CreateMerchantAccountInput = {
  tenantId: "",
  name: "",
  email: "",
  password: "",
  role: "MANAGER",
};

/**
 * Adds a merchant user to an existing tenant. The tenant comes from a select of
 * real tenants, and the API re-validates the tenant and membership server-side.
 * It is mounted only while open, so its form always starts blank.
 */
function CreateAccountDialog({
  onClose,
  onCreated,
}: {
  onClose: () => void;
  onCreated: (email: string, tenantName: string) => void;
}) {
  const toast = useToast();
  const [form, setForm] = useState<CreateMerchantAccountInput>(EMPTY_FORM);
  const [tenants, setTenants] = useState<TenantOption[] | null>(null);
  const [tenantError, setTenantError] = useState<string | null>(null);
  const [errors, setErrors] = useState<Partial<Record<AccountField, string>>>(
    {},
  );
  const [pending, setPending] = useState(false);

  useEffect(() => {
    let cancelled = false;
    fetchTenants({ limit: 100 })
      .then((result) => {
        if (cancelled) return;
        setTenants(
          result.map((tenant) => ({ id: tenant.id, name: tenant.name })),
        );
      })
      .catch(() => {
        if (!cancelled) setTenantError("Daftar tenant tidak dapat dimuat.");
      });
    return () => {
      cancelled = true;
    };
  }, []);

  function setField(field: AccountField, value: string) {
    setForm((previous) => ({ ...previous, [field]: value }));
  }

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;

    const validation = validateAccountForm(form);
    if (Object.keys(validation).length > 0) {
      setErrors(validation);
      return;
    }

    setErrors({});
    setPending(true);
    try {
      const account = await createMerchantAccount(form);
      onCreated(account.email, account.tenantName);
    } catch (cause) {
      if (cause instanceof ApiError) {
        const { form: formError, ...fields } = mapFieldErrors(
          cause.details,
          cause.message,
        );
        if (formError) toast.error(formError);
        setErrors(fields);
      } else {
        toast.error("Akun tidak dapat dibuat. Coba lagi.");
      }
      setPending(false);
    }
  }

  return (
    <Modal
      open
      onClose={onClose}
      title="Akun merchant baru"
      description="Tambahkan akun merchant ke salah satu tenant."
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
            form="create-account-form"
            disabled={pending}
            className="min-h-11 flex-1 rounded-full text-label-lg"
          >
            {pending ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : null}
            Buat akun
          </Button>
        </>
      }
    >
      <form
        id="create-account-form"
        onSubmit={handleSubmit}
        noValidate
        className="flex flex-col gap-gutter-md"
      >
        <FormField
          label="Tenant"
          htmlFor="account-tenant"
          error={errors.tenantId}
        >
          <Select
            id="account-tenant"
            value={form.tenantId}
            onChange={(event) => setField("tenantId", event.target.value)}
            disabled={pending || tenants === null}
            aria-invalid={errors.tenantId ? true : undefined}
          >
            <option value="">
              {tenants === null ? "Memuat tenant…" : "Pilih tenant"}
            </option>
            {tenants?.map((tenant) => (
              <option key={tenant.id} value={tenant.id}>
                {tenant.name}
              </option>
            ))}
          </Select>
          {tenantError ? (
            <p className="text-body-sm text-destructive">{tenantError}</p>
          ) : null}
        </FormField>

        <FormField label="Nama" htmlFor="account-name" error={errors.name}>
          <Input
            id="account-name"
            value={form.name}
            onChange={(event) => setField("name", event.target.value)}
            disabled={pending}
            aria-invalid={errors.name ? true : undefined}
            placeholder="Budi Santoso"
          />
        </FormField>

        <FormField label="Email" htmlFor="account-email" error={errors.email}>
          <Input
            id="account-email"
            type="email"
            autoComplete="off"
            value={form.email}
            onChange={(event) => setField("email", event.target.value)}
            disabled={pending}
            aria-invalid={errors.email ? true : undefined}
            placeholder="kasir@warung.com"
          />
        </FormField>

        <FormField label="Peran" htmlFor="account-role" error={errors.role}>
          <Select
            id="account-role"
            value={form.role}
            onChange={(event) => setField("role", event.target.value)}
            disabled={pending}
            aria-invalid={errors.role ? true : undefined}
          >
            <option value="OWNER">Owner</option>
            <option value="MANAGER">Manager</option>
            <option value="STAFF">Staff</option>
          </Select>
        </FormField>

        <FormField
          label="Password awal"
          htmlFor="account-password"
          error={errors.password}
          hint="Minimal 8 karakter. Kosongkan bila email sudah terdaftar."
        >
          <Input
            id="account-password"
            type="password"
            autoComplete="new-password"
            value={form.password}
            onChange={(event) => setField("password", event.target.value)}
            disabled={pending}
            aria-invalid={errors.password ? true : undefined}
          />
        </FormField>
      </form>
    </Modal>
  );
}

/**
 * Detail of one merchant account: its tenant memberships and outlet access
 * grants, plus the password-reset action (a new password is set and all existing
 * sessions are revoked). Mounted only while a user is selected.
 */
function AccountDetailDialog({
  userId,
  onClose,
  onReset,
}: {
  userId: string;
  onClose: () => void;
  onReset: (email: string) => void;
}) {
  const [detail, setDetail] = useState<MerchantAccountDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [resetting, setResetting] = useState(false);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const result = await fetchMerchantAccount(userId);
        if (!cancelled) setDetail(result);
      } catch (cause) {
        if (cancelled) return;
        setError(
          cause instanceof ApiError
            ? cause.message
            : "Detail akun tidak dapat dimuat.",
        );
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [userId]);

  return (
    <>
      <Modal
        open={!resetting}
        onClose={onClose}
        title="Detail akun merchant"
        footer={
          <>
            <Button
              type="button"
              variant="ghost"
              onClick={onClose}
              className="min-h-11 flex-1 rounded-full bg-card text-label-lg text-foreground shadow-sm hover:bg-muted"
            >
              Tutup
            </Button>
            <Button
              type="button"
              onClick={() => setResetting(true)}
              disabled={detail === null}
              className="min-h-11 flex-1 rounded-full text-label-lg"
            >
              <KeyRound aria-hidden />
              Reset password
            </Button>
          </>
        }
      >
        {error ? (
          <ErrorAlert message={error} />
        ) : detail === null ? (
          <div className="flex flex-col gap-gutter-md">
            <Skeleton className="h-6 w-40 rounded-md" />
            <Skeleton className="h-20 w-full rounded-md" />
          </div>
        ) : (
          <div className="flex flex-col gap-gutter-lg">
            <div className="flex flex-col gap-gutter-xs">
              <span className="text-title-md text-foreground">
                {detail.name}
              </span>
              <span className="text-body-sm text-muted-foreground">
                {detail.email}
              </span>
              <span className="flex items-center gap-gutter-sm pt-gutter-xs">
                <AccountStatusBadge status={detail.userStatus} />
                <span className="text-body-sm text-muted-foreground tabular-nums">
                  Dibuat {formatDate(detail.createdAt)}
                </span>
              </span>
            </div>

            <section className="flex flex-col gap-gutter-sm">
              <span className="text-label-sm tracking-wide text-muted-foreground uppercase">
                Keanggotaan tenant
              </span>
              {detail.tenantMemberships.length === 0 ? (
                <p className="text-body-sm text-muted-foreground">
                  Tidak ada keanggotaan tenant.
                </p>
              ) : (
                <ul className="flex flex-col divide-y divide-border/40 rounded-md bg-background">
                  {detail.tenantMemberships.map((membership) => (
                    <li
                      key={membership.tenantId}
                      className="flex items-center justify-between gap-gutter-sm px-gutter-md py-gutter-sm"
                    >
                      <span className="min-w-0 truncate text-title-md text-foreground">
                        {membership.tenantName}
                      </span>
                      <span className="flex shrink-0 items-center gap-gutter-xs">
                        <Pill tone="neutral">
                          {ROLE_LABELS[membership.role]}
                        </Pill>
                        <Pill
                          tone={
                            membership.status === "ACTIVE" ? "tonal" : "neutral"
                          }
                        >
                          {membership.status === "ACTIVE"
                            ? "Aktif"
                            : "Nonaktif"}
                        </Pill>
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </section>

            <section className="flex flex-col gap-gutter-sm">
              <span className="text-label-sm tracking-wide text-muted-foreground uppercase">
                Akses outlet
              </span>
              {detail.outletMemberships.length === 0 ? (
                <p className="text-body-sm text-muted-foreground">
                  Belum ada akses outlet.
                </p>
              ) : (
                <ul className="flex flex-col divide-y divide-border/40 rounded-md bg-background">
                  {detail.outletMemberships.map((grant) => (
                    <li
                      key={grant.outletId}
                      className="flex items-center justify-between gap-gutter-sm px-gutter-md py-gutter-sm"
                    >
                      <span className="min-w-0 truncate text-title-md text-foreground">
                        {grant.outletName}
                      </span>
                      <span className="shrink-0 text-body-sm text-muted-foreground">
                        {grant.tenantName}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </div>
        )}
      </Modal>

      {resetting ? (
        <ResetPasswordDialog
          userId={userId}
          email={detail?.email ?? ""}
          onCancel={() => setResetting(false)}
          onDone={() => {
            onClose();
            if (detail) onReset(detail.email);
          }}
        />
      ) : null}
    </>
  );
}

/** Sets a new password for a merchant account; existing sessions are revoked. */
function ResetPasswordDialog({
  userId,
  email,
  onCancel,
  onDone,
}: {
  userId: string;
  email: string;
  onCancel: () => void;
  onDone: () => void;
}) {
  const toast = useToast();
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;

    if (password.length < 8) {
      setError("Password minimal 8 karakter.");
      return;
    }

    setError(null);
    setPending(true);
    try {
      await resetMerchantPassword(userId, password);
      onDone();
    } catch (cause) {
      toast.error(
        cause instanceof ApiError
          ? cause.message
          : "Password tidak dapat direset.",
      );
      setPending(false);
    }
  }

  return (
    <Modal
      open
      onClose={onCancel}
      title="Reset password"
      description={`Tetapkan password baru untuk ${email}. Sesi lama akun ini akan dicabut.`}
      size="sm"
      footer={
        <>
          <Button
            type="button"
            variant="ghost"
            onClick={onCancel}
            disabled={pending}
            className="min-h-11 flex-1 rounded-full bg-card text-label-lg text-foreground shadow-sm hover:bg-muted"
          >
            Batal
          </Button>
          <Button
            type="submit"
            form="reset-password-form"
            disabled={pending}
            className="min-h-11 flex-1 rounded-full text-label-lg"
          >
            {pending ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : null}
            Reset
          </Button>
        </>
      }
    >
      <form id="reset-password-form" onSubmit={handleSubmit} noValidate>
        <FormField
          label="Password baru"
          htmlFor="reset-password"
          error={error ?? undefined}
          hint="Minimal 8 karakter."
        >
          <Input
            id="reset-password"
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            disabled={pending}
            aria-invalid={error ? true : undefined}
          />
        </FormField>
      </form>
    </Modal>
  );
}

function validateAccountForm(
  form: CreateMerchantAccountInput,
): Partial<Record<AccountField, string>> {
  const errors: Partial<Record<AccountField, string>> = {};
  if (!form.tenantId) errors.tenantId = "Pilih tenant.";
  if (!form.name.trim()) errors.name = "Nama wajib diisi.";
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(form.email.trim())) {
    errors.email = "Format email tidak valid.";
  }
  const role: MembershipRole = form.role;
  if (!["OWNER", "MANAGER", "STAFF"].includes(role)) {
    errors.role = "Pilih peran yang valid.";
  }
  if (form.password && form.password.length < 8) {
    errors.password = "Password minimal 8 karakter.";
  }
  return errors;
}

function mapFieldErrors(
  details: ApiErrorDetail[],
  fallback: string,
): Partial<Record<AccountField | "form", string>> {
  const errors: Partial<Record<AccountField | "form", string>> = {};
  const known: AccountField[] = [
    "tenantId",
    "name",
    "email",
    "password",
    "role",
  ];
  for (const detail of details) {
    if (detail.field && known.includes(detail.field as AccountField)) {
      errors[detail.field as AccountField] = detail.issue;
    }
  }
  if (Object.keys(errors).length === 0) errors.form = fallback;
  return errors;
}
