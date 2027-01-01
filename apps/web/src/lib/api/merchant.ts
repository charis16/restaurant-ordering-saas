import { apiRequest } from "./client";
import type {
  Category,
  CashierOrder,
  CounterOrderInput,
  KitchenTicket,
  Location,
  LocationInvitation,
  LocationType,
  MenuItem,
  MenuItemOptions,
  MenuItemOptionsInput,
  MerchantMember,
  MerchantMemberInput,
  MerchantSettings,
  MerchantSettingsInput,
  MerchantSubOrder,
  MerchantSubOrderDetail,
  NewTable,
  Outlet,
  PendingInvitation,
  PresignedUpload,
  PushSubscriptionInput,
  ReportsOverview,
  SalesReport,
  SalesReportFilter,
  SubOrderAction,
  SubOrderCounts,
  SubOrderPaymentState,
  SubOrderStatus,
  Table,
  TableQR,
  TableSessionClosure,
  TableSessionTransfer,
  Tenant,
  TransferOrderInput,
  UploadedImage,
} from "./types";

/**
 * Merchant endpoints (API.md §4–§5). Every call runs inside the tenant scope the
 * session provider selects through `X-Tenant-Id`; the API re-validates the
 * caller's membership before touching data.
 */

export function fetchCurrentTenant(): Promise<Tenant> {
  return apiRequest<Tenant>("/merchant/tenants/current");
}

/** Returns every outlet for an Owner, and only granted outlets for other roles. */
export function fetchOutlets(): Promise<Outlet[]> {
  return apiRequest<Outlet[]>("/merchant/outlets");
}

// --- Menu categories --------------------------------------------------------

export type CategoryInput = {
  name: string;
  description?: string;
  sortOrder?: number;
};

export function fetchCategories(outletId: string): Promise<Category[]> {
  return apiRequest<Category[]>(`/merchant/outlets/${outletId}/categories`);
}

export function createCategory(
  outletId: string,
  input: CategoryInput,
): Promise<Category> {
  return apiRequest<Category>(`/merchant/outlets/${outletId}/categories`, {
    method: "POST",
    body: input,
  });
}

export function updateCategory(
  categoryId: string,
  input: Partial<CategoryInput>,
): Promise<Category> {
  return apiRequest<Category>(`/merchant/categories/${categoryId}`, {
    method: "PATCH",
    body: input,
  });
}

/** Deactivates (never hard-deletes) a category. Responds 409 if it still has items. */
export function deactivateCategory(categoryId: string): Promise<void> {
  return apiRequest<void>(`/merchant/categories/${categoryId}`, {
    method: "DELETE",
  });
}

// --- Menu items -------------------------------------------------------------

export type MenuItemInput = {
  categoryId: string;
  name: string;
  description?: string;
  priceAmount: number;
  /** Ordered gallery keys; the first is the cover. Empty clears every image. */
  imageKeys?: string[];
  sortOrder?: number;
};

export function fetchMenuItems(
  outletId: string,
  options: { categoryId?: string; limit?: number; page?: number } = {},
): Promise<MenuItem[]> {
  const params = new URLSearchParams();
  if (options.categoryId) params.set("categoryId", options.categoryId);
  if (options.limit !== undefined) params.set("limit", String(options.limit));
  if (options.page !== undefined) params.set("page", String(options.page));
  const query = params.toString();

  return apiRequest<MenuItem[]>(
    `/merchant/outlets/${outletId}/menu-items${query ? `?${query}` : ""}`,
  );
}

/**
 * Typo-tolerant catalog search for the till (`GET .../menu-items/search`,
 * ADR-049). Answers with the same menu-item shape as `fetchMenuItems`, so a
 * result renders with the same card; `meta.total` is every match, not just the
 * returned page.
 */
export function searchMenuItems(
  outletId: string,
  options: { query: string; categoryId?: string; limit?: number },
): Promise<MenuItem[]> {
  const params = new URLSearchParams();
  params.set("q", options.query);
  if (options.categoryId) params.set("categoryId", options.categoryId);
  if (options.limit !== undefined) params.set("limit", String(options.limit));

  return apiRequest<MenuItem[]>(
    `/merchant/outlets/${outletId}/menu-items/search?${params.toString()}`,
  );
}

export function createMenuItem(
  outletId: string,
  input: MenuItemInput,
): Promise<MenuItem> {
  return apiRequest<MenuItem>(`/merchant/outlets/${outletId}/menu-items`, {
    method: "POST",
    body: input,
  });
}

export function updateMenuItem(
  itemId: string,
  input: Partial<Omit<MenuItemInput, "sortOrder">> & {
    isActive?: boolean;
  },
): Promise<MenuItem> {
  return apiRequest<MenuItem>(`/merchant/menu-items/${itemId}`, {
    method: "PATCH",
    body: input,
  });
}

/** Toggles whether an item can be ordered right now (sold out / restocked). */
export function setMenuItemAvailability(
  itemId: string,
  isAvailable: boolean,
): Promise<MenuItem> {
  return apiRequest<MenuItem>(`/merchant/menu-items/${itemId}/availability`, {
    method: "PATCH",
    body: { isAvailable },
  });
}

// --- Menu item options: variants & modifiers (ADR-020) ----------------------

/** Returns the item's variant and modifier groups, including inactive options. */
export function fetchMenuItemOptions(itemId: string): Promise<MenuItemOptions> {
  return apiRequest<MenuItemOptions>(`/merchant/menu-items/${itemId}/options`);
}

/**
 * Replaces the item's whole option configuration. Groups absent from the input
 * are removed, so the body is the complete desired state; the response is the
 * stored configuration read back.
 */
export function replaceMenuItemOptions(
  itemId: string,
  input: MenuItemOptionsInput,
): Promise<MenuItemOptions> {
  return apiRequest<MenuItemOptions>(`/merchant/menu-items/${itemId}/options`, {
    method: "PUT",
    body: input,
  });
}

// --- Image uploads ----------------------------------------------------------

/**
 * Requests a short-lived presigned PUT URL for a menu image. The object key is
 * generated server-side under the caller's tenant/outlet namespace; secrets
 * never reach the browser. Responds 503 when object storage is not configured.
 */
export function presignMenuImage(input: {
  outletId: string;
  contentType: string;
  sizeBytes: number;
  fileName?: string;
}): Promise<PresignedUpload> {
  return apiRequest<PresignedUpload>("/merchant/uploads/presign", {
    method: "POST",
    body: input,
  });
}

/**
 * Requests a presigned URL for the tenant logo. The object key is generated
 * server-side under the caller's tenant namespace (not outlet-scoped).
 */
export function presignLogoImage(input: {
  contentType: string;
  sizeBytes: number;
  fileName?: string;
}): Promise<PresignedUpload> {
  return apiRequest<PresignedUpload>("/merchant/uploads/logo/presign", {
    method: "POST",
    body: input,
  });
}

/**
 * Uploads an image to the API itself, used when presign returns a POST target
 * (local filesystem storage in development) instead of a direct-to-storage PUT.
 * The URL already carries the namespace and the object key presign issued.
 */
export function uploadLocalImage(
  uploadUrl: string,
  file: File,
): Promise<UploadedImage> {
  const form = new FormData();
  form.set("file", file);
  return apiRequest<UploadedImage>(uploadUrl, { method: "POST", body: form });
}

/**
 * Commits a validated file to the target presign issued: a direct PUT to object
 * storage, or a POST to the API for local storage. Returns the object key to
 * persist.
 */
export async function commitImageUpload(
  presigned: PresignedUpload,
  file: File,
): Promise<string> {
  if (presigned.method.toUpperCase() === "PUT") {
    const response = await fetch(presigned.uploadUrl, {
      method: "PUT",
      headers: presigned.headers,
      body: file,
    });
    if (!response.ok) {
      throw new Error(`Unggah ke penyimpanan gagal (${response.status}).`);
    }
    return presigned.objectKey;
  }
  return (await uploadLocalImage(presigned.uploadUrl, file)).objectKey;
}

// --- Ordering locations (Phase 4A) ------------------------------------------

export type LocationInput = {
  type: LocationType;
  label: string;
};

export function fetchLocations(): Promise<Location[]> {
  return apiRequest<Location[]>("/merchant/locations");
}

export function createLocation(input: LocationInput): Promise<Location> {
  return apiRequest<Location>("/merchant/locations", {
    method: "POST",
    body: input,
  });
}

export function updateLocation(
  locationId: string,
  input: { type?: LocationType; label?: string; isActive?: boolean },
): Promise<Location> {
  return apiRequest<Location>(`/merchant/locations/${locationId}`, {
    method: "PATCH",
    body: input,
  });
}

// --- Tables and their QR codes (Platform → Location → Table → QR) -----------

/** Every table of a location, each with its QR status and open session. */
export function fetchTables(locationId: string): Promise<Table[]> {
  return apiRequest<Table[]>(`/merchant/locations/${locationId}/tables`);
}

/** Creates a table and returns its one-time raw QR token (ADR-021). */
export function createTable(
  locationId: string,
  input: { name: string },
): Promise<NewTable> {
  return apiRequest<NewTable>(`/merchant/locations/${locationId}/tables`, {
    method: "POST",
    body: input,
  });
}

/** Renames a table or moves it in/out of service (nil leaves a field unchanged). */
export function updateTable(
  locationId: string,
  tableId: string,
  input: { name?: string; isActive?: boolean },
): Promise<Table> {
  return apiRequest<Table>(
    `/merchant/locations/${locationId}/tables/${tableId}`,
    { method: "PATCH", body: input },
  );
}

/** Returns print metadata only; the raw token is never stored server-side. */
export function fetchTableQR(
  locationId: string,
  tableId: string,
): Promise<TableQR> {
  return apiRequest<TableQR>(
    `/merchant/locations/${locationId}/tables/${tableId}/qr`,
  );
}

/** Rotates a table's QR, invalidating the previous code, and returns the new one. */
export function regenerateTableQR(
  locationId: string,
  tableId: string,
): Promise<TableQR> {
  return apiRequest<TableQR>(
    `/merchant/locations/${locationId}/tables/${tableId}/regenerate-qr`,
    { method: "POST" },
  );
}

/** Revokes a table's QR without deleting the table; its old code stops resolving. */
export function revokeTableQR(
  locationId: string,
  tableId: string,
): Promise<TableQR> {
  return apiRequest<TableQR>(
    `/merchant/locations/${locationId}/tables/${tableId}/revoke-qr`,
    { method: "POST" },
  );
}

// --- Dining session management (ADR-030) ------------------------------------

/**
 * Moves an ACTIVE dining session to another table of the same location without
 * creating a new session: identity, participants, cart, and orders all stay.
 * An occupied destination is refused with `DESTINATION_TABLE_OCCUPIED` (409).
 */
export function transferTableSession(
  locationId: string,
  sessionId: string,
  input: { destinationTableId: string; reason?: string },
): Promise<TableSessionTransfer> {
  return apiRequest<TableSessionTransfer>(
    `/merchant/locations/${locationId}/dining-sessions/${sessionId}/transfer`,
    { method: "POST", body: input },
  );
}

/**
 * Force-closes an ACTIVE session a staff member has confirmed is empty. The
 * reason is required; participant tokens are invalidated and the session cannot
 * be reused, while orders and cart history are preserved (ADR-030).
 */
export function forceCloseTableSession(
  locationId: string,
  sessionId: string,
  input: { reason: string },
): Promise<TableSessionClosure> {
  return apiRequest<TableSessionClosure>(
    `/merchant/locations/${locationId}/dining-sessions/${sessionId}/force-close`,
    { method: "POST", body: input },
  );
}

// --- Outlet assignment consent (ADR-029) ------------------------------------

/** Every consent row for a location, including terminal states. */
export function fetchLocationInvitations(
  locationId: string,
): Promise<LocationInvitation[]> {
  return apiRequest<LocationInvitation[]>(
    `/merchant/locations/${locationId}/outlet-invitations`,
  );
}

export function inviteOutlet(
  locationId: string,
  input: { outletId: string; sortOrder?: number },
): Promise<LocationInvitation> {
  return apiRequest<LocationInvitation>(
    `/merchant/locations/${locationId}/outlet-invitations`,
    { method: "POST", body: input },
  );
}

/** Invitations awaiting a decision by the caller's tenant. */
export function fetchPendingInvitations(): Promise<PendingInvitation[]> {
  return apiRequest<PendingInvitation[]>("/merchant/outlet-invitations");
}

export type InvitationDecision = "approve" | "reject" | "remove";

/**
 * Restaurant-side transitions: approve → ACTIVE, reject → DECLINED,
 * remove → REMOVED. All are outlet-scoped and re-checked server-side.
 */
export function decideInvitation(
  invitationId: string,
  decision: InvitationDecision,
  reason?: string,
): Promise<LocationInvitation> {
  return apiRequest<LocationInvitation>(
    `/merchant/outlet-invitations/${invitationId}/${decision}`,
    { method: "POST", body: reason ? { reason } : undefined },
  );
}

/** Grantor-side transition: withdraws an invitation or an active grant → REVOKED. */
export function revokeInvitation(
  invitationId: string,
): Promise<LocationInvitation> {
  return apiRequest<LocationInvitation>(
    `/merchant/outlet-invitations/${invitationId}/revoke`,
    { method: "POST" },
  );
}

// --- Outlet sub-orders (Phase 5C/5D) ----------------------------------------

/**
 * One page of the caller outlet's own sub-orders, newest first (API.md §9). Every
 * read is outlet-scoped: a sub-order of another outlet or tenant is NOT_FOUND
 * (ADR-028). `search` matches the order reference, the sub-order number or the
 * table name server-side (ADR-042); `statuses` and `paymentState` narrow the
 * list so one board tab can span several statuses or a payment split.
 */
export function fetchOutletSubOrders(
  outletId: string,
  options: {
    statuses?: SubOrderStatus[];
    paymentState?: SubOrderPaymentState;
    /** Matches the order reference, the sub-order number or the table name. */
    search?: string;
    page?: number;
    limit?: number;
  } = {},
): Promise<MerchantSubOrder[]> {
  const params = new URLSearchParams();
  if (options.statuses?.length) {
    params.set("statuses", options.statuses.join(","));
  }
  if (options.paymentState) params.set("payment_state", options.paymentState);
  if (options.search) params.set("search", options.search);
  if (options.page) params.set("page", String(options.page));
  if (options.limit) params.set("limit", String(options.limit));
  const query = params.toString();

  return apiRequest<MerchantSubOrder[]>(
    `/merchant/outlets/${outletId}/sub-orders${query ? `?${query}` : ""}`,
  );
}

/**
 * The outlet board's tallies — a count per lifecycle status plus how many still
 * await payment (ADR-042/ADR-043). It applies the same search filter as the
 * list but ignores its status and payment filters, so every tab keeps its count
 * while another is selected.
 */
export function fetchOutletSubOrderCounts(
  outletId: string,
  options: { search?: string } = {},
): Promise<SubOrderCounts> {
  const params = new URLSearchParams();
  if (options.search) params.set("search", options.search);
  const query = params.toString();

  return apiRequest<SubOrderCounts>(
    `/merchant/outlets/${outletId}/sub-orders/counts${query ? `?${query}` : ""}`,
  );
}

/** One sub-order with its item snapshots; out-of-scope is NOT_FOUND. */
export function fetchSubOrder(
  subOrderId: string,
): Promise<MerchantSubOrderDetail> {
  return apiRequest<MerchantSubOrderDetail>(
    `/merchant/sub-orders/${subOrderId}`,
  );
}

/**
 * Drives one sub-order lifecycle transition (ADR-040). The backend rejects an
 * illegal transition with 409 and an out-of-scope sub-order with 404, so the
 * client must not rely on its own state to decide what is allowed.
 */
export function transitionSubOrder(
  subOrderId: string,
  action: SubOrderAction,
  reason?: string,
): Promise<MerchantSubOrderDetail> {
  return apiRequest<MerchantSubOrderDetail>(
    `/merchant/sub-orders/${subOrderId}/${action}`,
    { method: "POST", body: reason ? { reason } : undefined },
  );
}

/**
 * Moves exactly one parent order to another serving table of the same ordering
 * location (ADR-041). The order's dining session, participant, sub-orders,
 * items, prices, status, and every other order stay untouched. A destination
 * occupied by another customer group is refused with
 * `DESTINATION_TABLE_OCCUPIED` (409); a same-location, active, unoccupied
 * destination succeeds.
 */
export function transferSubOrder(
  subOrderId: string,
  input: TransferOrderInput,
): Promise<MerchantSubOrderDetail> {
  return apiRequest<MerchantSubOrderDetail>(
    `/merchant/sub-orders/${subOrderId}/transfer`,
    { method: "POST", body: input },
  );
}

/**
 * The outlet's active kitchen tickets, oldest first (Phase 5H). Terminal
 * sub-orders (completed, rejected, cancelled) are excluded; each ticket carries
 * its lines and their preparation state. Outlet-scoped: another outlet's queue
 * is NOT_FOUND (ADR-028).
 */
export function fetchKitchenTickets(
  outletId: string,
): Promise<KitchenTicket[]> {
  return apiRequest<KitchenTicket[]>(
    `/merchant/outlets/${outletId}/kitchen/sub-orders`,
  );
}

/**
 * Ticks one order line prepared on the kitchen board (idempotent, Phase 5H).
 * The actor and time are recorded once server-side, so a repeated call is
 * safe. An out-of-scope sub-order or a line that is not part of it is NOT_FOUND.
 */
export function markKitchenItemPrepared(
  subOrderId: string,
  itemId: string,
): Promise<MerchantSubOrderDetail> {
  return apiRequest<MerchantSubOrderDetail>(
    `/merchant/sub-orders/${subOrderId}/items/${itemId}/prepared`,
    { method: "POST" },
  );
}

/**
 * Marks every remaining line of the sub-order prepared and advances that
 * sub-order to READY (Phase 5H). It never affects a sibling restaurant's
 * sub-order and never completes the parent order. A sub-order still awaiting
 * confirmation is refused with 409.
 */
export function completeKitchenPreparation(
  subOrderId: string,
): Promise<MerchantSubOrderDetail> {
  return apiRequest<MerchantSubOrderDetail>(
    `/merchant/sub-orders/${subOrderId}/prepared`,
    { method: "POST" },
  );
}

// --- Cashier payment collection (Phase 6B, ADR-043) -------------------------

/**
 * Finds a parent order by the public reference the customer shows the cashier
 * (ADR-041/ADR-043). Location-scoped: an order at a location the caller may not
 * operate on is NOT_FOUND, so another tenant's orders cannot be enumerated. The
 * reference is case-insensitive.
 */
export function lookupCashierOrder(
  orderReference: string,
): Promise<CashierOrder> {
  return apiRequest<CashierOrder>(
    `/merchant/cashier/orders/${encodeURIComponent(orderReference)}`,
  );
}

/**
 * Settles the parent order's cash collection (ADR-043). The amount is derived
 * and validated server-side — the client never sends one. The call is
 * transactional and idempotent, so confirming an already-paid order returns the
 * existing record (original actor and timestamp) without a second audit row. It
 * never changes the order's fulfilment status.
 */
export function confirmCashPayment(
  orderReference: string,
): Promise<CashierOrder> {
  return apiRequest<CashierOrder>(
    `/merchant/cashier/orders/${encodeURIComponent(orderReference)}/confirm`,
    { method: "POST" },
  );
}

/**
 * Records a counter order (POS, 000022): what the cashier rings up at the till
 * for a walk-in guest. The outlet is authorized against the caller's grants,
 * the order's location is the one its outlet currently serves, and every
 * amount is server-derived (ADR-020). The guest pays at the counter, so the
 * order is written with its collection already settled and its parts confirmed
 * straight into the kitchen queue — the response is the same view the cashier
 * reads an order with, ready to print.
 */
export function createCounterOrder(
  outletId: string,
  input: CounterOrderInput,
): Promise<CashierOrder> {
  return apiRequest<CashierOrder>(`/merchant/outlets/${outletId}/orders`, {
    method: "POST",
    body: input,
  });
}

// --- Web Push subscriptions (ADR-045) ---------------------------------------

/**
 * Registers this dashboard device to receive "new order" pushes for the active
 * tenant. The user and tenant come from the validated request scope (the
 * `X-Tenant-Id` header + access token), never the body, so a device can only
 * subscribe for a tenant the caller belongs to.
 */
export function subscribeMerchantPush(
  subscription: PushSubscriptionInput,
): Promise<void> {
  return apiRequest<void>("/merchant/push-subscriptions", {
    method: "POST",
    body: subscription,
  });
}

// --- Merchant staff & access (Phase 7, API.md §4) ---------------------------

/** Every member of the caller's tenant; requires `member:view`. */
export function fetchMembers(): Promise<MerchantMember[]> {
  return apiRequest<MerchantMember[]>("/merchant/members");
}

/**
 * Invites a member by name, email and role. A password is required only when the
 * email is not yet a user; an existing user keeps their password and is simply
 * granted the membership (SECURITY.md §3). Requires `member:manage` (Owner).
 */
export function createMember(
  input: MerchantMemberInput,
): Promise<MerchantMember> {
  return apiRequest<MerchantMember>("/merchant/members", {
    method: "POST",
    body: input,
  });
}

/**
 * Changes a member's role and/or membership status. Omitted fields are left
 * unchanged. The API refuses to deactivate or demote the last active Owner
 * (409 CONFLICT). Requires `member:manage` (Owner).
 */
export function updateMember(
  userId: string,
  input: { role?: MerchantMember["role"]; status?: MerchantMember["status"] },
): Promise<MerchantMember> {
  return apiRequest<MerchantMember>(`/merchant/members/${userId}`, {
    method: "PATCH",
    body: input,
  });
}

// --- Merchant business settings (Phase 7, API.md §4) ------------------------

/** The caller tenant's business profile and weekly hours; requires `tenant:view`. */
export function fetchSettings(): Promise<MerchantSettings> {
  return apiRequest<MerchantSettings>("/merchant/settings");
}

/**
 * Replaces the caller tenant's settings document. The tenant is taken from the
 * validated request scope, never the body; requires `tenant:manage` (Owner).
 */
export function updateSettings(
  input: MerchantSettingsInput,
): Promise<MerchantSettings> {
  return apiRequest<MerchantSettings>("/merchant/settings", {
    method: "PUT",
    body: input,
  });
}

// --- Merchant sales reporting (Phase 5G, API.md §4) -------------------------

/** The optional `from`/`to`/`outletId` window both report endpoints share. */
function reportQuery(filter: SalesReportFilter): string {
  const params = new URLSearchParams();
  if (filter.from) params.set("from", filter.from);
  if (filter.to) params.set("to", filter.to);
  if (filter.outletId) params.set("outletId", filter.outletId);
  const query = params.toString();
  return query ? `?${query}` : "";
}

/**
 * The merchant sales overview for the caller's tenant, restricted to the outlets
 * the caller is authorized for. `from` is inclusive and `to` exclusive (half-open
 * on the parent order's created_at); omitting either leaves that side unbounded
 * (API.md §4). Requires `order:view`.
 */
export function fetchSalesReport(
  filter: SalesReportFilter = {},
): Promise<SalesReport> {
  return apiRequest<SalesReport>(
    `/merchant/reports/sales${reportQuery(filter)}`,
  );
}

/**
 * The merchant overview the dashboard landing screen reads (API.md §4): the same
 * scoping and the same half-open window as the sales report, but answering the
 * Overview's questions — a daily series, the rush hours, the money by collection
 * method and the best sellers. Requires `order:view`.
 */
export function fetchReportsOverview(
  filter: SalesReportFilter = {},
): Promise<ReportsOverview> {
  return apiRequest<ReportsOverview>(
    `/merchant/reports/overview${reportQuery(filter)}`,
  );
}
