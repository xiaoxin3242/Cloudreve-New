// Shared helpers for the short link dialogs. They mirror the server rules so the
// hint, the client-side check and the remark limit cannot drift apart.

/**
 * Builds the keyword pattern: letters and digits plus the punctuation the admin
 * enabled, with a letter or digit at both ends. `-` must be escaped: inside a
 * character class an unescaped dash creates a range (e.g. `9-_` also matches
 * `:` and `@`), which would accept characters the server rejects.
 *
 * minLen/maxLen follow the domain the slug belongs to: a dedicated domain may
 * allow slugs as short as 1 character, so the bounds are parameters.
 */
export function buildSlugRegex(symbols: string, minLen = 4, maxLen = 32): RegExp {
  const escaped = symbols.replace(/[.*+?^${}()|[\]\\-]/g, "\\$&");
  // The server rejects two dots in a row: such a slug looks like a separate
  // path segment and is easy to mistype in a chat. Keeping the rule here means
  // the field turns red before the request instead of after it.
  const noDoubleDot = "(?!.*\\.\\.)";
  const symClass = escaped ? `[${escaped}]` : "";
  // Edge punctuation is excluded with look-aheads only (no look-behind, which
  // older Safari versions do not support).
  const noLeading = symClass ? `(?!${symClass})` : "";
  const noTrailing = symClass ? `(?!.*${symClass}$)` : "";
  const lo = Math.max(1, Math.min(minLen, maxLen, 32));
  const hi = Math.max(lo, Math.min(maxLen, 32));
  return new RegExp(`^${noDoubleDot}${noLeading}${noTrailing}[A-Za-z0-9${escaped}]{${lo},${hi}}$`);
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

/** One entry of the user-facing domain picker (default domain + managed ones). */
export interface ShortLinkPickerOption {
  id: number;
  url: string;
  note?: string;
  weight: number;
  min_length: number;
  max_length: number;
  random_length: number;
}

/**
 * Builds the domain picker options: the default domain (id 0) takes part in
 * the ordering through its own weight, the managed domains follow theirs.
 * Higher weight first; ties keep the default domain ahead.
 */
export function buildDomainPickerOptions(policy: {
  base_domain: string;
  domains?: {
    id: number;
    url: string;
    note?: string;
    weight?: number;
    min_length?: number;
    max_length?: number;
    random_length?: number;
  }[];
  default_domain?: { min_length: number; max_length: number; random_length: number; weight: number };
}): ShortLinkPickerOption[] {
  const dd = policy.default_domain;
  const options: ShortLinkPickerOption[] = [
    {
      id: 0,
      url: policy.base_domain,
      weight: dd?.weight ?? 0,
      min_length: dd && dd.min_length > 0 ? dd.min_length : 4,
      max_length: dd && dd.max_length > 0 ? dd.max_length : 32,
      random_length: dd?.random_length ?? 0,
    },
  ];
  for (const d of policy.domains ?? []) {
    options.push({
      id: d.id,
      url: d.url,
      note: d.note,
      weight: d.weight ?? 0,
      min_length: d.min_length && d.min_length > 0 ? d.min_length : 4,
      max_length: d.max_length && d.max_length > 0 ? d.max_length : 32,
      random_length: d.random_length ?? 0,
    });
  }
  return options.sort((a, b) => b.weight - a.weight || (a.id === 0 ? -1 : b.id === 0 ? 1 : a.id - b.id));
}
