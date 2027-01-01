/**
 * Table QR helpers for the merchant dashboard.
 *
 * A raw QR token is never stored server-side (ADR-021): it exists only in the
 * create/regenerate response. To let a merchant preview, download, and print a
 * table's QR again on the same device, the token the merchant generated is kept
 * in localStorage keyed by table id — exactly like a guest's participant token.
 * Regenerating overwrites it; revoking clears it. It is only ever turned into the
 * public customer URL, never sent anywhere else.
 *
 * PNG and PDF are produced in the browser (no added dependency): the QR is
 * rendered to a canvas, exported as a PNG for download/printing, and embedded as
 * a JPEG image in a minimal, hand-built PDF for PDF downloads.
 */

const TOKEN_PREFIX = "rr.tableqr.";

export function customerQrUrl(token: string): string {
  return `${window.location.origin}/qr/${encodeURIComponent(token)}`;
}

export function readTableQrToken(tableId: string): string | null {
  try {
    return window.localStorage.getItem(TOKEN_PREFIX + tableId);
  } catch {
    return null;
  }
}

export function storeTableQrToken(tableId: string, token: string): void {
  try {
    window.localStorage.setItem(TOKEN_PREFIX + tableId, token);
  } catch {
    // Storage can be unavailable (private mode, blocked cookies).
  }
}

export function clearTableQrToken(tableId: string): void {
  try {
    window.localStorage.removeItem(TOKEN_PREFIX + tableId);
  } catch {
    // See storeTableQrToken.
  }
}

/** One printable/downloadable table QR card. */
export type QrCard = {
  venueLabel: string;
  tableName: string;
  /** Lossless image used for on-screen printing. */
  pngDataUrl: string;
  /** JPEG image embedded in the PDF (DCTDecode). */
  jpegDataUrl: string;
  width: number;
  height: number;
};

/** Builds a card from a rendered QR canvas (which already carries its quiet zone). */
export function qrCardFromCanvas(
  canvas: HTMLCanvasElement,
  venueLabel: string,
  tableName: string,
): QrCard {
  return {
    venueLabel,
    tableName,
    pngDataUrl: canvas.toDataURL("image/png"),
    jpegDataUrl: canvas.toDataURL("image/jpeg", 0.95),
    width: canvas.width,
    height: canvas.height,
  };
}

/** A file-safe fragment of a venue/table name for download file names. */
export function filePart(value: string): string {
  return (
    value
      .trim()
      .replace(/[^\p{L}\p{N}]+/gu, "-")
      .replace(/^-+|-+$/g, "") || "meja"
  );
}

export async function downloadCanvasPng(
  canvas: HTMLCanvasElement,
  fileName: string,
): Promise<void> {
  const blob = await new Promise<Blob>((resolve, reject) => {
    canvas.toBlob(
      (result) =>
        result ? resolve(result) : reject(new Error("PNG gagal dibuat.")),
      "image/png",
    );
  });
  downloadBlob(blob, fileName);
}

export function downloadTableQrPdf(cards: QrCard[], fileName: string): void {
  downloadBlob(buildPdf(cards), fileName);
}

/**
 * Prints one or more table QR cards, one per page, with the venue name, the
 * table name, and a scan instruction — suitable for acrylic table stands.
 */
export function printTableQrCards(cards: QrCard[]): void {
  const body = cards
    .map(
      (card) => `
      <section class="card">
        <p class="venue">${escapeHtml(card.venueLabel)}</p>
        <p class="table">${escapeHtml(card.tableName)}</p>
        <img src="${card.pngDataUrl}" alt="" />
        <p class="hint">Scan untuk melihat menu dan memesan</p>
      </section>`,
    )
    .join("");

  const html = `<!doctype html>
<html lang="id">
<head>
<meta charset="utf-8" />
<title>QR Meja</title>
<style>
  * { box-sizing: border-box; }
  body { margin: 0; font-family: system-ui, -apple-system, Segoe UI, sans-serif; color: #000; }
  .card { page-break-after: always; break-after: page; display: flex; flex-direction: column;
    align-items: center; justify-content: center; gap: 8px; min-height: 96vh; text-align: center; padding: 24px; }
  .card:last-child { page-break-after: auto; break-after: auto; }
  .venue { margin: 0; font-size: 15px; color: #444; }
  .table { margin: 0; font-size: 30px; font-weight: 700; }
  img { width: 320px; height: 320px; image-rendering: pixelated; }
  .hint { margin: 0; font-size: 14px; color: #222; }
  @page { margin: 12mm; }
</style>
</head>
<body>${body}</body>
</html>`;

  printHtml(html);
}

// --- internals --------------------------------------------------------------

/** Saves a blob to the user's device under `fileName`. */
export function downloadBlob(blob: Blob, fileName: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = fileName;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
}

function printHtml(html: string): void {
  const iframe = document.createElement("iframe");
  iframe.setAttribute("aria-hidden", "true");
  iframe.style.cssText =
    "position:fixed;right:0;bottom:0;width:0;height:0;border:0;";
  iframe.onload = () => {
    const win = iframe.contentWindow;
    if (win) {
      win.focus();
      win.print();
    }
    window.setTimeout(() => iframe.remove(), 1000);
  };
  iframe.srcdoc = html;
  document.body.appendChild(iframe);
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

/** Escapes a string for a PDF literal string (WinAnsi, printable ASCII only). */
function pdfText(value: string): string {
  return value
    .replace(/[^\x20-\x7e]/g, "")
    .replace(/\\/g, "\\\\")
    .replace(/\(/g, "\\(")
    .replace(/\)/g, "\\)");
}

function dataUrlBytes(dataUrl: string): Uint8Array<ArrayBuffer> {
  const base64 = dataUrl.slice(dataUrl.indexOf(",") + 1);
  const binary = atob(base64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i += 1) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes;
}

function concatParts(
  parts: (string | Uint8Array<ArrayBuffer>)[],
): Uint8Array<ArrayBuffer> {
  const encoder = new TextEncoder();
  const chunks = parts.map((part) =>
    typeof part === "string" ? encoder.encode(part) : part,
  );
  const total = chunks.reduce((sum, chunk) => sum + chunk.length, 0);
  const out = new Uint8Array(total);
  let position = 0;
  for (const chunk of chunks) {
    out.set(chunk, position);
    position += chunk.length;
  }
  return out;
}

/**
 * Builds a minimal, valid single-font PDF with one page per card, each embedding
 * the QR as a JPEG image (DCTDecode) plus the venue name, table name, and scan
 * instruction. Written by hand to avoid adding a PDF dependency.
 */
function buildPdf(cards: QrCard[]): Blob {
  const encoder = new TextEncoder();
  const pageCount = Math.max(cards.length, 1);

  const pageObj = (i: number) => 3 + i * 3;
  const imageObj = (i: number) => 4 + i * 3;
  const contentObj = (i: number) => 5 + i * 3;
  const fontObj = 3 + pageCount * 3;

  const objects: (string | Uint8Array<ArrayBuffer>)[] = [];
  objects[0] = "<< /Type /Catalog /Pages 2 0 R >>";

  const kids = cards.map((_, i) => `${pageObj(i)} 0 R`).join(" ");
  objects[1] = `<< /Type /Pages /Kids [${kids}] /Count ${pageCount} >>`;

  cards.forEach((card, i) => {
    const imageBytes = dataUrlBytes(card.jpegDataUrl);
    const content = [
      "q",
      "380 0 0 380 107.5 400 cm",
      "/Im0 Do",
      "Q",
      `BT /F1 20 Tf 52 372 Td (${pdfText(card.tableName)}) Tj ET`,
      `BT /F1 13 Tf 52 350 Td (${pdfText(card.venueLabel)}) Tj ET`,
      "BT /F1 12 Tf 52 328 Td (Scan untuk melihat menu dan memesan) Tj ET",
    ].join("\n");
    const contentBytes = encoder.encode(content);

    objects[pageObj(i) - 1] =
      `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] ` +
      `/Resources << /XObject << /Im0 ${imageObj(i)} 0 R >> /Font << /F1 ${fontObj} 0 R >> >> ` +
      `/Contents ${contentObj(i)} 0 R >>`;

    objects[imageObj(i) - 1] = concatParts([
      `<< /Type /XObject /Subtype /Image /Width ${card.width} /Height ${card.height} ` +
        `/ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${imageBytes.length} >>\nstream\n`,
      imageBytes,
      "\nendstream",
    ]);

    objects[contentObj(i) - 1] = concatParts([
      `<< /Length ${contentBytes.length} >>\nstream\n`,
      contentBytes,
      "\nendstream",
    ]);
  });

  objects[fontObj - 1] =
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>";

  const pieces: Uint8Array<ArrayBuffer>[] = [];
  let offset = 0;
  const push = (part: Uint8Array<ArrayBuffer>) => {
    pieces.push(part);
    offset += part.length;
  };

  push(encoder.encode("%PDF-1.4\n"));
  push(new Uint8Array([0x25, 0xe2, 0xe3, 0xcf, 0xd3, 0x0a]));

  const objectOffsets: number[] = [];
  objects.forEach((object, index) => {
    objectOffsets[index] = offset;
    const head = encoder.encode(`${index + 1} 0 obj\n`);
    const body = typeof object === "string" ? encoder.encode(object) : object;
    const tail = encoder.encode("\nendobj\n");
    push(head);
    push(body);
    push(tail);
  });

  const xrefOffset = offset;
  let xref = `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`;
  for (const objectOffset of objectOffsets) {
    xref += `${objectOffset.toString().padStart(10, "0")} 00000 n \n`;
  }
  const trailer = `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xrefOffset}\n%%EOF`;
  push(encoder.encode(xref + trailer));

  return new Blob(pieces, { type: "application/pdf" });
}
