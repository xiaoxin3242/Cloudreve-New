// Static asset acceleration base, injected into index.html by the backend
// when the feature is enabled. Empty/undefined means "serve from the main
// site", which keeps the default deployment byte-for-byte unchanged.
declare global {
  interface Window {
    __STATIC_BASE__?: string;
    __STATIC_CDN_ENABLED__?: boolean;
  }
}

/**
 * Resolve a root-relative local asset path against the configured acceleration
 * domain. Absolute URLs (http(s)://, protocol-relative, data:, blob:) and
 * already-prefixed paths are returned untouched, so the function is safe to
 * apply repeatedly and to admin-authored external URLs.
 */
export const assetUrl = (path: string): string => {
  const base = typeof window !== "undefined" ? window.__STATIC_BASE__ : undefined;
  if (!base || !path.startsWith("/") || path.startsWith("//")) {
    return path;
  }
  if (path === base || path.startsWith(`${base}/`)) {
    return path;
  }
  return `${base}${path}`;
};

/** Whether static asset acceleration is active for this page load. */
export const staticCdnEnabled = (): boolean =>
  typeof window !== "undefined" && window.__STATIC_CDN_ENABLED__ === true;
