import type {
  Cart,
  CheckoutResult,
  GuestOrder,
  PublicPayment,
} from "@/lib/api/types";

/** A minimal valid guest cart; override only what a test is about. */
export function makeCart(overrides: Partial<Cart> = {}): Cart {
  return {
    id: "cart-1",
    locationId: "loc-1",
    itemCount: 2,
    subtotalAmount: 55_000,
    totalAmount: 55_000,
    groups: [
      {
        outletId: "outlet-1",
        outletName: "Warung A",
        subtotalAmount: 55_000,
        items: [
          {
            id: "line-1",
            menuItemId: "item-1",
            outletId: "outlet-1",
            itemName: "Nasi Goreng",
            quantity: 2,
            basePriceAmount: 27_500,
            optionDeltaAmount: 0,
            unitPriceAmount: 27_500,
            lineTotalAmount: 55_000,
            options: [],
            hasOptions: false,
            isAvailable: true,
          },
        ],
      },
    ],
    ...overrides,
  };
}

/** The result of a successful checkout. */
export function makeCheckoutResult(
  publicOrderToken: string | undefined = "pub-token-1",
): CheckoutResult {
  return {
    order: {
      publicOrderToken,
      orderReference: "ORD-0000TEST",
      status: "PENDING",
      totalAmount: 55_000,
    },
    subOrders: [],
  };
}

/** A minimal valid guest order; override only what a test is about. */
export function makeGuestOrder(
  overrides: Partial<GuestOrder> = {},
): GuestOrder {
  return {
    orderReference: "ORD-0000TEST",
    servingTableName: "Meja 12",
    status: "IN_PROGRESS",
    paymentStatus: "UNPAID",
    partialFailure: false,
    customerMessage: "Pesanan sedang disiapkan.",
    totalAmount: 55_000,
    subOrders: [
      { id: "sub-1", restaurantName: "Warung A", status: "CONFIRMED" },
    ],
    ...overrides,
  };
}

/** An online QRIS collection as the API returns it (ADR-047). */
export function makeQrisPayment(
  overrides: Partial<PublicPayment> = {},
): PublicPayment {
  return {
    id: "pay-1",
    method: "QRIS",
    status: "PENDING",
    amount: 55_000,
    currency: "IDR",
    qrString: "00020101021226610014ID.CO.QRIS.WWW",
    qrImageUrl: "https://api.sandbox.midtrans.com/v2/qris/txn-1/qr-code",
    expiresAt: "2026-01-01T00:15:00.000Z",
    ...overrides,
  };
}
