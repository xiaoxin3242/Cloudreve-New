import { store } from "../redux/store";
import { promotionReportVisit } from "../api/promotion";

/**
 * Promotion referral attribution, shared by the invite link (?ref=CODE) and
 * the signup form:
 *  - capturePromoRef: writes the attribution cookie and reports one visit.
 *    Called once per page load from App; repeated pings are deduplicated by
 *    sessionStorage and server-side UV hashing.
 *  - readPromoRef / writePromoRef: the cookie shared with the signup form.
 */

const REF_COOKIE = "promotion_ref";
const SESSION_REPORTED = "promotion_visit_reported";
export const writePromoRef = (code: string) => {
  // Admins can configure the attribution window; fall back to 30 days.
  const configured = Number(
    (store.getState() as any)?.siteConfig?.basic?.config?.promotion_cookie_days,
  );
  const days = Number.isFinite(configured) && configured > 0 ? configured : 30;
  const expires = new Date(Date.now() + days * 24 * 3600 * 1000);
  document.cookie = `${REF_COOKIE}=${encodeURIComponent(code)}; expires=${expires.toUTCString()}; path=/; SameSite=Lax`;
};

export const readPromoRef = (): string => {
  const match = document.cookie.match(new RegExp(`(?:^|;\\s*)${REF_COOKIE}=([^;]*)`));
  return match ? decodeURIComponent(match[1]) : "";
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
