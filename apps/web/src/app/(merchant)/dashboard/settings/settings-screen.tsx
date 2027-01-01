"use client";

import { useEffect, useState } from "react";
import {
  Building2,
  Clock,
  Image as ImageIcon,
  LoaderCircle,
  MapPin,
  RefreshCw,
  Save,
} from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { ImageDropzone } from "@/components/upload/image-dropzone";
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
import {
  commitImageUpload,
  fetchSettings,
  presignLogoImage,
  updateSettings,
} from "@/lib/api/merchant";
import {
  DAY_OF_WEEK_LABELS,
  DEFAULT_TIMEZONE,
  TENANT_TIMEZONES,
  type MerchantSettings,
  type MerchantSettingsInput,
} from "@/lib/api/types";
import { cn } from "@/lib/utils";

/**
 * Merchant settings (API.md §4): business profile, weekly operating hours and a
 * manual map coordinate. Everything is scoped to the caller's validated tenant;
 * the API re-checks `tenant:manage` on every save. Operating hours are read in
 * the tenant timezone, and a close time earlier than the open time means the
 * window ends on the following day.
 *
 * NOTE: no map provider is configured in this project, so the location is set
 * through manual latitude/longitude input rather than a draggable pin.
 */

const DAYS = [1, 2, 3, 4, 5, 6, 7];

type HourRow = {
  dayOfWeek: number;
  isClosed: boolean;
  openTime: string;
  closeTime: string;
};

type FormState = {
  name: string;
  contactEmail: string;
  contactPhone: string;
  timezone: string;
  latitude: string;
  longitude: string;
  hours: HourRow[];
  logoKey: string;
  logoUrl: string;
};

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

function toForm(settings: MerchantSettings): FormState {
  const byDay = new Map(
    settings.operatingHours.map((hour) => [hour.dayOfWeek, hour]),
  );
  return {
    name: settings.name,
    contactEmail: settings.contactEmail ?? "",
    contactPhone: settings.contactPhone ?? "",
    timezone: settings.timezone || DEFAULT_TIMEZONE,
    latitude: settings.latitude != null ? String(settings.latitude) : "",
    longitude: settings.longitude != null ? String(settings.longitude) : "",
    logoKey: settings.logoKey ?? "",
    logoUrl: settings.logoUrl ?? "",
    hours: DAYS.map((day) => {
      const hour = byDay.get(day);
      return {
        dayOfWeek: day,
        isClosed: hour ? hour.isClosed : true,
        openTime: hour?.openTime ?? "09:00",
        closeTime: hour?.closeTime ?? "17:00",
      };
    }),
  };
}

/** Both coordinates are optional, but must be present together and in range. */
function coordinateError(latitude: string, longitude: string): string | null {
  const lat = latitude.trim();
  const lng = longitude.trim();
  if (lat === "" && lng === "") return null;
  if (lat === "" || lng === "") {
    return "Latitude dan longitude harus diisi bersamaan.";
  }
  const latNum = Number(lat);
  const lngNum = Number(lng);
  if (Number.isNaN(latNum) || Number.isNaN(lngNum)) {
    return "Koordinat harus berupa angka.";
  }
  if (latNum < -90 || latNum > 90) return "Latitude harus antara -90 dan 90.";
  if (lngNum < -180 || lngNum > 180) {
    return "Longitude harus antara -180 dan 180.";
  }
  return null;
}

function hoursError(hours: HourRow[]): string | null {
  for (const hour of hours) {
    if (hour.isClosed) continue;
    const day = DAY_OF_WEEK_LABELS[hour.dayOfWeek];
    if (!hour.openTime || !hour.closeTime) {
      return `${day}: jam buka dan tutup wajib diisi.`;
    }
    if (hour.openTime === hour.closeTime) {
      return `${day}: jam buka dan tutup tidak boleh sama.`;
    }
  }
  return null;
}

export default function SettingsScreen() {
  const { activeTenantId, membership, can } = useSession();
  const canView = can("tenant:view");
  const canManage = can("tenant:manage");
  const toast = useToast();

  const [loaded, setLoaded] = useState<{
    key: string;
    form: FormState;
  } | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [reloadToken, setReloadToken] = useState(0);

  const [form, setForm] = useState<FormState | null>(null);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);

  const scopeKey = `${activeTenantId ?? ""}|${canView}`;
  const initialLoading = loaded?.key !== scopeKey && loadError === null;

  useEffect(() => {
    if (!activeTenantId || !canView) return;

    let cancelled = false;
    const key = scopeKey;

    void (async () => {
      try {
        const settings = await fetchSettings();
        if (cancelled) return;
        const next = toForm(settings);
        setLoaded({ key, form: next });
        setForm(next);
        setLoadError(null);
      } catch (cause) {
        if (cancelled) return;
        setLoadError(messageOf(cause, "Pengaturan tidak dapat dimuat."));
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [scopeKey, activeTenantId, canView, reloadToken]);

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
          <CardTitle>Akses pengaturan diperlukan</CardTitle>
        </CardHeader>
        <CardContent className="text-sm text-muted-foreground">
          Peran Anda tidak memiliki izin untuk melihat pengaturan tenant.
        </CardContent>
      </Card>
    );
  }

  async function handleSubmit(event: React.FormEvent) {
    event.preventDefault();
    if (!form) return;

    const validationError =
      coordinateError(form.latitude, form.longitude) ?? hoursError(form.hours);
    if (validationError) {
      setFormError(validationError);
      return;
    }

    setSaving(true);
    setFormError(null);

    const input: MerchantSettingsInput = {
      name: form.name.trim(),
      contactEmail: form.contactEmail.trim(),
      contactPhone: form.contactPhone.trim(),
      timezone: form.timezone,
      latitude: form.latitude.trim() === "" ? null : Number(form.latitude),
      longitude: form.longitude.trim() === "" ? null : Number(form.longitude),
      operatingHours: form.hours.map((hour) =>
        hour.isClosed
          ? { dayOfWeek: hour.dayOfWeek, isClosed: true }
          : {
              dayOfWeek: hour.dayOfWeek,
              isClosed: false,
              openTime: hour.openTime,
              closeTime: hour.closeTime,
            },
      ),
      logoKey: form.logoKey,
    };

    try {
      const saved = await updateSettings(input);
      const next = toForm(saved);
      setForm(next);
      setLoaded({ key: scopeKey, form: next });
      toast.success("Pengaturan disimpan");
    } catch (cause) {
      toast.error("Gagal menyimpan", {
        description: messageOf(cause, "Pengaturan tidak dapat disimpan."),
      });
    } finally {
      setSaving(false);
    }
  }

  return (
    <>
      <section
        aria-label="Judul Halaman"
        className="flex flex-col gap-gutter-xs"
      >
        <h1 className="text-display-lg-mobile text-balance text-foreground lg:text-display-lg">
          Pengaturan
        </h1>
        <p className="text-body-md text-pretty text-muted-foreground">
          Profil bisnis, jam operasional, dan lokasi tenant{" "}
          {membership.tenantName}.
        </p>
      </section>

      {initialLoading ? <SettingsSkeleton /> : null}

      {loadError !== null ? (
        <Alert variant="destructive">
          <AlertTitle>Gagal memuat data</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            <span>{loadError}</span>
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                setLoadError(null);
                setReloadToken((token) => token + 1);
              }}
            >
              <RefreshCw aria-hidden />
              Coba lagi
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {form !== null && !initialLoading ? (
        <form onSubmit={handleSubmit} className="flex flex-col gap-section">
          <LogoCard form={form} disabled={!canManage} onChange={setForm} />

          <BusinessCard form={form} disabled={!canManage} onChange={setForm} />

          <HoursCard form={form} disabled={!canManage} onChange={setForm} />

          <LocationCard form={form} disabled={!canManage} onChange={setForm} />

          {formError !== null ? (
            <p className="px-gutter-xs text-body-sm text-destructive">
              {formError}
            </p>
          ) : null}

          {canManage ? (
            <div className="flex justify-end">
              <Button
                type="submit"
                disabled={saving}
                className="min-h-10 rounded-full px-gutter-lg"
              >
                {saving ? (
                  <LoaderCircle className="animate-spin" aria-hidden />
                ) : (
                  <Save aria-hidden />
                )}
                Simpan pengaturan
              </Button>
            </div>
          ) : (
            <p className="px-gutter-xs text-body-sm text-muted-foreground">
              Hanya owner yang dapat mengubah pengaturan tenant.
            </p>
          )}
        </form>
      ) : null}
    </>
  );
}

type CardProps = {
  form: FormState;
  disabled: boolean;
  onChange: (next: FormState) => void;
};

function patch(form: FormState, next: Partial<FormState>): FormState {
  return { ...form, ...next };
}

function LogoCard({ form, disabled, onChange }: CardProps) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-gutter-sm">
          <ImageIcon className="size-4 text-muted-foreground" aria-hidden />
          Logo bisnis
        </CardTitle>
        <CardDescription>
          Logo tampil di dashboard dan halaman pelanggan. Mengunggah mengganti
          logo saat ini; simpan untuk menerapkan.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <ImageDropzone
          label="Logo"
          max={1}
          disabled={disabled}
          images={
            form.logoKey
              ? [{ key: form.logoKey, url: form.logoUrl || undefined }]
              : []
          }
          hint="JPG, PNG, atau WebP. Maksimal 5 MB."
          upload={async (file) => {
            const presigned = await presignLogoImage({
              contentType: file.type,
              sizeBytes: file.size,
              fileName: file.name,
            });
            return commitImageUpload(presigned, file);
          }}
          onChange={(images) =>
            onChange(
              patch(form, {
                logoKey: images[0]?.key ?? "",
                logoUrl: images[0]?.url ?? "",
              }),
            )
          }
        />
      </CardContent>
    </Card>
  );
}

function BusinessCard({ form, disabled, onChange }: CardProps) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-gutter-sm">
          <Building2 className="size-4 text-muted-foreground" aria-hidden />
          Informasi bisnis
        </CardTitle>
        <CardDescription>
          Nama bisnis dan kontak yang dapat dihubungi.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid grid-cols-1 gap-gutter-md sm:grid-cols-2">
        <div className="flex flex-col gap-gutter-xs sm:col-span-2">
          <Label htmlFor="settings-name">Nama bisnis</Label>
          <Input
            id="settings-name"
            value={form.name}
            disabled={disabled}
            required
            onChange={(event) =>
              onChange(patch(form, { name: event.target.value }))
            }
          />
        </div>

        <div className="flex flex-col gap-gutter-xs">
          <Label htmlFor="settings-email">Email kontak</Label>
          <Input
            id="settings-email"
            type="email"
            value={form.contactEmail}
            disabled={disabled}
            placeholder="nama@contoh.com"
            onChange={(event) =>
              onChange(patch(form, { contactEmail: event.target.value }))
            }
          />
        </div>

        <div className="flex flex-col gap-gutter-xs">
          <Label htmlFor="settings-phone">Telepon kontak</Label>
          <Input
            id="settings-phone"
            type="tel"
            value={form.contactPhone}
            disabled={disabled}
            placeholder="+62…"
            onChange={(event) =>
              onChange(patch(form, { contactPhone: event.target.value }))
            }
          />
        </div>
      </CardContent>
    </Card>
  );
}

function HoursCard({ form, disabled, onChange }: CardProps) {
  const timezoneOptions = TENANT_TIMEZONES.some(
    (zone) => zone.value === form.timezone,
  )
    ? TENANT_TIMEZONES
    : [{ value: form.timezone, label: form.timezone }, ...TENANT_TIMEZONES];

  function updateHour(day: number, next: Partial<HourRow>) {
    onChange(
      patch(form, {
        hours: form.hours.map((hour) =>
          hour.dayOfWeek === day ? { ...hour, ...next } : hour,
        ),
      }),
    );
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-gutter-sm">
          <Clock className="size-4 text-muted-foreground" aria-hidden />
          Jam operasional
        </CardTitle>
        <CardDescription>
          Atur jam buka tiap hari. Jam tutup yang lebih awal dari jam buka
          berarti tutup keesokan hari.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-gutter-md">
        <div className="flex flex-col gap-gutter-xs sm:max-w-xs">
          <Label htmlFor="settings-timezone">Zona waktu</Label>
          <Select
            id="settings-timezone"
            value={form.timezone}
            disabled={disabled}
            onChange={(event) =>
              onChange(patch(form, { timezone: event.target.value }))
            }
          >
            {timezoneOptions.map((zone) => (
              <option key={zone.value} value={zone.value}>
                {zone.label}
              </option>
            ))}
          </Select>
        </div>

        <ul className="flex flex-col divide-y divide-border/40">
          {form.hours.map((hour) => (
            <DayRow
              key={hour.dayOfWeek}
              hour={hour}
              disabled={disabled}
              onChange={(next) => updateHour(hour.dayOfWeek, next)}
            />
          ))}
        </ul>
      </CardContent>
    </Card>
  );
}

function DayRow({
  hour,
  disabled,
  onChange,
}: {
  hour: HourRow;
  disabled: boolean;
  onChange: (next: Partial<HourRow>) => void;
}) {
  const overnight =
    !hour.isClosed && hour.openTime > hour.closeTime && hour.closeTime !== "";

  return (
    <li className="flex flex-col gap-gutter-sm py-gutter-md sm:flex-row sm:items-center sm:justify-between">
      <label className="flex items-center gap-gutter-sm">
        <input
          type="checkbox"
          checked={!hour.isClosed}
          disabled={disabled}
          onChange={(event) => onChange({ isClosed: !event.target.checked })}
          className="size-4 rounded border-input text-primary focus-visible:ring-3 focus-visible:ring-ring/50"
        />
        <span className="w-20 text-title-md text-foreground">
          {DAY_OF_WEEK_LABELS[hour.dayOfWeek]}
        </span>
      </label>

      {hour.isClosed ? (
        <span className="text-body-sm text-muted-foreground sm:pr-gutter-lg">
          Tutup
        </span>
      ) : (
        <div className="flex items-center gap-gutter-sm">
          <Input
            aria-label={`Jam buka ${DAY_OF_WEEK_LABELS[hour.dayOfWeek]}`}
            type="time"
            value={hour.openTime}
            disabled={disabled}
            className="w-28"
            onChange={(event) => onChange({ openTime: event.target.value })}
          />
          <span className="text-body-sm text-muted-foreground">–</span>
          <Input
            aria-label={`Jam tutup ${DAY_OF_WEEK_LABELS[hour.dayOfWeek]}`}
            type="time"
            value={hour.closeTime}
            disabled={disabled}
            className={cn("w-28")}
            onChange={(event) => onChange({ closeTime: event.target.value })}
          />
          {overnight ? (
            <span className="text-label-sm text-muted-foreground">besok</span>
          ) : null}
        </div>
      )}
    </li>
  );
}

function LocationCard({ form, disabled, onChange }: CardProps) {
  const error = coordinateError(form.latitude, form.longitude);

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-gutter-sm">
          <MapPin className="size-4 text-muted-foreground" aria-hidden />
          Lokasi
        </CardTitle>
        <CardDescription>
          Tentukan koordinat lokasi bisnis. Peta interaktif belum tersedia pada
          konfigurasi ini, jadi masukkan latitude dan longitude secara manual.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid grid-cols-1 gap-gutter-md sm:grid-cols-2">
        <div className="flex flex-col gap-gutter-xs">
          <Label htmlFor="settings-latitude">Latitude</Label>
          <Input
            id="settings-latitude"
            type="number"
            step="any"
            inputMode="decimal"
            min={-90}
            max={90}
            value={form.latitude}
            disabled={disabled}
            placeholder="-6.200000"
            aria-invalid={error !== null}
            onChange={(event) =>
              onChange(patch(form, { latitude: event.target.value }))
            }
          />
        </div>

        <div className="flex flex-col gap-gutter-xs">
          <Label htmlFor="settings-longitude">Longitude</Label>
          <Input
            id="settings-longitude"
            type="number"
            step="any"
            inputMode="decimal"
            min={-180}
            max={180}
            value={form.longitude}
            disabled={disabled}
            placeholder="106.816666"
            aria-invalid={error !== null}
            onChange={(event) =>
              onChange(patch(form, { longitude: event.target.value }))
            }
          />
        </div>

        {error !== null ? (
          <p className="text-body-sm text-destructive sm:col-span-2">{error}</p>
        ) : null}
      </CardContent>
    </Card>
  );
}

function SettingsSkeleton() {
  return (
    <div className="flex flex-col gap-section">
      {[0, 1, 2].map((index) => (
        <div
          key={index}
          className="flex flex-col gap-gutter-md rounded-xl bg-card p-gutter-lg shadow-sm"
        >
          <Skeleton className="h-6 w-48 rounded-md" />
          <Skeleton className="h-9 w-full rounded-md" />
          <Skeleton className="h-9 w-full rounded-md" />
        </div>
      ))}
    </div>
  );
}
