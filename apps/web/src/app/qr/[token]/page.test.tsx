import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import QRPage from "@/app/qr/[token]/page";
import { ToastProvider } from "@/components/ui/toast";
import type {
  DiningSessionContext,
  LocationContext,
  LocationMenu,
  PublicMenuItem,
} from "@/lib/api/types";
import { makeCart } from "@/test/fixtures";

/**
 * The floating cart dock is driven only by the guest cart state: hidden while
 * the cart is empty (or not loaded), shown with the count and total once an item
 * exists, and gone when the cart empties again. These tests drive the page's
 * real data flow with the API and the heavy children stubbed.
 */

const { tokenRef } = vi.hoisted(() => ({ tokenRef: { value: "loc-token" } }));

vi.mock("next/navigation", () => ({
  useParams: () => ({ token: tokenRef.value }),
}));
vi.mock("next/link", () => ({
  default: ({
    href,
    children,
  }: {
    href: string;
    children: React.ReactNode;
  }) => <a href={href}>{children}</a>,
}));
vi.mock("@/components/branding/platform-brand", () => ({
  GuestBrand: () => <span>Brand</span>,
}));
vi.mock("@/components/menu/guest-menu", () => ({
  GuestMenu: ({
    canOrder,
    onAdd,
  }: {
    canOrder: boolean;
    onAdd: (item: PublicMenuItem) => void;
  }) =>
    canOrder ? (
      <button
        type="button"
        onClick={() =>
          onAdd({
            id: "item-1",
            name: "Nasi Goreng",
            priceAmount: 27_500,
            outletId: "outlet-1",
            outletName: "Warung A",
            hasOptions: false,
          })
        }
      >
        Tambah
      </button>
    ) : null,
}));
vi.mock("@/components/menu/product-config-sheet", () => ({
  ProductConfigSheet: () => null,
}));
vi.mock("@/lib/api/public", () => ({
  resolveQRLocation: vi.fn(),
  joinDiningSession: vi.fn(),
  fetchLocationMenu: vi.fn(),
  fetchGuestCart: vi.fn(),
  fetchGuestCartRelated: vi.fn(),
  addGuestCartItem: vi.fn(),
}));
vi.mock("@/lib/guest-session", () => ({
  readParticipantToken: vi.fn(() => null),
  writeParticipantToken: vi.fn(),
}));

import {
  addGuestCartItem,
  fetchGuestCart,
  fetchGuestCartRelated,
  fetchLocationMenu,
  joinDiningSession,
  resolveQRLocation,
} from "@/lib/api/public";

const context: LocationContext = {
  location: { id: "loc-1", type: "TABLE", label: "Lantai 1" },
  table: { id: "table-1", name: "Meja 12" },
  restaurants: [
    {
      outletId: "outlet-1",
      outletName: "Warung A",
      outletSlug: "warung-a",
      tenantSlug: "tenant-a",
    },
  ],
};

const session: DiningSessionContext = {
  sessionToken: "session-1",
  participantToken: "participant-1",
  location: context.location,
  table: context.table,
  expiresAt: "2026-01-01T01:00:00.000Z",
  restaurants: context.restaurants,
};

const menu: LocationMenu = {
  location: context.location,
  table: context.table,
  restaurants: [],
};

const emptyCart = () =>
  makeCart({ itemCount: 0, subtotalAmount: 0, totalAmount: 0, groups: [] });

function renderPage() {
  return render(
    <ToastProvider>
      <QRPage />
    </ToastProvider>,
  );
}

describe("QR menu floating cart", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    tokenRef.value = "loc-token";
    vi.mocked(resolveQRLocation).mockResolvedValue(context);
    vi.mocked(joinDiningSession).mockResolvedValue(session);
    vi.mocked(fetchLocationMenu).mockResolvedValue(menu);
    vi.mocked(fetchGuestCartRelated).mockResolvedValue([]);
  });

  it("is hidden while the cart is empty", async () => {
    vi.mocked(fetchGuestCart).mockResolvedValue(emptyCart());

    renderPage();
    await act(async () => {});

    expect(screen.queryByText(/item di keranjang/)).toBeNull();
    expect(screen.queryByRole("link", { name: /Lihat Keranjang/ })).toBeNull();
  });

  it("shows the count, the total and the cart link once an item exists", async () => {
    vi.mocked(fetchGuestCart).mockResolvedValue(makeCart());

    renderPage();
    await act(async () => {});

    expect(await screen.findByText("2 item di keranjang")).toBeTruthy();
    expect(screen.getByText(/55\.000/)).toBeTruthy();
    const link = screen.getByRole("link", { name: /Lihat Keranjang/ });
    expect(link.getAttribute("href")).toBe("/qr/loc-token/cart");
  });

  it("appears on the first add and updates count and total on the next", async () => {
    vi.mocked(fetchGuestCart).mockResolvedValue(emptyCart());
    vi.mocked(addGuestCartItem)
      .mockResolvedValueOnce(
        makeCart({ itemCount: 1, subtotalAmount: 27_500, totalAmount: 27_500 }),
      )
      .mockResolvedValueOnce(
        makeCart({ itemCount: 2, subtotalAmount: 55_000, totalAmount: 55_000 }),
      );

    renderPage();
    await act(async () => {});
    expect(screen.queryByText(/item di keranjang/)).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Tambah" }));
    expect(await screen.findByText("1 item di keranjang")).toBeTruthy();
    expect(screen.getByText(/27\.500/)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Tambah" }));
    expect(await screen.findByText("2 item di keranjang")).toBeTruthy();
    expect(screen.getByText(/55\.000/)).toBeTruthy();
  });

  it("does not show the previous location's cart after the token changes", async () => {
    vi.mocked(fetchGuestCart).mockResolvedValue(makeCart());

    const view = renderPage();
    expect(await screen.findByText("2 item di keranjang")).toBeTruthy();

    vi.mocked(fetchGuestCart).mockResolvedValue(emptyCart());
    tokenRef.value = "loc-token-2";
    view.rerender(
      <ToastProvider>
        <QRPage />
      </ToastProvider>,
    );

    await waitFor(() =>
      expect(screen.queryByText(/item di keranjang/)).toBeNull(),
    );
  });
});
