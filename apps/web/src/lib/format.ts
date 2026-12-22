/** Display helpers. Timestamps travel as UTC ISO strings (PRD.md business rule 11). */

const ID_DATE = new Intl.DateTimeFormat("id-ID", { dateStyle: "medium" });

export function formatDate(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : ID_DATE.format(date);
}

export function formatDateTime(value: string, timeZone?: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "—";

  try {
    return new Intl.DateTimeFormat("id-ID", {
      dateStyle: "medium",
      timeStyle: "short",
      timeZone,
    }).format(date);
  } catch {
    return ID_DATE.format(date);
  }
}
