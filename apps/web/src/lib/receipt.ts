import {
  PAYMENT_STATUS_LABELS,
  type CashierOrder,
  type MerchantOrderItem,
  type MerchantSubOrder,
  type MerchantSubOrderDetail,
} from "@/lib/api/types";
import { formatCurrency, formatDateTime } from "@/lib/format";

/**
 * The 80 mm thermal document the till and the board both print (Phase 6B).
 * `nota` is the customer's priced receipt; `checklist` is the same order as a
 * tick list of items, printed when staff confirm an order so the table's items
 * can be verified one by one on paper.
 */
export type ReceiptMode = "nota" | "checklist";

/**
 * The data a printed nota needs, normalized from either a cashier order (the
 * whole parent order, several restaurants) or a merchant sub-order detail (one
 * restaurant). Keeping one shape lets both flows share a single 80 mm
 * document builder.
 */
export type ReceiptData = {
  orderReference: string;
  servingTableName?: string;
  locationLabel?: string;
  /** Customer contact captured on the parent order (Phase 6C), when present. */
  customerName?: string;
  customerPhone?: string;
  parts: {
    /** Omitted for a single-restaurant nota (the merchant's own order). */
    restaurantName?: string;
    items: MerchantOrderItem[];
    subtotalAmount: number;
  }[];
  totalAmount: number;
  payment: string;
};

/** Build the nota for a cashier order (whole parent order, per restaurant). */
export function cashierReceiptData(order: CashierOrder): ReceiptData {
  return {
    orderReference: order.orderReference,
    servingTableName: order.servingTableName,
    locationLabel: order.locationLabel,
    customerName: order.customerName,
    customerPhone: order.customerPhone,
    parts: order.subOrders.map((part) => ({
      restaurantName: part.restaurantName,
      items: part.items,
      subtotalAmount: part.subtotalAmount,
    })),
    totalAmount: order.amount,
    payment: order.paidAt
      ? `${PAYMENT_STATUS_LABELS[order.paymentStatus]} · ${formatDateTime(order.paidAt)}`
      : PAYMENT_STATUS_LABELS[order.paymentStatus],
  };
}

/**
 * Build the nota for one merchant sub-order, from either the list summary (the
 * card's "Cetak Nota") or the full detail — the detail's location and contact
 * fields are optional, so both shapes satisfy this signature.
 */
export function subOrderReceiptData(
  order: MerchantSubOrder &
    Partial<
      Pick<
        MerchantSubOrderDetail,
        "locationLabel" | "customerName" | "customerPhone"
      >
    >,
): ReceiptData {
  return {
    orderReference: order.orderReference,
    servingTableName: order.servingTableName,
    locationLabel: order.locationLabel,
    customerName: order.customerName,
    customerPhone: order.customerPhone,
    parts: [{ items: order.items, subtotalAmount: order.subtotalAmount }],
    totalAmount: order.subtotalAmount,
    payment: order.paymentStatus
      ? PAYMENT_STATUS_LABELS[order.paymentStatus]
      : "—",
  };
}

/**
 * Print an 80 mm thermal receipt in an isolated window so the dashboard layout
 * is never part of the print job; the `@page` rule matches a standard receipt
 * printer's paper. A popup the browser blocks simply does nothing.
 */
export function printReceipt(data: ReceiptData, mode: ReceiptMode = "nota") {
  const win = window.open("", "_blank", "width=420,height=640");
  if (!win) return;
  win.document.open();
  win.document.write(receiptDocument(data, mode));
  win.document.close();
  win.focus();
  win.setTimeout(() => win.print(), 300);
}

/** The standalone HTML document for the nota. */
function receiptDocument(data: ReceiptData, mode: ReceiptMode): string {
  const rows: [string, string][] = [["No. pesanan", data.orderReference]];
  if (data.customerName) rows.push(["Pemesan", data.customerName]);
  if (data.customerPhone) rows.push(["Telepon", data.customerPhone]);
  rows.push(["Meja", data.servingTableName || "—"]);
  if (mode === "nota") rows.push(["Lokasi", data.locationLabel || "—"]);

  const meta = rows
    .map(
      ([label, value]) =>
        `<div class="row"><span class="muted">${escapeHtml(label)}</span><span>${escapeHtml(value)}</span></div>`,
    )
    .join("");

  if (mode === "checklist") {
    const items = data.parts
      .flatMap((part) => part.items.map(checklistItem))
      .join("");
    return `<!doctype html>
<html lang="id">
<head><meta charset="utf-8" /><title>${escapeHtml(data.orderReference)}</title><style>${RECEIPT_STYLES}</style></head>
<body>
  <h1>CEK LIST ITEM</h1>
  <div class="meta">${meta}</div>
  <hr />
  ${items}
  <hr />
  <div class="footer">Centang tiap item saat disajikan</div>
</body>
</html>`;
  }

  const parts = data.parts
    .map(
      (part) => `<section class="part">
        ${part.restaurantName ? `<div class="part-name">${escapeHtml(part.restaurantName)}</div>` : ""}
        ${part.items.map(receiptItem).join("")}
        <div class="row subtotal"><span>Subtotal</span><span>${escapeHtml(formatCurrency(part.subtotalAmount))}</span></div>
      </section>`,
    )
    .join("");

  return `<!doctype html>
<html lang="id">
<head><meta charset="utf-8" /><title>${escapeHtml(data.orderReference)}</title><style>${RECEIPT_STYLES}</style></head>
<body>
  <h1>NOTA PESANAN</h1>
  <div class="meta">${meta}</div>
  <hr />
  ${parts}
  <hr />
  <div class="total"><span>TOTAL</span><span>${escapeHtml(formatCurrency(data.totalAmount))}</span></div>
  <div class="row"><span class="muted">Pembayaran</span><span>${escapeHtml(data.payment)}</span></div>
  <div class="footer">Terima kasih</div>
</body>
</html>`;
}

/** One item line as it appears on the printed nota. */
function receiptItem(item: MerchantOrderItem): string {
  const options = item.options.map((option) => option.optionName).join(", ");
  return `<div class="item">
    <div class="row"><span>${item.quantity}&times; ${escapeHtml(item.name)}</span><span>${escapeHtml(formatCurrency(item.lineTotalAmount))}</span></div>
    ${options ? `<div class="sub">${escapeHtml(options)}</div>` : ""}
    ${item.notes ? `<div class="sub">Catatan: ${escapeHtml(item.notes)}</div>` : ""}
  </div>`;
}

/** One tickable line on the printed check list — no prices, just what to tick. */
function checklistItem(item: MerchantOrderItem): string {
  const options = item.options.map((option) => option.optionName).join(", ");
  return `<div class="item">
    <div class="row"><span>${CHECKBOX} ${item.quantity}&times; ${escapeHtml(item.name)}</span></div>
    ${options ? `<div class="sub">${escapeHtml(options)}</div>` : ""}
    ${item.notes ? `<div class="sub">Catatan: ${escapeHtml(item.notes)}</div>` : ""}
  </div>`;
}

/** A ballot box (U+2610) written as an entity, keeping the document ASCII. */
const CHECKBOX = "&#9744;";

/** Escapes text for safe insertion into the receipt document. */
function escapeHtml(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

/** Print styles sized for a standard 80 mm thermal receipt printer. */
const RECEIPT_STYLES = `
  @page { size: 80mm auto; margin: 0; }
  * { box-sizing: border-box; }
  html, body { width: 80mm; margin: 0; padding: 0; }
  body { padding: 4mm 3mm; font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 12px; line-height: 1.45; color: #000; }
  h1 { font-size: 15px; text-align: center; margin: 0 0 4px; letter-spacing: 0.5px; }
  .muted { color: #444; }
  .row { display: flex; justify-content: space-between; gap: 8px; }
  hr { border: 0; border-top: 1px dashed #000; margin: 6px 0; }
  .part { margin: 6px 0; break-inside: avoid; }
  .part-name { font-weight: 700; }
  .item { margin: 3px 0; }
  .sub { padding-left: 8px; font-size: 11px; color: #333; }
  .subtotal { font-weight: 700; }
  .total { display: flex; justify-content: space-between; font-size: 15px; font-weight: 700; margin-top: 6px; }
  .footer { text-align: center; margin-top: 10px; }
`;
