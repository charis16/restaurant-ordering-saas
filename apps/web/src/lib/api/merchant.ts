import { apiRequest } from "./client";
import type { Outlet, Tenant } from "./types";

/**
 * Merchant endpoints (API.md §4). Every call runs inside the tenant scope the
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
