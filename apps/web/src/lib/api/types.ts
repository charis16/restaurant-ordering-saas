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
  | "member:manage";

/** One tenant the signed-in user belongs to. */
export type Membership = {
  tenantId: string;
  tenantName: string;
  tenantSlug: string;
  tenantStatus: TenantStatus;
  role: MembershipRole;
  status: MembershipStatus;
  permissions: Permission[];
};

export type Profile = {
  id: string;
  name: string;
  email: string;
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
};

export const TENANT_STATUS_LABELS: Record<TenantStatus, string> = {
  ACTIVE: "Aktif",
  SUSPENDED: "Ditangguhkan",
};

export const OUTLET_STATUS_LABELS: Record<OutletStatus, string> = {
  ACTIVE: "Aktif",
  INACTIVE: "Nonaktif",
};
