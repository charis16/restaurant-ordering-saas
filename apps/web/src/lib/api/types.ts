/**
 * Client-safe API types. Mirrors the Go response shapes in apps/api
 * (internal/auth, internal/tenants, internal/outlets). See API.md.
 */

export type MembershipRole = "OWNER" | "MANAGER" | "STAFF";
export type MembershipStatus = "ACTIVE" | "SUSPENDED";
export type TenantStatus = "ACTIVE" | "SUSPENDED";
export type OutletStatus = "ACTIVE" | "INACTIVE";

/** Tenant-scoped capability. Mirrors internal/roles.Permission (SECURITY.md §3). */
export type Permission =
  | "tenant:view"
  | "tenant:manage"
  | "outlet:view"
  | "outlet:manage"
  | "member:view"
  | "member:manage"
  | "menu:view"
  | "menu:manage"
  | "location:view"
  | "location:manage"
  | "location:outlet:invite"
  | "location:outlet:decide"
  | "location:outlet:revoke"
  | "order:view"
  | "order:manage"
  | "session:transfer"
  | "session:force_close"
  | "payment:view"
  | "payment:collect";

/** One tenant the signed-in user belongs to. */
export type Membership = {
  tenantId: string;
  tenantName: string;
  tenantSlug: string;
  tenantStatus: TenantStatus;
  /** Public read URL of the tenant logo, when one is set. */
  tenantLogoUrl?: string;
  role: MembershipRole;
  status: MembershipStatus;
  permissions: Permission[];
};

export type Profile = {
  id: string;
  name: string;
  email: string;
  /** Public read URL of the user's profile photo, when one is set. */
  avatarUrl?: string;
  /** Platform-scope flag, not a tenant role: grants platform operations only. */
  isPlatformAdmin: boolean;
  memberships: Membership[];
};

/** Result of POST /auth/login and POST /auth/refresh. The refresh token never reaches JS. */
export type Session = {
  accessToken: string;
  expiresAt: string;
  user: Profile;
};

export type Tenant = {
  id: string;
  name: string;
  slug: string;
  status: TenantStatus;
  createdAt: string;
  updatedAt: string;
};

export type Outlet = {
  id: string;
  name: string;
  slug: string;
  timezone: string;
  address?: string;
  status: OutletStatus;
  createdAt: string;
  updatedAt: string;
};

/** Menu category, scoped to one outlet (API.md §5). */
export type Category = {
  id: string;
  outletId: string;
  name: string;
  description?: string;
  sortOrder: number;
  isActive: boolean;
  createdAt: string;
  updatedAt: string;
};

/** One ordered gallery image of a menu item: the storage key plus its read URL. */
export type MenuImage = {
  key: string;
  url?: string;
};

/** Menu item. `priceAmount` is an integer in IDR (never a float). */
export type MenuItem = {
  id: string;
  outletId: string;
  categoryId: string;
  name: string;
  description?: string;
  priceAmount: number;
  imageKey?: string;
  imageUrl?: string;
  /** Ordered gallery; the first image is the cover (`imageUrl`). */
  images?: MenuImage[];
  isAvailable: boolean;
  isActive: boolean;
  sortOrder: number;
  createdAt: string;
  updatedAt: string;
};

/** How many options a group lets a guest pick (ADR-020). */
export type OptionSelectionType = "SINGLE" | "MULTIPLE";

/** One selectable choice inside a variant or modifier group. */
export type MenuItemOption = {
  id: string;
  name: string;
  /** Non-negative IDR delta added to the base item price (ADR-020). */
  priceDeltaAmount: number;
  isActive: boolean;
  sortOrder: number;
};

/** A variant or modifier group, scoped to a single menu item (ADR-020). */
export type MenuItemOptionGroup = {
  id: string;
  name: string;
  selectionType: OptionSelectionType;
  isRequired: boolean;
  minSelect: number;
  maxSelect: number;
  sortOrder: number;
  options: MenuItemOption[];
};

/**
 * A menu item's whole option configuration: the variants that price it and the
 * modifiers that extend it. Final unit price is
 * `base price + Σ(variant deltas) + Σ(modifier deltas)`, always computed
 * server-side (ADR-020). See API.md §5.
 */
export type MenuItemOptions = {
  variants: MenuItemOptionGroup[];
  modifiers: MenuItemOptionGroup[];
};

/** One option in a whole-set replacement of an item's configuration. */
export type MenuItemOptionInput = {
  name: string;
  priceDeltaAmount: number;
  /** Defaults to active when omitted. */
  isActive?: boolean;
};

/** One group in a whole-set replacement of an item's configuration. */
export type MenuItemOptionGroupInput = {
  name: string;
  selectionType: OptionSelectionType;
  isRequired: boolean;
  minSelect: number;
  maxSelect: number;
  options: MenuItemOptionInput[];
};

/**
 * Body of `PUT /merchant/menu-items/:menuItemId/options`. The option set is
 * replaced whole: groups absent from the payload are removed.
 */
export type MenuItemOptionsInput = {
  variants: MenuItemOptionGroupInput[];
  modifiers: MenuItemOptionGroupInput[];
};

/**
 * Returned by POST /merchant/uploads/presign. `method` says how to upload:
 * "PUT" uploads the bytes straight to object storage, "POST" uploads the bytes
 * to the API itself (local storage in development).
 */
export type PresignedUpload = {
  uploadUrl: string;
  method: string;
  objectKey: string;
  headers: Record<string, string>;
  expiresAt: string;
  publicUrl?: string;
};

/** Result of the API-received menu image upload. */
export type UploadedImage = {
  objectKey: string;
  imageUrl?: string;
};

/** Ordering location kind. Mirrors internal/db/sqlc LocationType (Model A, ADR-025). */
export type LocationType = "TABLE" | "AREA" | "COUNTER";

/** A physical point of order owned by the caller's tenant. */
export type Location = {
  id: string;
  type: LocationType;
  label: string;
  isActive: boolean;
  createdAt: string;
  updatedAt: string;
};

/** A table's QR state: a revoked QR no longer resolves until regenerated (ADR-021). */
export type TableQRStatus = "ACTIVE" | "REVOKED";

/**
 * One table inside an ordering location (Platform → Location → Table → QR). It
 * owns exactly one QR and is shared by every restaurant assigned to the
 * location — a QR never belongs to a single restaurant/outlet.
 */
export type Table = {
  id: string;
  locationId: string;
  name: string;
  isActive: boolean;
  qrStatus: TableQRStatus;
  qrRevokedAt?: string;
  /** The table's current dining session, when one is open (derived, not stored). */
  sessionId?: string;
  sessionExpiresAt?: string;
  /** When the open session started, so a busy table reads at a glance (ADR-030). */
  sessionStartedAt?: string;
  /** How many devices are in the open session; 0 when the table is free. */
  participantCount: number;
  createdAt: string;
  updatedAt: string;
};

/**
 * Result of moving an ACTIVE dining session to another table of the same
 * location (ADR-030). The session keeps its identity — only its table
 * association changes — so the source and destination ids are echoed back for
 * the receipt and audit trail.
 */
export type TableSessionTransfer = {
  sessionId: string;
  locationId: string;
  sourceTableId: string;
  destinationTableId: string;
  status: string;
  expiresAt: string;
};

/** Result of closing a dining session, normally or by force (ADR-030). */
export type TableSessionClosure = {
  id: string;
  locationId: string;
  status: string;
  closedAt?: string;
};

/** A newly created table plus its one-time raw QR token (ADR-021). */
export type NewTable = Table & { qrToken?: string };

/**
 * A table's printable QR payload. `qrToken` is present only in the
 * create/regenerate response — the raw token is never stored server-side, so a
 * bare GET cannot return it.
 */
export type TableQR = {
  tableId: string;
  locationId: string;
  locationLabel: string;
  name: string;
  isActive: boolean;
  qrStatus: TableQRStatus;
  qrToken?: string;
};

/** Cross-tenant outlet assignment consent state machine (ADR-029). */
export type LocationOutletStatus =
  "INVITED" | "ACTIVE" | "DECLINED" | "REMOVED" | "REVOKED" | "EXPIRED";

/** One location↔outlet consent row (grantor view). */
export type LocationInvitation = {
  id: string;
  locationId: string;
  outletId: string;
  outletName?: string;
  outletSlug?: string;
  tenantId?: string;
  tenantName?: string;
  tenantSlug?: string;
  status: LocationOutletStatus;
  sortOrder: number;
  invitedAt?: string;
  expiresAt?: string;
  decidedAt?: string;
  decisionReason?: string;
};

/** An invitation awaiting a decision by the caller's tenant (restaurant view). */
export type PendingInvitation = {
  id: string;
  locationId: string;
  locationLabel: string;
  locationType: LocationType;
  outletId: string;
  outletName: string;
  invitedAt?: string;
  expiresAt?: string;
};

/** A restaurant assigned (ACTIVE) to a location, as seen by a customer. */
export type PublicRestaurant = {
  outletId: string;
  outletName: string;
  outletSlug: string;
  tenantSlug: string;
  timezone?: string;
  /** Public read URL of the restaurant's logo, when one is set. */
  logoUrl?: string;
};

/** Customer-facing location identity resolved from a QR token. */
export type PublicLocation = {
  id: string;
  type: LocationType;
  label: string;
};

/** Customer-facing table identity resolved from a QR (e.g. "Table 01"). */
export type PublicTable = {
  id: string;
  name: string;
};

/** Result of resolving a QR token (API.md §2). */
export type LocationContext = {
  location: PublicLocation;
  table: PublicTable;
  restaurants: PublicRestaurant[];
};

/**
 * A customer's shared dining session (ADR-030). `participantToken` is the
 * per-device secret identifying this participant; it is returned once and only
 * its hash is stored server-side, so the browser must keep it.
 */
export type DiningSessionContext = {
  sessionToken: string;
  participantToken: string;
  location: PublicLocation;
  table: PublicTable;
  expiresAt: string;
  restaurants: PublicRestaurant[];
};

/**
 * One orderable item on the unified customer menu. `outletId`/`outletName`
 * identify the owning restaurant so the UI can label it and later group a cart
 * per restaurant. `hasOptions` opens the configuration sheet (Phase 3B): it is
 * true when the item has at least one variant or modifier group.
 */
export type PublicMenuItem = {
  id: string;
  name: string;
  description?: string;
  priceAmount: number;
  imageUrl?: string;
  /** Ordered gallery image URLs; the first is the cover (`imageUrl`). */
  images?: string[];
  outletId: string;
  outletName: string;
  hasOptions: boolean;
};

/** A restaurant's category on the unified menu. */
export type PublicMenuCategory = {
  id: string;
  name: string;
  items: PublicMenuItem[];
};

/** One restaurant on the unified menu, with its own categories. */
export type PublicMenuRestaurant = {
  outletId: string;
  outletName: string;
  /** Public read URL of the restaurant's logo, when one is set. */
  logoUrl?: string;
  categories: PublicMenuCategory[];
  /**
   * Whether this restaurant has more categories past `categories`. The guest
   * menu requests them a page at a time as the guest scrolls (API.md §2); a
   * whole-menu response always reports false.
   */
  hasMore: boolean;
};

/**
 * Result of GET /public/locations/:locationToken/menu (API.md §2). The server
 * decides the restaurants from `location_outlets`; the client sends no
 * tenant/outlet identifier.
 */
export type LocationMenu = {
  location: PublicLocation;
  table: PublicTable;
  restaurants: PublicMenuRestaurant[];
};

/**
 * One selected variant or modifier on a cart line, snapshotted when the line was
 * added or edited so the cart still renders if the merchant later changes the
 * option (Phase 5B). `priceDeltaAmount` is the non-negative IDR delta already
 * priced into the line's unit price (ADR-020).
 */
export type CartOption = {
  kind: "VARIANT" | "MODIFIER";
  groupId?: string;
  groupName: string;
  optionId: string;
  optionName: string;
  priceDeltaAmount: number;
};

/** One configured product in the unified cart. */
export type CartLine = {
  id: string;
  menuItemId: string;
  outletId: string;
  itemName: string;
  imageUrl?: string;
  quantity: number;
  basePriceAmount: number;
  optionDeltaAmount: number;
  unitPriceAmount: number;
  lineTotalAmount: number;
  note?: string;
  options: CartOption[];
  /**
   * True when the item still offers an active variant or modifier group, so the
   * line can be reconfigured. Mirrors the menu's `hasOptions`: a line whose item
   * has no options left shows no customization affordance.
   */
  hasOptions: boolean;
  /** False when the item or its restaurant assignment is no longer orderable. */
  isAvailable: boolean;
};

/** One restaurant's lines with its own subtotal. */
export type CartGroup = {
  outletId: string;
  outletName: string;
  subtotalAmount: number;
  items: CartLine[];
};

/**
 * The guest's whole cart: lines grouped per restaurant plus server-derived
 * totals. It belongs to one ordering location and one participant (Phase 5B);
 * amounts are always the server's, so the client never sends a price.
 */
export type Cart = {
  id: string;
  locationId: string;
  orderNote?: string;
  itemCount: number;
  subtotalAmount: number;
  totalAmount: number;
  groups: CartGroup[];
};

/** One recommendation drawn from any restaurant at the location (UNIFIED §9). */
export type CartRelatedItem = {
  menuItemId: string;
  outletId: string;
  outletName: string;
  name: string;
  description?: string;
  priceAmount: number;
  imageUrl?: string;
  hasOptions: boolean;
};

/**
 * Aggregate parent-order status (ADR-026). It is derived from the sub-orders
 * server-side and never written directly, so the customer client only reads it.
 * `PARTIALLY_COMPLETED` means some restaurants served their part while others
 * did not.
 */
export type OrderStatus =
  | "PENDING"
  | "IN_PROGRESS"
  | "COMPLETED"
  | "PARTIALLY_COMPLETED"
  | "REJECTED"
  | "CANCELLED";

/** How a collection is taken (ADR-043/ADR-047). */
export type PaymentMethod = "CASH" | "QRIS";

/**
 * Payment-collection state, deliberately separate from order fulfilment
 * (ADR-043). A cash order is owed (`UNPAID`) from creation and settles once into
 * `PAID`. An online QRIS collection additionally reserves first (`PENDING`) and
 * can end `EXPIRED` or `FAILED`; only a verified provider notification moves it
 * to `PAID` (ADR-047). Confirming payment never advances an order's status.
 */
export type PaymentStatus =
  "UNPAID" | "PENDING" | "PAID" | "EXPIRED" | "FAILED";

/**
 * The collection the customer should act on (API.md § Get order status). For a
 * reserved online QRIS collection `qrString` is the scannable EMVCo payload and
 * `expiresAt` is its absolute expiry; both are the server's, never a client
 * value. Provider internals and credentials are never included (ADR-047).
 */
export type PublicPayment = {
  id: string;
  method: PaymentMethod;
  status: PaymentStatus;
  /** Server-derived order total, in whole IDR. */
  amount: number;
  currency: string;
  /** The EMVCo payload, kept for compatibility; not the display source. */
  qrString?: string;
  /**
   * Midtrans' hosted QR image URL — the QRIS display source in every
   * environment, shown verbatim (ADR-047). Absent when the provider returned no
   * image action.
   */
  qrImageUrl?: string;
  expiresAt?: string;
};

/**
 * One restaurant's sub-order status; each restaurant works only its own
 * sub-order (ADR-026). The parent order is never exposed to merchants.
 */
export type SubOrderStatus =
  | "PENDING_CONFIRMATION"
  | "CONFIRMED"
  | "PREPARING"
  | "READY"
  | "COMPLETED"
  | "REJECTED"
  | "CANCELLED";

/**
 * The payment split the order board filters by (ADR-043). Only a settled or
 * unsettled view is offered — the raw collection states are internal.
 */
export type SubOrderPaymentState = "UNPAID" | "PAID";

/**
 * The outlet board's sub-order tallies: a count per lifecycle status plus how
 * many still await payment, so every tab shows its own count while another is
 * selected. Statuses with no sub-orders are absent (ADR-042/ADR-043).
 */
export type SubOrderCounts = {
  byStatus: Partial<Record<SubOrderStatus, number>>;
  unpaid: number;
};

/** One purchased line, snapshotted at checkout (API.md § Create order). */
export type CheckoutItem = {
  name: string;
  quantity: number;
  unitPriceAmount: number;
  lineTotalAmount: number;
  notes?: string;
};

/** One restaurant's part of a completed checkout. */
export type CheckoutSubOrder = {
  restaurantId?: string;
  restaurantName: string;
  status: SubOrderStatus;
  subtotalAmount: number;
  items: CheckoutItem[];
};

/**
 * Result of `POST /public/orders`: one parent order plus one sub-order per
 * restaurant in the cart. `publicOrderToken` is returned once, when this
 * request created the order; an idempotency retry omits it (the token is never
 * rotated), and the customer falls back to the idempotency key it already
 * holds to read the order (ADR-021/ADR-030).
 */
export type CheckoutResult = {
  order: {
    publicOrderToken?: string;
    /**
     * Non-guessable, human-readable public order id (`ORD-XXXXXXXX`, ADR-041),
     * shown to the customer and to staff. The internal `orderNumber` is never
     * shown.
     */
    orderReference: string;
    status: OrderStatus;
    totalAmount: number;
    customerNote?: string;
    /** Contact details entered on the Payment step (Phase 6C). */
    customerName?: string;
    customerPhone?: string;
    customerEmail?: string;
  };
  subOrders: CheckoutSubOrder[];
};

/**
 * One restaurant's status in the customer order view. `id` is the sub-order's
 * own id, resolved only under this participant's scope, so the customer can
 * cancel the sub-order it owns while it is still `PENDING_CONFIRMATION`
 * (ADR-040).
 */
export type GuestSubOrder = {
  id: string;
  restaurantName: string;
  status: SubOrderStatus;
};

/**
 * Result of `GET /public/orders/:publicOrderToken` (API.md § Get order status):
 * the derived aggregate status, a customer-facing summary, and each
 * restaurant's sub-order. `partialFailure` is true when at least one restaurant
 * cannot serve its part (ADR-026 amendment).
 */
export type GuestOrder = {
  /** Non-guessable public order id (`ORD-XXXXXXXX`, ADR-041). */
  orderReference: string;
  /**
   * The table the order is served at now; it changes only when staff transfer
   * the order and may differ from the table the customer ordered at (ADR-041).
   */
  servingTableName?: string;
  status: OrderStatus;
  /**
   * Payment-collection state of the parent order (ADR-043), shown to the
   * customer so a pay-at-cashier order is legible. Never derived from the
   * fulfilment status. This is the *cash* lifecycle; the online QRIS state
   * lives on `payment` (ADR-047) and takes precedence when present.
   */
  paymentStatus: PaymentStatus;
  /**
   * The collection to act on: the live online QRIS collection when one exists,
   * otherwise the cashier collection. Read-only — a read never creates a charge
   * (ADR-047).
   */
  payment?: PublicPayment;
  partialFailure: boolean;
  customerMessage: string;
  totalAmount: number;
  /** Contact details the customer submitted on the Payment step (Phase 6C). */
  customerName?: string;
  customerPhone?: string;
  customerEmail?: string;
  subOrders: GuestSubOrder[];
};

/**
 * A merchant-visible sub-order (Phase 5C). The parent order is never exposed
 * through merchant APIs (ADR-025 #6); the caller sees only its own outlet's
 * sub-orders (ADR-028).
 */
export type MerchantSubOrder = {
  id: string;
  subOrderNumber: string;
  /**
   * The parent order's non-guessable public id (`ORD-XXXXXXXX`, ADR-041), so
   * staff can identify and communicate the order. The parent order id itself is
   * never exposed (ADR-025 #6).
   */
  orderReference: string;
  /**
   * Current serving table name, resolved by the API from the order's explicit
   * override or its dining session (ADR-042). Omitted when the order has none.
   */
  servingTableName?: string;
  /**
   * Name the customer entered on the parent order's Payment step (Phase 6C),
   * derived read-only so the board can title each card with the guest it belongs
   * to. Omitted when the customer skipped the contact step.
   */
  customerName?: string;
  outletId: string;
  status: SubOrderStatus;
  /**
   * The parent order's payment state, derived read-only for this restaurant's
   * staff (ADR-043). Payment is settled on the parent order, so this restaurant
   * cannot change it and never sees another restaurant's payment record.
   */
  paymentStatus?: PaymentStatus;
  /**
   * The parent order's live online QRIS collection state (`PENDING`/`PAID`),
   * omitted when the order has no online collection (ADR-047). It is additive to
   * `paymentStatus` because the cash and online lifecycles are separate
   * (ADR-043): while it is `PENDING` the customer is still paying, so the order
   * is not yet the merchant's to confirm.
   */
  onlinePaymentStatus?: PaymentStatus;
  subtotalAmount: number;
  itemCount: number;
  /**
   * The sub-order's snapshotted lines. Every read path fills them — the board
   * list includes them so each card renders its itemised table without a second
   * request (ADR-042).
   */
  items: MerchantOrderItem[];
  note?: string;
  createdAt: string;
  confirmedAt?: string;
  completedAt?: string;
  rejectedAt?: string;
  rejectionReason?: string;
  cancelledAt?: string;
  cancellationReason?: string;
};

/** One snapshotted option on a merchant sub-order line. */
export type MerchantOrderItemOption = {
  kind: "VARIANT" | "MODIFIER";
  groupId?: string;
  groupName: string;
  optionId: string;
  optionName: string;
  priceDeltaAmount: number;
};

/** One snapshotted line of a merchant sub-order. */
export type MerchantOrderItem = {
  id: string;
  name: string;
  description?: string;
  quantity: number;
  unitPriceAmount: number;
  lineTotalAmount: number;
  notes?: string;
  options: MerchantOrderItemOption[];
  /** Ticked off on the kitchen board; `preparedAt` is when it was first ticked. */
  prepared: boolean;
  preparedAt?: string;
};

/**
 * One active ticket on the kitchen board (Dapur, Phase 5H): a merchant
 * sub-order, which already carries its lines with their preparation state. It
 * is a sub-order view, so the parent order id is never present (ADR-025 #6).
 */
export type KitchenTicket = MerchantSubOrder;

/** One entry of an order's table-transfer history (ADR-041). */
export type OrderTableTransfer = {
  fromTableId?: string;
  fromTableName?: string;
  toTableId: string;
  toTableName: string;
  actorName?: string;
  reason?: string;
  createdAt: string;
};

/**
 * A sub-order with its items, the parent order's public reference and current
 * serving table, and the order's transfer history (API.md §9, ADR-041).
 */
export type MerchantSubOrderDetail = MerchantSubOrder & {
  locationId?: string;
  locationLabel?: string;
  servingTableId?: string;
  /** Omitted by the API when the order has no table transfers yet. */
  transfers?: OrderTableTransfer[];
  /**
   * Phone the customer entered on the parent order (Phase 6C), read-only for
   * staff. The name lives on `MerchantSubOrder`, which the board also lists.
   */
  customerPhone?: string;
};

/**
 * Body of `POST /merchant/sub-orders/:id/transfer` (ADR-041): move exactly one
 * parent order to another table of the same ordering location.
 */
export type TransferOrderInput = {
  destinationTableId: string;
  reason?: string;
};

/** How a counter order is served (POS, 000022). */
export type CounterFulfillmentType = "DINE_IN" | "TAKEAWAY";

/** The tenders a cashier takes at the till; each is recorded already settled. */
export type CounterPaymentMethod = "CASH" | "QRIS" | "EDC";

/**
 * One line the cashier rang up. No price is part of it: every line is re-priced
 * from the live catalog server-side (ADR-020).
 */
export type CounterOrderItemInput = {
  menuItemId: string;
  quantity: number;
  note?: string;
  optionIds?: string[];
};

/**
 * Body of `POST /merchant/outlets/:outletId/orders` (POS, 000022): the order a
 * cashier rings up for a walk-in guest. The outlet is authorized against the
 * caller's grants, the order's location is the one its outlet currently
 * serves, and the client mints `idempotencyKey` so a double tap or a retried
 * request returns the order the first attempt created.
 */
export type CounterOrderInput = {
  idempotencyKey: string;
  fulfillmentType: CounterFulfillmentType;
  customerName?: string;
  /** Required for DINE_IN; a takeaway order is collected at the counter. */
  tableId?: string;
  paymentMethod: CounterPaymentMethod;
  items: CounterOrderItemInput[];
};

/**
 * One restaurant's part of a cashier order, shown as the amount breakdown the
 * cashier verifies before settling, with the part's items so the cashier can
 * read back the order and print the receipt (ADR-043). It carries no payment
 * record of its own: the parent order is the single payment unit.
 */
export type CashierSubOrder = {
  restaurantName: string;
  status: SubOrderStatus;
  subtotalAmount: number;
  items: MerchantOrderItem[];
};

/**
 * The location-scoped view a cashier uses to find a parent order by its public
 * reference and settle it (ADR-043). Because one cashier payment settles the
 * whole parent order, it shows the full amount and every restaurant's part; the
 * internal order id is never exposed. `status` is the fulfilment status, shown
 * for context only — it is never changed by confirming payment.
 */
export type CashierOrder = {
  orderReference: string;
  /** Omitted by the API when the order has no serving table. */
  servingTableName?: string;
  locationId: string;
  locationLabel: string;
  status: OrderStatus;
  paymentStatus: PaymentStatus;
  /** How the order is served: at `servingTableName`, or picked up at the till. */
  fulfillmentType: CounterFulfillmentType;
  /**
   * The tender the collection was taken with. Empty when the order was not
   * rung up at the counter, so staff must not read it as a payment method.
   */
  paymentMethod: CounterPaymentMethod | "";
  /** Server-derived amount owed, in minor units (never sent by the client). */
  amount: number;
  currency: string;
  /** Customer contact on the parent order (Phase 6C), read-only for staff. */
  customerName?: string;
  customerPhone?: string;
  /** Set once the collection is PAID; the actor and timestamp of settlement. */
  paidAt?: string;
  paidBy?: string;
  subOrders: CashierSubOrder[];
};

/**
 * A merchant lifecycle action on a sub-order (ADR-040). `reject` requires a
 * reason; the others carry none.
 */
export type SubOrderAction =
  "confirm" | "reject" | "start-preparing" | "mark-ready" | "complete";

/**
 * Web Push availability (ADR-045). Public: it exposes only whether push is
 * enabled and the VAPID public key a browser must subscribe with — never a
 * secret. Callers hide the opt-in when `enabled` is false.
 */
export type PushConfig = { enabled: boolean; publicKey?: string };

/** One browser subscription, as produced by `PushSubscription.toJSON()`. */
export type PushSubscriptionInput = {
  endpoint: string;
  keys: { p256dh: string; auth: string };
};

/** Body of `POST /public/locations/:token/cart/items`; the server prices it. */
export type AddCartItemInput = {
  menuItemId: string;
  quantity?: number;
  optionIds?: string[];
  note?: string;
};

/** Partial edit of one cart line; an absent field is left unchanged. */
export type UpdateCartItemInput = {
  quantity?: number;
  optionIds?: string[];
  note?: string;
};

/** Server-enforced note bounds (UNIFIED §8): per item 200, per order 300. */
export const MAX_ITEM_NOTE_LENGTH = 200;
export const MAX_ORDER_NOTE_LENGTH = 300;

// --- Platform administration (platform-scope only, SECURITY.md §3) ---------

/**
 * A user account's lifecycle status. Platform Admin activates or deactivates a
 * merchant account; a suspended account cannot authenticate.
 */
export type AccountStatus = "ACTIVE" | "SUSPENDED";

/** Platform-wide counts shown on the Platform Admin overview (never hardcoded). */
export type PlatformOverviewStats = {
  totalTenants: number;
  activeTenants: number;
  suspendedTenants: number;
  totalMerchantUsers: number;
  totalOutlets: number;
};

/** One audit record, already redacted at write time. */
export type AuditEntry = {
  id: string;
  action: string;
  entityType: string;
  entityId: string;
  tenantId: string;
  tenantName: string;
  actorName: string;
  actorEmail: string;
  metadata?: Record<string, unknown>;
  createdAt: string;
};

/** Platform dashboard landing payload: real statistics plus recent activity. */
export type PlatformOverview = {
  stats: PlatformOverviewStats;
  recentActivity: AuditEntry[];
};

/** A tenant row in the Platform Admin listing, with its outlet/member counts. */
export type TenantSummary = Tenant & {
  outletCount: number;
  memberCount: number;
};

/** One outlet of a tenant, as summarised on the tenant detail. */
export type PlatformTenantOutlet = {
  id: string;
  name: string;
  slug: string;
  status: OutletStatus;
};

/** One tenant member, as summarised on the tenant detail. */
export type PlatformTenantMember = {
  userId: string;
  name: string;
  email: string;
  role: MembershipRole;
  status: MembershipStatus;
  userStatus: AccountStatus;
  createdAt: string;
};

/** A tenant with its outlets and members. */
export type TenantDetail = {
  tenant: TenantSummary;
  outlets: PlatformTenantOutlet[];
  members: PlatformTenantMember[];
};

/** A merchant user inside a tenant; one row per tenant membership. */
export type MerchantAccount = {
  userId: string;
  name: string;
  email: string;
  userStatus: AccountStatus;
  tenantId: string;
  tenantName: string;
  role: MembershipRole;
  membershipStatus: MembershipStatus;
  createdAt: string;
};

/** Public platform branding: the app name and logo shown to guests. */
export type PlatformBranding = {
  appName: string;
  /** Public read URL of the platform logo, when one is set. */
  logoUrl?: string;
};

/** The platform branding document as edited on the Platform Admin settings. */
export type PlatformSettings = {
  appName: string;
  /** Storage key of the platform logo, when one is set. */
  logoKey?: string;
  /** Public read URL of the platform logo, when one is set. */
  logoUrl?: string;
};

export type PlatformSettingsInput = {
  appName: string;
  /** Storage key of the platform logo; an empty string clears it. */
  logoKey?: string;
};

/** One tenant membership of a merchant account. */
export type TenantMembershipView = {
  tenantId: string;
  tenantName: string;
  tenantSlug: string;
  role: MembershipRole;
  status: MembershipStatus;
};

/** One outlet access grant of a merchant account. */
export type OutletGrantView = {
  outletId: string;
  outletName: string;
  outletSlug: string;
  tenantId: string;
  tenantName: string;
};

/** One merchant account with every tenant and outlet membership it holds. */
export type MerchantAccountDetail = {
  userId: string;
  name: string;
  email: string;
  userStatus: AccountStatus;
  createdAt: string;
  tenantMemberships: TenantMembershipView[];
  outletMemberships: OutletGrantView[];
};

export const ROLE_LABELS: Record<MembershipRole, string> = {
  OWNER: "Owner",
  MANAGER: "Manager",
  STAFF: "Staff",
};

export const PERMISSION_LABELS: Record<Permission, string> = {
  "tenant:view": "Lihat tenant",
  "tenant:manage": "Kelola tenant",
  "outlet:view": "Lihat outlet",
  "outlet:manage": "Kelola outlet",
  "member:view": "Lihat anggota",
  "member:manage": "Kelola anggota",
  "menu:view": "Lihat menu",
  "menu:manage": "Kelola menu",
  "location:view": "Lihat lokasi",
  "location:manage": "Kelola lokasi",
  "location:outlet:invite": "Undang outlet ke lokasi",
  "location:outlet:decide": "Putuskan undangan outlet",
  "location:outlet:revoke": "Cabut undangan outlet",
  "order:view": "Lihat pesanan",
  "order:manage": "Kelola pesanan",
  "session:transfer": "Pindahkan sesi meja",
  "session:force_close": "Tutup paksa sesi meja",
  "payment:view": "Lihat pembayaran",
  "payment:collect": "Proses pembayaran",
};

export const LOCATION_TYPE_LABELS: Record<LocationType, string> = {
  TABLE: "Meja",
  AREA: "Area",
  COUNTER: "Konter",
};

export const TABLE_QR_STATUS_LABELS: Record<TableQRStatus, string> = {
  ACTIVE: "Aktif",
  REVOKED: "Dicabut",
};

export const LOCATION_OUTLET_STATUS_LABELS: Record<
  LocationOutletStatus,
  string
> = {
  INVITED: "Diundang",
  ACTIVE: "Aktif",
  DECLINED: "Ditolak",
  REMOVED: "Dilepas",
  REVOKED: "Dicabut",
  EXPIRED: "Kedaluwarsa",
};

export const TENANT_STATUS_LABELS: Record<TenantStatus, string> = {
  ACTIVE: "Aktif",
  SUSPENDED: "Ditangguhkan",
};

export const ACCOUNT_STATUS_LABELS: Record<AccountStatus, string> = {
  ACTIVE: "Aktif",
  SUSPENDED: "Nonaktif",
};

export const OUTLET_STATUS_LABELS: Record<OutletStatus, string> = {
  ACTIVE: "Aktif",
  INACTIVE: "Nonaktif",
};

export const ORDER_STATUS_LABELS: Record<OrderStatus, string> = {
  PENDING: "Menunggu konfirmasi",
  IN_PROGRESS: "Sedang diproses",
  COMPLETED: "Selesai",
  PARTIALLY_COMPLETED: "Selesai sebagian",
  REJECTED: "Tidak dapat diproses",
  CANCELLED: "Dibatalkan",
};

export const SUB_ORDER_STATUS_LABELS: Record<SubOrderStatus, string> = {
  PENDING_CONFIRMATION: "Menunggu konfirmasi",
  CONFIRMED: "Dikonfirmasi",
  PREPARING: "Sedang disiapkan",
  READY: "Siap",
  COMPLETED: "Selesai",
  REJECTED: "Tidak dapat diproses",
  CANCELLED: "Dibatalkan",
};

export const PAYMENT_METHOD_LABELS: Record<PaymentMethod, string> = {
  CASH: "Bayar di Kasir",
  QRIS: "QRIS",
};

export const PAYMENT_STATUS_LABELS: Record<PaymentStatus, string> = {
  UNPAID: "Belum dibayar",
  PENDING: "Menunggu pembayaran",
  PAID: "Sudah dibayar",
  EXPIRED: "Kedaluwarsa",
  FAILED: "Gagal",
};

/**
 * The collection to show the customer: the online QRIS payment whenever one
 * exists, otherwise the cashier collection. The cash `paymentStatus` and the
 * online QRIS state are separate lifecycles, so a QRIS-paid order must not read
 * as "belum dibayar" off the cash row (ADR-043/ADR-047).
 */
export function guestPayment(order: GuestOrder): {
  method: PaymentMethod;
  status: PaymentStatus;
} {
  if (order.payment?.method === "QRIS") {
    return { method: "QRIS", status: order.payment.status };
  }
  return {
    method: order.payment?.method ?? "CASH",
    status: order.paymentStatus,
  };
}

/** The state that holds a sub-order's confirmation while the customer pays online. */
type MerchantPaymentState = Pick<
  MerchantSubOrder,
  "status" | "onlinePaymentStatus"
>;

/**
 * Whether a merchant sub-order is still waiting for the customer's online QRIS
 * payment. Only a `PENDING_CONFIRMATION` sub-order can be in this state, because
 * the API refuses to confirm one while its QRIS collection is live (ADR-047).
 */
export function awaitingQrisPayment(order: MerchantPaymentState): boolean {
  return (
    order.status === "PENDING_CONFIRMATION" &&
    order.onlinePaymentStatus === "PENDING"
  );
}

/**
 * The status label a merchant reads for a sub-order. While the customer is still
 * paying their QRIS the order is not awaiting confirmation but a payment, so it
 * must not read as "Menunggu konfirmasi" (ADR-047).
 */
export function merchantSubOrderStatusLabel(
  order: MerchantPaymentState,
): string {
  return awaitingQrisPayment(order)
    ? "Menunggu pembayaran QRIS"
    : SUB_ORDER_STATUS_LABELS[order.status];
}

// --- Merchant staff & business settings (Phase 7) ---------------------------

/** One member of the caller's tenant (API.md §4). */
export type MerchantMember = {
  userId: string;
  name: string;
  email: string;
  role: MembershipRole;
  status: MembershipStatus;
  userStatus: AccountStatus;
  createdAt: string;
};

export type MerchantMemberInput = {
  name: string;
  email: string;
  /** Required only when the email does not belong to an existing user. */
  password?: string;
  role: MembershipRole;
};

/** One day's operating hours; ISO `dayOfWeek` 1 = Mon … 7 = Sun. */
export type OperatingHour = {
  dayOfWeek: number;
  isClosed: boolean;
  /** "HH:MM" in the tenant timezone; present only when the day is open. */
  openTime?: string;
  closeTime?: string;
};

/**
 * The merchant's business profile and weekly operating hours (API.md §4). Always
 * scoped to the caller's tenant; `timezone` drives how the hours are read.
 */
export type MerchantSettings = {
  tenantId: string;
  name: string;
  slug: string;
  status: TenantStatus;
  contactEmail?: string;
  contactPhone?: string;
  timezone: string;
  latitude?: number;
  longitude?: number;
  operatingHours: OperatingHour[];
  /** Storage key of the tenant logo, when one is set. */
  logoKey?: string;
  /** Public read URL of the tenant logo, when one is set. */
  logoUrl?: string;
};

export type MerchantSettingsInput = {
  name: string;
  contactEmail: string;
  contactPhone: string;
  timezone: string;
  /** Both coordinates are sent together, or both null to clear the pin. */
  latitude: number | null;
  longitude: number | null;
  operatingHours: OperatingHour[];
  /** Storage key of the tenant logo; an empty string clears it. */
  logoKey?: string;
};

export const DAY_OF_WEEK_LABELS: Record<number, string> = {
  1: "Senin",
  2: "Selasa",
  3: "Rabu",
  4: "Kamis",
  5: "Jumat",
  6: "Sabtu",
  7: "Minggu",
};

/** Common Indonesian zones offered for operating hours. */
export const TENANT_TIMEZONES: { value: string; label: string }[] = [
  { value: "Asia/Jakarta", label: "WIB — Asia/Jakarta (GMT+7)" },
  { value: "Asia/Makassar", label: "WITA — Asia/Makassar (GMT+8)" },
  { value: "Asia/Jayapura", label: "WIT — Asia/Jayapura (GMT+9)" },
];

export const DEFAULT_TIMEZONE = "Asia/Jakarta";

// --- Merchant sales reporting (Phase 5G, API.md §4) -------------------------

/**
 * Customer-transaction totals, computed over parent orders that are wholly
 * within the caller's authorized outlets (API.md §4). A parent spanning another
 * tenant or an unauthorized outlet is excluded, so its total is never exposed.
 */
export type SalesReportTotals = {
  /** Distinct parent orders — the customer-transaction count. */
  orderCount: number;
  /** The caller's sub-orders, the unit the restaurant breakdown counts. */
  subOrderCount: number;
  /** Sum of those parent orders' totals (the parent order is the GOV source). */
  grossOrderValue: number;
  /** Parent-level cash collection with status PAID. */
  paidAmount: number;
  /** Parent-level cash collection with status UNPAID. */
  unpaidAmount: number;
};

/** Restaurant fulfillment breakdown, counted on sub-orders (ADR-026/ADR-040). */
export type SalesReportStatusCount = {
  status: SubOrderStatus;
  count: number;
};

/**
 * One authorized outlet's share: its own sub-order sales
 * (`sub_orders.subtotal_amount`), never the parent order total. Paid/unpaid are
 * omitted because no accurate per-restaurant allocation exists (ADR-027).
 */
export type SalesReportOutlet = {
  outletId: string;
  outletName: string;
  /** Distinct parent orders that touched this outlet. */
  orderCount: number;
  subOrderCount: number;
  salesAmount: number;
};

/** The merchant sales overview payload; empty periods return zeros, not null. */
export type SalesReport = {
  from?: string;
  to?: string;
  currency: string;
  totals: SalesReportTotals;
  statusBreakdown: SalesReportStatusCount[];
  outlets: SalesReportOutlet[];
};

export type SalesReportFilter = {
  /** Inclusive lower bound (RFC 3339 instant); omit for unbounded. */
  from?: string;
  /** Exclusive upper bound (RFC 3339 instant); omit for unbounded. */
  to?: string;
  /** Narrows to one authorized outlet. */
  outletId?: string;
};

// --- Merchant overview (Phase 9, API.md §4) ---------------------------------

/**
 * How each counter method reads on the overview. Separate from
 * `PAYMENT_METHOD_LABELS` because the till records three methods while the
 * guest-facing cash row only ever knows two.
 */
export const REPORT_PAYMENT_METHOD_LABELS: Record<
  CounterPaymentMethod,
  string
> = {
  QRIS: "QRIS Dinamis",
  CASH: "Tunai / Kasir",
  EDC: "Kartu / EDC",
};

/** One local calendar day, `YYYY-MM-DD` in the outlet's timezone. */
export type ReportsOverviewDay = {
  date: string;
  orderCount: number;
  grossOrderValue: number;
};

/**
 * One local day-and-hour bucket that saw orders: the screen sums these per hour
 * for its session panel, and reads one date's buckets to name that day's rush.
 */
export type ReportsOverviewHour = {
  /** `YYYY-MM-DD` in the outlet's timezone. */
  date: string;
  /** 0–23 in the outlet's timezone. */
  hour: number;
  orderCount: number;
  /** Summed total of the orders created in the bucket. */
  grossOrderValue: number;
};

/** Money collected through one method; amounts add up to `totals.paidAmount`. */
export type ReportsOverviewPaymentMethod = {
  method: CounterPaymentMethod;
  count: number;
  amount: number;
};

/** One best-selling line, ranked by portions sold. */
export type ReportsOverviewTopItem = {
  name: string;
  quantity: number;
  amount: number;
};

export type ReportsOverviewTotals = SalesReportTotals & {
  /** Gross order value ÷ order count, truncated to whole rupiah. */
  averageOrderValue: number;
};

/**
 * The merchant overview payload: the sales report's totals plus the daily
 * series the chart plots, the hourly distribution, the collected money by
 * method and the best sellers. An empty period returns zeros and empty arrays.
 */
export type ReportsOverview = {
  from?: string;
  to?: string;
  /** The outlet timezone the days and hours are bucketed in. */
  timezone: string;
  currency: string;
  totals: ReportsOverviewTotals;
  /** Oldest first, so the chart renders it as-is. */
  daily: ReportsOverviewDay[];
  /** Ascending by hour. */
  hourly: ReportsOverviewHour[];
  paymentMethods: ReportsOverviewPaymentMethod[];
  topItems: ReportsOverviewTopItem[];
  statusBreakdown: SalesReportStatusCount[];
};
