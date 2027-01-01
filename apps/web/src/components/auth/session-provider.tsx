"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import {
  loginWithPassword,
  requestSession,
  revokeSession,
} from "@/lib/api/auth";
import { setApiAuthBridge } from "@/lib/api/client";
import type { Membership, Permission, Profile, Session } from "@/lib/api/types";

/**
 * Merchant dashboard session.
 *
 * The refresh token is an HttpOnly cookie scoped to `/api/v1/auth`, so the
 * Next.js server never sees it and no token is ever persisted in
 * localStorage (SECURITY.md §2). On mount we exchange the cookie for an access
 * token, which then lives only in memory.
 */

const ACTIVE_TENANT_KEY = "rr.activeTenantId";

type SessionState =
  | { status: "loading" }
  | { status: "anonymous" }
  | { status: "authenticated"; user: Profile; activeTenantId: string | null };

type SessionContextValue = {
  status: SessionState["status"];
  user: Profile | null;
  /** Membership for the selected tenant; null for a platform admin without one. */
  membership: Membership | null;
  activeTenantId: string | null;
  /** Active tenants the user may switch between. */
  memberships: Membership[];
  setActiveTenantId: (tenantId: string) => void;
  /**
   * Replaces the cached profile after the user edits their own account (photo
   * change). The active tenant is left alone — memberships did not change.
   */
  setUser: (user: Profile) => void;
  can: (permission: Permission) => boolean;
  /** Authenticates and returns the resolved profile so the caller can route. */
  login: (email: string, password: string) => Promise<Profile>;
  logout: () => Promise<void>;
};

const SessionContext = createContext<SessionContextValue | null>(null);

export function SessionProvider({ children }: { children: React.ReactNode }) {
  const [state, setState] = useState<SessionState>({ status: "loading" });

  // Request credentials live in refs so the API bridge stays stable and does
  // not re-render the tree on every access token rotation.
  const accessTokenRef = useRef<string | null>(null);
  const activeTenantRef = useRef<string | null>(null);
  const refreshInFlightRef = useRef<Promise<boolean> | null>(null);

  const applySession = useCallback((session: Session) => {
    accessTokenRef.current = session.accessToken;

    const active = session.user.memberships.filter(
      (membership) => membership.status === "ACTIVE",
    );
    const preferred = activeTenantRef.current ?? readStoredTenantId();
    const selected =
      (preferred
        ? active.find((membership) => membership.tenantId === preferred)
            ?.tenantId
        : undefined) ??
      active[0]?.tenantId ??
      null;

    activeTenantRef.current = selected;
    writeStoredTenantId(selected);

    setState({
      status: "authenticated",
      user: session.user,
      activeTenantId: selected,
    });
  }, []);

  /** Single-flight: concurrent 401s share one rotation. */
  const refreshSession = useCallback((): Promise<boolean> => {
    if (refreshInFlightRef.current) return refreshInFlightRef.current;

    const task = (async () => {
      try {
        const session = await requestSession();
        applySession(session);
        return true;
      } catch {
        // Missing, expired, or revoked refresh cookie -> visitor is anonymous.
        accessTokenRef.current = null;
        activeTenantRef.current = null;
        setState({ status: "anonymous" });
        return false;
      } finally {
        refreshInFlightRef.current = null;
      }
    })();

    refreshInFlightRef.current = task;
    return task;
  }, [applySession]);

  useEffect(() => {
    setApiAuthBridge({
      getAccessToken: () => accessTokenRef.current,
      getTenantId: () => activeTenantRef.current,
      refresh: refreshSession,
    });
    return () => setApiAuthBridge(null);
  }, [refreshSession]);

  // Bootstrap: no valid refresh cookie means the visitor is simply anonymous.
  useEffect(() => {
    void refreshSession();
  }, [refreshSession]);

  const setActiveTenantId = useCallback((tenantId: string) => {
    activeTenantRef.current = tenantId;
    writeStoredTenantId(tenantId);
    setState((previous) =>
      previous.status === "authenticated"
        ? { ...previous, activeTenantId: tenantId }
        : previous,
    );
  }, []);

  const setUser = useCallback((user: Profile) => {
    setState((previous) =>
      previous.status === "authenticated" ? { ...previous, user } : previous,
    );
  }, []);

  const login = useCallback(
    async (email: string, password: string) => {
      const session = await loginWithPassword(email, password);
      applySession(session);
      return session.user;
    },
    [applySession],
  );

  const logout = useCallback(async () => {
    try {
      await revokeSession();
    } catch {
      // Revocation is best-effort; local state is cleared regardless.
    }
    accessTokenRef.current = null;
    activeTenantRef.current = null;
    writeStoredTenantId(null);
    setState({ status: "anonymous" });
  }, []);

  const value = useMemo<SessionContextValue>(() => {
    const user = state.status === "authenticated" ? state.user : null;
    const activeTenantId =
      state.status === "authenticated" ? state.activeTenantId : null;
    const memberships = (user?.memberships ?? []).filter(
      (membership) => membership.status === "ACTIVE",
    );
    const membership =
      memberships.find((item) => item.tenantId === activeTenantId) ?? null;

    return {
      status: state.status,
      user,
      membership,
      activeTenantId,
      memberships,
      setActiveTenantId,
      setUser,
      can: (permission) =>
        membership?.permissions.includes(permission) ?? false,
      login,
      logout,
    };
  }, [state, setActiveTenantId, setUser, login, logout]);

  return <SessionContext value={value}>{children}</SessionContext>;
}

export function useSession(): SessionContextValue {
  const value = useContext(SessionContext);
  if (!value) {
    throw new Error("useSession must be used inside <SessionProvider>");
  }
  return value;
}

/** Tenant choice is a UI preference, not a credential, so localStorage is fine. */
function readStoredTenantId(): string | null {
  try {
    return window.localStorage.getItem(ACTIVE_TENANT_KEY);
  } catch {
    return null;
  }
}

function writeStoredTenantId(tenantId: string | null): void {
  try {
    if (tenantId) window.localStorage.setItem(ACTIVE_TENANT_KEY, tenantId);
    else window.localStorage.removeItem(ACTIVE_TENANT_KEY);
  } catch {
    // Storage can be unavailable (private mode, blocked cookies).
  }
}
