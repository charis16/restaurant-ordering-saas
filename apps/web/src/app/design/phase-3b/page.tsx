"use client";

import { useEffect, useState } from "react";
import { Check, FlaskConical } from "lucide-react";

import {
  CartScreen,
  CustomerMenuScreen,
} from "@/components/design/phase-3b/customer-screens";
import { MerchantMenuPreview } from "@/components/design/phase-3b/merchant-screen";
import { OptionsEditor } from "@/components/design/phase-3b/options-editor";
import { PhoneFrame } from "@/components/design/phase-3b/primitives";
import {
  PRODUCTS,
  SAMPLE_CART,
  cartCount,
  cartTotal,
  newId,
  recommendProducts,
  selectedOptionDetails,
  type CartLine,
  type MenuProduct,
  type OptionGroup,
} from "@/components/design/phase-3b/mock-data";
import { formatCurrency } from "@/lib/format";
import { cn } from "@/lib/utils";

const PRINT_STYLES = `
@media print {
  .phase-3b-board { background: #fff !important; }
  .board-section { break-inside: avoid; }
  @page { size: A4 landscape; margin: 10mm; }
}
`;

const NAV = [
  { href: "#screen-a", label: "A · Menu management" },
  { href: "#screen-b", label: "B · Editor opsi" },
  { href: "#screen-cde", label: "C–E · Menu pelanggan" },
  { href: "#ux-rules", label: "Aturan UX" },
];

const UX_RULES = [
  "Produk tanpa opsi ditambahkan langsung ke keranjang dari daftar menu, tanpa modal.",
  "Produk beropsi membuka bottom sheet konfigurasi sebelum masuk keranjang.",
  "Daftar menu tidak menampilkan aksi catatan apa pun.",
  "Grup varian/tambahan yang kosong tidak pernah ditampilkan.",
  "Pelanggan tidak pernah dipaksa mengonfigurasi produk tanpa opsi.",
  "Catatan item dan catatan pesanan adalah dua hal terpisah dan tidak pernah digabung.",
  "Catatan item ditambahkan atau diubah setelah produk masuk keranjang.",
  "Catatan item diubah lewat bottom sheet ringan, bukan dengan memperluas baris keranjang.",
  "Opsi atau catatan yang berbeda membuat baris keranjang terpisah; opsi dan catatan yang sama boleh digabung jumlahnya.",
  "Label meja tampil di ujung kanan baris header keranjang.",
  'Rekomendasi "Mungkin Kamu Juga Suka" tampil tepat di bawah header keranjang, dalam satu baris gulir horizontal.',
  'Rekomendasi "Mungkin Kamu Juga Suka" memakai pasangan kategori pelengkap dan tidak mengulang item yang sudah di keranjang.',
  "Kartu rekomendasi berbentuk melebar dengan gambar di kolom kiri dan teks di kolom kanan.",
  "Rekomendasi digulir horizontal dalam satu baris dan tidak pernah membungkus ke baris kedua.",
  "Batas catatan item 200 karakter, catatan pesanan 300 karakter, keduanya dengan penghitung langsung.",
  "Pemesanan pelanggan tidak memerlukan akun atau login.",
  "Harga memakai format Rupiah dengan angka tabular agar mudah dipindai.",
];

function lineSignature(
  options: { groupName: string; optionName: string }[],
  note: string,
) {
  return `${options
    .map((option) => `${option.groupName}:${option.optionName}`)
    .sort()
    .join("|")}::${note}`;
}

/** Isolated design canvas for the Phase 3B menu-options UI. Mock data only. */
export default function Phase3BDesignPage() {
  const [products, setProducts] = useState<MenuProduct[]>(PRODUCTS);
  const [cart, setCart] = useState<CartLine[]>(SAMPLE_CART);
  const [orderNote, setOrderNote] = useState("");
  const [editingId, setEditingId] = useState<string | null>(null);

  const editingProduct =
    products.find((product) => product.id === editingId) ?? null;
  const latte = products.find((product) => product.id === "p-latte") ?? null;

  useEffect(() => {
    if (!editingProduct) return;
    function handleKey(event: KeyboardEvent) {
      if (event.key === "Escape") setEditingId(null);
    }
    window.addEventListener("keydown", handleKey);
    return () => window.removeEventListener("keydown", handleKey);
  }, [editingProduct]);

  function saveItem(item: MenuProduct) {
    setProducts((current) =>
      current.some((product) => product.id === item.id)
        ? current.map((product) => (product.id === item.id ? item : product))
        : [...current, item],
    );
  }

  function saveGroups(productId: string, groups: OptionGroup[]) {
    setProducts((current) =>
      current.map((product) =>
        product.id === productId ? { ...product, groups } : product,
      ),
    );
  }

  function toggleAvailability(productId: string) {
    setProducts((current) =>
      current.map((product) =>
        product.id === productId
          ? { ...product, isAvailable: !product.isAvailable }
          : product,
      ),
    );
  }

  function addLine(
    product: MenuProduct,
    optionIds: string[],
    quantity: number,
    note: string,
  ) {
    const options = selectedOptionDetails(product.groups, optionIds);
    const trimmedNote = note.trim();
    const signature = lineSignature(options, trimmedNote);

    setCart((current) => {
      const index = current.findIndex(
        (line) =>
          line.productId === product.id &&
          lineSignature(line.options, line.note) === signature,
      );

      if (index >= 0) {
        return current.map((line, position) =>
          position === index
            ? { ...line, quantity: line.quantity + quantity }
            : line,
        );
      }

      return [
        ...current,
        {
          id: newId("l"),
          productId: product.id,
          name: product.name,
          imageUrl: product.imageUrl,
          quantity,
          basePriceAmount: product.priceAmount,
          options,
          note: trimmedNote,
        },
      ];
    });
  }

  function removeLine(lineId: string) {
    setCart((current) => current.filter((line) => line.id !== lineId));
  }

  function changeQuantity(lineId: string, quantity: number) {
    setCart((current) =>
      current.map((line) =>
        line.id === lineId ? { ...line, quantity } : line,
      ),
    );
  }

  /**
   * Editing a note can make a line identical to another one, so the same
   * product + options + note rule that applies to `addLine` applies here too.
   */
  function changeNote(lineId: string, note: string) {
    setCart((current) => {
      const target = current.find((line) => line.id === lineId);
      if (!target) return current;

      const trimmed = note.trim();
      const signature = lineSignature(target.options, trimmed);
      const others = current.filter((line) => line.id !== lineId);
      const twin = others.find(
        (line) =>
          line.productId === target.productId &&
          lineSignature(line.options, line.note) === signature,
      );

      if (twin) {
        return others.map((line) =>
          line.id === twin.id
            ? { ...line, quantity: line.quantity + target.quantity }
            : line,
        );
      }

      return current.map((line) =>
        line.id === lineId ? { ...line, note: trimmed } : line,
      );
    });
  }

  const itemCount = cartCount(cart);
  const total = cartTotal(cart);
  const cartHref = "#screen-cde";
  const recommendations = recommendProducts(products, cart);

  return (
    <main className="phase-3b-board min-h-svh bg-muted/40">
      <style>{PRINT_STYLES}</style>

      <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-12 px-5 py-10 md:px-8">
        <header className="flex flex-col gap-4">
          <span className="w-fit rounded-full border bg-background px-3 py-1 font-mono text-xs text-muted-foreground">
            Phase 3B · UI design preview
          </span>
          <div className="flex flex-col gap-2">
            <h1 className="font-heading text-3xl font-semibold tracking-tight">
              Menu options — varian &amp; tambahan
            </h1>
            <p className="max-w-3xl text-sm text-muted-foreground">
              Pratinjau desain untuk Phase 3B pada platform QR ordering coffee
              shop. Seluruh data adalah mock dan tidak ada panggilan API.
            </p>
          </div>

          <nav
            className="flex flex-wrap gap-2 print:hidden"
            aria-label="Navigasi layar"
          >
            {NAV.map((item) => (
              <a
                key={item.href}
                href={item.href}
                className="rounded-full border bg-background px-3 py-1 text-xs font-medium text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
              >
                {item.label}
              </a>
            ))}
          </nav>

          <p className="flex items-start gap-2 rounded-lg border border-dashed bg-background px-3 py-2 text-xs text-muted-foreground">
            <FlaskConical className="mt-0.5 size-3.5 shrink-0" aria-hidden />
            <span>
              Prototype desain. Backend, migrasi, dan kontrak API tidak diubah;
              tidak ada autentikasi pelanggan pada alur ini.
            </span>
          </p>
        </header>

        <BoardSection
          id="screen-a"
          code="A"
          title="Merchant — Menu management"
          description="Daftar item lengkap dengan penanda opsi, aksi Opsi per item, pengaturan ketersediaan, serta form buat/ubah item."
        >
          <MerchantMenuPreview
            products={products}
            onSaveItem={saveItem}
            onToggleAvailability={toggleAvailability}
            onManageOptions={(product) => setEditingId(product.id)}
          />
        </BoardSection>

        <BoardSection
          id="screen-b"
          code="B"
          title="Merchant — Editor varian &amp; tambahan"
          description="Dialog yang terbuka dari aksi Opsi. Kelola grup, opsi, harga tambahan, dan aturan pemilihan; simpan untuk melihat dampaknya pada layar pelanggan."
        >
          <div className="flex flex-col gap-3">
            <div className="mx-auto w-full max-w-3xl overflow-hidden rounded-xl border bg-background shadow-sm">
              {latte ? (
                <OptionsEditor
                  productName={latte.name}
                  basePriceAmount={latte.priceAmount}
                  initialGroups={latte.groups}
                  onSave={(groups) => saveGroups(latte.id, groups)}
                />
              ) : null}
            </div>
            <p className="text-center text-xs text-muted-foreground">
              Dialog yang sama juga terbuka dari tombol Opsi pada tabel item di
              layar A.
            </p>
          </div>
        </BoardSection>

        <BoardSection
          id="screen-cde"
          code="C · D · E"
          title="Pelanggan — Menu QR, konfigurasi, dan keranjang"
          description="Alur pemesanan tamu tanpa login. Produk tanpa opsi langsung masuk keranjang; produk beropsi membuka bottom sheet konfigurasi. Catatan item diubah lewat bottom sheet dari keranjang, catatan pesanan dikelola terpisah, dan rekomendasi menu tampil melebar tepat di bawah header keranjang."
        >
          <div className="flex flex-wrap items-start gap-8">
            <PhoneFrame label="C · Produk tanpa opsi — tambah langsung">
              <CustomerMenuScreen
                products={products}
                onAddLine={addLine}
                cartCount={itemCount}
                cartTotalAmount={total}
                cartHref={cartHref}
              />
            </PhoneFrame>

            <PhoneFrame label="D · Produk beropsi — bottom sheet">
              <CustomerMenuScreen
                products={products}
                initialOpenProductId="p-latte"
                onAddLine={addLine}
                cartCount={itemCount}
                cartTotalAmount={total}
                cartHref={cartHref}
              />
            </PhoneFrame>

            <PhoneFrame label="E · Keranjang tamu — catatan & rekomendasi">
              <CartScreen
                lines={cart}
                recommendations={recommendations}
                orderNote={orderNote}
                onRemove={removeLine}
                onChangeQuantity={changeQuantity}
                onChangeNote={changeNote}
                onChangeOrderNote={setOrderNote}
                onAddLine={addLine}
              />
            </PhoneFrame>
          </div>

          <p className="text-xs text-muted-foreground">
            Total keranjang saat ini:{" "}
            <span className="font-medium text-foreground tabular-nums">
              {formatCurrency(total)}
            </span>{" "}
            · {itemCount} item.
          </p>
        </BoardSection>

        <BoardSection
          id="ux-rules"
          code="UX"
          title="Aturan alur yang diterapkan"
          description="Aturan wajib dari brief desain, dipetakan ke perilaku antarmuka di atas."
        >
          <ul className="grid gap-2 sm:grid-cols-2">
            {UX_RULES.map((rule) => (
              <li
                key={rule}
                className="flex items-start gap-2 rounded-lg border bg-background px-3 py-2 text-sm"
              >
                <Check
                  className="mt-0.5 size-4 shrink-0 text-muted-foreground"
                  aria-hidden
                />
                <span>{rule}</span>
              </li>
            ))}
          </ul>
        </BoardSection>
      </div>

      {editingProduct ? (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
          <button
            type="button"
            aria-label="Tutup dialog opsi"
            className="absolute inset-0 bg-foreground/40"
            onClick={() => setEditingId(null)}
          />
          <div
            role="dialog"
            aria-modal="true"
            aria-label={`Varian dan tambahan — ${editingProduct.name}`}
            className="relative flex max-h-[85vh] w-full max-w-2xl flex-col overflow-hidden rounded-xl border bg-background shadow-lg"
          >
            <OptionsEditor
              key={editingProduct.id}
              productName={editingProduct.name}
              basePriceAmount={editingProduct.priceAmount}
              initialGroups={editingProduct.groups}
              onSave={(groups) => {
                saveGroups(editingProduct.id, groups);
                setEditingId(null);
              }}
              onCancel={() => setEditingId(null)}
            />
          </div>
        </div>
      ) : null}
    </main>
  );
}

function BoardSection({
  id,
  code,
  title,
  description,
  children,
}: {
  id: string;
  code: string;
  title: string;
  description: string;
  children: React.ReactNode;
}) {
  return (
    <section id={id} className={cn("board-section flex flex-col gap-4")}>
      <div className="flex max-w-3xl flex-col gap-1">
        <span className="font-mono text-xs tracking-wide text-muted-foreground uppercase">
          {code}
        </span>
        <h2 className="font-heading text-xl font-semibold tracking-tight">
          {title}
        </h2>
        <p className="text-sm text-muted-foreground">{description}</p>
      </div>
      {children}
    </section>
  );
}
