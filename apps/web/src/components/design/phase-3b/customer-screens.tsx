"use client";

import { useState } from "react";
import {
  Check,
  ChevronLeft,
  CircleAlert,
  Coffee,
  MessageSquarePlus,
  MessageSquareText,
  Pencil,
  Plus,
  ShoppingBag,
  SlidersHorizontal,
  Trash2,
  X,
} from "lucide-react";

import { Stepper } from "@/components/design/phase-3b/primitives";
import {
  CATEGORIES,
  MAX_ITEM_NOTE_LENGTH,
  MAX_ORDER_NOTE_LENGTH,
  OUTLET,
  cartCount,
  cartTotal,
  defaultSelection,
  lineTotal,
  lineUnitPrice,
  selectionDelta,
  type CartLine,
  type MenuProduct,
  type OptionGroup,
} from "@/components/design/phase-3b/mock-data";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { formatCurrency } from "@/lib/format";
import { cn } from "@/lib/utils";

const ALL_CATEGORY = { id: "all", name: "Semua" };

/** Adds a configured product to the cart. Notes are always attached later, in the cart. */
type AddLineFn = (
  product: MenuProduct,
  optionIds: string[],
  quantity: number,
  note: string,
) => void;

type MenuScreenProps = {
  products: MenuProduct[];
  onAddLine: AddLineFn;
  cartCount: number;
  cartTotalAmount: number;
  cartHref: string;
  /** Opens the configuration sheet on first render (screen D). */
  initialOpenProductId?: string;
};

/**
 * Screens C and D — the guest QR menu. Items without groups are added straight
 * to the cart; items with groups open the configuration sheet instead. The menu
 * listing carries no note affordance at all: notes are added in the cart.
 */
export function CustomerMenuScreen({
  products,
  onAddLine,
  cartCount: itemCount,
  cartTotalAmount,
  cartHref,
  initialOpenProductId,
}: MenuScreenProps) {
  const [category, setCategory] = useState(ALL_CATEGORY.id);
  const [openProductId, setOpenProductId] = useState<string | null>(
    initialOpenProductId ?? null,
  );

  const openProduct =
    products.find((product) => product.id === openProductId) ?? null;
  const visible =
    category === ALL_CATEGORY.id
      ? products
      : products.filter((product) => product.categoryId === category);

  return (
    <div className="relative flex h-[600px] flex-col">
      <header className="flex items-center gap-3 border-b px-4 py-3">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary text-primary-foreground">
          <Coffee className="size-4" aria-hidden />
        </span>
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="truncate text-sm font-medium">{OUTLET.name}</span>
          <span className="truncate text-xs text-muted-foreground">
            {OUTLET.tagline}
          </span>
        </div>
        <Badge variant="secondary">{OUTLET.tableLabel}</Badge>
      </header>

      <div className="flex gap-2 overflow-x-auto border-b px-4 py-2">
        {[ALL_CATEGORY, ...CATEGORIES].map((item) => (
          <button
            key={item.id}
            type="button"
            aria-pressed={category === item.id}
            onClick={() => setCategory(item.id)}
            className={cn(
              "shrink-0 rounded-full border px-3 py-1 text-xs font-medium transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
              category === item.id
                ? "border-primary bg-primary text-primary-foreground"
                : "border-border text-muted-foreground hover:text-foreground",
            )}
          >
            {item.name}
          </button>
        ))}
      </div>

      <ul className="flex min-h-0 flex-1 flex-col divide-y overflow-y-auto">
        {visible.map((product) => (
          <li
            key={product.id}
            className={cn(
              "flex items-start gap-3 px-4 py-3",
              !product.isAvailable && "opacity-60",
            )}
          >
            <div className="flex size-20 shrink-0 items-center justify-center overflow-hidden rounded-xl border bg-muted">
              <ProductThumb imageUrl={product.imageUrl} />
            </div>

            <div className="flex min-w-0 flex-1 flex-col gap-1">
              <span className="text-sm font-medium">{product.name}</span>
              <p className="line-clamp-2 text-xs text-muted-foreground">
                {product.description}
              </p>
              <div className="mt-1 flex items-center justify-between gap-2">
                <span className="flex flex-col">
                  <span className="text-sm font-medium tabular-nums">
                    {formatCurrency(product.priceAmount)}
                  </span>
                  {product.groups.length > 0 ? (
                    <span className="text-xs text-muted-foreground">
                      {product.groups.length} grup opsi
                    </span>
                  ) : null}
                </span>

                {product.isAvailable ? (
                  product.groups.length > 0 ? (
                    <Button
                      type="button"
                      size="xs"
                      variant="outline"
                      className="shrink-0"
                      onClick={() => setOpenProductId(product.id)}
                    >
                      <SlidersHorizontal aria-hidden />
                      Pilih Opsi
                    </Button>
                  ) : (
                    <Button
                      type="button"
                      size="xs"
                      className="shrink-0"
                      onClick={() => onAddLine(product, [], 1, "")}
                    >
                      <Plus aria-hidden />
                      Tambah
                    </Button>
                  )
                ) : (
                  <Button
                    type="button"
                    size="xs"
                    variant="secondary"
                    className="shrink-0"
                    disabled
                  >
                    Habis
                  </Button>
                )}
              </div>
            </div>
          </li>
        ))}
      </ul>

      <div className="border-t bg-background px-4 py-3">
        <a
          href={cartHref}
          className={cn(
            "flex h-12 items-center gap-3 rounded-xl bg-primary px-3 text-primary-foreground transition-opacity outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
            itemCount === 0 && "pointer-events-none opacity-50",
          )}
        >
          <ShoppingBag className="size-4 shrink-0" aria-hidden />
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="text-sm font-medium">{itemCount} item</span>
            <span className="text-xs tabular-nums opacity-80">
              {formatCurrency(cartTotalAmount)}
            </span>
          </span>
          <span className="shrink-0 text-sm font-medium">Lihat keranjang</span>
        </a>
      </div>

      {openProduct ? (
        <ProductSheet
          product={openProduct}
          onClose={() => setOpenProductId(null)}
          onAdd={(optionIds, quantity) => {
            onAddLine(openProduct, optionIds, quantity, "");
            setOpenProductId(null);
          }}
        />
      ) : null}
    </div>
  );
}

type CartProps = {
  lines: CartLine[];
  /** Complementary products derived from the cart's categories. */
  recommendations: MenuProduct[];
  orderNote: string;
  onRemove: (lineId: string) => void;
  onChangeQuantity: (lineId: string, quantity: number) => void;
  onChangeNote: (lineId: string, note: string) => void;
  onChangeOrderNote: (note: string) => void;
  onAddLine: AddLineFn;
};

/**
 * Screen E — guest cart. Fixed order: header carrying the table label, the
 * related-menu carousel, the item list with per-item notes, the order-level
 * note, then the totals and the primary action. Item notes open a bottom sheet
 * and are never merged with the order note.
 */
export function CartScreen({
  lines,
  recommendations,
  orderNote,
  onRemove,
  onChangeQuantity,
  onChangeNote,
  onChangeOrderNote,
  onAddLine,
}: CartProps) {
  const [openProduct, setOpenProduct] = useState<MenuProduct | null>(null);
  const [noteLineId, setNoteLineId] = useState<string | null>(null);
  const editingLine = lines.find((line) => line.id === noteLineId) ?? null;
  const total = cartTotal(lines);

  return (
    <div className="relative flex h-[600px] flex-col">
      <header className="flex items-center gap-3 border-b px-4 py-3">
        <span className="flex size-8 shrink-0 items-center justify-center rounded-lg border">
          <ChevronLeft className="size-4" aria-hidden />
        </span>
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="truncate text-sm font-medium">Keranjang</span>
          <span className="truncate text-xs text-muted-foreground">
            {cartCount(lines)} item
          </span>
        </div>
        <Badge variant="secondary" className="shrink-0">
          {OUTLET.tableLabel}
        </Badge>
      </header>

      {recommendations.length > 0 ? (
        <section className="flex flex-col gap-2 border-b px-4 py-3">
          <h2 className="text-sm font-semibold">Mungkin Kamu Juga Suka</h2>
          <ul className="-mx-4 flex snap-x snap-mandatory gap-2 overflow-x-auto px-4 pb-1">
            {recommendations.map((product) => (
              <li key={product.id} className="w-56 shrink-0 snap-start">
                <div className="flex h-full items-center gap-3 rounded-xl border bg-background p-2.5">
                  <div className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-muted">
                    <ProductThumb imageUrl={product.imageUrl} />
                  </div>
                  <div className="flex min-w-0 flex-1 flex-col gap-1">
                    <span className="line-clamp-2 text-xs font-medium">
                      {product.name}
                    </span>
                    <span className="text-xs text-muted-foreground tabular-nums">
                      {formatCurrency(product.priceAmount)}
                    </span>
                    {product.groups.length > 0 ? (
                      <Button
                        type="button"
                        size="xs"
                        variant="outline"
                        className="mt-0.5 w-full"
                        onClick={() => setOpenProduct(product)}
                      >
                        <SlidersHorizontal aria-hidden />
                        Pilih Opsi
                      </Button>
                    ) : (
                      <Button
                        type="button"
                        size="xs"
                        variant="outline"
                        className="mt-0.5 w-full"
                        onClick={() => onAddLine(product, [], 1, "")}
                      >
                        <Plus aria-hidden />
                        Tambah
                      </Button>
                    )}
                  </div>
                </div>
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        {lines.length === 0 ? (
          <p className="m-4 rounded-xl border border-dashed px-4 py-6 text-center text-sm text-muted-foreground">
            Keranjang masih kosong. Tambahkan item dari menu.
          </p>
        ) : (
          <ul className="flex flex-col divide-y">
            {lines.map((line) => (
              <li key={line.id} className="flex items-start gap-3 px-4 py-3">
                <div className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded-lg border bg-muted">
                  <ProductThumb imageUrl={line.imageUrl} />
                </div>

                <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                  <div className="flex items-start justify-between gap-2">
                    <span className="min-w-0 text-sm font-medium">
                      {line.name}
                    </span>
                    <span className="shrink-0 text-sm font-medium tabular-nums">
                      {formatCurrency(lineTotal(line))}
                    </span>
                  </div>

                  <p className="text-xs text-muted-foreground">
                    {line.options.length > 0
                      ? line.options
                          .map((option) => option.optionName)
                          .join(" · ")
                      : "Tanpa opsi"}
                  </p>

                  {line.quantity > 1 ? (
                    <span className="text-xs text-muted-foreground tabular-nums">
                      {formatCurrency(lineUnitPrice(line))} × {line.quantity}
                    </span>
                  ) : null}

                  <LineNote line={line} onEdit={() => setNoteLineId(line.id)} />

                  <div className="mt-0.5 flex items-center justify-between gap-2">
                    <Stepper
                      value={line.quantity}
                      onChange={(value) => onChangeQuantity(line.id, value)}
                      min={1}
                      max={20}
                      label={line.name}
                    />
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="ghost"
                      aria-label={`Hapus ${line.name}`}
                      onClick={() => onRemove(line.id)}
                    >
                      <Trash2 aria-hidden />
                    </Button>
                  </div>
                </div>
              </li>
            ))}
          </ul>
        )}

        {lines.length > 0 ? (
          <section className="flex flex-col gap-2 border-t px-4 py-3">
            <h2 className="text-sm font-semibold">Catatan untuk pesanan</h2>
            <NoteTextarea
              ariaLabel="Catatan untuk pesanan"
              value={orderNote}
              onChange={onChangeOrderNote}
              maxLength={MAX_ORDER_NOTE_LENGTH}
              rows={3}
              placeholder="Contoh: Pesanan dibungkus terpisah, tidak perlu sedotan, atau permintaan lainnya..."
            />
          </section>
        ) : null}
      </div>

      <div className="flex flex-col gap-2 border-t bg-background px-4 py-3">
        <div className="flex items-center justify-between text-sm">
          <span className="text-muted-foreground">Subtotal</span>
          <span className="tabular-nums">{formatCurrency(total)}</span>
        </div>
        <div className="flex items-center justify-between text-sm font-medium">
          <span>Total</span>
          <span className="tabular-nums">{formatCurrency(total)}</span>
        </div>
        <Button
          type="button"
          size="lg"
          className="h-12"
          disabled={lines.length === 0}
        >
          Buat Pesanan
        </Button>
      </div>

      {openProduct ? (
        <ProductSheet
          product={openProduct}
          onClose={() => setOpenProduct(null)}
          onAdd={(optionIds, quantity) => {
            onAddLine(openProduct, optionIds, quantity, "");
            setOpenProduct(null);
          }}
        />
      ) : null}

      {editingLine ? (
        <NoteSheet
          key={editingLine.id}
          line={editingLine}
          onClose={() => setNoteLineId(null)}
          onSave={(note) => {
            onChangeNote(editingLine.id, note);
            setNoteLineId(null);
          }}
        />
      ) : null}
    </div>
  );
}

type SheetProps = {
  product: MenuProduct;
  onClose: () => void;
  onAdd: (optionIds: string[], quantity: number) => void;
};

/**
 * Screen D — configuration sheet, rendered over its parent's relative
 * container. Groups with no active option are not rendered at all, so a product
 * without options can never open an empty sheet. Item notes are deliberately
 * absent here: they are added in the cart.
 */
function ProductSheet({ product, onClose, onAdd }: SheetProps) {
  const [selected, setSelected] = useState<string[]>(() =>
    defaultSelection(product),
  );
  const [quantity, setQuantity] = useState(1);

  const groups = product.groups
    .map((group) => ({
      ...group,
      options: group.options.filter((option) => option.isActive),
    }))
    .filter((group) => group.options.length > 0);

  function chosenIn(group: OptionGroup): number {
    return group.options.filter((option) => selected.includes(option.id))
      .length;
  }

  function toggle(group: OptionGroup, optionId: string) {
    setSelected((current) => {
      if (group.selectionType === "SINGLE") {
        return [
          ...current.filter(
            (id) => !group.options.some((option) => option.id === id),
          ),
          optionId,
        ];
      }
      if (current.includes(optionId)) {
        return current.filter((id) => id !== optionId);
      }
      if (chosenIn(group) >= group.maxSelect) return current;
      return [...current, optionId];
    });
  }

  const unmet = groups.filter(
    (group) =>
      group.isRequired && chosenIn(group) < Math.max(1, group.minSelect),
  );
  const valid = unmet.length === 0;
  const total =
    (product.priceAmount + selectionDelta(product.groups, selected)) * quantity;

  return (
    <SheetShell label="Tutup panel produk" onClose={onClose}>
      <SheetHeader product={product} onClose={onClose} />

      <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto px-4 pb-4">
        {groups.map((group) => {
          const multiple = group.selectionType === "MULTIPLE";
          return (
            <div key={group.id} className="flex flex-col gap-2">
              <div className="flex items-center gap-2">
                <span className="text-sm font-medium">{group.name}</span>
                <Badge variant={group.isRequired ? "secondary" : "outline"}>
                  {group.isRequired ? "Wajib" : "Opsional"}
                </Badge>
                <span className="ml-auto shrink-0 text-xs text-muted-foreground">
                  {multiple ? `Maks ${group.maxSelect}` : "Pilih satu"}
                </span>
              </div>

              <div
                role={multiple ? "group" : "radiogroup"}
                aria-label={group.name}
                className="flex flex-col gap-1.5"
              >
                {group.options.map((option) => (
                  <ChoiceRow
                    key={option.id}
                    label={option.name}
                    delta={option.priceDeltaAmount}
                    multiple={multiple}
                    selected={selected.includes(option.id)}
                    onSelect={() => toggle(group, option.id)}
                  />
                ))}
              </div>
            </div>
          );
        })}
      </div>

      <div className="flex flex-col gap-2 border-t px-4 py-3">
        {valid ? null : (
          <p className="flex items-start gap-1.5 text-xs text-destructive">
            <CircleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden />
            Pilih opsi wajib terlebih dahulu:{" "}
            {unmet.map((group) => group.name).join(", ")}.
          </p>
        )}

        <div className="flex items-center gap-3">
          <Stepper
            value={quantity}
            onChange={setQuantity}
            min={1}
            max={20}
            label="jumlah"
          />
          <Button
            type="button"
            className="h-auto flex-1 flex-col gap-0.5 py-2"
            disabled={!valid}
            onClick={() => onAdd(selected, quantity)}
          >
            <span>Tambah ke Pesanan</span>
            <span className="text-xs tabular-nums opacity-80">
              {formatCurrency(total)}
            </span>
          </Button>
        </div>
      </div>
    </SheetShell>
  );
}

/**
 * Screen E — note sheet for a single cart item. Lightweight bottom sheet with
 * the item identity, a capped free-text field, and save/remove actions. Notes
 * always belong to one cart line and are never mixed with the order note.
 */
function NoteSheet({
  line,
  onClose,
  onSave,
}: {
  line: CartLine;
  onClose: () => void;
  onSave: (note: string) => void;
}) {
  const [draft, setDraft] = useState(line.note);
  const summary =
    line.options.length > 0
      ? line.options.map((option) => option.optionName).join(" · ")
      : "Tanpa opsi";

  return (
    <SheetShell label={`Tutup catatan ${line.name}`} onClose={onClose}>
      <div className="flex items-start gap-3 px-4 pb-3">
        <div className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded-xl border bg-muted">
          <ProductThumb imageUrl={line.imageUrl} />
        </div>
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="truncate text-sm font-medium">{line.name}</span>
          <span className="truncate text-xs text-muted-foreground">
            {summary}
          </span>
        </div>
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label="Tutup"
          onClick={onClose}
        >
          <X aria-hidden />
        </Button>
      </div>

      <div className="px-4 pb-4">
        <NoteTextarea
          ariaLabel={`Catatan untuk ${line.name}`}
          value={draft}
          onChange={setDraft}
          maxLength={MAX_ITEM_NOTE_LENGTH}
          rows={3}
          placeholder="Contoh: Jangan terlalu banyak es."
        />
      </div>

      <div className="flex items-center gap-2 border-t px-4 py-3">
        {line.note ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="text-destructive hover:text-destructive"
            onClick={() => onSave("")}
          >
            Hapus catatan
          </Button>
        ) : null}
        <div className="ml-auto flex items-center gap-2">
          <Button type="button" size="sm" variant="ghost" onClick={onClose}>
            Batal
          </Button>
          <Button type="button" size="sm" onClick={() => onSave(draft)}>
            Simpan
          </Button>
        </div>
      </div>
    </SheetShell>
  );
}

/** Shared bottom-sheet chrome: backdrop plus a panel anchored to the phone frame. */
function SheetShell({
  label,
  onClose,
  children,
}: {
  label: string;
  onClose: () => void;
  children: React.ReactNode;
}) {
  return (
    <>
      <button
        type="button"
        aria-label={label}
        className="absolute inset-0 z-10 bg-foreground/30"
        onClick={onClose}
      />
      <div className="absolute inset-x-0 bottom-0 z-20">
        <div className="flex max-h-[520px] flex-col overflow-hidden rounded-t-2xl border-t bg-background shadow-lg">
          <div className="flex justify-center pt-2 pb-1">
            <span className="h-1 w-10 rounded-full bg-border" aria-hidden />
          </div>
          {children}
        </div>
      </div>
    </>
  );
}

/** Shared sheet chrome: product identity and a close affordance. */
function SheetHeader({
  product,
  onClose,
}: {
  product: MenuProduct;
  onClose: () => void;
}) {
  return (
    <div className="flex items-start gap-3 px-4 pb-3">
      <div className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded-xl border bg-muted">
        <ProductThumb imageUrl={product.imageUrl} />
      </div>
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-sm font-medium">{product.name}</span>
        <span className="text-xs text-muted-foreground tabular-nums">
          {formatCurrency(product.priceAmount)}
        </span>
      </div>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label="Tutup"
        onClick={onClose}
      >
        <X aria-hidden />
      </Button>
    </div>
  );
}

/**
 * Per-item note inside the cart: an editable chip when the line has a note, or
 * a "Tambah catatan" action when it does not. Both open the note bottom sheet.
 */
function LineNote({ line, onEdit }: { line: CartLine; onEdit: () => void }) {
  return line.note ? (
    <button
      type="button"
      aria-label={`Ubah catatan untuk ${line.name}`}
      onClick={onEdit}
      className="flex w-full items-start gap-1.5 rounded-md bg-muted px-2 py-1 text-left text-xs transition-colors outline-none hover:bg-muted/60 focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      <MessageSquareText
        className="mt-0.5 size-3 shrink-0 text-muted-foreground"
        aria-hidden
      />
      <span className="min-w-0 flex-1 italic">{line.note}</span>
      <Pencil
        className="mt-0.5 size-3 shrink-0 text-muted-foreground"
        aria-hidden
      />
    </button>
  ) : (
    <button
      type="button"
      onClick={onEdit}
      className="flex w-fit items-center gap-1 rounded-md py-1 text-xs font-medium text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      <MessageSquarePlus className="size-3.5" aria-hidden />
      Tambah catatan
    </button>
  );
}

/** Free-text note input with a live character counter. */
function NoteTextarea({
  value,
  onChange,
  maxLength,
  placeholder,
  ariaLabel,
  rows = 2,
}: {
  value: string;
  onChange: (value: string) => void;
  maxLength: number;
  placeholder: string;
  ariaLabel: string;
  rows?: number;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-right text-xs text-muted-foreground tabular-nums">
        {value.length}/{maxLength}
      </span>
      <textarea
        aria-label={ariaLabel}
        value={value}
        rows={rows}
        maxLength={maxLength}
        onChange={(event) => onChange(event.target.value)}
        placeholder={placeholder}
        className="w-full resize-none rounded-lg border border-input bg-transparent px-2.5 py-2 text-sm transition-colors outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50"
      />
    </div>
  );
}

/** Placeholder tile used everywhere a product image would render. */
function ProductThumb({
  imageUrl,
  className,
}: {
  imageUrl: string;
  className?: string;
}) {
  if (imageUrl) {
    // eslint-disable-next-line @next/next/no-img-element
    return <img src={imageUrl} alt="" className="size-full object-cover" />;
  }
  return (
    <Coffee
      className={cn("size-4 text-muted-foreground", className)}
      aria-hidden
    />
  );
}

function ChoiceRow({
  label,
  delta,
  selected,
  multiple,
  onSelect,
}: {
  label: string;
  delta: number;
  selected: boolean;
  multiple: boolean;
  onSelect: () => void;
}) {
  return (
    <button
      type="button"
      role={multiple ? "checkbox" : "radio"}
      aria-checked={selected}
      onClick={onSelect}
      className={cn(
        "flex items-center gap-3 rounded-lg border px-3 py-2 text-left transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
        selected
          ? "border-primary/60 bg-primary/5"
          : "border-border hover:bg-muted/60",
      )}
    >
      <span
        aria-hidden
        className={cn(
          "flex size-4 shrink-0 items-center justify-center border transition-colors",
          multiple ? "rounded-[5px]" : "rounded-full",
          selected ? "border-primary" : "border-input",
        )}
      >
        {selected ? (
          multiple ? (
            <Check className="size-3 text-primary" aria-hidden />
          ) : (
            <span className="size-2 rounded-full bg-primary" />
          )
        ) : null}
      </span>

      <span className="min-w-0 flex-1 text-sm">{label}</span>

      {delta > 0 ? (
        <span className="shrink-0 text-sm text-muted-foreground tabular-nums">
          +{formatCurrency(delta)}
        </span>
      ) : null}
    </button>
  );
}
