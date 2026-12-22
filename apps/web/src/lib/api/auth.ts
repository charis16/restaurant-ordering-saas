import { apiRequest } from "./client";
import type { Profile, Session } from "./types";

/** Dashboard authentication endpoints (API.md §3). Customers never call these. */

export function loginWithPassword(
  email: string,
  password: string,
): Promise<Session> {
  return apiRequest<Session>("/auth/login", {
    method: "POST",
    body: { email, password },
    retryOnUnauthorized: false,
  });
}

/** Rotates the refresh token and returns a fresh access token + profile. */
export function requestSession(): Promise<Session> {
  return apiRequest<Session>("/auth/refresh", {
    method: "POST",
    retryOnUnauthorized: false,
  });
}

/** Revokes the presented refresh token. Idempotent; responds 204. */
export function revokeSession(): Promise<void> {
  return apiRequest<void>("/auth/logout", {
    method: "POST",
    retryOnUnauthorized: false,
  });
}

export function fetchProfile(): Promise<Profile> {
  return apiRequest<Profile>("/auth/me");
}
