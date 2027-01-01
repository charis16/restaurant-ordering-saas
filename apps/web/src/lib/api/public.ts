import { API_BASE_URL, apiRequest } from "./client";
import type {
  AddCartItemInput,
  Cart,
  CartRelatedItem,
  CheckoutResult,
  DiningSessionContext,
  GuestOrder,
  LocationContext,
  LocationMenu,
  MenuItemOptions,
  PlatformBranding,
  PublicMenuItem,
  PublicPayment,
  PushConfig,
  PushSubscriptionInput,
  UpdateCartItemInput,
} from "./types";

/**
 * Guest (unauthenticated) endpoints (API.md §2). Customers never log in, so no
 * access token or tenant header is attached. An unknown or inactive QR token
 * responds 404 and is surfaced as a friendly "invalid code" state.
 */

/** The platform app name and logo shown in the guest header (Phase 7). */
export function fetchBranding(): Promise<PlatformBranding> {
  return apiRequest<PlatformBranding>("/public/branding");
}

/** Resolves a QR token to its location and the restaurants assigned to it. */
export function resolveQRLocation(qrToken: string): Promise<LocationContext> {
  return apiRequest<LocationContext>(
    `/public/qr/${encodeURIComponent(qrToken)}`,
  );
}

/**
 * Categories fetched per menu page. The guest menu loads a location's
 * categories a page at a time as the guest scrolls, so a long menu is never
 * fetched — or rendered — in one go; each restaurant's `hasMore` says whether
 * another page remains (API.md §2).
 */
export const MENU_CATEGORY_PAGE_SIZE = 6;

/**
 * Fetches one page of the unified menu for a location: every restaurant assigned
 * (ACTIVE) to it, each with up to one page of its active categories and active,
 * available items. The server decides the restaurants; the client sends no
 * tenant/outlet identifier. `categoryOffset` skips that many categories in each
 * restaurant, which is how the next page is requested.
 */
export function fetchLocationMenu(
  locationToken: string,
  categoryOffset = 0,
): Promise<LocationMenu> {
  const params = new URLSearchParams({
    categoryLimit: String(MENU_CATEGORY_PAGE_SIZE),
    categoryOffset: String(categoryOffset),
  });
  return apiRequest<LocationMenu>(
    `/public/locations/${encodeURIComponent(locationToken)}/menu?${params.toString()}`,
  );
}

/**
 * Typo-tolerant menu search across every restaurant assigned (ACTIVE) to the
 * location (ADR-048). The server derives the outlet scope from the QR token, so
 * the client sends no tenant/outlet identifier; `signal` lets a caller abort a
 * superseded request when the query changes. An optional `categoryId` narrows
 * the search to one category of that location's menu.
 */
export function searchLocationMenu(
  locationToken: string,
  query: string,
  options: { signal?: AbortSignal; categoryId?: string } = {},
): Promise<PublicMenuItem[]> {
  const params = new URLSearchParams({ q: query });
  if (options.categoryId) params.set("categoryId", options.categoryId);
  return apiRequest<PublicMenuItem[]>(
    `/public/locations/${encodeURIComponent(locationToken)}/search?${params.toString()}`,
    { signal: options.signal },
  );
}

/**
 * The variant and modifier groups a guest can choose for one item on a
 * location's menu. The item is resolved against the QR token server-side, and
 * inactive options are filtered out, so the customer only ever sees orderable
 * choices (ADR-020).
 */
export function fetchPublicItemOptions(
  locationToken: string,
  itemId: string,
): Promise<MenuItemOptions> {
  return apiRequest<MenuItemOptions>(
    `/public/locations/${encodeURIComponent(locationToken)}/menu-items/${itemId}/options`,
  );
}

/**
 * Joins (or creates) the location's single shared dining session and returns
 * this device's participant token. Sending a previously issued token makes the
 * call idempotent for that device instead of creating a second participant.
 */
export function joinDiningSession(input: {
  qrToken: string;
  participantToken?: string;
}): Promise<DiningSessionContext> {
  return apiRequest<DiningSessionContext>("/public/dining-sessions", {
    method: "POST",
    body: input,
  });
}

/**
 * The unified cart (Phase 5B). Every call carries the device's opaque
 * `X-Participant-Token`; the server resolves it to the participant + location,
 * so a cart can never cross locations or leak to another participant. Amounts
 * come from the server — the client only ever sends item and option ids.
 */

const PARTICIPANT_TOKEN_HEADER = "X-Participant-Token";

function participantHeaders(participantToken: string): Record<string, string> {
  return { [PARTICIPANT_TOKEN_HEADER]: participantToken };
}

function cartPath(locationToken: string, suffix = ""): string {
  return `/public/locations/${encodeURIComponent(locationToken)}/cart${suffix}`;
}

/** Reads the participant's cart (an empty cart is returned when none exists). */
export function fetchGuestCart(
  locationToken: string,
  participantToken: string,
): Promise<Cart> {
  return apiRequest<Cart>(cartPath(locationToken), {
    headers: participantHeaders(participantToken),
  });
}

/** Adds one configured item; the server validates the options and prices it. */
export function addGuestCartItem(
  locationToken: string,
  participantToken: string,
  input: AddCartItemInput,
): Promise<Cart> {
  return apiRequest<Cart>(cartPath(locationToken, "/items"), {
    method: "POST",
    body: input,
    headers: participantHeaders(participantToken),
  });
}

/** Applies a partial change (quantity, options, or note) to one line. */
export function updateGuestCartItem(
  locationToken: string,
  participantToken: string,
  itemId: string,
  input: UpdateCartItemInput,
): Promise<Cart> {
  return apiRequest<Cart>(
    cartPath(locationToken, `/items/${encodeURIComponent(itemId)}`),
    {
      method: "PATCH",
      body: input,
      headers: participantHeaders(participantToken),
    },
  );
}

/** Removes one line from the cart. */
export function removeGuestCartItem(
  locationToken: string,
  participantToken: string,
  itemId: string,
): Promise<Cart> {
  return apiRequest<Cart>(
    cartPath(locationToken, `/items/${encodeURIComponent(itemId)}`),
    { method: "DELETE", headers: participantHeaders(participantToken) },
  );
}

/** Replaces the cart-wide order note (max 300 characters). */
export function setGuestCartOrderNote(
  locationToken: string,
  participantToken: string,
  note: string,
): Promise<Cart> {
  return apiRequest<Cart>(cartPath(locationToken, "/note"), {
    method: "PUT",
    body: { note },
    headers: participantHeaders(participantToken),
  });
}

/** Recommendations across the location's restaurants, excluding cart items. */
export function fetchGuestCartRelated(
  locationToken: string,
  participantToken: string,
): Promise<CartRelatedItem[]> {
  return apiRequest<CartRelatedItem[]>(cartPath(locationToken, "/related"), {
    headers: participantHeaders(participantToken),
  });
}

/**
 * Checkout (Phase 5C): converts the participant's server-persisted cart into
 * exactly one parent order plus one sub-order per restaurant (API.md § Create
 * order). Amounts and notes come from the server's cart, so the client sends
 * only the idempotency key and the customer's contact details (captured on the
 * Payment step) — resubmitting after a timeout or lost response returns the
 * same order instead of creating a second one (ADR-026).
 */
export function checkoutGuest(
  participantToken: string,
  input: {
    idempotencyKey: string;
    customerName: string;
    customerPhone?: string;
    customerEmail?: string;
  },
): Promise<CheckoutResult> {
  return apiRequest<CheckoutResult>("/public/orders", {
    method: "POST",
    body: input,
    headers: participantHeaders(participantToken),
  });
}

/**
 * Starts — or resumes — the parent order's online QRIS collection and returns
 * the customer-safe collection to act on: its `qrImageUrl` (the provider's
 * hosted QR image, shown as-is) and `expiresAt` (ADR-047). The order is
 * addressed by its public token — or the participant's own idempotency key on
 * the recovery path — under the participant's scope, so another device's order
 * is NOT_FOUND (ADR-030). The amount is always the server's order total: the
 * client sends only the method and can never supply an amount. A live charge is
 * reused, so calling this again after a refresh never creates a second provider
 * charge (ADR-047).
 */
export function createQrisPayment(
  participantToken: string,
  publicOrderToken: string,
): Promise<PublicPayment> {
  return apiRequest<PublicPayment>(
    `/public/orders/${encodeURIComponent(publicOrderToken)}/payments`,
    {
      method: "POST",
      body: { method: "QRIS" },
      headers: participantHeaders(participantToken),
    },
  );
}

/**
 * Downloads the order's QRIS image through the API, which streams the provider's
 * own image bytes. The provider's hosted url sends no CORS header, so a browser
 * cannot fetch it directly; this proxy adds the participant scope the provider
 * url must not carry, and refuses anything that is not an image (ADR-047).
 */
export async function fetchQrisImage(
  participantToken: string,
  publicOrderToken: string,
): Promise<Blob> {
  const response = await fetch(
    `${API_BASE_URL}/public/orders/${encodeURIComponent(publicOrderToken)}/payment/qr-image`,
    { headers: participantHeaders(participantToken) },
  );
  const contentType = response.headers.get("Content-Type") ?? "";
  if (!response.ok || !contentType.startsWith("image/")) {
    throw new Error("Kode QR tidak dapat diunduh.");
  }
  return response.blob();
}

/**
 * The customer's order by its opaque public token (API.md § Get order status):
 * the derived aggregate status across every restaurant plus each restaurant's
 * sub-order. The participant token must own the order (another device's order
 * is NOT_FOUND, ADR-030), so the token is never guessable.
 */
export function fetchGuestOrder(
  participantToken: string,
  publicOrderToken: string,
): Promise<GuestOrder> {
  return apiRequest<GuestOrder>(
    `/public/orders/${encodeURIComponent(publicOrderToken)}`,
    { headers: participantHeaders(participantToken) },
  );
}

/**
 * Cancels one of the participant's own sub-orders while it is still
 * `PENDING_CONFIRMATION` (Phase 5D, ADR-040). The order is addressed by the
 * same public token used to read it, or the participant's own idempotency key
 * on the recovery path; both resolve under the participant scope, so another
 * device's sub-order is NOT_FOUND (ADR-030). The reason is optional, and a
 * sub-order the restaurant already confirmed cannot be cancelled (409).
 */
export function cancelGuestSubOrder(
  participantToken: string,
  publicOrderToken: string,
  subOrderId: string,
  reason?: string,
): Promise<GuestOrder> {
  return apiRequest<GuestOrder>(
    `/public/orders/${encodeURIComponent(publicOrderToken)}/sub-orders/${encodeURIComponent(subOrderId)}/cancel`,
    {
      method: "POST",
      body: reason ? { reason } : undefined,
      headers: participantHeaders(participantToken),
    },
  );
}

/**
 * Web Push (ADR-045). The config is public: it exposes only whether push is
 * enabled and the VAPID public key a browser must subscribe with — never a
 * secret. Callers hide the opt-in when `enabled` is false.
 */
export function fetchPushConfig(): Promise<PushConfig> {
  return apiRequest<PushConfig>("/public/push/config");
}

/**
 * Registers this device to receive status pushes for one parent order. The
 * order is resolved under the participant's own scope, so a device can only
 * track an order it created (ADR-030/ADR-045).
 */
export function subscribeGuestPush(
  participantToken: string,
  publicOrderToken: string,
  subscription: PushSubscriptionInput,
): Promise<void> {
  return apiRequest<void>(
    `/public/orders/${encodeURIComponent(publicOrderToken)}/push-subscriptions`,
    {
      method: "POST",
      body: subscription,
      headers: participantHeaders(participantToken),
    },
  );
}
