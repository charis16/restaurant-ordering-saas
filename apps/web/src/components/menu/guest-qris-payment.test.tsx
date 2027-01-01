import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { QrisPaymentCard } from "@/components/menu/guest-qris-payment";
import { ToastProvider } from "@/components/ui/toast";

/**
 * The card shows the provider's own QR image and downloads it through the API.
 * Both edges are stubbed: the API call and the browser save. The card never
 * draws a QR from the payload, so no QR library is mocked or referenced.
 */
vi.mock("@/lib/api/public", () => ({ fetchQrisImage: vi.fn() }));

// Keep the real file-name logic; stub only the browser save.
vi.mock("@/lib/table-qr", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/table-qr")>();
  return { ...actual, downloadBlob: vi.fn() };
});

import { fetchQrisImage } from "@/lib/api/public";
import { downloadBlob } from "@/lib/table-qr";

const download = vi.mocked(downloadBlob);
const fetchImage = vi.mocked(fetchQrisImage);

const EXPIRES_AT = "2026-01-01T00:15:00.000Z";
const IMAGE_URL = "https://api.sandbox.midtrans.com/v2/qris/txn-1/qr-code";

function renderCard(
  props: Partial<React.ComponentProps<typeof QrisPaymentCard>> = {},
) {
  render(
    <ToastProvider>
      <QrisPaymentCard
        qrImageUrl={IMAGE_URL}
        orderToken="pub-token-1"
        participantToken="participant-token"
        amount={55_000}
        orderReference="ORD-0000TEST"
        onExpired={vi.fn()}
        {...props}
      />
    </ToastProvider>,
  );
}

function qrImage() {
  return screen.getByAltText("Kode QR pembayaran QRIS") as HTMLImageElement;
}

describe("QrisPaymentCard", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-01-01T00:00:00.000Z"));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("shows the provider image url, the order total and the server expiry", () => {
    renderCard({ expiresAt: EXPIRES_AT });

    expect(qrImage().getAttribute("src")).toBe(IMAGE_URL);
    expect(screen.getByText(/55\.000/)).toBeTruthy();
    expect(screen.getByText("15:00")).toBeTruthy();
  });

  it("counts down to zero without going negative and notifies once", () => {
    const onExpired = vi.fn();
    renderCard({ expiresAt: EXPIRES_AT, onExpired });

    act(() => {
      vi.advanceTimersByTime(60_000);
    });
    expect(screen.getByText("14:00")).toBeTruthy();
    expect(onExpired).not.toHaveBeenCalled();

    act(() => {
      vi.advanceTimersByTime(14 * 60_000);
    });
    expect(screen.getByText("0:00")).toBeTruthy();
    expect(onExpired).toHaveBeenCalledTimes(1);

    // Past the expiry the countdown stays at zero and does not notify again.
    act(() => {
      vi.advanceTimersByTime(10 * 60_000);
    });
    expect(screen.getByText("0:00")).toBeTruthy();
    expect(onExpired).toHaveBeenCalledTimes(1);
  });

  it("does not notify when the server sends no expiry", () => {
    const onExpired = vi.fn();
    renderCard({ onExpired });

    act(() => {
      vi.advanceTimersByTime(60_000);
    });
    expect(onExpired).not.toHaveBeenCalled();
  });
});

describe("QrisPaymentCard image states", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.useRealTimers();
  });

  it("holds the image back until it has loaded", () => {
    renderCard();

    const image = qrImage();
    expect(image.className).toContain("object-contain");
    expect(image.className).toContain("invisible");

    fireEvent.load(image);
    expect(image.className).not.toContain("invisible");
  });

  it("reports a failure when the provider image cannot be loaded", () => {
    renderCard();

    fireEvent.error(qrImage());

    expect(screen.getByText(/Kode QR gagal dimuat/)).toBeTruthy();
  });

  it("shows a missing state when the server sent no image url", () => {
    renderCard({ qrImageUrl: undefined });

    expect(screen.queryByAltText("Kode QR pembayaran QRIS")).toBeNull();
    expect(screen.getByText(/Kode QR belum tersedia/)).toBeTruthy();
  });
});

describe("QrisPaymentCard download", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.useRealTimers();
  });

  it("enables the download while an image url exists", () => {
    renderCard();

    const button = screen.getByRole("button", {
      name: /Unduh QRIS/,
    }) as HTMLButtonElement;
    expect(button.disabled).toBe(false);
  });

  it("disables the download when there is no image url", () => {
    renderCard({ qrImageUrl: "   " });

    const button = screen.getByRole("button", {
      name: /Unduh QRIS/,
    }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
  });

  it("downloads the provider image through the API, named for the order", async () => {
    const image = new Blob(["png-bytes"], { type: "image/png" });
    fetchImage.mockResolvedValueOnce(image);
    renderCard();

    fireEvent.click(screen.getByRole("button", { name: /Unduh QRIS/ }));

    await waitFor(() => expect(download).toHaveBeenCalledTimes(1));
    expect(fetchImage).toHaveBeenCalledWith("participant-token", "pub-token-1");
    expect(download).toHaveBeenCalledWith(
      image,
      "qris-payment-ORD-0000TEST.png",
    );
    expect(await screen.findByText(/berhasil diunduh/i)).toBeTruthy();
  });

  it("reports a failure when the image cannot be downloaded", async () => {
    fetchImage.mockRejectedValueOnce(new Error("not an image"));
    renderCard();

    fireEvent.click(screen.getByRole("button", { name: /Unduh QRIS/ }));

    expect(await screen.findByText(/Gagal mengunduh/i)).toBeTruthy();
    expect(download).not.toHaveBeenCalled();
  });
});

describe("QrisPaymentCard sandbox affordance", () => {
  const writeText = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
    vi.useRealTimers();
    writeText.mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
  });

  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it("copies the exact provider image url in the sandbox", async () => {
    vi.stubEnv("NEXT_PUBLIC_MIDTRANS_ENV", "sandbox");
    renderCard();

    fireEvent.click(
      screen.getByRole("button", { name: /Salin URL QR \(sandbox\)/ }),
    );

    await waitFor(() => expect(writeText).toHaveBeenCalledWith(IMAGE_URL));
    expect(await screen.findByText(/URL gambar QR disalin/i)).toBeTruthy();
  });

  it("is absent outside the sandbox", () => {
    vi.stubEnv("NEXT_PUBLIC_MIDTRANS_ENV", "production");
    renderCard();

    expect(screen.queryByRole("button", { name: /Salin URL QR/ })).toBeNull();
    expect(screen.getByRole("button", { name: /Unduh QRIS/ })).toBeTruthy();
  });
});
