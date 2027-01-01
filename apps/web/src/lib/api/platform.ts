import { apiRequest } from "./client";
import type {
  AccountStatus,
  AuditEntry,
  MembershipRole,
  MerchantAccount,
  MerchantAccountDetail,
  PlatformOverview,
  PlatformSettings,
  PlatformSettingsInput,
  PresignedUpload,
  Tenant,
  TenantDetail,
  TenantSummary,
} from "./types";

/**
 * Platform administration endpoints (API.md §4). Every call here is
 * platform-scope: the API gates the whole `/platform` group behind
 * `auth.RequirePlatformAdmin`, and a platform flag never grants tenant-scoped
 * access (SECURITY.md §3).
 */

/** Matches httpx.DefaultPageLimit; list endpoints read `page` and `limit`. */
export const PLATFORM_PAGE_SIZE = 20;

type ListQuery = { page?: number; search?: string; limit?: number };

function listQuery({ page, search, limit }: ListQuery): string {
  const params = new URLSearchParams();
  // The API caps `limit` at 100 (httpx.MaxPageLimit), so a caller asking for a
  // whole dropdown can stay within one page.
  params.set("limit", String(limit ?? PLATFORM_PAGE_SIZE));
  if (page && page > 1) params.set("page", String(page));
  const trimmed = search?.trim();
  if (trimmed) params.set("search", trimmed);
  return `?${params.toString()}`;
}

export function fetchPlatformOverview(): Promise<PlatformOverview> {
  return apiRequest<PlatformOverview>("/platform/overview");
}

// --- Platform branding ------------------------------------------------------

/** The platform app name and logo edited on the Platform Admin settings. */
export function fetchPlatformSettings(): Promise<PlatformSettings> {
  return apiRequest<PlatformSettings>("/platform/settings");
}

/** Replaces the platform branding; an empty `logoKey` clears the logo. */
export function updatePlatformSettings(
  input: PlatformSettingsInput,
): Promise<PlatformSettings> {
  return apiRequest<PlatformSettings>("/platform/settings", {
    method: "PUT",
    body: input,
  });
}

/**
 * Requests a presigned URL for the platform logo. The object key is generated
 * server-side under the platform namespace; secrets never reach the browser.
 */
export function presignPlatformLogo(input: {
  contentType: string;
  sizeBytes: number;
  fileName?: string;
}): Promise<PresignedUpload> {
  return apiRequest<PresignedUpload>("/platform/uploads/logo/presign", {
    method: "POST",
    body: input,
  });
}

// --- Tenant management ------------------------------------------------------

/** Tenants with outlet/member counts; `search` matches name or slug. */
export function fetchTenants(
  options: ListQuery = {},
): Promise<TenantSummary[]> {
  return apiRequest<TenantSummary[]>(`/platform/tenants${listQuery(options)}`);
}

export type CreateTenantInput = {
  name: string;
  slug: string;
  ownerName: string;
  ownerEmail: string;
  ownerPassword: string;
};

/** Creates the tenant, its first Merchant Admin, and the membership atomically. */
export function createTenant(input: CreateTenantInput): Promise<Tenant> {
  return apiRequest<Tenant>("/platform/tenants", {
    method: "POST",
    body: input,
  });
}

export function fetchTenant(tenantId: string): Promise<TenantDetail> {
  return apiRequest<TenantDetail>(
    `/platform/tenants/${encodeURIComponent(tenantId)}`,
  );
}

/** Edits the business name and/or status; slug and ownership are immutable. */
export function updateTenant(
  tenantId: string,
  input: { name?: string; status?: AccountStatus },
): Promise<Tenant> {
  return apiRequest<Tenant>(
    `/platform/tenants/${encodeURIComponent(tenantId)}`,
    {
      method: "PATCH",
      body: input,
    },
  );
}

export function fetchTenantAuditLogs(
  tenantId: string,
  options: ListQuery = {},
): Promise<AuditEntry[]> {
  return apiRequest<AuditEntry[]>(
    `/platform/tenants/${encodeURIComponent(tenantId)}/audit-logs${listQuery(options)}`,
  );
}

// --- Audit logs -------------------------------------------------------------

/** The platform-wide audit log, newest first. */
export function fetchAuditLogs(options: ListQuery = {}): Promise<AuditEntry[]> {
  return apiRequest<AuditEntry[]>(`/platform/audit-logs${listQuery(options)}`);
}

// --- Merchant accounts ------------------------------------------------------

/** Merchant accounts across tenants; one row per tenant membership. */
export function fetchMerchantAccounts(
  options: ListQuery = {},
): Promise<MerchantAccount[]> {
  return apiRequest<MerchantAccount[]>(
    `/platform/merchant-accounts${listQuery(options)}`,
  );
}

export type CreateMerchantAccountInput = {
  tenantId: string;
  name: string;
  email: string;
  /** Required when the email is new; ignored for an existing user. */
  password?: string;
  role: MembershipRole;
};

export function createMerchantAccount(
  input: CreateMerchantAccountInput,
): Promise<MerchantAccount> {
  return apiRequest<MerchantAccount>("/platform/merchant-accounts", {
    method: "POST",
    body: input,
  });
}

export function fetchMerchantAccount(
  userId: string,
): Promise<MerchantAccountDetail> {
  return apiRequest<MerchantAccountDetail>(
    `/platform/merchant-accounts/${encodeURIComponent(userId)}`,
  );
}

/** Activates or deactivates an account; deactivation blocks login. */
export function updateMerchantAccountStatus(
  userId: string,
  status: AccountStatus,
): Promise<MerchantAccountDetail> {
  return apiRequest<MerchantAccountDetail>(
    `/platform/merchant-accounts/${encodeURIComponent(userId)}`,
    { method: "PATCH", body: { status } },
  );
}

/** Sets a new password and revokes the account's existing sessions. */
export function resetMerchantPassword(
  userId: string,
  password: string,
): Promise<void> {
  return apiRequest<void>(
    `/platform/merchant-accounts/${encodeURIComponent(userId)}/password`,
    { method: "POST", body: { password } },
  );
}
