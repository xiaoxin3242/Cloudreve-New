import { CustomProps, ViewerGroup } from "./explorer.ts";
import { User } from "./user.ts";
import type { HelpDocTopic } from "../util/helpDocs.ts";

export enum CaptchaType {
  NORMAL = "normal",
  RECAPTCHA = "recaptcha",
  // Deprecated
  TCAPTCHA = "tcaptcha",
  TURNSTILE = "turnstile",
  CAP = "cap",
}

export interface SiteConfig {
  instance_id?: string;
  title?: string;
  site_notice?: string;
  login_captcha?: boolean;
  reg_captcha?: boolean;
  forget_captcha?: boolean;
  abuse_report_captcha?: boolean;
  themes?: string;
  default_theme?: string;
  authn?: boolean;
  user?: User;
  captcha_ReCaptchaKey?: string;
  captcha_type?: CaptchaType;
  turnstile_site_id?: string;
  captcha_cap_instance_url?: string;
  captcha_cap_site_key?: string;
  captcha_cap_secret_key?: string;
  captcha_cap_asset_server?: string;
  register_enabled?: boolean;
  sso_enabled?: boolean;
  sso_name?: string;
  login_providers?: LoginProvider[];
  logo?: string;
  logo_light?: string;
  tos_url?: string;
  privacy_policy_url?: string;
  // Resolved in-app help link per topic (see util/helpDocs.ts). The backend
  // always fills every known topic, falling back to upstream docs for any the
  // operator has not overridden.
  help_docs_url?: Partial<Record<HelpDocTopic, string>>;
  // End-user facing description for the WebDAV gateway nodes card. Resolved by
  // the backend against the operator's override, falling back to a default.
  dav_gateway_hint?: string;
  icons?: string;
  emoji_preset?: string;
  map_provider?: string;
  mapbox_ak?: string;
  google_map_tile_type?: string;
  file_viewers?: ViewerGroup[];
  default_viewer_mapping?: {
    [ext: string]: string;
  };
  max_batch_size?: number;
  app_promotion?: boolean;
  desktop_app_promotion?: boolean;
  app_feedback?: string;
  app_forum?: string;
  shared_with_me_acl?: boolean;
  thumbnail_width?: number;
  thumbnail_height?: number;
  custom_props?: CustomProps[];
  custom_nav_items?: CustomNavItem[];
  custom_html?: CustomHTML;
  thumb_exts?: string[];
  show_encryption_status?: boolean;
  full_text_search?: boolean;
  shop_nav_enabled?: boolean;
  realname_enabled?: boolean;
  realname_entry_visible?: boolean;
  shortlink_enabled?: boolean;
  /** Sidebar "referral program" entry, mirrors promotion_enabled on the backend. */
  promotion_nav_enabled?: boolean;
  /** Referral program master switch, independent of the sidebar entry. */
  promotion_enabled?: boolean;
  /** Referral attribution cookie lifetime in days. */
  promotion_cookie_days?: number;
  /** Sidebar "clear browser cache" entry, enabled by the admin. */
  cache_cleanup_enabled?: boolean;
  /** FTP listener port from the site conf ([FTP] Port); absent when FTP is disabled. */
  ftp_port?: number;
  point_enabled?: boolean;
  point_price?: number;
  share_point_gain_rate?: number;
  payment?: PaymentSetting;
  anonymous_purchase?: boolean;
  storage_products?: StorageProduct[];
  group_skus?: GroupProduct[];
}

export interface LoginProvider {
  id: number;
  type: "qq" | "logto" | "oidc" | string;
  name: string;
  icon?: string;
  enabled: boolean;
  direct_sign_in?: boolean;
}

export interface PaymentSetting {
  currency_code: string;
  currency_mark: string;
  currency_unit: number;
  providers: PaymentProvider[];
  local_enabled?: boolean;
  local_payment?: boolean;
}

export interface PaymentProvider {
  id: string;
  name: string;
  type?: string;
  endpoint?: string;
  secret_key?: string;
  secret?: string;
  app_id?: string;
  public_key?: string;
  merchant_id?: string;
  certificate_serial?: string;
  api_private_key?: string;
}

export interface ProductSpec {
  /** Duration in days; also serves as the stable spec id sent on purchase. */
  days: number;
  /** Optional display label, e.g. "月付" / "季付". Falls back to "${days}天". */
  label?: string;
  /** List price in the currency min unit; the per-spec discount wins over the SKU default. */
  price: number;
  /** Optional per-spec discount percent (1-100; 100 means no discount); falls back to the SKU default. */
  discount?: number;
  /** Optional points price; when absent the spec cannot be bought with points. */
  points?: number;
}

export interface StorageProduct {
  id: string;
  name: string;
  size: number;
  price: number;
  duration: number;
  time?: number;
  points?: number;
  chip?: string;
  highlight?: boolean;
  specs_enabled?: boolean;
  discount?: number;
  specs?: ProductSpec[];
  /** Optional HTML notice shown in the purchase dialog. */
  purchase_notice?: string;
  /** Referral cash commission percent override; omit/0 = use the global default. */
  promotion_cash_percent?: number;
}

export interface GroupProduct {
  id: string;
  name: string;
  group: number;
  group_id?: number;
  price: number;
  duration: number;
  time?: number;
  points?: number;
  chip?: string;
  des?: string[];
  description?: string;
  highlight?: boolean;
  specs_enabled?: boolean;
  discount?: number;
  specs?: ProductSpec[];
  /** Optional HTML notice shown in the purchase dialog. */
  purchase_notice?: string;
  /** Referral cash commission percent override; omit/0 = use the global default. */
  promotion_cash_percent?: number;
}

/**
 * Compute the discounted price of a spec. Must mirror the server-side
 * integer arithmetic exactly (Go: (price*d+50)/100 floor-division, i.e.
 * round(price*d/100) with half-up rounding) — a double-rounded variant here
 * would display a price one unit off from what the buyer is charged.
 */
export const discountedSpecPrice = (price: number, discount?: number): number => {
  const d = !discount || discount <= 0 || discount >= 100 ? 100 : discount;
  if (d >= 100 || price <= 0) return price;
  return Math.round((price * d) / 100);
};

/** True when the product exposes selectable duration specs. */
export const hasDurationSpecs = (product: {specs_enabled?: boolean; specs?: ProductSpec[]}): boolean =>
  !!product.specs_enabled && (product.specs?.length ?? 0) > 0;

export interface CaptchaResponse {
  ticket: string;
  image: string;
}

export interface CustomNavItem {
  name: string;
  url: string;
  icon: string;
}

export interface CustomHTML {
  headless_footer?: string;
  headless_bottom?: string;
  sidebar_bottom?: string;
}
