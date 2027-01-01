import { describe, expect, it } from "vitest";

import {
  awaitingQrisPayment,
  guestPayment,
  merchantSubOrderStatusLabel,
  PAYMENT_METHOD_LABELS,
  PAYMENT_STATUS_LABELS,
} from "@/lib/api/types";
import { makeGuestOrder, makeQrisPayment } from "@/test/fixtures";

describe("guestPayment", () => {
  it("prefers the online QRIS collection over the cash row", () => {
    // The cash lifecycle still reads UNPAID while the QRIS collection is paid;
    // the QRIS state must win so a paid order never reads "belum dibayar".
    const order = makeGuestOrder({
      paymentStatus: "UNPAID",
      payment: makeQrisPayment({ status: "PAID" }),
    });

    expect(guestPayment(order)).toEqual({ method: "QRIS", status: "PAID" });
  });

  it("falls back to the cashier collection when no online payment exists", () => {
    const order = makeGuestOrder({ paymentStatus: "UNPAID" });

    expect(guestPayment(order)).toEqual({ method: "CASH", status: "UNPAID" });
  });
});

describe("payment labels", () => {
  it("labels every method and status", () => {
    expect(PAYMENT_METHOD_LABELS.CASH).toBe("Bayar di Kasir");
    expect(PAYMENT_METHOD_LABELS.QRIS).toBe("QRIS");
    expect(PAYMENT_STATUS_LABELS.PENDING).toBe("Menunggu pembayaran");
    expect(PAYMENT_STATUS_LABELS.EXPIRED).toBe("Kedaluwarsa");
    expect(PAYMENT_STATUS_LABELS.FAILED).toBe("Gagal");
  });
});

describe("merchant QRIS awareness (ADR-047)", () => {
  it("holds a PENDING_CONFIRMATION order while its QRIS collection is live", () => {
    const order = {
      status: "PENDING_CONFIRMATION" as const,
      onlinePaymentStatus: "PENDING" as const,
    };

    expect(awaitingQrisPayment(order)).toBe(true);
    expect(merchantSubOrderStatusLabel(order)).toBe("Menunggu pembayaran QRIS");
  });

  it("releases the order once the QRIS collection is gone", () => {
    // A lapsed reservation reports no live online status, so the order reads as
    // awaiting the merchant's confirmation again.
    const order = {
      status: "PENDING_CONFIRMATION" as const,
      onlinePaymentStatus: undefined,
    };

    expect(awaitingQrisPayment(order)).toBe(false);
    expect(merchantSubOrderStatusLabel(order)).toBe("Menunggu konfirmasi");
  });

  it("never labels a confirmed order by its payment", () => {
    const order = {
      status: "CONFIRMED" as const,
      onlinePaymentStatus: "PAID" as const,
    };

    expect(awaitingQrisPayment(order)).toBe(false);
    expect(merchantSubOrderStatusLabel(order)).toBe("Dikonfirmasi");
  });
});
