"use client";

import { useState } from "react";
import {
  BookOpen,
  ClipboardList,
  LayoutDashboard,
  LogOut,
  Pencil,
  Plus,
  QrCode,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Store,
  Users,
  UtensilsCrossed,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";

import {
  MenuItemForm,
  type MenuItemFormValues,
} from "@/components/menu/menu-item-form";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Select } from "@/components/ui/select";
import {
  CATEGORIES,
  OUTLET,
  categoryName,
  newId,
  type MenuProduct,
} from "@/components/design/phase-3b/mock-data";
import type { Category, MenuItem } from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";

const FORM_CATEGORIES: Category[] = CATEGORIES.map((category, index) => ({
  id: category.id,
  outletId: OUTLET.id,
  name: category.name,
  sortOrder: index,
  isActive: true,
  createdAt: "",
  updatedAt: "",
}));

function toMenuItem(product: MenuProduct): MenuItem {
  return {
    id: product.id,
    outletId: OUTLET.id,
    categoryId: product.categoryId,
    name: product.name,
    description: product.description,
    priceAmount: product.priceAmount,
    imageKey: "",
    imageUrl: product.imageUrl,
    isAvailable: product.isAvailable,
    isActive: product.isActive,
    sortOrder: 0,
    createdAt: "",
    updatedAt: "",
  };
}

function applyValues(
  product: MenuProduct | null,
  values: MenuItemFormValues,
): MenuProduct {
  return {
    id: product?.id ?? newId("p"),
    categoryId: values.categoryId,
    name: values.name,
    description: values.description ?? "",
    priceAmount: values.priceAmount,
    imageUrl: product?.imageUrl ?? "",
    isAvailable: product?.isAvailable ?? true,
    isActive: values.isActive ?? product?.isActive ?? true,
    groups: product?.groups ?? [],
  };
}

type Props = {
  products: MenuProduct[];
  onSaveItem: (product: MenuProduct) => void;
  onToggleAvailability: (productId: string) => void;
  onManageOptions: (product: MenuProduct) => void;
};

/**
 * Screen A — merchant menu management, rendered inside a static copy of the
 * dashboard chrome so the design can be reviewed without a session.
 */
export function MerchantMenuPreview({
  products,
  onSaveItem,
  onToggleAvailability,
  onManageOptions,
}: Props) {
  const [filter, setFilter] = useState("");
  const [adding, setAdding] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);

  const visible = filter
    ? products.filter((product) => product.categoryId === filter)
    : products;

  return (
    <DashboardFrame>
      <header className="flex flex-col gap-1">
        <h1 className="font-heading text-2xl font-semibold tracking-tight">
          Menu
        </h1>
        <p className="text-sm text-muted-foreground">
          Kelola kategori, item, harga, dan opsi untuk satu outlet.
        </p>
      </header>

      <div className="grid items-start gap-6 lg:grid-cols-[18rem_1fr]">
        <CategoryPanel products={products} />

        <Card>
          <CardHeader>
            <CardTitle>Item menu</CardTitle>
            <CardDescription>
              Daftar item untuk outlet ini beserta harga, ketersediaan, dan
              opsinya.
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center gap-2">
              <Select
                aria-label="Filter kategori"
                value={filter}
                onChange={(event) => setFilter(event.target.value)}
              >
                <option value="">Semua kategori</option>
                {CATEGORIES.map((category) => (
                  <option key={category.id} value={category.id}>
                    {category.name}
                  </option>
                ))}
              </Select>

              {adding ? null : (
                <Button
                  type="button"
                  size="sm"
                  className="ml-auto"
                  onClick={() => setAdding(true)}
                >
                  <Plus aria-hidden />
                  Item baru
                </Button>
              )}
            </div>

            {adding ? (
              <div className="rounded-lg border p-3">
                <MenuItemForm
                  outletId={OUTLET.id}
                  categories={FORM_CATEGORIES}
                  submitLabel="Tambah item"
                  onCancel={() => setAdding(false)}
                  onSubmit={async (values) => {
                    onSaveItem(applyValues(null, values));
                    setAdding(false);
                  }}
                />
              </div>
            ) : null}

            {!adding && visible.length === 0 ? (
              <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
                {products.length === 0
                  ? "Belum ada item pada outlet ini."
                  : "Tidak ada item pada kategori ini."}
              </p>
            ) : null}

            {visible.length > 0 ? (
              <ul className="flex flex-col divide-y">
                {visible.map((product) =>
                  editingId === product.id ? (
                    <li key={product.id} className="py-3 first:pt-0 last:pb-0">
                      <div className="rounded-lg border p-3">
                        <MenuItemForm
                          outletId={OUTLET.id}
                          categories={FORM_CATEGORIES}
                          initial={toMenuItem(product)}
                          submitLabel="Simpan perubahan"
                          onCancel={() => setEditingId(null)}
                          onSubmit={async (values) => {
                            onSaveItem(applyValues(product, values));
                            setEditingId(null);
                          }}
                        />
                      </div>
                    </li>
                  ) : (
                    <li
                      key={product.id}
                      className="flex items-start gap-3 py-3 first:pt-0 last:pb-0"
                    >
                      <div className="flex size-14 shrink-0 items-center justify-center overflow-hidden rounded-lg border bg-muted">
                        {product.imageUrl ? (
                          // eslint-disable-next-line @next/next/no-img-element
                          <img
                            src={product.imageUrl}
                            alt=""
                            className="size-full object-cover"
                          />
                        ) : (
                          <span className="text-[10px] text-muted-foreground">
                            Tanpa foto
                          </span>
                        )}
                      </div>

                      <div className="flex min-w-0 flex-1 flex-col gap-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="truncate text-sm font-medium">
                            {product.name}
                          </span>
                          {product.isActive ? null : (
                            <Badge variant="outline">Nonaktif</Badge>
                          )}
                          <Badge
                            variant={
                              product.isAvailable ? "secondary" : "destructive"
                            }
                          >
                            {product.isAvailable ? "Tersedia" : "Habis"}
                          </Badge>
                          {product.groups.length > 0 ? (
                            <Badge variant="outline">
                              <SlidersHorizontal aria-hidden />
                              {product.groups.length} grup opsi
                            </Badge>
                          ) : (
                            <Badge variant="outline" className="border-dashed">
                              Tanpa opsi
                            </Badge>
                          )}
                        </div>
                        <span className="text-xs text-muted-foreground">
                          {categoryName(product.categoryId)}
                        </span>
                        <span className="text-sm font-medium tabular-nums">
                          {formatCurrency(product.priceAmount)}
                        </span>
                      </div>

                      <div className="flex shrink-0 flex-col items-end gap-1 sm:flex-row sm:items-center">
                        <Button
                          type="button"
                          size="xs"
                          variant="outline"
                          onClick={() => onManageOptions(product)}
                        >
                          <SlidersHorizontal aria-hidden />
                          Opsi
                        </Button>
                        <Button
                          type="button"
                          size="xs"
                          variant="outline"
                          onClick={() => onToggleAvailability(product.id)}
                        >
                          {product.isAvailable
                            ? "Tandai habis"
                            : "Tandai tersedia"}
                        </Button>
                        <Button
                          type="button"
                          size="icon-sm"
                          variant="ghost"
                          aria-label={`Ubah ${product.name}`}
                          onClick={() => setEditingId(product.id)}
                        >
                          <Pencil aria-hidden />
                        </Button>
                      </div>
                    </li>
                  ),
                )}
              </ul>
            ) : null}
          </CardContent>
        </Card>
      </div>
    </DashboardFrame>
  );
}

function CategoryPanel({ products }: { products: MenuProduct[] }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Kategori</CardTitle>
        <CardDescription>
          Kelompokkan item agar mudah dipindai pelanggan.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <ul className="flex flex-col divide-y">
          {CATEGORIES.map((category) => {
            const count = products.filter(
              (product) => product.categoryId === category.id,
            ).length;
            return (
              <li
                key={category.id}
                className="flex items-center justify-between gap-3 py-2 first:pt-0 last:pb-0"
              >
                <span className="truncate text-sm font-medium">
                  {category.name}
                </span>
                <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                  {count} item
                </span>
              </li>
            );
          })}
        </ul>
      </CardContent>
    </Card>
  );
}

const NAV_ITEMS: {
  label: string;
  icon: LucideIcon;
  active?: boolean;
  soon?: boolean;
}[] = [
  { label: "Overview", icon: LayoutDashboard },
  { label: "Orders", icon: ClipboardList, soon: true },
  { label: "Menu", icon: BookOpen, active: true },
  { label: "Tables & QR", icon: QrCode, soon: true },
  { label: "Outlets", icon: Store, soon: true },
  { label: "Staff & access", icon: Users, soon: true },
  { label: "Settings", icon: Settings, soon: true },
];

/** Static copy of the merchant shell so screen A can render without a session. */
function DashboardFrame({ children }: { children: React.ReactNode }) {
  return (
    <div className="overflow-hidden rounded-xl border bg-muted/40 ring-1 ring-foreground/10">
      <div className="flex min-h-[720px] flex-col md:flex-row">
        <aside className="hidden w-56 shrink-0 flex-col border-r bg-background md:flex">
          <div className="flex h-14 items-center gap-2 border-b px-4">
            <span className="flex size-7 items-center justify-center rounded-md bg-primary text-primary-foreground">
              <UtensilsCrossed className="size-3.5" aria-hidden />
            </span>
            <span className="text-sm font-medium">Restaurant Ordering</span>
          </div>

          <nav
            className="flex flex-col gap-0.5 p-3"
            aria-label="Navigasi dashboard"
          >
            {NAV_ITEMS.map((item) => (
              <span
                key={item.label}
                aria-current={item.active ? "page" : undefined}
                className={
                  item.active
                    ? "flex items-center gap-2 rounded-lg bg-muted px-2 py-1.5 text-sm font-medium text-foreground"
                    : "flex items-center gap-2 rounded-lg px-2 py-1.5 text-sm text-muted-foreground/60"
                }
              >
                <item.icon className="size-4" aria-hidden />
                {item.label}
                {item.active ? (
                  <span className="ml-auto size-1.5 rounded-full bg-primary" />
                ) : null}
              </span>
            ))}
          </nav>

          <div className="mt-auto flex flex-col gap-1 border-t p-3">
            <span className="px-2 text-xs font-medium tracking-wide text-muted-foreground uppercase">
              Tenant aktif
            </span>
            <span className="truncate px-2 text-sm font-medium">
              {OUTLET.name}
            </span>
            <span className="flex items-center gap-1.5 px-2 text-xs text-muted-foreground">
              <ShieldCheck className="size-3.5" aria-hidden />
              Owner
            </span>
          </div>
        </aside>

        <div className="flex min-w-0 flex-1 flex-col">
          <header className="flex h-14 items-center gap-3 border-b bg-background px-4">
            <span className="flex items-center gap-2 md:hidden">
              <span className="flex size-7 items-center justify-center rounded-md bg-primary text-primary-foreground">
                <UtensilsCrossed className="size-3.5" aria-hidden />
              </span>
              <span className="text-sm font-medium">{OUTLET.name}</span>
            </span>

            <div className="ml-auto flex items-center gap-3">
              <span className="hidden min-w-0 flex-col items-end sm:flex">
                <span className="truncate text-sm font-medium">
                  Dewi Kartika
                </span>
                <span className="truncate text-xs text-muted-foreground">
                  dewi@kopisenja.id
                </span>
              </span>
              <Button type="button" variant="outline" size="sm">
                <LogOut aria-hidden />
                Keluar
              </Button>
            </div>
          </header>

          <main className="flex min-w-0 flex-1 flex-col gap-6 px-4 py-6 md:px-8">
            {children}
          </main>
        </div>
      </div>
    </div>
  );
}
