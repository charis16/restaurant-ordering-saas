import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  createQrisPayment,
  fetchQrisImage,
  searchLocationMenu,
} from "@/lib/api/public";
import { makeQrisPayment } from "@/test/fixtures";

const ORIGINAL_FETCH = globalThis.fetch;

function mockFetch(body: unknown, status = 201) {
  const fetchMock = vi.fn(
    async () => new Response(JSON.stringify({ data: body }), { status }),
  );
  globalThis.fetch = fetchMock as unknown as typeof fetch;
  return fetchMock;
}

describe("createQrisPayment", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  afterEach(() => {
    globalThis.fetch = ORIGINAL_FETCH;
  });

  it("posts only the method to the order's payments endpoint", async () => {
    const payment = makeQrisPayment();
    const fetchMock = mockFetch(payment);

    const result = await createQrisPayment("participant-abc", "pub-token-1");

    expect(result).toEqual(payment);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ];
    expect(url).toMatch(/\/public\/orders\/pub-token-1\/payments$/);
    expect(init.method).toBe("POST");
    // The client never supplies an amount: the server prices the charge.
    expect(init.body).toBe(JSON.stringify({ method: "QRIS" }));
    expect(new Headers(init.headers).get("X-Participant-Token")).toBe(
      "participant-abc",
    );
  });

  it("surfaces the API error envelope as an ApiError", async () => {
    globalThis.fetch = vi.fn(
      async () =>
        new Response(
          JSON.stringify({
            error: { code: "CONFLICT", message: "Pesanan sudah dibayar" },
          }),
          { status: 409 },
        ),
    ) as unknown as typeof fetch;

    await expect(
      createQrisPayment("participant-abc", "pub-token-1"),
    ).rejects.toMatchObject({ code: "CONFLICT", status: 409 });
  });
});

describe("searchLocationMenu", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  afterEach(() => {
    globalThis.fetch = ORIGINAL_FETCH;
  });

  it("encodes the query and omits categoryId when unscoped", async () => {
    const fetchMock = mockFetch([], 200);

    await searchLocationMenu("tok en", "nasgor kampng");

    const [url] = fetchMock.mock.calls[0] as unknown as [string];
    expect(url).toMatch(/\/public\/locations\/tok%20en\/search\?/);
    expect(url).toContain("q=nasgor+kampng");
    expect(url).not.toContain("categoryId");
  });

  it("adds categoryId when the search is scoped to a category", async () => {
    const fetchMock = mockFetch([], 200);

    await searchLocationMenu("tok", "minuman", { categoryId: "cat-1" });

    const [url] = fetchMock.mock.calls[0] as unknown as [string];
    expect(url).toContain("categoryId=cat-1");
  });
});

describe("fetchQrisImage", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  afterEach(() => {
    globalThis.fetch = ORIGINAL_FETCH;
  });

  it("streams the proxied image under the participant scope", async () => {
    const fetchMock = vi.fn(
      async () =>
        new Response("png-bytes", {
          status: 200,
          headers: { "Content-Type": "image/png" },
        }),
    );
    globalThis.fetch = fetchMock as unknown as typeof fetch;

    const image = await fetchQrisImage("participant-abc", "pub-token-1");

    expect(await image.text()).toBe("png-bytes");
    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ];
    expect(url).toMatch(/\/public\/orders\/pub-token-1\/payment\/qr-image$/);
    expect(new Headers(init.headers).get("X-Participant-Token")).toBe(
      "participant-abc",
    );
  });

  it("refuses a reply that is not an image", async () => {
    // The provider answers a missing transaction with JSON, not a PNG: it must
    // never be saved as an image.
    globalThis.fetch = vi.fn(
      async () =>
        new Response(
          JSON.stringify({
            status_code: "404",
            status_message: "Transaction doesn't exist.",
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        ),
    ) as unknown as typeof fetch;

    await expect(
      fetchQrisImage("participant-abc", "pub-token-1"),
    ).rejects.toThrow();
  });

  it("refuses an error response", async () => {
    globalThis.fetch = vi.fn(
      async () => new Response(null, { status: 404 }),
    ) as unknown as typeof fetch;

    await expect(
      fetchQrisImage("participant-abc", "pub-token-1"),
    ).rejects.toThrow();
  });
});
