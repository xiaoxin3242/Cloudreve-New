import { store } from "../redux/store";
import { promotionReportVisit } from "../api/promotion";

/**
 * Promotion referral attribution, shared by the invite link (?ref=CODE) and
 * the signup form:
 *  - capturePromoRef: when the page is opened with ?ref=CODE, persists the
 *    attribution immediately (cookie + localStorage) and reports one visit.
 *    Called once per page load from App; repeated pings are deduplicated by
 *    sessionStorage and server-side UV hashing.
 *  - readPromoRef / writePromoRef: the persisted attribution shared with the
 *    signup form. Cookie is the primary store; localStorage is a resilient
 *    fallback so that revisits WITHOUT ?ref= still carry the code even when
 *    the cookie was dropped (privacy mode, cleanup, ITP, ...).
 */

const REF_COOKIE = "promotion_ref";
const REF_STORAGE = "promotion_ref";
const SESSION_REPORTED = "promotion_visit_reported";

const attributionDays = (): number => {
  // Admins can configure the attribution window; fall back to 30 days.
  const configured = Number(
    (store.getState() as any)?.siteConfig?.basic?.config?.promotion_cookie_days,
  );
  return Number.isFinite(configured) && configured > 0 ? configured : 30;
};

export const writePromoRef = (code: string) => {
  const days = attributionDays();
  const expires = new Date(Date.now() + days * 24 * 3600 * 1000);
  document.cookie = `${REF_COOKIE}=${encodeURIComponent(code)}; expires=${expires.toUTCString()}; path=/; SameSite=Lax`;

  // localStorage mirror: survives cookie loss, same expiry window (checked
  // against the stored timestamp on read, not by the storage itself).
  try {
    localStorage.setItem(
      REF_STORAGE,
      JSON.stringify({ c: code, ts: Date.now(), days }),
    );
  } catch {
    // Storage unavailable: the cookie above still covers the common case.
  }
};

export const readPromoRef = (): string => {
  const match = document.cookie.match(new RegExp(`(?:^|;\\s*)${REF_COOKIE}=([^;]*)`));
  if (match) {
    return decodeURIComponent(match[1]);
  }

  // Cookie missing (expired / blocked / cleared): fall back to the localStorage
  // mirror written on the original ?ref= visit, honoring its expiry window.
  try {
    const raw = localStorage.getItem(REF_STORAGE);
    if (!raw) return "";
    const saved = JSON.parse(raw) as { c?: string; ts?: number; days?: number };
    if (!saved?.c || !saved.ts) return "";
    const days = Number.isFinite(saved.days) && (saved.days as number) > 0 ? (saved.days as number) : 30;
    if (Date.now() - saved.ts > days * 24 * 3600 * 1000) {
      localStorage.removeItem(REF_STORAGE);
      return "";
    }
    return saved.c;
  } catch {
    return "";
  }
};

export const capturePromoRef = () => {
  const params = new URLSearchParams(window.location.search);
  const code = (params.get("ref") ?? "").trim().toUpperCase();
  if (!code || !/^[A-Z0-9]{4,16}$/.test(code)) {
    return;
  }

  writePromoRef(code);

  // One visit report per browser session per code; the server additionally
  // deduplicates UV by IP+UA hash within 24h.
  let reported: string[] = [];
  try {
    reported = JSON.parse(sessionStorage.getItem(SESSION_REPORTED) ?? "[]");
    if (!Array.isArray(reported)) reported = [];
  } catch {
    reported = [];
  }
  if (reported.includes(code)) {
    return;
  }
  try {
    sessionStorage.setItem(SESSION_REPORTED, JSON.stringify([...reported, code].slice(-16)));
  } catch {
    // Storage full or unavailable: still report this visit.
  }

  try {
    store
      .dispatch(promotionReportVisit(code, document.referrer, window.location.pathname + window.location.search))
      .catch(() => undefined);
  } catch {
    // Reporting failures must never break the page.
  }
};
