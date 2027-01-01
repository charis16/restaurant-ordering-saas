import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { GuestPaymentScreen } from "@/components/menu/guest-payment-screen";
import { ToastProvider } from "@/components/ui/toast";
import { makeCart, makeCheckoutResult, makeQrisPayment } from "@/test/fixtures";

const { replace } = vi.hoisted(() => ({ replace: vi.fn() }));

vi.mock("next/navigation", () => ({ useRouter: () => ({ replace }) }));
vi.mock("next/link", () => ({
  default: ({
    href,
    children,
  }: {
    href: string;
    children: React.ReactNode;
  }) => <a href={href}>{children}</a>,
}));
vi.mock("@/lib/api/public", () => ({
  fetchGuestCart: vi.fn(),
  checkoutGuest: vi.fn(),
  createQrisPayment: vi.fn(),
}));

import {
  checkoutGuest,
  createQrisPayment,
  fetchGuestCart,
} from "@/lib/api/public";

const fetchCart = vi.mocked(fetchGuestCart);
const checkout = vi.mocked(checkoutGuest);
const charge = vi.mocked(createQrisPayment);

function renderScreen() {
  return render(
    <ToastProvider>
      <GuestPaymentScreen
        locationToken="loc-token"
        participantToken="participant-token"
        locationLabel="Meja 12"
        cartHref="/qr/loc-token/cart"
        menuHref="/qr/loc-token"
      />
    </ToastProvider>,
  );
}

async function renderReady() {
  fetchCart.mockResolvedValue(makeCart());
  renderScreen();
  fireEvent.change(await screen.findByLabelText(/Nama lengkap/), {
    target: { value: "Budi" },
  });
}

describe("GuestPaymentScreen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("shows the combined total, both payment methods, and defaults to QRIS", async () => {
    await renderReady();

    expect(screen.getAllByText(/55\.000/).length).toBeGreaterThan(0);
    expect(
      screen.getByRole("radio", { name: /QRIS/, checked: true }),
    ).toBeTruthy();
    expect(screen.getByRole("radio", { name: /Bayar di Kasir/ })).toBeTruthy();
  });

  it("starts a QRIS collection with the order token when QRIS is chosen", async () => {
    checkout.mockResolvedValue(makeCheckoutResult("pub-token-1"));
    charge.mockResolvedValue(makeQrisPayment());
    await renderReady();

    fireEvent.click(screen.getByRole("radio", { name: /QRIS/ }));
    fireEvent.click(screen.getByRole("button", { name: /Buat Pesanan/ }));

    await waitFor(() => expect(replace).toHaveBeenCalledTimes(1));
    expect(charge).toHaveBeenCalledWith("participant-token", "pub-token-1");
    expect(replace).toHaveBeenCalledWith(
      expect.stringContaining("/confirmation/pub-token-1"),
    );
  });

  it("never charges when the customer chooses Bayar di Kasir", async () => {
    checkout.mockResolvedValue(makeCheckoutResult("pub-token-2"));
    await renderReady();

    fireEvent.click(screen.getByRole("radio", { name: /Bayar di Kasir/ }));
    fireEvent.click(screen.getByRole("button", { name: /Buat Pesanan/ }));

    await waitFor(() => expect(replace).toHaveBeenCalledTimes(1));
    expect(charge).not.toHaveBeenCalled();
  });

  it("blocks a second submission while the first is in flight", async () => {
    let resolveCheckout: (
      value: ReturnType<typeof makeCheckoutResult>,
    ) => void = () => {};
    checkout.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveCheckout = resolve;
        }),
    );
    await renderReady();

    fireEvent.click(screen.getByRole("button", { name: /Buat Pesanan/ }));

    const pending = screen.getByRole("button", { name: /Membuat pesanan/ });
    expect((pending as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(pending);
    expect(checkout).toHaveBeenCalledTimes(1);

    await act(async () => {
      resolveCheckout(makeCheckoutResult("pub-token-3"));
    });
    await waitFor(() => expect(replace).toHaveBeenCalledTimes(1));
  });
});
