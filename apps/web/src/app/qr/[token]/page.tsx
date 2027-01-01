"use client";

import { Suspense, useCallback, useEffect, useRef, useState } from "react";
import { useParams } from "next/navigation";
import { LoaderCircle, RefreshCw, TriangleAlert } from "lucide-react";

import {
  GuestLargeTitle,
  GuestNavBar,
  GuestShell,
} from "@/components/menu/guest-shell";
import { GuestCartDock } from "@/components/menu/guest-cart-dock";
import { GuestMenu, type MenuState } from "@/components/menu/guest-menu";
import { ProductConfigSheet } from "@/components/menu/product-config-sheet";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  addGuestCartItem,
  fetchGuestCart,
  fetchGuestCartRelated,
  fetchLocationMenu,
  joinDiningSession,
  MENU_CATEGORY_PAGE_SIZE,
  resolveQRLocation,
} from "@/lib/api/public";
import {
  readParticipantToken,
  writeParticipantToken,
} from "@/lib/guest-session";
import {
  type Cart,
  type CartRelatedItem,
  type DiningSessionContext,
  type LocationContext,
  type LocationMenu,
  type PublicMenuItem,
} from "@/lib/api/types";

/**
 * Customer entry point reached by scanning a location QR. It resolves the
 * location and its restaurants, shows the unified menu across every restaurant
 * active at the location (Phase 5A), automatically opens or resumes the table's
 * shared dining session (ADR-030), and lets the guest add items to the unified
 * cart (Phase 5B) — directly for items without options, via the configuration
 * sheet for the rest. No login is required, and nothing tenant-internal is
 * exposed.
 */

type ResolveState =
  | { status: "loading" }
  | { status: "invalid" }
  | { status: "error"; message: string }
  | { status: "ready"; context: LocationContext };

/** The design's quiet "Dine-in" chip, shown in the brand bar on every state. */
const dineInChip = (
  <span className="inline-flex items-center rounded-full bg-muted px-gutter-sm py-gutter-xs text-label-sm text-muted-foreground">
    Dine-in
  </span>
);

export default function QRPage() {
  return (
    <Suspense
      fallback={
        <GuestShell nav={<GuestNavBar trailing={dineInChip} />}>
          <ResolveSkeleton />
        </GuestShell>
      }
    >
      <QRPageContent />
    </Suspense>
  );
}

function QRPageContent() {
  const params = useParams<{ token: string }>();
  const token = typeof params?.token === "string" ? params.token : "";
  const toast = useToast();

  const [resolved, setResolved] = useState<{
    key: string;
    state: ResolveState;
  } | null>(null);
  const [menu, setMenu] = useState<{
    key: string;
    state: MenuState;
    /** True while the next page of categories is being fetched. */
    loadingMore: boolean;
  } | null>(null);
  const [session, setSession] = useState<DiningSessionContext | null>(null);
  const [joinError, setJoinError] = useState<string | null>(null);
  const [reloadToken, setReloadToken] = useState(0);
  // The token+retry scope whose session join has already been attempted, so a
  // re-render or a refresh never creates a second session for the same table.
  const joinedRef = useRef<string | null>(null);
  // The category offset the next menu page starts at, and a guard so a menu page
  // is never requested twice while one is in flight (the scroll sentinel can
  // fire again before React re-renders the loading state — API.md §2).
  const menuOffsetRef = useRef(0);
  const menuLoadingRef = useRef(false);

  // Keyed by token so a result for another location is never shown as this
  // one's cart, and a switch can never display stale cart information.
  const [cart, setCart] = useState<{ key: string; cart: Cart } | null>(null);
  // Recommendations from the location's related menu, keyed by restaurant below.
  const [related, setRelated] = useState<CartRelatedItem[]>([]);
  const [configuring, setConfiguring] = useState<PublicMenuItem | null>(null);
  const [addBusy, setAddBusy] = useState(false);

  const scopeKey = `${token}|${reloadToken}`;

  // Derived: an empty token is invalid, and a result for another token/retry is
  // still "loading" so a stale location is never shown.
  const state: ResolveState = !token
    ? { status: "invalid" }
    : resolved?.key === scopeKey
      ? resolved.state
      : { status: "loading" };

  const menuState: MenuState =
    menu?.key === scopeKey ? menu.state : { status: "loading" };
  const menuLoadingMore = menu?.key === scopeKey ? menu.loadingMore : false;

  const startSession = useCallback(
    async (context: LocationContext) => {
      setJoinError(null);
      try {
        const existing = readParticipantToken(context.table.id);
        const joined = await joinDiningSession({
          qrToken: token,
          participantToken: existing ?? undefined,
        });
        writeParticipantToken(context.table.id, joined.participantToken);
        setSession(joined);
      } catch (cause) {
        setJoinError(
          cause instanceof ApiError
            ? cause.message
            : "Sesi tidak dapat dimulai. Coba lagi.",
        );
      }
    },
    [token],
  );

  useEffect(() => {
    if (!token) return;

    let cancelled = false;
    const key = scopeKey;

    // A fresh scope starts again at the first page of categories.
    menuOffsetRef.current = 0;

    void (async () => {
      let context: LocationContext;
      try {
        context = await resolveQRLocation(token);
      } catch (cause) {
        if (cancelled) return;
        if (cause instanceof ApiError && cause.code === "NOT_FOUND") {
          setResolved({ key, state: { status: "invalid" } });
          return;
        }
        setResolved({
          key,
          state: {
            status: "error",
            message:
              cause instanceof ApiError
                ? cause.message
                : "Tidak dapat menghubungi server.",
          },
        });
        return;
      }

      if (cancelled) return;
      setResolved({ key, state: { status: "ready", context } });

      // Auto-join: a valid QR immediately joins (this device's participant) or
      // creates (first device) the table's shared session (ADR-030), so the
      // guest can order without a separate "start session" step. The scope key
      // makes it once per token/retry, so re-renders and refreshes — which
      // re-run the resolve — never open a second session for the same table.
      // An invalid or revoked QR never reaches this point.
      if (context.restaurants.length > 0 && joinedRef.current !== key) {
        joinedRef.current = key;
        void startSession(context);
      }

      // The unified menu is a separate public read; a failure here must not
      // hide the resolved location.
      try {
        const loaded = await fetchLocationMenu(token);
        if (!cancelled) {
          setMenu({
            key,
            state: { status: "ready", menu: loaded },
            loadingMore: false,
          });
        }
      } catch (cause) {
        if (cancelled) return;
        setMenu({
          key,
          state: {
            status: "error",
            message:
              cause instanceof ApiError
                ? cause.message
                : "Tidak dapat memuat menu.",
          },
          loadingMore: false,
        });
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [token, scopeKey, startSession]);

  // Infinite scroll: as the guest nears the end of the menu, the page asks for
  // the next batch of categories and merges it into what is already shown, so a
  // long menu is never fetched — or rendered — in one go (API.md §2). A request
  // that fails leaves the menu untouched; the sentinel retries on the next
  // scroll.
  const loadMoreMenu = useCallback(async () => {
    if (menuLoadingRef.current) return;

    const key = scopeKey;
    const offset = menuOffsetRef.current;
    menuLoadingRef.current = true;
    setMenu((prev) =>
      prev?.key === key ? { ...prev, loadingMore: true } : prev,
    );

    try {
      const page = await fetchLocationMenu(token, offset);
      menuOffsetRef.current = offset + MENU_CATEGORY_PAGE_SIZE;
      setMenu((prev) =>
        prev?.key === key && prev.state.status === "ready"
          ? {
              key,
              state: {
                status: "ready",
                menu: appendMenuPage(prev.state.menu, page),
              },
              loadingMore: false,
            }
          : prev,
      );
    } catch {
      setMenu((prev) =>
        prev?.key === key ? { ...prev, loadingMore: false } : prev,
      );
    } finally {
      menuLoadingRef.current = false;
    }
  }, [scopeKey, token]);

  // Recommendations exclude items already in the cart, so an add refreshes them.
  // They are supplementary: a failure hides the rows instead of erroring out.
  const refreshRelated = useCallback(async () => {
    if (!session) return;
    try {
      setRelated(await fetchGuestCartRelated(token, session.participantToken));
    } catch {
      setRelated([]);
    }
  }, [session, token]);

  // The cart is bound to the participant token, so it can be read only once the
  // session exists. Recommendations come from the same session scope.
  useEffect(() => {
    if (!session) return;

    let cancelled = false;
    void (async () => {
      try {
        const loaded = await fetchGuestCart(token, session.participantToken);
        if (!cancelled) setCart({ key: token, cart: loaded });
      } catch {
        // The cart bar simply stays empty; individual adds still report errors.
        if (!cancelled) setCart(null);
      }
      if (!cancelled) await refreshRelated();
    })();

    return () => {
      cancelled = true;
    };
  }, [token, session, refreshRelated]);

  const addItem = useCallback(
    async (item: PublicMenuItem, optionIds: string[], quantity: number) => {
      if (!session) return;
      setAddBusy(true);
      try {
        const updated = await addGuestCartItem(
          token,
          session.participantToken,
          { menuItemId: item.id, quantity, optionIds },
        );
        setCart({ key: token, cart: updated });
        setConfiguring(null);
        void refreshRelated();
      } catch (cause) {
        toast.error(
          cause instanceof ApiError
            ? cause.message
            : "Tidak dapat menambahkan ke keranjang.",
        );
      } finally {
        setAddBusy(false);
      }
    },
    [refreshRelated, session, token, toast],
  );

  const canOrder = session !== null;
  // The cart for this token only; the dock is driven by this, never a UI flag.
  const currentCart = cart?.key === token ? cart.cart : null;
  const itemCount = currentCart?.itemCount ?? 0;
  const cartTotal = currentCart?.totalAmount ?? 0;
  const cartHref = `/qr/${encodeURIComponent(token)}/cart`;

  // Recommendations are grouped by restaurant so each menu section shows only
  // its own products (never another restaurant's).
  const recommendations = related.reduce<Record<string, CartRelatedItem[]>>(
    (byOutlet, item) => {
      (byOutlet[item.outletId] ??= []).push(item);
      return byOutlet;
    },
    {},
  );

  return (
    <GuestShell
      nav={
        <GuestNavBar
          trailing={dineInChip}
          title={
            state.status === "ready" ? state.context.table.name : undefined
          }
          subtitle={
            state.status === "ready" ? state.context.location.label : undefined
          }
        />
      }
      footer={
        // The dock is only meaningful once ordering is possible; it animates in
        // with the first item and out again when the cart empties. Rendering it
        // (rather than nothing) whenever we can order keeps the shell's reserved
        // bottom room steady, so the appearance never nudges the page.
        canOrder ? (
          <GuestCartDock
            visible={itemCount > 0}
            itemCount={itemCount}
            totalAmount={cartTotal}
            href={cartHref}
          />
        ) : null
      }
    >
      {state.status === "loading" ? <ResolveSkeleton /> : null}

      {state.status === "invalid" ? (
        <Card>
          <CardHeader>
            <span className="flex size-9 items-center justify-center rounded-full bg-destructive/10 text-destructive">
              <TriangleAlert className="size-4.5" aria-hidden />
            </span>
            <CardTitle>Kode QR tidak berlaku</CardTitle>
            <CardDescription>
              Kode ini tidak dikenali atau lokasinya sedang tidak aktif. Minta
              staf untuk mencetak ulang kode QR.
            </CardDescription>
          </CardHeader>
        </Card>
      ) : null}

      {state.status === "error" ? (
        <Alert variant="destructive">
          <AlertTitle>Gagal membuka lokasi</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            <span>{state.message}</span>
            <Button
              variant="outline"
              size="sm"
              onClick={() => setReloadToken((value) => value + 1)}
            >
              <RefreshCw aria-hidden />
              Coba lagi
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {state.status === "ready" ? (
        <>
          <GuestLargeTitle
            title={state.context.table.name}
            subtitle={state.context.location.label}
          />

          {joinError ? (
            <Alert variant="destructive">
              <AlertTitle>Tidak dapat memulai sesi</AlertTitle>
              <AlertDescription className="flex flex-col items-start gap-3">
                <span>{joinError}</span>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => setReloadToken((value) => value + 1)}
                >
                  <RefreshCw aria-hidden />
                  Coba lagi
                </Button>
              </AlertDescription>
            </Alert>
          ) : !session && state.context.restaurants.length > 0 ? (
            <p className="flex items-center gap-2 rounded-md bg-card p-gutter-lg text-body-md text-muted-foreground">
              <LoaderCircle className="size-4 animate-spin" aria-hidden />
              Menyiapkan sesi meja…
            </p>
          ) : null}

          <GuestMenu
            state={menuState}
            canOrder={canOrder}
            locationToken={token}
            loadingMore={menuLoadingMore}
            onLoadMore={() => void loadMoreMenu()}
            recommendations={recommendations}
            onAdd={(item) => void addItem(item, [], 1)}
            onConfigure={(item) => {
              setConfiguring(item);
            }}
          />
        </>
      ) : null}

      {configuring ? (
        <ProductConfigSheet
          key={configuring.id}
          locationToken={token}
          item={configuring}
          submitting={addBusy}
          onSubmit={(optionIds, quantity) =>
            void addItem(configuring, optionIds, quantity)
          }
          onClose={() => {
            setConfiguring(null);
          }}
        />
      ) : null}
    </GuestShell>
  );
}

function ResolveSkeleton() {
  return (
    <div className="flex flex-col gap-section">
      <Skeleton className="h-16 w-2/3 rounded-md" />
      <Skeleton className="h-24 w-full rounded-md" />
      <Skeleton className="h-56 w-full rounded-md" />
    </div>
  );
}

/**
 * Merges the next menu page into the menu already loaded: each restaurant keeps
 * the categories it already showed and gains the new page's, and its `hasMore`
 * comes from the newest page so the guest keeps loading until every restaurant
 * runs out (API.md §2).
 */
function appendMenuPage(
  current: LocationMenu,
  page: LocationMenu,
): LocationMenu {
  const nextByOutlet = new Map(
    page.restaurants.map((restaurant) => [restaurant.outletId, restaurant]),
  );
  return {
    ...current,
    restaurants: current.restaurants.map((restaurant) => {
      const next = nextByOutlet.get(restaurant.outletId);
      return next
        ? {
            ...restaurant,
            categories: [...restaurant.categories, ...next.categories],
            hasMore: next.hasMore,
          }
        : restaurant;
    }),
  };
}
