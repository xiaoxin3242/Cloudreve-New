// Shared helpers for the short link dialogs. They mirror the server rules so the
// hint, the client-side check and the remark limit cannot drift apart.

/**
 * Builds the keyword pattern: letters and digits plus the punctuation the admin
 * enabled, with a letter or digit at both ends. `-` must be escaped: inside a
 * character class an unescaped dash creates a range (e.g. `9-_` also matches
 * `:` and `@`), which would accept characters the server rejects.
 */
export function buildSlugRegex(symbols: string): RegExp {
  const escaped = symbols.replace(/[.*+?^${}()|[\]\\-]/g, "\\$&");
  // The server rejects two dots in a row: such a slug looks like a separate
  // path segment and is easy to mistype in a chat. Keeping the rule here means
  // the field turns red before the request instead of after it.
  const noDoubleDot = "(?!.*\\.\\.)";
  if (!escaped) {
    return new RegExp(`^${noDoubleDot}[A-Za-z0-9]{4,32}$`);
  }
  return new RegExp(`^${noDoubleDot}[A-Za-z0-9][A-Za-z0-9${escaped}]{2,30}[A-Za-z0-9]$`);
}

/** Renders the allowed symbols with spaces so they are readable in a hint. */
export function formatSymbols(symbols: string): string {
  return symbols.split("").join(" ");
}

/**
 * Clamps a remark to `max` characters. Slice on the array of code points, not on
 * UTF-16 units, so an emoji counts as one character like it does on the server.
 */
export function clampRemark(text: string, max: number): string {
  return Array.from(text).slice(0, max).join("");
}

export interface ShortLinkLimitsView {
  expires_at?: string | null;
  max_visits?: number;
  hits: number;
}

/** True when the link's expiry stamp has passed; the redirect answers 410. */
export function isShortLinkExpired(link: ShortLinkLimitsView): boolean {
  return !!link.expires_at && new Date(link.expires_at).getTime() <= Date.now();
}

/**
 * True when the visit cap is set and reached. The server folds the hit counter
 * in every ten seconds, so this mirrors the redirect guard closely enough for
 * display purposes.
 */
export function isShortLinkLimited(link: ShortLinkLimitsView): boolean {
  return (link.max_visits ?? 0) > 0 && link.hits >= link.max_visits!;
}

/** RFC3339 stamp to a datetime-local input value (local wall clock). */
export function toLocalInputValue(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
