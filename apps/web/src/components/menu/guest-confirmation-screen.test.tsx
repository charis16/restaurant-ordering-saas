import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { GuestConfirmationScreen } from "@/components/menu/guest-confirmation-screen";
import { ToastProvider } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import type { GuestOrder } from "@/lib/api/types";
import { makeGuestOrder, makeQrisPayment } from "@/test/fixtures";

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
  fetchGuestOrder: vi.fn(),
  createQrisPayment: vi.fn(),
  cancelGuestSubOrder: vi.fn(),
  fetchQrisImage: vi.fn(),
}));
// The browser save is stubbed; the card's own state handling is exercised.
vi.mock("@/lib/table-qr", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/table-qr")>();
  return { ...actual, downloadBlob: vi.fn() };
});

import {
  createQrisPayment,
  fetchGuestOrder,
  fetchQrisImage,
} from "@/lib/api/public";
import { downloadBlob } from "@/lib/table-qr";

const download = vi.mocked(downloadBlob);
const fetchImage = vi.mocked(fetchQrisImage);

const fetchOrder = vi.mocked(fetchGuestOrder);
const charge = vi.mocked(createQrisPayment);

const NOW = new Date("2026-01-01T00:00:00.000Z");
const QR_IMAGE_URL = "https://api.sandbox.midtrans.com/v2/qris/txn-1/qr-code";

/** The QR the customer scans: the provider image the card displays. */
function qrImage() {
  return screen.getByAltText("Kode QR pembayaran QRIS");
}

async function renderScreen(order: GuestOrder) {
  fetchOrder.mockResolvedValue(order);
  render(
    <ToastProvider>
      <GuestConfirmationScreen
        participantToken="participant-token"
        orderToken="pub-token-1"
        trackingHref="/qr/loc-token/order/pub-token-1"
        menuHref="/qr/loc-token"
      />
    </ToastProvider>,
  );
  await act(async () => {});
}

/** One poll interval, then let the resulting request settle. */
async function advance(ms: number) {
  act(() => {
    vi.advanceTimersByTime(ms);
  });
  await act(async () => {});
}

describe("GuestConfirmationScreen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.useFakeTimers();
    vi.setSystemTime(NOW);
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("reuses the server's live QR on open and only reads while pending", async () => {
    await renderScreen(makeGuestOrder({ payment: makeQrisPayment() }));

    // The QR is the provider's own image, and the countdown is anchored to the
    // server's expiry — never to a locally computed one.
    expect(qrImage().getAttribute("src")).toBe(QR_IMAGE_URL);
    expect(screen.getByText("15:00")).toBeTruthy();
    expect(screen.getByText(/Menunggu pembayaran QRIS/)).toBeTruthy();
    // Opening the screen never starts a charge.
    expect(charge).not.toHaveBeenCalled();

    await advance(10_000);

    expect(fetchOrder).toHaveBeenCalledTimes(2);
    expect(charge).not.toHaveBeenCalled();
  });

  it("downloads the QR image without starting another payment", async () => {
    const image = new Blob(["png-bytes"], { type: "image/png" });
    fetchImage.mockResolvedValue(image);
    await renderScreen(makeGuestOrder({ payment: makeQrisPayment() }));

    fireEvent.click(screen.getByRole("button", { name: /Unduh QRIS/ }));
    await act(async () => {});

    expect(download).toHaveBeenCalledTimes(1);
    expect(fetchImage).toHaveBeenCalledWith("participant-token", "pub-token-1");
    expect(download).toHaveBeenCalledWith(
      image,
      "qris-payment-ORD-0000TEST.png",
    );
    // Downloading the image is not a charge and needs no extra read.
    expect(charge).not.toHaveBeenCalled();
    expect(fetchOrder).toHaveBeenCalledTimes(1);
  });

  it("shows the confirmation once PAID and keeps polling while the order is in flight", async () => {
    await renderScreen(
      makeGuestOrder({
        paymentStatus: "UNPAID",
        payment: makeQrisPayment({ status: "PAID" }),
      }),
    );

    expect(screen.getByText(/Pembayaran berhasil/)).toBeTruthy();
    expect(screen.getByText("ORD-0000TEST")).toBeTruthy();
    expect(screen.queryByAltText("Kode QR pembayaran QRIS")).toBeNull();

    // The order is still being prepared, so the screen keeps re-reading; the
    // fulfilment status lands without a manual reload (ADR-043 amendment).
    await advance(10_000);
    await advance(10_000);
    await advance(10_000);

    expect(fetchOrder).toHaveBeenCalledTimes(4);
  });

  it("stops polling once the order reaches a terminal status", async () => {
    await renderScreen(
      makeGuestOrder({
        status: "COMPLETED",
        payment: makeQrisPayment({ status: "PAID" }),
      }),
    );

    await advance(30_000);

    expect(fetchOrder).toHaveBeenCalledTimes(1);
  });

  it("hides an expired QR and only renews on an explicit tap", async () => {
    await renderScreen(
      makeGuestOrder({ payment: makeQrisPayment({ status: "EXPIRED" }) }),
    );

    expect(screen.queryByAltText("Kode QR pembayaran QRIS")).toBeNull();
    expect(screen.getByText(/Pembayaran QRIS kedaluwarsa/)).toBeTruthy();
    expect(charge).not.toHaveBeenCalled();

    charge.mockResolvedValue(makeQrisPayment());
    fireEvent.click(
      screen.getByRole("button", { name: /Buat Kode QRIS Baru/ }),
    );
    await act(async () => {});

    expect(charge).toHaveBeenCalledTimes(1);
    expect(charge).toHaveBeenCalledWith("participant-token", "pub-token-1");
  });

  it("explains a failed payment and keeps the cashier available", async () => {
    await renderScreen(
      makeGuestOrder({ payment: makeQrisPayment({ status: "FAILED" }) }),
    );

    expect(screen.getByText(/Pembayaran gagal/)).toBeTruthy();
    expect(screen.getByRole("radio", { name: /Bayar di Kasir/ })).toBeTruthy();
    expect(
      screen.getByRole("button", { name: /Buat Kode QRIS Baru/ }),
    ).toBeTruthy();
  });

  it("falls back to the cashier when the customer picks it over a new QR", async () => {
    await renderScreen(
      makeGuestOrder({ payment: makeQrisPayment({ status: "EXPIRED" }) }),
    );

    fireEvent.click(screen.getByRole("radio", { name: /Bayar di Kasir/ }));
    fireEvent.click(
      screen.getByRole("button", { name: /Lanjutkan Bayar di Kasir/ }),
    );
    await act(async () => {});

    // The cashier collection the order already carries is shown, and no charge
    // is started by choosing the counter (ADR-043/ADR-047).
    expect(screen.getByText(/Pesanan berhasil dibuat/)).toBeTruthy();
    expect(screen.queryByText(/Pilih Pembayaran Ulang/)).toBeNull();
    expect(charge).not.toHaveBeenCalled();
  });

  it("keeps the pending QR when a poll fails on the network", async () => {
    await renderScreen(makeGuestOrder({ payment: makeQrisPayment() }));

    fetchOrder.mockRejectedValueOnce(
      new ApiError("NETWORK_ERROR", "Tidak dapat menghubungi server.", 0),
    );
    await advance(10_000);

    expect(qrImage()).toBeTruthy();
    expect(screen.getByText(/Menunggu pembayaran QRIS/)).toBeTruthy();
    expect(screen.queryByText(/Pembayaran gagal/)).toBeNull();
  });

  it("offers cashier payment when there is no online collection", async () => {
    await renderScreen(makeGuestOrder({ paymentStatus: "UNPAID" }));

    expect(screen.getByText("Bayar di Kasir")).toBeTruthy();
    expect(
      screen.getByText(/Tunjukkan nomor pesanan ini ke kasir/),
    ).toBeTruthy();
  });

  it("does not offer cashier payment while a QRIS collection is pending", async () => {
    await renderScreen(makeGuestOrder({ payment: makeQrisPayment() }));

    expect(
      screen.queryByText(/Tunjukkan nomor pesanan ini ke kasir/),
    ).toBeNull();
    expect(screen.getAllByText("QRIS").length).toBeGreaterThan(0);
  });
});
