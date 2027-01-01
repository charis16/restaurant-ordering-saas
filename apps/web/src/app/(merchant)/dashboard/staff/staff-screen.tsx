"use client";

import { useCallback, useEffect, useState } from "react";
import {
  LoaderCircle,
  RefreshCw,
  Send,
  ShieldCheck,
  UserPlus,
} from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { Pill, type PillTone } from "@/components/dashboard/pill";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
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
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import { createMember, fetchMembers, updateMember } from "@/lib/api/merchant";
import {
  ACCOUNT_STATUS_LABELS,
  ROLE_LABELS,
  type MembershipRole,
  type MerchantMember,
} from "@/lib/api/types";
import { formatDate } from "@/lib/format";

/**
 * Staff & access (API.md §4). An Owner invites members, assigns roles and
 * activates/deactivates accounts; the API is the authority — it refuses to touch
 * another tenant's members and to remove or deactivate the last active Owner
 * (409). Buttons are hidden by permission, never trusted for authorization.
 */

const ROLES: MembershipRole[] = ["OWNER", "MANAGER", "STAFF"];

type MembersState = { members: MerchantMember[] };

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

/** Role → pill emphasis: Owner stands out, the rest are settled. */
function rolePill(role: MembershipRole): PillTone {
  return role === "OWNER" ? "tonal" : "neutral";
}

export default function StaffScreen() {
  const { user, activeTenantId, membership, can } = useSession();
  const canView = can("member:view");
  const canManage = can("member:manage");

  const [loaded, setLoaded] = useState<{
    key: string;
    data: MembersState;
  } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [reloadToken, setReloadToken] = useState(0);
  const [busyUserId, setBusyUserId] = useState<string | null>(null);
  const toast = useToast();

  const scopeKey = `${activeTenantId ?? ""}|${canView}`;
  const data = loaded?.key === scopeKey ? loaded.data : null;
  const initialLoading = data === null && error === null;

  useEffect(() => {
    if (!activeTenantId || !canView) return;

    let cancelled = false;
    const key = scopeKey;

    void (async () => {
      try {
        const members = await fetchMembers();
        if (cancelled) return;
        setLoaded({ key, data: { members } });
        setError(null);
      } catch (cause) {
        if (cancelled) return;
        setError(messageOf(cause, "Daftar anggota tidak dapat dimuat."));
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [scopeKey, activeTenantId, canView, reloadToken]);

  const handleCreated = useCallback(
    (created: MerchantMember) => {
      setLoaded((previous) =>
        previous && previous.key === scopeKey
          ? {
              ...previous,
              data: { members: [...previous.data.members, created] },
            }
          : previous,
      );
    },
    [scopeKey],
  );

  const handleChanged = useCallback(
    (updated: MerchantMember) => {
      setLoaded((previous) =>
        previous && previous.key === scopeKey
          ? {
              ...previous,
              data: {
                members: previous.data.members.map((member) =>
                  member.userId === updated.userId ? updated : member,
                ),
              },
            }
          : previous,
      );
    },
    [scopeKey],
  );

  if (!activeTenantId || !membership) {
    return (
      <section className="flex flex-col gap-gutter-sm">
        <h2 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
          Tidak ada tenant aktif
        </h2>
        <p className="rounded-md bg-card p-gutter-lg text-body-md text-muted-foreground shadow-sm">
          Akun Anda belum terhubung ke tenant mana pun. Hubungi owner tenant
          untuk mendapatkan akses.
        </p>
      </section>
    );
  }

  if (!canView) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>Akses anggota diperlukan</CardTitle>
        </CardHeader>
        <CardContent className="text-sm text-muted-foreground">
          Peran Anda tidak memiliki izin untuk melihat anggota tenant. Minta
          owner atau manager memberikan akses.
        </CardContent>
      </Card>
    );
  }

  const members = data?.members ?? [];

  return (
    <>
      <section
        aria-label="Judul Halaman"
        className="flex flex-col gap-gutter-xs"
      >
        <h1 className="text-display-lg-mobile text-balance text-foreground lg:text-display-lg">
          Staff &amp; access
        </h1>
        <p className="text-body-md text-pretty text-muted-foreground">
          Kelola anggota tim, peran, dan status akun tenant{" "}
          {membership.tenantName}.
        </p>
      </section>

      {canManage ? (
        <InviteForm
          onCreated={(created) => {
            handleCreated(created);
            toast.success("Anggota diundang", {
              description: `${created.name} ditambahkan sebagai ${ROLE_LABELS[created.role]}.`,
            });
          }}
        />
      ) : null}

      <section
        aria-label="Daftar Anggota"
        className="flex flex-col gap-gutter-sm"
      >
        <h2 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
          Anggota
        </h2>
        <div className="overflow-hidden rounded-md bg-card shadow-sm">
          {initialLoading ? <MembersSkeleton /> : null}
          {error !== null ? (
            <div className="p-gutter-lg">
              <ErrorState
                message={error}
                onRetry={() => {
                  setError(null);
                  setReloadToken((token) => token + 1);
                }}
              />
            </div>
          ) : null}
          {data !== null ? (
            members.length === 0 ? (
              <EmptyState />
            ) : (
              <ul className="divide-y divide-border/40">
                {members.map((member) => (
                  <MemberRow
                    key={member.userId}
                    member={member}
                    canManage={canManage}
                    isSelf={member.userId === user?.id}
                    busy={busyUserId === member.userId}
                    onBusy={setBusyUserId}
                    onChanged={handleChanged}
                    onError={(cause) =>
                      toast.error("Perubahan gagal", {
                        description: messageOf(
                          cause,
                          "Anggota tidak dapat diperbarui.",
                        ),
                      })
                    }
                  />
                ))}
              </ul>
            )
          ) : null}
        </div>
      </section>
    </>
  );
}

function InviteForm({
  onCreated,
}: {
  onCreated: (created: MerchantMember) => void;
}) {
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<MembershipRole>("STAFF");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const toast = useToast();

  async function handleSubmit(event: React.FormEvent) {
    event.preventDefault();
    setSubmitting(true);
    setError(null);

    try {
      const created = await createMember({
        name: name.trim(),
        email: email.trim(),
        password: password || undefined,
        role,
      });
      onCreated(created);
      setName("");
      setEmail("");
      setPassword("");
      setRole("STAFF");
    } catch (cause) {
      const message = messageOf(cause, "Anggota tidak dapat ditambahkan.");
      setError(message);
      toast.error("Gagal menambah anggota", { description: message });
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-gutter-sm">
          <UserPlus className="size-4 text-muted-foreground" aria-hidden />
          Undang anggota
        </CardTitle>
        <CardDescription>
          Tambahkan anggota dengan email dan peran. Kata sandi wajib untuk
          pengguna baru; kosongkan bila email sudah punya akun, karena akun lama
          tetap memakai kata sandinya.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={handleSubmit}
          className="grid grid-cols-1 gap-gutter-md sm:grid-cols-2"
        >
          <div className="flex flex-col gap-gutter-xs">
            <Label htmlFor="staff-name">Nama</Label>
            <Input
              id="staff-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              required
              autoComplete="name"
              placeholder="Nama lengkap"
            />
          </div>

          <div className="flex flex-col gap-gutter-xs">
            <Label htmlFor="staff-email">Email</Label>
            <Input
              id="staff-email"
              type="email"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              required
              autoComplete="email"
              placeholder="nama@contoh.com"
            />
          </div>

          <div className="flex flex-col gap-gutter-xs">
            <Label htmlFor="staff-password">Kata sandi</Label>
            <Input
              id="staff-password"
              type="password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              autoComplete="new-password"
              placeholder="Kosongkan jika sudah punya akun"
            />
          </div>

          <div className="flex flex-col gap-gutter-xs">
            <Label htmlFor="staff-role">Peran</Label>
            <Select
              id="staff-role"
              value={role}
              onChange={(event) =>
                setRole(event.target.value as MembershipRole)
              }
            >
              {ROLES.map((item) => (
                <option key={item} value={item}>
                  {ROLE_LABELS[item]}
                </option>
              ))}
            </Select>
          </div>

          {error !== null ? (
            <p className="text-body-sm text-destructive sm:col-span-2">
              {error}
            </p>
          ) : null}

          <div className="flex justify-end sm:col-span-2">
            <Button
              type="submit"
              disabled={submitting}
              className="min-h-9 rounded-full px-gutter-lg"
            >
              {submitting ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : (
                <Send aria-hidden />
              )}
              Undang anggota
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  );
}

function MemberRow({
  member,
  canManage,
  isSelf,
  busy,
  onBusy,
  onChanged,
  onError,
}: {
  member: MerchantMember;
  canManage: boolean;
  isSelf: boolean;
  busy: boolean;
  onBusy: (userId: string | null) => void;
  onChanged: (updated: MerchantMember) => void;
  onError: (cause: unknown) => void;
}) {
  const active = member.status === "ACTIVE";

  async function apply(input: {
    role?: MembershipRole;
    status?: MerchantMember["status"];
  }) {
    onBusy(member.userId);
    try {
      onChanged(await updateMember(member.userId, input));
    } catch (cause) {
      onError(cause);
    } finally {
      onBusy(null);
    }
  }

  return (
    <li className="flex flex-col gap-gutter-md px-gutter-lg py-gutter-md sm:flex-row sm:items-center sm:justify-between">
      <div className="flex min-w-0 flex-col gap-gutter-xs">
        <div className="flex min-w-0 items-center gap-gutter-sm">
          <span className="truncate text-title-md text-foreground">
            {member.name}
          </span>
          <Pill tone={rolePill(member.role)}>{ROLE_LABELS[member.role]}</Pill>
          {isSelf ? (
            <span className="shrink-0 text-label-sm text-muted-foreground">
              Anda
            </span>
          ) : null}
        </div>
        <span className="truncate text-body-sm text-muted-foreground">
          {member.email} · bergabung {formatDate(member.createdAt)}
        </span>
      </div>

      <div className="flex shrink-0 items-center gap-gutter-md">
        <Pill tone={active ? "tonal" : "error"}>
          {active
            ? ACCOUNT_STATUS_LABELS.ACTIVE
            : ACCOUNT_STATUS_LABELS.SUSPENDED}
        </Pill>

        {canManage ? (
          <div className="flex items-center gap-gutter-sm">
            <Select
              aria-label={`Peran ${member.name}`}
              value={member.role}
              disabled={busy}
              onChange={(event) =>
                void apply({ role: event.target.value as MembershipRole })
              }
              className="w-32"
            >
              {ROLES.map((item) => (
                <option key={item} value={item}>
                  {ROLE_LABELS[item]}
                </option>
              ))}
            </Select>

            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={busy}
              onClick={() =>
                void apply({ status: active ? "SUSPENDED" : "ACTIVE" })
              }
              className="min-h-8 rounded-full"
            >
              {busy ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : null}
              {active ? "Nonaktifkan" : "Aktifkan"}
            </Button>
          </div>
        ) : null}
      </div>
    </li>
  );
}

function EmptyState() {
  return (
    <div className="flex flex-col items-center justify-center gap-gutter-sm p-gutter-xl text-center">
      <span className="flex size-11 items-center justify-center rounded-full bg-background text-muted-foreground">
        <ShieldCheck className="size-5" aria-hidden />
      </span>
      <p className="text-title-md text-foreground">Belum ada anggota</p>
      <p className="text-body-sm text-muted-foreground">
        Undang anggota untuk membantu mengelola operasional tenant.
      </p>
    </div>
  );
}

function ErrorState({
  message,
  onRetry,
}: {
  message: string;
  onRetry: () => void;
}) {
  return (
    <Alert variant="destructive">
      <AlertTitle>Gagal memuat data</AlertTitle>
      <AlertDescription className="flex flex-col items-start gap-3">
        <span>{message}</span>
        <Button variant="outline" size="sm" onClick={onRetry}>
          <RefreshCw aria-hidden />
          Coba lagi
        </Button>
      </AlertDescription>
    </Alert>
  );
}

function MembersSkeleton() {
  return (
    <div className="flex flex-col gap-gutter-md p-gutter-lg">
      <Skeleton className="h-10 w-full rounded-md" />
      <Skeleton className="h-10 w-full rounded-md" />
      <Skeleton className="h-10 w-full rounded-md" />
    </div>
  );
}
