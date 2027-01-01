"use client";

import { Suspense, useCallback, useEffect, useState } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { FolderPlus, Plus, RefreshCw, Store } from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { CategoryManager } from "@/components/menu/category-manager";
import { MenuItemManager } from "@/components/menu/menu-item-manager";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { ApiError } from "@/lib/api/client";
import {
  fetchCategories,
  fetchMenuItems,
  fetchOutlets,
} from "@/lib/api/merchant";
import type { Category, MenuItem, Outlet } from "@/lib/api/types";
import { cn } from "@/lib/utils";

/**
 * Menu management for one outlet at a time. The active outlet is a UI
 * preference carried in `?outlet=<id>`, so a view can be linked and reloaded.
 * Every request is scoped to the session's tenant; the API re-validates
 * membership before returning any row.
 */

/** Header actions (design: large-title row): quiet category, filled item. */
const ACTION_PILL =
  "inline-flex min-h-10 items-center gap-gutter-xs rounded-full px-gutter-md text-label-md transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:pointer-events-none disabled:opacity-50";

type MenuData = {
  categories: Category[];
  items: MenuItem[];
  /** Resolved outlet the catalog belongs to; null when the tenant has none. */
  selectedOutletId: string | null;
};

type MenuState =
  { status: "ready"; data: MenuData } | { status: "error"; message: string };

export default function MenuPage() {
  return (
    <Suspense fallback={<MenuSkeleton />}>
      <MenuPageContent />
    </Suspense>
  );
}

function MenuPageContent() {
  const { activeTenantId, membership, can } = useSession();
  const canView = can("menu:view");
  const canManage = can("menu:manage");

  const router = useRouter();
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const requestedOutletId = searchParams.get("outlet");

  // Outlet list lives outside the catalog state so the selector never unmounts
  // while a newly selected outlet's menu is loading.
  const [outlets, setOutlets] = useState<Outlet[]>([]);
  const [reloadToken, setReloadToken] = useState(0);

  const scopeKey = `${activeTenantId ?? ""}|${requestedOutletId ?? ""}|${canView}`;

  // Results are tagged with the scope they belong to, so switching outlet (or
  // tenant) shows the loading state instead of the previous outlet's menu.
  const [loaded, setLoaded] = useState<{
    key: string;
    state: MenuState;
  } | null>(null);
  const state: MenuState | { status: "loading" } =
    loaded?.key === scopeKey ? loaded.state : { status: "loading" };

  // The category the grid filters to, plus the two sheets the header can open.
  // All three are held here because the header and the section below it are the
  // two ends of the same control.
  const [selectedCategoryId, setSelectedCategoryId] = useState("all");
  const [quickAddOpen, setQuickAddOpen] = useState(false);
  const [creatingItem, setCreatingItem] = useState(false);

  useEffect(() => {
    if (!activeTenantId || !canView) return;

    let cancelled = false;
    const key = scopeKey;

    void (async () => {
      try {
        const available = await fetchOutlets();
        if (cancelled) return;
        setOutlets(available);

        const selectedOutletId =
          available.find((outlet) => outlet.id === requestedOutletId)?.id ??
          available[0]?.id ??
          null;

        if (!selectedOutletId) {
          setLoaded({
            key,
            state: {
              status: "ready",
              data: { categories: [], items: [], selectedOutletId: null },
            },
          });
          return;
        }

        const [categories, items] = await Promise.all([
          fetchCategories(selectedOutletId),
          fetchMenuItems(selectedOutletId),
        ]);
        if (cancelled) return;

        setLoaded({
          key,
          state: {
            status: "ready",
            data: { categories, items, selectedOutletId },
          },
        });
      } catch (error) {
        if (cancelled) return;
        setLoaded({
          key,
          state: {
            status: "error",
            message:
              error instanceof ApiError
                ? error.message
                : "Menu tidak dapat dimuat.",
          },
        });
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [scopeKey, reloadToken, activeTenantId, canView, requestedOutletId]);

  /** Reloads without clearing the table, so inline edits do not flash. */
  const refresh = useCallback(() => setReloadToken((token) => token + 1), []);

  const retry = useCallback(() => {
    setLoaded(null);
    setReloadToken((token) => token + 1);
  }, []);

  const selectOutlet = useCallback(
    (outletId: string) => {
      const params = new URLSearchParams(searchParams.toString());
      params.set("outlet", outletId);
      router.replace(`${pathname}?${params.toString()}`);
    },
    [pathname, router, searchParams],
  );

  /** Applies an availability toggle in place instead of refetching the list. */
  const handleItemUpdated = useCallback((updated: MenuItem) => {
    setLoaded((previous) => {
      if (!previous || previous.state.status !== "ready") return previous;
      return {
        ...previous,
        state: {
          status: "ready",
          data: {
            ...previous.state.data,
            items: previous.state.data.items.map((item) =>
              item.id === updated.id ? updated : item,
            ),
          },
        },
      };
    });
  }, []);

  if (!activeTenantId || !membership) {
    return (
      <NoticeState title="Tidak ada tenant aktif">
        Pilih tenant aktif terlebih dahulu untuk mengelola menu.
      </NoticeState>
    );
  }

  if (!canView) {
    return (
      <NoticeState title="Akses menu diperlukan">
        Peran Anda tidak memiliki izin untuk melihat menu. Minta owner atau
        manager tenant memberikan akses.
      </NoticeState>
    );
  }

  const selectedOutletId =
    requestedOutletId &&
    outlets.some((outlet) => outlet.id === requestedOutletId)
      ? requestedOutletId
      : (outlets[0]?.id ?? null);

  const catalog = state.status === "ready" ? state.data : null;
  // A category kept in state after switching outlet is not a filter any more,
  // so an unknown id falls back to "all" instead of hiding every item.
  const categoryId = catalog?.categories.some(
    (category) => category.id === selectedCategoryId,
  )
    ? selectedCategoryId
    : "all";

  return (
    <>
      <section
        aria-label="Judul Halaman"
        className="flex flex-col justify-between gap-gutter-md sm:flex-row sm:items-end"
      >
        <div className="flex flex-col gap-gutter-xs">
          <h1 className="text-display-lg-mobile text-balance text-foreground lg:text-display-lg">
            Menu
          </h1>
          <p className="text-body-md text-pretty text-muted-foreground">
            Tambah kategori langsung di atas dan kelola seluruh item menu dalam
            satu tampilan.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-gutter-sm">
          {outlets.length > 1 ? (
            <Select
              aria-label="Outlet"
              value={selectedOutletId ?? ""}
              onChange={(event) => selectOutlet(event.target.value)}
              className="w-full sm:w-44"
              selectClassName="h-auto min-h-10 rounded-full border-border/40 bg-card pl-gutter-md text-body-sm"
            >
              {outlets.map((outlet) => (
                <option key={outlet.id} value={outlet.id}>
                  {outlet.name}
                </option>
              ))}
            </Select>
          ) : null}

          {canManage ? (
            <div className="flex flex-wrap items-center gap-gutter-sm">
              <button
                type="button"
                disabled={!selectedOutletId}
                onClick={() => setQuickAddOpen(true)}
                className={cn(
                  ACTION_PILL,
                  "border border-border/40 bg-card text-primary shadow-sm",
                )}
              >
                <FolderPlus className="size-4" aria-hidden />
                Kategori baru
              </button>
              <button
                type="button"
                disabled={
                  !selectedOutletId || (catalog?.categories.length ?? 0) === 0
                }
                onClick={() => setCreatingItem(true)}
                className={cn(
                  ACTION_PILL,
                  "bg-primary px-gutter-lg text-primary-foreground shadow-sm",
                )}
              >
                <Plus className="size-4" aria-hidden />
                Item baru
              </button>
            </div>
          ) : null}
        </div>
      </section>

      {state.status === "loading" ? <MenuSkeleton /> : null}

      {state.status === "error" ? (
        <Alert variant="destructive">
          <AlertTitle>Gagal memuat menu</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            <span>{state.message}</span>
            <Button variant="outline" size="sm" onClick={retry}>
              <RefreshCw aria-hidden />
              Coba lagi
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {state.status === "ready" && state.data.selectedOutletId === null ? (
        <div className="flex flex-col items-center justify-center gap-gutter-sm rounded-xl border border-border/20 bg-card p-gutter-xl text-center shadow-sm">
          <span className="flex size-11 items-center justify-center rounded-full bg-background text-muted-foreground">
            <Store className="size-5" aria-hidden />
          </span>
          <p className="text-title-md text-foreground">Belum ada outlet</p>
          <p className="text-body-sm text-muted-foreground">
            Tambahkan outlet terlebih dahulu untuk mulai menyusun menu.
          </p>
        </div>
      ) : null}

      {catalog && catalog.selectedOutletId ? (
        <div className="flex flex-col gap-gutter-lg">
          <CategoryManager
            outletId={catalog.selectedOutletId}
            categories={catalog.categories}
            items={catalog.items}
            selectedId={categoryId}
            onSelect={setSelectedCategoryId}
            canManage={canManage}
            quickAddOpen={quickAddOpen}
            onQuickAddOpenChange={setQuickAddOpen}
            onChanged={refresh}
          />
          <MenuItemManager
            outletId={catalog.selectedOutletId}
            categories={catalog.categories}
            items={catalog.items}
            canManage={canManage}
            categoryId={categoryId}
            onCategoryChange={setSelectedCategoryId}
            creating={creatingItem}
            onCreatingChange={setCreatingItem}
            onChanged={refresh}
            onItemUpdated={handleItemUpdated}
          />
        </div>
      ) : null}
    </>
  );
}

function MenuSkeleton() {
  return (
    <div className="flex flex-col gap-gutter-lg">
      <Skeleton className="h-36 w-full rounded-xl" />
      <div className="columns-1 gap-gutter-md md:columns-2 xl:columns-3">
        {Array.from({ length: 6 }, (_, index) => (
          <Skeleton
            key={index}
            className="mb-gutter-md h-44 w-full break-inside-avoid rounded-xl"
          />
        ))}
      </div>
    </div>
  );
}

function NoticeState({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <section className="flex flex-col gap-gutter-sm">
      <h2 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
        {title}
      </h2>
      <p className="rounded-md bg-card p-gutter-lg text-body-md text-muted-foreground shadow-sm">
        {children}
      </p>
    </section>
  );
}
