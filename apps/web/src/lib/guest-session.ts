/**
 * The per-device participant token is the guest's identity within a table's
 * shared dining session (ADR-030). It is an opaque secret that only this browser
 * holds, so it lives in localStorage keyed by the table: reopening the same
 * table's QR on this device rejoins the same participant (and therefore the same
 * cart), while a different table or another device gets its own. It is never the
 * access token.
 */

function participantKey(tableId: string): string {
  return `rr.dining.${tableId}`;
}

export function readParticipantToken(tableId: string): string | null {
  try {
    return window.localStorage.getItem(participantKey(tableId));
  } catch {
    return null;
  }
}

export function writeParticipantToken(tableId: string, token: string): void {
  try {
    window.localStorage.setItem(participantKey(tableId), token);
  } catch {
    // Storage can be unavailable (private mode, blocked cookies).
  }
}

export function clearParticipantToken(tableId: string): void {
  try {
    window.localStorage.removeItem(participantKey(tableId));
  } catch {
    // See writeParticipantToken.
  }
}
