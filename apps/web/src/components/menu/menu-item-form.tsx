"use client";

import { useMemo, useState } from "react";
import { Combobox } from "@base-ui/react/combobox";
import { Check, ChevronDown, LoaderCircle, Save } from "lucide-react";

import { ImageDropzone } from "@/components/upload/image-dropzone";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ApiError, type ApiErrorDetail } from "@/lib/api/client";
import {
  commitImageUpload,
  presignMenuImage,
  type MenuItemInput,
} from "@/lib/api/merchant";
import type { Category, MenuImage, MenuItem } from "@/lib/api/types";
import { formatAmountInput, parseAmountInput } from "@/lib/format";
import { cn } from "@/lib/utils";

/** Maximum number of images one menu item may carry (server-enforced too). */
const MAX_ITEM_IMAGES = 5;

export type MenuItemFormValues = MenuItemInput & { isActive?: boolean };

/**
 * iOS sheet field: an inset white surface with a hairline stroke, matching the
 * "Tambah item menu" sheet in the design. Kept without horizontal padding so the
 * category combobox can reserve its own space for the chevron.
 */
const FIELD_CLASS =
  "h-auto w-full rounded-sm border border-input/60 bg-card py-gutter-sm text-body-md text-foreground transition-colors outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/30 disabled:opacity-50 md:text-body-md";

type Props = {
  outletId: string;
  categories: Category[];
  /** Present when editing an existing item. */
  initial?: MenuItem;
  /** Label of the inline submit button; unused when `formId` moves the row. */
  submitLabel?: string;
  /**
   * When set, the form is submitted through this id and its action row moves to
   * the modal footer, so the primary action stays reachable without scrolling.
   */
  formId?: string;
  onSubmit: (values: MenuItemFormValues) => Promise<void>;
  onCancel: () => void;
};

function fieldErrorsFrom(details: ApiErrorDetail[]): Record<string, string> {
  const errors: Record<string, string> = {};
  for (const detail of details) {
    if (detail.field && !errors[detail.field])
      errors[detail.field] = detail.issue;
  }
  return errors;
}

/**
 * Create/edit fields for a menu item. Rendered inline (design previews) it
 * carries its own action row; pass `formId` to move that row into a modal
 * footer instead, where the primary action is always visible.
 */
export function MenuItemForm({
  outletId,
  categories,
  initial,
  submitLabel,
  formId,
  onSubmit,
  onCancel,
}: Props) {
  const [name, setName] = useState(initial?.name ?? "");
  const [description, setDescription] = useState(initial?.description ?? "");
  const [price, setPrice] = useState(
    initial ? formatAmountInput(String(initial.priceAmount)) : "",
  );
  const [categoryId, setCategoryId] = useState(
    initial?.categoryId ?? categories[0]?.id ?? "",
  );
  const [images, setImages] = useState<MenuImage[]>(() => {
    if (!initial) return [];
    if (initial.images && initial.images.length > 0) return initial.images;
    if (initial.imageKey) {
      return [{ key: initial.imageKey, url: initial.imageUrl }];
    }
    return [];
  });
  const [isActive, setIsActive] = useState(initial?.isActive ?? true);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});

  // Selection carries the category id, while the list still renders the record
  // so the popup can be typed into like a search field.
  const categoryItems = useMemo(
    () =>
      Combobox.createItems(categories, {
        getValue: (category) => category.id,
        getLabel: (category) =>
          category.isActive ? category.name : `${category.name} (nonaktif)`,
      }),
    [categories],
  );

  // The popup is portalled so the sheet's overflow cannot clip it. It lands in
  // the iOS theme scope when there is one (see `Modal`) so the palette matches.
  const portalHost =
    typeof document === "undefined"
      ? undefined
      : (document.querySelector<HTMLElement>(".ios-surface") ?? undefined);

  const priceAmount = parseAmountInput(price) ?? Number.NaN;

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;

    const nextErrors: Record<string, string> = {};
    if (!name.trim()) nextErrors.name = "Wajib diisi";
    if (!categoryId) nextErrors.categoryId = "Wajib diisi";
    if (Number.isNaN(priceAmount) || priceAmount < 0) {
      nextErrors.priceAmount = "Masukkan harga dalam rupiah";
    }
    if (Object.keys(nextErrors).length > 0) {
      setFieldErrors(nextErrors);
      setError("Periksa kembali isian yang ditandai.");
      return;
    }

    setPending(true);
    setError(null);
    setFieldErrors({});

    try {
      await onSubmit({
        categoryId,
        name: name.trim(),
        description: description.trim(),
        priceAmount,
        imageKeys: images.map((image) => image.key),
        ...(initial ? { isActive } : {}),
      });
    } catch (cause) {
      if (cause instanceof ApiError) {
        setError(cause.message);
        setFieldErrors(fieldErrorsFrom(cause.details));
      } else {
        setError("Tidak dapat menyimpan item. Coba lagi.");
      }
      setPending(false);
    }
  }

  return (
    <form
      id={formId}
      onSubmit={handleSubmit}
      className="flex flex-col gap-gutter-lg"
      noValidate
    >
      {error ? (
        <Alert variant="destructive">
          <AlertTitle>Gagal menyimpan</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <div className="grid gap-gutter-md sm:grid-cols-2">
        <div className="flex flex-col gap-gutter-xs sm:col-span-2">
          <Label htmlFor="item-name" className="text-label-md text-foreground">
            Nama
          </Label>
          <Input
            id="item-name"
            value={name}
            maxLength={120}
            placeholder="Mis. Sate Ayam Madura"
            disabled={pending}
            className={cn(FIELD_CLASS, "px-gutter-md")}
            aria-invalid={fieldErrors.name ? true : undefined}
            onChange={(event) => setName(event.target.value)}
          />
          {fieldErrors.name ? (
            <p className="text-body-sm text-destructive">{fieldErrors.name}</p>
          ) : null}
        </div>

        <div className="flex flex-col gap-gutter-xs">
          <Label
            htmlFor="item-category"
            className="text-label-md text-foreground"
          >
            Kategori
          </Label>
          <Combobox.Root
            items={categoryItems}
            value={categoryId}
            onValueChange={(value) => setCategoryId(value ?? "")}
            disabled={pending || categories.length === 0}
          >
            <Combobox.InputGroup
              className={cn(
                FIELD_CLASS,
                "flex items-center gap-gutter-xs pr-gutter-sm pl-gutter-md focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/30 data-[disabled]:opacity-50",
              )}
            >
              <Combobox.Input
                id="item-category"
                placeholder={
                  categories.length === 0
                    ? "Belum ada kategori"
                    : "Cari kategori…"
                }
                aria-invalid={fieldErrors.categoryId ? true : undefined}
                className="min-w-0 flex-1 bg-transparent text-body-md text-foreground outline-none placeholder:text-muted-foreground"
              />
              <Combobox.Trigger
                aria-label="Buka daftar kategori"
                className="shrink-0 rounded-full p-1 text-muted-foreground transition-opacity ease-state-change outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
              >
                <ChevronDown className="size-4" aria-hidden />
              </Combobox.Trigger>
            </Combobox.InputGroup>

            <Combobox.Portal container={portalHost}>
              <Combobox.Positioner
                sideOffset={4}
                positionMethod="fixed"
                className="z-[60] outline-none"
              >
                <Combobox.Popup className="w-[var(--anchor-width)] min-w-44 origin-[var(--transform-origin)] overflow-hidden rounded-lg border border-border/40 bg-card p-1 shadow-xl transition-[scale,opacity] duration-100 ease-state-change data-[ending-style]:scale-95 data-[ending-style]:opacity-0 data-[starting-style]:scale-95 data-[starting-style]:opacity-0">
                  <Combobox.Empty className="px-gutter-sm py-3 text-body-sm text-muted-foreground">
                    Kategori tidak ditemukan.
                  </Combobox.Empty>
                  <Combobox.List className="max-h-[min(18rem,var(--available-height))] scroll-py-1 overflow-y-auto overscroll-contain outline-none">
                    {(category: Category) => (
                      <Combobox.Item
                        key={category.id}
                        value={category.id}
                        className="flex cursor-default items-center justify-between gap-gutter-sm rounded-md px-gutter-sm py-2 text-body-md outline-none select-none data-[highlighted]:bg-secondary data-[highlighted]:text-primary data-[selected]:font-medium"
                      >
                        <span className="min-w-0 flex-1 truncate">
                          {category.name}
                          {category.isActive ? "" : " (nonaktif)"}
                        </span>
                        <Combobox.ItemIndicator className="shrink-0 text-primary">
                          <Check className="size-4" aria-hidden />
                        </Combobox.ItemIndicator>
                      </Combobox.Item>
                    )}
                  </Combobox.List>
                </Combobox.Popup>
              </Combobox.Positioner>
            </Combobox.Portal>
          </Combobox.Root>
          {fieldErrors.categoryId ? (
            <p className="text-body-sm text-destructive">
              {fieldErrors.categoryId}
            </p>
          ) : null}
        </div>

        <div className="flex flex-col gap-gutter-xs">
          <Label htmlFor="item-price" className="text-label-md text-foreground">
            Harga (Rp)
          </Label>
          <Input
            id="item-price"
            type="text"
            inputMode="numeric"
            value={price}
            placeholder="10.000"
            disabled={pending}
            className={cn(FIELD_CLASS, "px-gutter-md tabular-nums")}
            aria-invalid={fieldErrors.priceAmount ? true : undefined}
            onChange={(event) =>
              setPrice(formatAmountInput(event.target.value))
            }
          />
          {fieldErrors.priceAmount ? (
            <p className="text-body-sm text-destructive">
              {fieldErrors.priceAmount}
            </p>
          ) : null}
        </div>

        <div className="flex flex-col gap-gutter-xs sm:col-span-2">
          <Label
            htmlFor="item-description"
            className="text-label-md text-foreground"
          >
            Deskripsi
          </Label>
          <textarea
            id="item-description"
            value={description}
            maxLength={500}
            rows={2}
            disabled={pending}
            placeholder="Deskripsi singkat hidangan…"
            onChange={(event) => setDescription(event.target.value)}
            className={cn(FIELD_CLASS, "resize-none px-gutter-md")}
          />
        </div>

        <div className="sm:col-span-2">
          <ImageDropzone
            label="Gambar"
            images={images}
            max={MAX_ITEM_IMAGES}
            disabled={pending}
            hint="JPG, PNG, atau WebP. Maksimal 5 MB per gambar. Gambar pertama menjadi cover."
            upload={async (file) => {
              const presigned = await presignMenuImage({
                outletId,
                contentType: file.type,
                sizeBytes: file.size,
                fileName: file.name,
              });
              return commitImageUpload(presigned, file);
            }}
            onChange={setImages}
          />
        </div>

        {initial ? (
          <label className="flex items-center gap-gutter-sm text-body-md text-foreground sm:col-span-2">
            <input
              type="checkbox"
              checked={isActive}
              disabled={pending}
              onChange={(event) => setIsActive(event.target.checked)}
              className="size-4 rounded border-input accent-primary"
            />
            Tampilkan di menu (aktif)
          </label>
        ) : null}
      </div>

      {formId ? null : (
        <div className="flex items-center justify-end gap-gutter-sm pt-gutter-xs">
          <Button
            type="button"
            variant="ghost"
            disabled={pending}
            onClick={onCancel}
            className="min-h-10 rounded-full bg-card px-gutter-lg text-label-md text-foreground shadow-sm hover:bg-muted"
          >
            Batal
          </Button>
          <Button
            type="submit"
            disabled={pending || categories.length === 0}
            className="min-h-10 rounded-full px-gutter-lg text-label-md"
          >
            {pending ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : (
              <Save aria-hidden />
            )}
            {submitLabel}
          </Button>
        </div>
      )}
    </form>
  );
}
