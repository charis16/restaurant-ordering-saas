"use client";

import { useEffect, useState } from "react";
import { LoaderCircle, Save } from "lucide-react";

import {
  ErrorAlert,
  FormField,
  PRIMARY_PILL,
  PageHeader,
} from "@/components/platform/platform-ui";
import { ImageDropzone } from "@/components/upload/image-dropzone";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import { commitImageUpload } from "@/lib/api/merchant";
import {
  fetchPlatformSettings,
  presignPlatformLogo,
  updatePlatformSettings,
} from "@/lib/api/platform";
import type { PlatformSettings } from "@/lib/api/types";

/**
 * Platform settings (Phase 7): the app name and logo the Platform Admin sets.
 * They brand the guest header and the Platform Admin shell, and are served
 * publicly at `/public/branding`. A platform logo is stored under the platform
 * object namespace, never a tenant's.
 */

type FormState = {
  appName: string;
  logoKey: string;
  logoUrl: string;
};

function toForm(settings: PlatformSettings): FormState {
  return {
    appName: settings.appName,
    logoKey: settings.logoKey ?? "",
    logoUrl: settings.logoUrl ?? "",
  };
}

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

export default function PlatformSettingsScreen() {
  const toast = useToast();

  const [loaded, setLoaded] = useState<FormState | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [reloadToken, setReloadToken] = useState(0);

  const [form, setForm] = useState<FormState | null>(null);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);

  const initialLoading = loaded === null && loadError === null;

  useEffect(() => {
    let cancelled = false;

    void (async () => {
      try {
        const settings = await fetchPlatformSettings();
        if (cancelled) return;
        const next = toForm(settings);
        setLoaded(next);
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
  }, [reloadToken]);

  async function handleSubmit(event: React.FormEvent) {
    event.preventDefault();
    if (!form) return;

    const appName = form.appName.trim();
    if (!appName) {
      setFormError("Nama aplikasi wajib diisi.");
      return;
    }

    setSaving(true);
    setFormError(null);

    try {
      const saved = await updatePlatformSettings({
        appName,
        logoKey: form.logoKey,
      });
      const next = toForm(saved);
      setForm(next);
      setLoaded(next);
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
      <PageHeader
        title="Settings"
        description="Nama dan logo aplikasi yang tampil di header pelanggan dan dashboard."
      />

      {initialLoading ? <SettingsSkeleton /> : null}

      {loadError !== null ? (
        <ErrorAlert
          message={loadError}
          onRetry={() => {
            setLoadError(null);
            setReloadToken((token) => token + 1);
          }}
        />
      ) : null}

      {form !== null ? (
        <form
          onSubmit={handleSubmit}
          className="flex flex-col gap-section"
          noValidate
        >
          <section
            aria-label="Branding Aplikasi"
            className="flex flex-col gap-gutter-lg rounded-md bg-card p-gutter-lg shadow-sm"
          >
            <FormField
              label="Nama aplikasi"
              htmlFor="platform-app-name"
              hint="Tampil sebagai judul di header pelanggan dan dashboard."
            >
              <Input
                id="platform-app-name"
                value={form.appName}
                required
                onChange={(event) =>
                  setForm({ ...form, appName: event.target.value })
                }
              />
            </FormField>

            <ImageDropzone
              label="Logo aplikasi"
              max={1}
              images={
                form.logoKey
                  ? [{ key: form.logoKey, url: form.logoUrl || undefined }]
                  : []
              }
              hint="JPG, PNG, atau WebP. Maksimal 5 MB."
              upload={async (file) => {
                const presigned = await presignPlatformLogo({
                  contentType: file.type,
                  sizeBytes: file.size,
                  fileName: file.name,
                });
                return commitImageUpload(presigned, file);
              }}
              onChange={(images) =>
                setForm({
                  ...form,
                  logoKey: images[0]?.key ?? "",
                  logoUrl: images[0]?.url ?? "",
                })
              }
            />
          </section>

          {formError !== null ? (
            <p className="px-gutter-xs text-body-sm text-destructive">
              {formError}
            </p>
          ) : null}

          <div className="flex justify-end">
            <Button
              type="submit"
              disabled={saving}
              className={`${PRIMARY_PILL} min-h-11`}
            >
              {saving ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : (
                <Save aria-hidden />
              )}
              Simpan pengaturan
            </Button>
          </div>
        </form>
      ) : null}
    </>
  );
}

function SettingsSkeleton() {
  return (
    <div className="flex flex-col gap-section">
      <div className="flex flex-col gap-gutter-md rounded-md bg-card p-gutter-lg shadow-sm">
        <Skeleton className="h-6 w-48 rounded-md" />
        <Skeleton className="h-9 w-full rounded-md" />
        <Skeleton className="h-32 w-full rounded-md" />
      </div>
    </div>
  );
}
