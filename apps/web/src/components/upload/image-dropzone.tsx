"use client";

import { useEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  Check,
  CircleAlert,
  ImagePlus,
  LoaderCircle,
  Upload,
  X,
} from "lucide-react";

import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import type { MenuImage } from "@/lib/api/types";

/**
 * The rules the API enforces for an image upload (type is sniffed from the
 * bytes server-side, the cap is `uploads.MaxImageBytes`). Exported so any other
 * image control validates in the browser the same way this one does.
 */
export const ALLOWED_IMAGE_TYPES = ["image/jpeg", "image/png", "image/webp"];
export const MAX_IMAGE_BYTES = 5 * 1024 * 1024;

type Props = {
  label: string;
  /** Ordered images; the first is the cover/primary image. */
  images: MenuImage[];
  /** Maximum number of images (1 = single image). */
  max: number;
  disabled?: boolean;
  hint?: string;
  /** Uploads one validated file and resolves its storage key. */
  upload: (file: File) => Promise<string>;
  onChange: (images: MenuImage[]) => void;
};

/**
 * Reusable drag-and-drop image field. Files are validated in the browser (type
 * and size), uploaded through the caller's presign flow, and reported as storage
 * keys — never absolute URLs. Existing images can be replaced, reordered and
 * removed before saving, and the first image is the cover. Drag-and-drop or a
 * click both work, including selecting several files at once.
 */
export function ImageDropzone({
  label,
  images,
  max,
  disabled,
  hint,
  upload,
  onChange,
}: Props) {
  const inputRef = useRef<HTMLInputElement>(null);
  const replaceIndexRef = useRef<number | null>(null);
  const blobUrls = useRef<Set<string>>(new Set());

  const [dragOver, setDragOver] = useState(false);
  const [errors, setErrors] = useState<string[]>([]);
  const [progress, setProgress] = useState<{
    done: number;
    total: number;
  } | null>(null);
  const [success, setSuccess] = useState<string | null>(null);
  const toast = useToast();

  useEffect(() => {
    const urls = blobUrls.current;
    return () => urls.forEach((url) => URL.revokeObjectURL(url));
  }, []);

  const busy = progress !== null;
  const full = images.length >= max;
  const single = max === 1;
  // Single image already present: the control replaces it in place.
  const replaces = single && images.length === 1;

  function openPicker(replaceIndex: number | null) {
    replaceIndexRef.current = replaceIndex;
    inputRef.current?.click();
  }

  function applyUploaded(uploaded: MenuImage[], replaceIndex: number | null) {
    if (replaceIndex !== null) {
      const next = images.slice();
      if (uploaded[0]) next[replaceIndex] = uploaded[0];
      onChange(next);
      return;
    }
    onChange([...images, ...uploaded]);
  }

  async function handleFiles(
    list: FileList | File[],
    replaceIndex: number | null,
  ) {
    const incoming = Array.from(list);
    if (incoming.length === 0) return;

    const capacity = replaceIndex !== null ? 1 : max - images.length;
    const candidates = replaceIndex !== null ? incoming.slice(0, 1) : incoming;

    const nextErrors: string[] = [];
    const accepted: File[] = [];
    for (const file of candidates) {
      if (!ALLOWED_IMAGE_TYPES.includes(file.type)) {
        nextErrors.push(`${file.name}: format harus JPG, PNG, atau WebP.`);
      } else if (file.size > MAX_IMAGE_BYTES) {
        nextErrors.push(`${file.name}: ukuran melebihi 5 MB.`);
      } else {
        accepted.push(file);
      }
    }
    if (accepted.length > capacity) {
      nextErrors.push(`Maksimal ${max} gambar.`);
    }
    setErrors(nextErrors);
    setSuccess(null);

    const withinCapacity = accepted.slice(0, capacity);
    if (withinCapacity.length === 0) return;

    setProgress({ done: 0, total: withinCapacity.length });
    const uploaded: MenuImage[] = [];
    try {
      for (const [index, file] of withinCapacity.entries()) {
        const key = await upload(file);
        const url = URL.createObjectURL(file);
        blobUrls.current.add(url);
        uploaded.push({ key, url });
        setProgress({ done: index + 1, total: withinCapacity.length });
      }
    } catch (cause) {
      if (uploaded.length > 0) applyUploaded(uploaded, replaceIndex);
      setProgress(null);
      if (cause instanceof ApiError && cause.code === "SERVICE_UNAVAILABLE") {
        toast.error("Unggah gambar belum tersedia pada lingkungan ini.");
      } else if (cause instanceof ApiError) {
        toast.error(cause.message);
      } else {
        toast.error(cause instanceof Error ? cause.message : "Unggah gagal.");
      }
      return;
    }

    setProgress(null);
    applyUploaded(uploaded, replaceIndex);
    setSuccess(
      uploaded.length > 1
        ? `${uploaded.length} gambar diunggah`
        : "Gambar diunggah",
    );
    if (inputRef.current) inputRef.current.value = "";
  }

  function handleDrop(event: React.DragEvent) {
    event.preventDefault();
    setDragOver(false);
    if (disabled || busy || (full && !replaces)) return;
    void handleFiles(event.dataTransfer.files, replaces ? 0 : null);
  }

  function move(index: number, delta: number) {
    const target = index + delta;
    if (target < 0 || target >= images.length) return;
    const next = images.slice();
    [next[index], next[target]] = [next[target], next[index]];
    onChange(next);
  }

  function remove(index: number) {
    onChange(images.filter((_, i) => i !== index));
  }

  const addDisabled = disabled || busy || (full && !replaces);

  return (
    <div className="flex flex-col gap-gutter-sm">
      <div className="flex items-center justify-between gap-gutter-sm">
        <span className="text-label-md text-foreground">{label}</span>
        {max > 1 ? (
          <span className="text-label-sm text-muted-foreground tabular-nums">
            {images.length}/{max}
          </span>
        ) : null}
      </div>

      {images.length > 0 ? (
        <ul className="grid grid-cols-2 gap-gutter-sm sm:grid-cols-3">
          {images.map((image, index) => (
            <li
              key={`${image.key}-${index}`}
              className="relative overflow-hidden rounded-md border border-border/40 bg-card"
            >
              <button
                type="button"
                disabled={disabled || busy}
                onClick={() => openPicker(index)}
                aria-label={`Ganti gambar ${index + 1}`}
                className="block aspect-square w-full transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
              >
                {image.url ? (
                  // The storage host is unknown at build time, so a plain <img>
                  // is used instead of next/image with remote patterns.
                  // eslint-disable-next-line @next/next/no-img-element
                  <img
                    src={image.url}
                    alt=""
                    className="size-full object-cover"
                  />
                ) : (
                  <span className="flex size-full items-center justify-center text-muted-foreground">
                    <ImagePlus className="size-5" aria-hidden />
                  </span>
                )}
              </button>

              {max > 1 && index === 0 ? (
                <span className="absolute top-1 left-1 rounded-full bg-foreground/80 px-gutter-xs py-0.5 text-label-sm text-card">
                  Utama
                </span>
              ) : null}

              <button
                type="button"
                disabled={disabled || busy}
                onClick={() => remove(index)}
                aria-label={`Hapus gambar ${index + 1}`}
                className="absolute top-1 right-1 inline-flex size-6 items-center justify-center rounded-full bg-foreground/70 text-card transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:opacity-50"
              >
                <X className="size-3.5" aria-hidden />
              </button>

              {max > 1 ? (
                <div className="absolute inset-x-1 bottom-1 flex justify-between">
                  <button
                    type="button"
                    disabled={disabled || busy || index === 0}
                    onClick={() => move(index, -1)}
                    aria-label={`Geser gambar ${index + 1} ke kiri`}
                    className="inline-flex size-6 items-center justify-center rounded-full bg-foreground/70 text-card transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:opacity-40"
                  >
                    <ArrowLeft className="size-3.5" aria-hidden />
                  </button>
                  <button
                    type="button"
                    disabled={disabled || busy || index === images.length - 1}
                    onClick={() => move(index, 1)}
                    aria-label={`Geser gambar ${index + 1} ke kanan`}
                    className="inline-flex size-6 items-center justify-center rounded-full bg-foreground/70 text-card transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:opacity-40"
                  >
                    <ArrowRight className="size-3.5" aria-hidden />
                  </button>
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}

      <button
        type="button"
        disabled={addDisabled}
        onClick={() => openPicker(replaces ? 0 : null)}
        onDragOver={(event) => {
          event.preventDefault();
          if (!addDisabled) setDragOver(true);
        }}
        onDragLeave={() => setDragOver(false)}
        onDrop={handleDrop}
        className={`flex min-h-24 w-full flex-col items-center justify-center gap-gutter-xs rounded-md border border-dashed px-gutter-md py-gutter-lg text-center transition-colors ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-50 ${
          dragOver
            ? "border-ring bg-muted"
            : "border-border/60 bg-card hover:bg-muted/50"
        }`}
      >
        {busy ? (
          <LoaderCircle
            className="size-5 animate-spin text-muted-foreground"
            aria-hidden
          />
        ) : (
          <Upload className="size-5 text-muted-foreground" aria-hidden />
        )}
        <span className="text-label-md text-foreground">
          {replaces
            ? "Ganti gambar"
            : full
              ? `Maksimal ${max} gambar tercapai`
              : single
                ? "Pilih gambar"
                : "Tambah gambar"}
        </span>
        {!full || replaces ? (
          <span className="text-body-sm text-muted-foreground">
            Seret & lepas atau klik untuk memilih
            {single ? "" : " (bisa beberapa sekaligus)"}
          </span>
        ) : null}
      </button>

      <input
        ref={inputRef}
        type="file"
        accept={ALLOWED_IMAGE_TYPES.join(",")}
        multiple={!single}
        className="sr-only"
        disabled={disabled || busy}
        onChange={(event) => {
          const files = event.target.files;
          if (!files || files.length === 0) return;
          const replaceIndex = replaceIndexRef.current;
          replaceIndexRef.current = null;
          void handleFiles(files, replaceIndex);
        }}
      />

      {hint ? (
        <p className="text-body-sm text-muted-foreground">{hint}</p>
      ) : null}

      {progress ? (
        <div className="flex flex-col gap-gutter-xs" role="status">
          <div
            role="progressbar"
            aria-valuemin={0}
            aria-valuemax={progress.total}
            aria-valuenow={progress.done}
            className="h-1.5 w-full overflow-hidden rounded-full bg-muted"
          >
            <div
              className="h-full rounded-full bg-primary transition-[width] ease-state-change"
              style={{ width: `${(progress.done / progress.total) * 100}%` }}
            />
          </div>
          <span className="text-body-sm text-muted-foreground tabular-nums">
            Mengunggah {progress.done}/{progress.total}…
          </span>
        </div>
      ) : null}

      {success && !progress ? (
        <p
          role="status"
          className="flex items-center gap-gutter-xs text-body-sm text-success"
        >
          <Check className="size-4 shrink-0" aria-hidden />
          {success}
        </p>
      ) : null}

      {errors.length > 0 ? (
        <ul className="flex flex-col gap-gutter-xs">
          {errors.map((error) => (
            <li
              key={error}
              role="alert"
              className="flex items-center gap-gutter-xs text-body-sm text-destructive"
            >
              <CircleAlert className="size-4 shrink-0" aria-hidden />
              {error}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}
