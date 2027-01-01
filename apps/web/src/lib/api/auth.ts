import { apiRequest } from "./client";
import type { PresignedUpload, Profile, Session } from "./types";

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

// --- Account settings (Pengaturan Akun) --------------------------------------

/**
 * Rotates the caller's password. The current password is verified server-side
 * and every *other* session is revoked, so the tab that made the change stays
 * signed in. Responds 204.
 */
export function changePassword(input: {
  currentPassword: string;
  newPassword: string;
}): Promise<void> {
  return apiRequest<void>("/auth/password", { method: "PUT", body: input });
}

/**
 * Requests a presigned URL for the caller's profile photo. The object key is
 * generated server-side inside the user's own namespace (`users/<id>/avatar/`)
 * rather than a tenant's. Responds 503 when object storage is not configured.
 */
export function presignAvatarImage(input: {
  contentType: string;
  sizeBytes: number;
  fileName?: string;
}): Promise<PresignedUpload> {
  return apiRequest<PresignedUpload>("/auth/avatar/presign", {
    method: "POST",
    body: input,
  });
}

/** Persists an uploaded avatar key and answers with the updated profile. */
export function updateAvatar(objectKey: string): Promise<Profile> {
  return apiRequest<Profile>("/auth/avatar", {
    method: "PUT",
    body: { objectKey },
  });
}

/** Removes the profile photo and answers with the updated profile. */
export function deleteAvatar(): Promise<Profile> {
  return apiRequest<Profile>("/auth/avatar", { method: "DELETE" });
}
