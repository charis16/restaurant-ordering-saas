"use client";

import { useEffect, useState } from "react";
import { LoaderCircle, UtensilsCrossed, X } from "lucide-react";

import { Button } from "@/components/ui/button";
import type { CartLine } from "@/lib/api/types";
import { MAX_ITEM_NOTE_LENGTH } from "@/lib/api/types";

/**
 * Lightweight bottom sheet for one cart line's note (Phase 5B). Notes belong to
 * a single line and are never mixed with the order-level note, so they are
 * edited here rather than inline. The field is capped at the server's limit
 * (200); clearing an existing note sends an empty string, which the server
 * stores as NULL.
 */
export function CartNoteSheet({
  line,
  submitting = false,
  error = null,
  onSubmit,
  onClose,
}: {
  line: CartLine;
  submitting?: boolean;
  error?: string | null;
  onSubmit: (note: string) => void;
  onClose: () => void;
}) {
  const [draft, setDraft] = useState(line.note ?? "");

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") onClose();
    }
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [onClose]);

  const summary =
    line.options.length > 0
      ? line.options.map((option) => option.optionName).join(" · ")
      : "Tanpa opsi";

  return (
    <div className="fixed inset-0 z-50 mx-auto flex max-w-md flex-col justify-end">
      <button
        type="button"
        aria-label={`Tutup catatan ${line.itemName}`}
        className="absolute inset-0 bg-foreground/40 backdrop-blur-xs"
        onClick={onClose}
      />

      <div
        role="dialog"
        aria-modal="true"
        aria-label={`Catatan untuk ${line.itemName}`}
        className="relative flex flex-col overflow-hidden rounded-t-xl bg-background px-page-margin pt-gutter-sm pb-gutter-xl shadow-xl"
      >
        <span className="mx-auto h-1 w-9 rounded-full bg-border" aria-hidden />

        <div className="flex items-start justify-between gap-gutter-md pt-gutter-lg pb-gutter-md">
          <div className="flex min-w-0 items-center gap-gutter-md">
            <div className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded bg-muted">
              {line.imageUrl ? (
                // eslint-disable-next-line @next/next/no-img-element
                <img
                  src={line.imageUrl}
                  alt=""
                  className="size-full object-cover"
                />
              ) : (
                <UtensilsCrossed
                  className="size-5 text-muted-foreground"
                  aria-hidden
                />
              )}
            </div>
            <div className="flex min-w-0 flex-col">
              <span className="truncate text-headline-md text-foreground">
                {line.itemName}
              </span>
              <span className="truncate text-body-sm text-muted-foreground">
                {summary}
              </span>
            </div>
          </div>
          <button
            type="button"
            aria-label="Tutup"
            onClick={onClose}
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
          >
            <X className="size-4.5" aria-hidden />
          </button>
        </div>

        <div className="flex flex-col gap-gutter-sm">
          <div className="flex items-center justify-between px-gutter-xs">
            <span className="text-label-md tracking-wide text-muted-foreground uppercase">
              Catatan
            </span>
            <span className="text-label-sm text-muted-foreground tabular-nums">
              {draft.length}/{MAX_ITEM_NOTE_LENGTH}
            </span>
          </div>
          <div className="overflow-hidden rounded-md bg-card">
            <textarea
              aria-label={`Catatan untuk ${line.itemName}`}
              value={draft}
              rows={3}
              maxLength={MAX_ITEM_NOTE_LENGTH}
              onChange={(event) => setDraft(event.target.value)}
              placeholder="Contoh: Jangan terlalu banyak es."
              className="w-full resize-none border-0 bg-transparent p-gutter-lg text-body-md text-foreground outline-none placeholder:text-muted-foreground focus:ring-0"
            />
          </div>
        </div>

        {error ? (
          <p className="pt-gutter-md text-body-sm text-destructive">{error}</p>
        ) : null}

        <div className="flex flex-col gap-gutter-sm pt-gutter-lg">
          <Button
            type="button"
            size="lg"
            className="h-11 w-full rounded-full text-label-lg"
            disabled={submitting}
            onClick={() => onSubmit(draft)}
          >
            {submitting ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : null}
            Simpan Catatan
          </Button>
          {line.note ? (
            <Button
              type="button"
              size="lg"
              variant="ghost"
              className="h-11 w-full rounded-full text-label-lg text-destructive hover:text-destructive"
              disabled={submitting}
              onClick={() => onSubmit("")}
            >
              Hapus catatan
            </Button>
          ) : (
            <Button
              type="button"
              size="lg"
              variant="ghost"
              className="h-11 w-full rounded-full text-label-lg"
              disabled={submitting}
              onClick={onClose}
            >
              Batal
            </Button>
          )}
        </div>
      </div>
    </div>
  );
}
