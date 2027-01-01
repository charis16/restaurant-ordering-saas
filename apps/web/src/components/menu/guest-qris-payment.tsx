"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  Clock,
  Copy,
  Download,
  LoaderCircle,
  Smartphone,
  TriangleAlert,
} from "lucide-react";

import { Button } from "@/components/ui/button";
import { useToast } from "@/components/ui/toast";
import { fetchQrisImage } from "@/lib/api/public";
import { formatCurrency } from "@/lib/format";
import { downloadBlob, filePart } from "@/lib/table-qr";
import { cn } from "@/lib/utils";

/**
 * The live QRIS collection the customer pays (Phase P5, ADR-047): the scannable
 * QR shown straight from the provider's hosted image url, the server-derived
 * amount, and a countdown to the server's `expiresAt`. It is read-only — it
 * never creates a charge and never marks the payment expired itself; when the
 * countdown hits zero it asks the parent to re-read the backend, which is the
 * only authority on payment state.
 *
 * The image is the provider's own, displayed as-is: nothing is drawn locally
 * from the payload and no QR library is involved, so the customer always scans
 * exactly what Midtrans issued.
 */

type Props = {
  /** The provider's hosted QR image url. Shown verbatim; never reconstructed. */
  qrImageUrl?: string;
  /** Public order token, used to download the image through the API. */
  orderToken: string;
  /** This device's participant token, sent when downloading the image. */
  participantToken: string;
  /** Server-derived order total, in whole IDR. */
  amount: number;
  /** Public order reference, used to name the downloaded image. */
  orderReference: string;
  /** Absolute expiry from the API, as an ISO string. */
  expiresAt?: string;
  /** Fired once when the server-provided expiry is reached. */
  onExpired: () => void;
};

export function QrisPaymentCard({
  qrImageUrl,
  orderToken,
  participantToken,
  amount,
  orderReference,
  expiresAt,
  onExpired,
}: Props) {
  const toast = useToast();
  const remaining = useCountdown(expiresAt);
  const [downloading, setDownloading] = useState(false);
  const url = qrImageUrl?.trim() ? qrImageUrl : undefined;
  const canDownload = Boolean(url);
  // A developer affordance for the official Midtrans QRIS simulator. Gate the
  // variable behind sandbox so the action never ships in a production build.
  const isSandbox = process.env.NEXT_PUBLIC_MIDTRANS_ENV === "sandbox";

  /** Streams the provider's image through the API and saves it as a PNG. */
  const downloadQr = useCallback(async () => {
    setDownloading(true);
    try {
      const image = await fetchQrisImage(participantToken, orderToken);
      downloadBlob(image, `qris-payment-${filePart(orderReference)}.png`);
      toast.success("Kode QR berhasil diunduh.");
    } catch {
      toast.error("Gagal mengunduh kode QR. Coba lagi.");
    } finally {
      setDownloading(false);
    }
  }, [orderToken, orderReference, participantToken, toast]);

  /** Copies the exact provider image url — never the payload — for the simulator. */
  const copyImageUrl = useCallback(async () => {
    if (!url) return;
    try {
      await navigator.clipboard.writeText(url);
      toast.success("URL gambar QR disalin.");
    } catch {
      toast.error("Gagal menyalin URL gambar QR.");
    }
  }, [toast, url]);

  // Re-read the backend once at expiry; the parent decides what the state is.
  // Keyed on the timestamp so a renewed QR (a new expiry) notifies again.
  const notified = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!expiresAt || remaining !== 0 || notified.current === expiresAt) return;
    notified.current = expiresAt;
    onExpired();
  }, [expiresAt, remaining, onExpired]);

  return (
    <section
      aria-labelledby="qris-heading"
      className="flex flex-col gap-gutter-sm"
    >
      <h2
        id="qris-heading"
        className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase"
      >
        Pembayaran QRIS
      </h2>

      <div className="flex flex-col items-center gap-gutter-lg rounded-md bg-card p-gutter-lg">
        <div className="flex w-full flex-col items-center gap-gutter-sm">
          {url ? (
            // Keyed on the url so a renewed QR remounts and reloads.
            <QrImage key={url} url={url} />
          ) : (
            <div className="flex aspect-square w-full max-w-[264px] flex-col items-center justify-center gap-gutter-xs rounded-lg border border-border/40 bg-white p-4 text-center">
              <TriangleAlert className="size-6 text-destructive" aria-hidden />
              <p className="text-body-sm text-muted-foreground">
                Kode QR belum tersedia.
              </p>
            </div>
          )}
          <p className="flex items-center gap-gutter-xs text-body-sm text-muted-foreground">
            <Smartphone className="size-4 shrink-0" aria-hidden />
            Pindai dengan aplikasi pembayaran QRIS apa pun.
          </p>
          {isSandbox && url ? (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="text-muted-foreground"
              onClick={() => void copyImageUrl()}
            >
              <Copy aria-hidden />
              Salin URL QR (sandbox)
            </Button>
          ) : null}
          <Button
            type="button"
            variant="outline"
            size="lg"
            className="h-11 w-full rounded-full text-label-lg"
            disabled={!canDownload || downloading}
            onClick={() => void downloadQr()}
          >
            {downloading ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : (
              <Download aria-hidden />
            )}
            Unduh QRIS
          </Button>
        </div>

        <ul className="w-full overflow-hidden rounded-md bg-background">
          <li className="flex items-center justify-between px-gutter-lg py-gutter-md">
            <span className="text-body-md text-muted-foreground">
              Total pembayaran
            </span>
            <span className="text-headline-md text-foreground tabular-nums">
              {formatCurrency(amount)}
            </span>
          </li>
          <li className="flex items-center justify-between border-t border-border/40 px-gutter-lg py-gutter-md">
            <span className="text-body-md text-muted-foreground">Metode</span>
            <span className="text-body-md text-foreground">QRIS</span>
          </li>
          {expiresAt ? (
            <li className="flex items-center justify-between border-t border-border/40 px-gutter-lg py-gutter-md">
              <span className="flex items-center gap-gutter-xs text-body-md text-muted-foreground">
                <Clock className="size-4 shrink-0" aria-hidden />
                Berlaku hingga
              </span>
              <span
                className="text-headline-md text-foreground tabular-nums"
                aria-label={`Sisa waktu ${formatRemaining(remaining)}`}
              >
                {formatRemaining(remaining)}
              </span>
            </li>
          ) : null}
        </ul>

        <p className="text-center text-body-sm text-muted-foreground">
          Menunggu konfirmasi pembayaran. Status di halaman ini diperbarui
          otomatis.
        </p>
      </div>
    </section>
  );
}

/**
 * The provider's QR image in a white, square frame with the quiet zone scanners
 * need. It reports its own loading and failure, so a slow or unreachable image
 * never looks like a ready-to-scan code.
 */
function QrImage({ url }: { url: string }) {
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");

  return (
    <div className="relative flex aspect-square w-full max-w-[264px] items-center justify-center overflow-hidden rounded-lg border border-border/40 bg-white p-4">
      {/* The provider host is unknown at build time, so a plain <img> is used
          instead of next/image with remote patterns. */}
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img
        src={url}
        alt="Kode QR pembayaran QRIS"
        className={cn(
          "size-full object-contain",
          state !== "ready" && "invisible",
        )}
        onLoad={() => setState("ready")}
        onError={() => setState("error")}
      />
      {state === "loading" ? (
        <LoaderCircle
          className="absolute size-6 animate-spin text-muted-foreground"
          aria-hidden
        />
      ) : null}
      {state === "error" ? (
        <span className="absolute flex flex-col items-center gap-gutter-xs px-gutter-lg text-center text-body-sm text-muted-foreground">
          <TriangleAlert className="size-6 text-destructive" aria-hidden />
          Kode QR gagal dimuat. Periksa koneksi Anda.
        </span>
      ) : null}
    </div>
  );
}

/**
 * Milliseconds until `expiresAt`, re-read every second and clamped at zero. The
 * timestamp is the server's, so the countdown resumes correctly after a refresh
 * instead of restarting. A missing or unparsable timestamp reads as zero.
 */
function useCountdown(expiresAt?: string): number {
  const target = expiresAt ? new Date(expiresAt).getTime() : null;
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    if (target === null || Number.isNaN(target)) return;
    const timer = window.setInterval(() => {
      const current = Date.now();
      setNow(current);
      if (current >= target) window.clearInterval(timer);
    }, 1_000);
    return () => window.clearInterval(timer);
  }, [target]);

  if (target === null || Number.isNaN(target)) return 0;
  return Math.max(0, target - now);
}

/** `m:ss`, never negative. */
function formatRemaining(ms: number): string {
  const totalSeconds = Math.ceil(ms / 1_000);
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}:${String(seconds).padStart(2, "0")}`;
}
