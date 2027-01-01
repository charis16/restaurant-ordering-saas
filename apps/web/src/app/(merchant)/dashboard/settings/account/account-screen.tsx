"use client";

import { useRef, useState } from "react";
import {
  Camera,
  CircleAlert,
  Eye,
  EyeOff,
  LoaderCircle,
  LockKeyhole,
  Trash2,
} from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { accountInitials } from "@/components/dashboard/shell-chrome";
import {
  ALLOWED_IMAGE_TYPES,
  MAX_IMAGE_BYTES,
} from "@/components/upload/image-dropzone";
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
import { useToast } from "@/components/ui/toast";
import {
  changePassword,
  deleteAvatar,
  presignAvatarImage,
  updateAvatar,
} from "@/lib/api/auth";
import { ApiError } from "@/lib/api/client";
import { commitImageUpload } from "@/lib/api/merchant";
import { ROLE_LABELS } from "@/lib/api/types";

/**
 * Pengaturan Akun (Google Stitch, `screens/merchant-settings`): the signed-in
 * user's own photo and password.
 *
 * Everything on this screen belongs to the *user*, not to a tenant: the tenant's
 * profile, hours and location stay on `/dashboard/settings`. That is why the
 * screen is reached from the account menu, and lives under the sidebar's
 * Pengaturan section as its second page.
 */
export default function AccountSettingsScreen() {
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-gutter-lg">
      <section
        aria-label="Judul Halaman"
        className="flex flex-col gap-gutter-xs"
      >
        <h1 className="text-display-lg-mobile text-balance text-foreground lg:text-display-lg">
          Pengaturan Akun
        </h1>
        <p className="text-body-md text-pretty text-muted-foreground">
          Kelola foto profil dan keamanan kata sandi akun Anda.
        </p>
      </section>

      <PhotoCard />
      <PasswordCard />
    </div>
  );
}

/** The profile photo: an 80px preview beside the identity it is shown with. */
function PhotoCard() {
  const { user, membership, setUser } = useSession();
  const toast = useToast();
  const inputRef = useRef<HTMLInputElement>(null);
  const [uploading, setUploading] = useState(false);
  const [removing, setRemoving] = useState(false);

  const name = user?.name ?? "";
  const avatarUrl = user?.avatarUrl;
  const role = membership ? ROLE_LABELS[membership.role] : null;
  const busy = uploading || removing;

  /**
   * Uploads through the same presign-then-commit flow the logo and menu images
   * use; only the namespace differs (the user's own key rather than a tenant's).
   * The API answers with the updated profile, which the session adopts so the
   * top-bar chip shows the new photo immediately.
   */
  async function handleSelected(file: File) {
    if (!ALLOWED_IMAGE_TYPES.includes(file.type)) {
      toast.error("Format foto harus JPG, PNG, atau WebP.");
      return;
    }
    if (file.size > MAX_IMAGE_BYTES) {
      toast.error("Ukuran foto maksimal 5 MB");
      return;
    }

    setUploading(true);
    try {
      const presigned = await presignAvatarImage({
        contentType: file.type,
        sizeBytes: file.size,
        fileName: file.name,
      });
      const objectKey = await commitImageUpload(presigned, file);
      setUser(await updateAvatar(objectKey));
      toast.success("Foto profil berhasil diperbarui");
    } catch (cause) {
      if (cause instanceof ApiError && cause.code === "SERVICE_UNAVAILABLE") {
        toast.error("Unggah gambar belum tersedia pada lingkungan ini.");
      } else if (cause instanceof ApiError) {
        toast.error(cause.message);
      } else {
        toast.error(cause instanceof Error ? cause.message : "Unggah gagal.");
      }
    } finally {
      setUploading(false);
    }
  }

  async function handleRemove() {
    setRemoving(true);
    try {
      setUser(await deleteAvatar());
      toast.success("Foto profil dihapus");
    } catch (cause) {
      toast.error("Foto profil tidak dapat dihapus", {
        description:
          cause instanceof ApiError
            ? cause.message
            : "Coba lagi sebentar lagi.",
      });
    } finally {
      setRemoving(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Foto Profil</CardTitle>
        <CardDescription>
          Foto ini tampil di akun merchant Anda saat menggunakan dashboard.
        </CardDescription>
      </CardHeader>

      <CardContent className="flex flex-col gap-gutter-lg sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-gutter-lg">
          <span className="flex size-20 shrink-0 items-center justify-center overflow-hidden rounded-full border border-border/30 bg-primary-container text-headline-lg text-primary">
            {avatarUrl ? (
              /* The storage host is unknown at build time, so a plain <img> is
                 used instead of next/image. */
              /* eslint-disable-next-line @next/next/no-img-element */
              <img src={avatarUrl} alt="" className="size-full object-cover" />
            ) : (
              accountInitials(name)
            )}
          </span>

          <div className="flex min-w-0 flex-col gap-gutter-xs">
            <p className="truncate text-title-md text-foreground">{name}</p>
            <div className="flex items-center gap-gutter-sm">
              {role ? (
                <span className="rounded-full bg-secondary px-gutter-sm py-0.5 text-label-sm text-primary">
                  {role}
                </span>
              ) : null}
              {membership ? (
                <span className="truncate text-body-sm text-muted-foreground">
                  {membership.tenantName}
                </span>
              ) : null}
            </div>
            <p className="text-body-sm text-pretty text-muted-foreground">
              Format JPG, PNG, atau WebP, maksimal 5 MB.
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-gutter-sm sm:shrink-0">
          <input
            ref={inputRef}
            type="file"
            accept={ALLOWED_IMAGE_TYPES.join(",")}
            className="sr-only"
            disabled={busy}
            onChange={(event) => {
              const file = event.target.files?.[0];
              // Cleared so picking the same file twice still fires a change.
              event.target.value = "";
              if (file) void handleSelected(file);
            }}
          />

          <Button
            type="button"
            size="lg"
            disabled={busy}
            onClick={() => inputRef.current?.click()}
            className="min-h-10 rounded-full px-gutter-lg text-label-md"
          >
            {uploading ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : (
              <Camera aria-hidden />
            )}
            Ubah Foto
          </Button>

          <Button
            type="button"
            size="lg"
            variant="ghost"
            disabled={busy || !avatarUrl}
            onClick={() => void handleRemove()}
            className="min-h-10 rounded-full bg-muted px-gutter-lg text-label-md text-muted-foreground hover:bg-muted/80"
          >
            {removing ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : (
              <Trash2 aria-hidden />
            )}
            Hapus Foto
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

/** The password change. The current password is the proof the API asks for. */
function PasswordCard() {
  const toast = useToast();
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  function reset() {
    setCurrentPassword("");
    setNewPassword("");
    setConfirmation("");
    setError(null);
  }

  async function handleSubmit(event: React.FormEvent) {
    event.preventDefault();

    if (currentPassword === "") {
      setError("Masukkan password saat ini terlebih dahulu.");
      return;
    }
    if (newPassword.length < 8) {
      setError("Password baru harus terdiri dari minimal 8 karakter.");
      return;
    }
    if (newPassword !== confirmation) {
      setError("Konfirmasi password baru tidak cocok.");
      return;
    }

    setSaving(true);
    setError(null);
    try {
      await changePassword({ currentPassword, newPassword });
      reset();
      toast.success("Password berhasil diperbarui");
    } catch (cause) {
      setError(
        cause instanceof ApiError
          ? cause.message
          : "Password tidak dapat diperbarui.",
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Ubah Password</CardTitle>
        <CardDescription>
          Gunakan minimal 8 karakter dengan kombinasi huruf dan angka untuk
          menjaga keamanan akun.
        </CardDescription>
      </CardHeader>

      <CardContent>
        <form
          onSubmit={handleSubmit}
          className="flex flex-col gap-gutter-md"
          noValidate
        >
          <div className="flex flex-col gap-gutter-xs">
            <Label htmlFor="current-password">Password Saat Ini</Label>
            <PasswordInput
              id="current-password"
              value={currentPassword}
              onChange={setCurrentPassword}
              placeholder="Masukkan password saat ini"
              autoComplete="current-password"
            />
          </div>

          <div className="grid grid-cols-1 gap-gutter-md md:grid-cols-2">
            <div className="flex flex-col gap-gutter-xs">
              <Label htmlFor="new-password">Password Baru</Label>
              <PasswordInput
                id="new-password"
                value={newPassword}
                onChange={setNewPassword}
                placeholder="Minimal 8 karakter"
                autoComplete="new-password"
              />
            </div>

            <div className="flex flex-col gap-gutter-xs">
              <Label htmlFor="confirm-password">Konfirmasi Password Baru</Label>
              <PasswordInput
                id="confirm-password"
                value={confirmation}
                onChange={setConfirmation}
                placeholder="Ulangi password baru"
                autoComplete="new-password"
              />
            </div>
          </div>

          {error !== null ? (
            <p
              role="alert"
              className="flex items-center gap-gutter-sm rounded-lg bg-error-container px-gutter-md py-gutter-sm text-body-sm text-on-error-container"
            >
              <CircleAlert className="size-4 shrink-0" aria-hidden />
              {error}
            </p>
          ) : null}

          <div className="flex items-center justify-end gap-gutter-sm border-t border-border/30 pt-gutter-sm">
            <Button
              type="button"
              size="lg"
              variant="ghost"
              disabled={saving}
              onClick={reset}
              className="min-h-10 rounded-full bg-muted px-gutter-lg text-label-md text-foreground hover:bg-muted/80"
            >
              Batal
            </Button>
            <Button
              type="submit"
              size="lg"
              disabled={saving}
              className="min-h-10 rounded-full px-gutter-lg text-label-md"
            >
              {saving ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : (
                <LockKeyhole aria-hidden />
              )}
              Simpan Password
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  );
}

/** A password field with its own reveal toggle (three of them on this screen). */
function PasswordInput({
  id,
  value,
  onChange,
  placeholder,
  autoComplete,
}: {
  id: string;
  value: string;
  onChange: (value: string) => void;
  placeholder: string;
  autoComplete: "current-password" | "new-password";
}) {
  const [visible, setVisible] = useState(false);

  return (
    <div className="relative flex items-center">
      <Input
        id={id}
        type={visible ? "text" : "password"}
        value={value}
        placeholder={placeholder}
        autoComplete={autoComplete}
        onChange={(event) => onChange(event.target.value)}
        className="min-h-11 pr-12"
      />
      <button
        type="button"
        aria-label={visible ? "Sembunyikan password" : "Tampilkan password"}
        onClick={() => setVisible((shown) => !shown)}
        className="absolute top-1/2 right-gutter-xs flex size-9 -translate-y-1/2 items-center justify-center rounded-full text-muted-foreground transition-colors ease-state-change outline-none hover:bg-muted/60 focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        {visible ? (
          <EyeOff className="size-4" aria-hidden />
        ) : (
          <Eye className="size-4" aria-hidden />
        )}
      </button>
    </div>
  );
}
