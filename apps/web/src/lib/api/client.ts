/**
 * Envelope-aware API client for the Go API (API.md §2).
 *
 * - Access token is held in memory by the session provider and attached as a
 *   Bearer header. It is never persisted to localStorage (SECURITY.md §2).
 * - The refresh token lives only in an HttpOnly cookie scoped to
 *   `/api/v1/auth`, so it is invisible to this code. `credentials: "include"`
 *   lets the browser send it on auth calls.
 * - `X-Tenant-Id` is a *selector* among the user's memberships, never proof of
 *   access. The API re-validates membership on every merchant request.
 */

const RAW_BASE_URL =
  process.env.NEXT_PUBLIC_API_BASE_URL ?? "http://localhost/api/v1";

export const API_BASE_URL = RAW_BASE_URL.replace(/\/+$/, "");

export type ApiErrorCode =
  | "VALIDATION_ERROR"
  | "UNAUTHORIZED"
  | "FORBIDDEN"
  | "NOT_FOUND"
  | "CONFLICT"
  | "DESTINATION_TABLE_OCCUPIED"
  | "TENANT_CONTEXT_INVALID"
  | "RATE_LIMITED"
  | "SERVICE_UNAVAILABLE"
  | "INTERNAL_ERROR"
  | "NETWORK_ERROR";

/** Field-level validation problem (apperr.Detail in apps/api). */
export type ApiErrorDetail = { field?: string; issue: string };

export class ApiError extends Error {
  readonly code: ApiErrorCode;
  readonly status: number;
  readonly details: ApiErrorDetail[];

  constructor(
    code: ApiErrorCode,
    message: string,
    status: number,
    details: ApiErrorDetail[] = [],
  ) {
    super(message);
    this.name = "ApiError";
    this.code = code;
    this.status = status;
    this.details = details;
  }
}

type SuccessEnvelope<T> = { data: T; meta?: Record<string, unknown> };
type ErrorEnvelope = {
  error?: { code?: string; message?: string; details?: ApiErrorDetail[] };
};

const KNOWN_ERROR_CODES: readonly ApiErrorCode[] = [
  "VALIDATION_ERROR",
  "UNAUTHORIZED",
  "FORBIDDEN",
  "NOT_FOUND",
  "CONFLICT",
  "DESTINATION_TABLE_OCCUPIED",
  "TENANT_CONTEXT_INVALID",
  "RATE_LIMITED",
  "SERVICE_UNAVAILABLE",
  "INTERNAL_ERROR",
];

function toErrorCode(value: string | undefined): ApiErrorCode {
  return KNOWN_ERROR_CODES.includes(value as ApiErrorCode)
    ? (value as ApiErrorCode)
    : "INTERNAL_ERROR";
}

/** Implemented by the session provider so the client stays free of React. */
export type ApiAuthBridge = {
  getAccessToken: () => string | null;
  getTenantId: () => string | null;
  refresh: () => Promise<boolean>;
};

let bridge: ApiAuthBridge | null = null;

export function setApiAuthBridge(next: ApiAuthBridge | null): void {
  bridge = next;
}

type RequestOptions = {
  method?: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
  body?: unknown;
  /** Overrides the tenant selected by the session provider. */
  tenantId?: string | null;
  signal?: AbortSignal;
  /**
   * Extra request headers. Guest cart calls use this to send the device's
   * opaque `X-Participant-Token`; the merchant surface never needs it.
   */
  headers?: Record<string, string>;
  /** Internal: `false` on auth endpoints so a 401 cannot trigger a refresh loop. */
  retryOnUnauthorized?: boolean;
};

async function readJSON(response: Response): Promise<unknown> {
  const text = await response.text();
  if (!text) return undefined;
  try {
    return JSON.parse(text) as unknown;
  } catch {
    return undefined;
  }
}

async function send<T>(
  path: string,
  options: RequestOptions,
  canRetry: boolean,
): Promise<T> {
  const headers = new Headers({ Accept: "application/json" });

  const accessToken = bridge?.getAccessToken() ?? null;
  if (accessToken) headers.set("Authorization", `Bearer ${accessToken}`);

  const tenantId = options.tenantId ?? bridge?.getTenantId() ?? null;
  if (tenantId) headers.set("X-Tenant-Id", tenantId);

  for (const [name, value] of Object.entries(options.headers ?? {})) {
    headers.set(name, value);
  }

  let body: BodyInit | undefined;
  if (options.body instanceof FormData) {
    // The browser must set the multipart boundary itself, so Content-Type stays
    // unset for file uploads.
    body = options.body;
  } else if (options.body !== undefined) {
    headers.set("Content-Type", "application/json");
    body = JSON.stringify(options.body);
  }

  let response: Response;
  try {
    response = await fetch(`${API_BASE_URL}${path}`, {
      method: options.method ?? "GET",
      headers,
      body,
      credentials: "include",
      cache: "no-store",
      signal: options.signal,
    });
  } catch {
    throw new ApiError(
      "NETWORK_ERROR",
      "Tidak dapat menghubungi server. Periksa koneksi Anda.",
      0,
    );
  }

  // False 401s happen when the short-lived access token expires mid-session.
  // Rotate the refresh token once, then replay the request.
  if (response.status === 401 && canRetry && bridge) {
    const refreshed = await bridge.refresh();
    if (refreshed) return send<T>(path, options, false);
  }

  if (response.status === 204) return undefined as T;

  const payload = await readJSON(response);

  if (!response.ok) {
    const error = (payload as ErrorEnvelope | undefined)?.error;
    throw new ApiError(
      toErrorCode(error?.code),
      error?.message ?? "Terjadi kesalahan pada server.",
      response.status,
      error?.details ?? [],
    );
  }

  const envelope = payload as SuccessEnvelope<T> | undefined;
  if (!envelope || envelope.data === undefined) {
    throw new ApiError(
      "INTERNAL_ERROR",
      "Respons server tidak dapat dibaca.",
      response.status,
    );
  }

  return envelope.data;
}

export function apiRequest<T>(
  path: string,
  options: RequestOptions = {},
): Promise<T> {
  return send<T>(path, options, options.retryOnUnauthorized ?? true);
}
