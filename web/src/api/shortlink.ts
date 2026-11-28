import { defaultOpts, downloadResponse, send, ThunkResponse } from "./request.ts";

export interface ShortLink {
  id: number;
  slug: string;
  url: string;
  direct_link_id: number;
  direct_link_url: string;
  file_id: number;
  file_name: string;
  /** Name read from the live direct link; empty when it was deleted. */
  file_name_live?: string;
  /** Target kind behind the link: 0 = file, 1 = folder. */
  file_type?: number;
  owner_id: number;
  owner_nick?: string;
  owner_email?: string;
  created_by: number;
  /** Bound managed short link domain; 0 = the default domain. */
  domain_id: number;
  /** Short note shown next to the link; empty means "no note". */
  remark: string;
  force_download: boolean;
  enabled: boolean;
  /** The direct link behind the short link no longer exists. */
  invalidated: boolean;
  hits: number;
  /** Visits inside the statistics window requested by the list call. */
  visits_window?: number;
  /** Current size of the target file in bytes, 0 when unknown. */
  file_size?: number;
  /** file_size × visits_window: the estimated downloaded bytes. */
  estimated_traffic?: number;
  last_access_at?: string;
  last_ip?: string;
  last_user_agent?: string;
  last_referer?: string;
  created_at: string;
  updated_at: string;
  /** RFC3339 stamp after which the redirect stops; null/absent = never. */
  expires_at?: string | null;
  /** Visit cap of the redirect; 0/absent = unlimited. */
  max_visits?: number;
  /** Per-link hotlink guard: "" = off, "white"/"black". */
  hotlink_mode?: string;
  /** One referer host per line; a leading dot matches any subdomain. */
  hotlink_domains?: string[];
  /** Empty referers (direct visits) are allowed. */
  hotlink_allow_empty?: boolean;
}

export interface ShortLinkList {
  items: ShortLink[];
  total: number;
  page: number;
  page_size: number;
  /** False when the visit trail is disabled: the window counters are always 0. */
  collect_visits?: boolean;
}

export interface ShortLinkTrendPoint {
  date: string;
  count: number;
}

/** One slice of the device or browser pie chart. */
export interface ShortLinkStatBucket {
  key: string;
  count: number;
}

/** Per-link statistics for the selected window. */
export interface ShortLinkStatsOfLink {
  range: string;
  since: string;
  visits: number;
  hits: number;
  collect_visits: boolean;
  retention_days: number;
  file_size: number;
  estimated_traffic: number;
  estimate_from_hits: boolean;
  devices: ShortLinkStatBucket[];
  browsers: ShortLinkStatBucket[];
  truncated: boolean;
}

export interface ShortLinkStats {
  total: number;
  enabled: number;
  disabled: number;
  invalidated: number;
  total_hits: number;
  today_hits: number;
  top: ShortLink[];
  trend: ShortLinkTrendPoint[];
  /** False when the visit trail is disabled: trend and today count stay empty. */
  collect_visits?: boolean;
}

export interface ShortLinkSettings {
  enabled: boolean;
  prefix: string;
  allow_custom: boolean;
  length: number;
  domain: string;
  force_download_default: boolean;
  collect_visits: boolean;
  retention_days: number;
  rate_limit: number;
  ip_rate_limit: number;
  reserved_words: string;
  /** Punctuation characters allowed in a custom slug, e.g. "-_.". */
  symbols: string;
  /** Admin-editable HTML note shown near the user domain selectors. */
  domain_hint: string;
  /** User trail masks the IP host part; the admin always sees the full value. */
  mask_ip: boolean;
  /** Keyword search of the visit trail is available. */
  visit_search: boolean;
  /** Admin block rules and the global log are available. */
  block_admin: boolean;
  /** Per-user block rules over the user's own links are available. */
  block_user: boolean;
  /** Users may configure hotlink protection on their own links. */
  hotlink_user: boolean;
  /** The admin may manage hotlink protection on any link. */
  hotlink_admin: boolean;
  /** Users may set the optional password protection of folder direct links. */
  folder_link_password: boolean;
  /** Folder direct link listings render the README.md announcement. */
  folder_link_readme: boolean;
  /** The default domain's own slug rules and picker weight. */
  default_min_length: number;
  default_max_length: number;
  default_weight: number;
  ready: boolean;
}

/** Rules shown by the create/edit dialogs. */
export interface ShortLinkPolicy {
  enabled: boolean;
  allow_custom: boolean;
  symbols: string;
  min_length: number;
  max_length: number;
  remark_max: number;
  force_download: boolean;
  /** Enabled domains the current user may pick, ordered by weight. */
  domains: ShortLinkDomainOption[];
  /** Admin-editable HTML shown near every user-facing domain selector. */
  domain_hint: string;
  /** Public route prefix ("/l"). */
  prefix: string;
  /** Origin of the default domain (custom short link domain or the site URL). */
  base_domain: string;
  /** The default domain's own slug rules and picker weight. */
  default_domain: {
    min_length: number;
    max_length: number;
    random_length: number;
    weight: number;
  };
  /** User trail masks the IP host part; the admin always sees the full value. */
  mask_ip: boolean;
  /** Keyword search of the visit trail is available. */
  visit_search: boolean;
  /** Admin block rules are available. */
  block_admin: boolean;
  /** Per-user block rules are available. */
  block_user: boolean;
  /** Users may configure hotlink protection on their own links. */
  hotlink_user: boolean;
  /** The admin may manage hotlink protection on any link. */
  hotlink_admin: boolean;
}

/** A domain a user may pick when creating or editing a short link. */
export interface ShortLinkDomainOption {
  id: number;
  url: string;
  note?: string;
  /** Per-domain slug rules; 0 = follow the module defaults. */
  min_length?: number;
  max_length?: number;
  random_length?: number;
}

/** One managed short link domain, admin side. */
export interface ShortLinkDomain {
  id: number;
  url: string;
  note?: string;
  enabled: boolean;
  weight: number;
  fallback_url?: string;
  /** Empty = available to every user; otherwise only these user ids may pick it. */
  allowed_users?: number[];
  /** Nick/email of the allowed users, so the picker renders name chips. */
  allowed_user_details?: { id: number; nick: string; email: string }[];
  /** Per-domain slug rules; 0 = follow the module defaults. */
  min_length: number;
  max_length: number;
  random_length: number;
  created_at: string;
  updated_at: string;
}

export interface ShortLinkKeyword {
  keyword: string;
  type: "white" | "black";
  note?: string;
  created_at: string;
}

export interface ShortLinkVisit {
  id: number;
  link_id: number;
  slug: string;
  created_at: string;
  ip: string;
  user_agent: string;
  referer: string;
}

export interface ShortLinkVisitList {
  items: ShortLinkVisit[];
  total: number;
  page: number;
  page_size: number;
}

export interface ShortLinkFilterParams {
  page?: number;
  page_size?: number;
  keyword?: string;
  status?: string;
  owner?: string;
  file_id?: number;
  since?: string;
  until?: string;
  order_by?: string;
  order_direction?: string;
  /** 24h / 7d / 31d asks the list to fill the window counters. */
  visit_range?: string;
}

export type ShortLinkBatchAction =
  | "enable"
  | "disable"
  | "delete"
  | "blacklist"
  | "enable_all"
  | "disable_all"
  | "delete_invalid"
  | "set_domain";

export function listShortLinks(params: ShortLinkFilterParams): ThunkResponse<ShortLinkList> {
  return async (dispatch) =>
    await dispatch(
      send("/admin/shortlink/list", { method: "GET", params }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

export function getShortLinkStats(): ThunkResponse<ShortLinkStats> {
  return async (dispatch) =>
    await dispatch(send("/admin/shortlink/stats", { method: "GET" }, { ...defaultOpts, bypassSnackbar: () => true }));
}

/** Per-link statistics panel, admin side. */
export function getShortLinkLinkStats(id: number, range: string): ThunkResponse<ShortLinkStatsOfLink> {
  return async (dispatch) =>
    await dispatch(
      send(
        `/admin/shortlink/${id}/stats`,
        { method: "GET", params: { range } },
        { ...defaultOpts, bypassSnackbar: () => true },
      ),
    );
}

/** Per-link statistics panel, user side. */
export function getFileShortLinkStats(id: number, range: string): ThunkResponse<ShortLinkStatsOfLink> {
  return async (dispatch) =>
    await dispatch(
      send(
        `/file/shortlink/stats/${id}`,
        { method: "GET", params: { range } },
        { ...defaultOpts, bypassSnackbar: () => true },
      ),
    );
}

export function getShortLink(id: number): ThunkResponse<ShortLink> {
  return async (dispatch) =>
    await dispatch(send(`/admin/shortlink/${id}`, { method: "GET" }, { ...defaultOpts, bypassSnackbar: () => true }));
}

export function createShortLink(data: {
  direct_link_id: string;
  slug?: string;
  remark?: string;
  force_download?: boolean;
  domain_id?: number;
  expires_at?: string;
  max_visits?: number;
}): ThunkResponse<ShortLink> {
  return async (dispatch) => await dispatch(send("/admin/shortlink", { method: "POST", data }, { ...defaultOpts }));
}

export function updateShortLink(
  id: number,
  data: {
    slug?: string;
    force_download?: boolean;
    remark?: string;
    uri?: string;
    domain_id?: number;
    /** RFC3339 stamp; empty string clears the expiry. */
    expires_at?: string;
    max_visits?: number;
    /** Hotlink guard: "" = off; domains are one host per line. */
    hotlink_mode?: string;
    hotlink_domains?: string;
    hotlink_allow_empty?: boolean;
  },
): ThunkResponse<ShortLink> {
  return async (dispatch) =>
    await dispatch(send(`/admin/shortlink/${id}`, { method: "PATCH", data }, { ...defaultOpts }));
}

export function setShortLinkEnabled(id: number, enabled: boolean): ThunkResponse<void> {
  return async (dispatch) =>
    await dispatch(send(`/admin/shortlink/${id}/status`, { method: "POST", data: { enabled } }, { ...defaultOpts }));
}

export function batchShortLinks(
  ids: number[],
  action: ShortLinkBatchAction,
  options?: { domain_id?: number },
): ThunkResponse<{ affected: number }> {
  return async (dispatch) =>
    await dispatch(
      send("/admin/shortlink/batch", { method: "POST", data: { ids, action, ...options } }, { ...defaultOpts }),
    );
}

/** Managed short link domains, admin side. */
export function listShortLinkDomains(): ThunkResponse<ShortLinkDomain[]> {
  return async (dispatch) =>
    await dispatch(
      send("/admin/shortlink/domains", { method: "GET" }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

/** Searches users (nick or email) for the domain allowed-user picker. */
export function searchShortLinkDomainUsers(
  keyword: string,
): ThunkResponse<{ id: number; nick: string; email: string }[]> {
  return async (dispatch) =>
    await dispatch(
      send(
        "/admin/shortlink/domains/users/search",
        { method: "GET", params: { keyword } },
        { ...defaultOpts, bypassSnackbar: () => true },
      ),
    );
}

/** Creates or updates one managed short link domain. */
export function saveShortLinkDomain(data: {
  id?: number;
  url: string;
  note?: string;
  enabled?: boolean;
  weight?: number;
  fallback_url?: string;
  allowed_users?: number[];
  /** Per-domain slug rules; 0/omitted = follow the module defaults. */
  min_length?: number;
  max_length?: number;
  random_length?: number;
}): ThunkResponse<ShortLinkDomain> {
  return async (dispatch) =>
    await dispatch(send("/admin/shortlink/domains", { method: "POST", data }, { ...defaultOpts }));
}

export function deleteShortLinkDomains(ids: number[]): ThunkResponse<{ affected: number }> {
  return async (dispatch) =>
    await dispatch(send("/admin/shortlink/domains/delete", { method: "POST", data: { ids } }, { ...defaultOpts }));
}

export function getShortLinkSettings(): ThunkResponse<ShortLinkSettings> {
  return async (dispatch) =>
    await dispatch(
      send("/admin/shortlink/settings", { method: "GET" }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

export function saveShortLinkSettings(patch: Partial<ShortLinkSettings>): ThunkResponse<ShortLinkSettings> {
  return async (dispatch) =>
    await dispatch(send("/admin/shortlink/settings", { method: "PATCH", data: patch }, { ...defaultOpts }));
}

export function listShortLinkKeywords(): ThunkResponse<ShortLinkKeyword[]> {
  return async (dispatch) =>
    await dispatch(
      send("/admin/shortlink/keywords", { method: "GET" }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

export function saveShortLinkKeyword(data: {
  keyword: string;
  type: "white" | "black";
  note?: string;
}): ThunkResponse<void> {
  return async (dispatch) =>
    await dispatch(send("/admin/shortlink/keywords", { method: "POST", data }, { ...defaultOpts }));
}

export function deleteShortLinkKeywords(keywords: string[]): ThunkResponse<{ affected: number }> {
  return async (dispatch) =>
    await dispatch(
      send("/admin/shortlink/keywords/delete", { method: "POST", data: { keywords } }, { ...defaultOpts }),
    );
}

export function listShortLinkVisits(
  id: number,
  params: { page?: number; page_size?: number; since?: string; until?: string; keyword?: string },
): ThunkResponse<ShortLinkVisitList> {
  return async (dispatch) =>
    await dispatch(
      send(`/admin/shortlink/${id}/visits`, { method: "GET", params }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

/** Visit history of one of the current user's short links. */
export function listFileShortLinkVisits(
  id: number,
  params: { page?: number; page_size?: number; since?: string; until?: string; keyword?: string },
): ThunkResponse<ShortLinkVisitList> {
  return async (dispatch) =>
    await dispatch(
      send(`/file/shortlink/visits/${id}`, { method: "GET", params }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

export function clearShortLinkVisits(id: number): ThunkResponse<{ affected: number }> {
  return async (dispatch) =>
    await dispatch(send(`/admin/shortlink/${id}/visits/clear`, { method: "POST" }, { ...defaultOpts }));
}

/** Deletes visit rows older than the configured retention window. */
export function purgeShortLinkVisits(): ThunkResponse<{ affected: number }> {
  return async (dispatch) =>
    await dispatch(send("/admin/shortlink/visits/purge", { method: "POST" }, { ...defaultOpts }));
}

export function createFileShortLink(data: {
  uri?: string;
  direct_link_id?: string;
  slug?: string;
  remark?: string;
  force_download?: boolean;
  domain_id?: number;
  expires_at?: string;
  max_visits?: number;
}): ThunkResponse<ShortLink> {
  // Errors are surfaced inside the short link dialog as a localized alert;
  // the default global snackbar would duplicate them in raw English.
  return async (dispatch) =>
    await dispatch(
      send("/file/shortlink", { method: "POST", data }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

export function listFileShortLinks(uri: string): ThunkResponse<ShortLink[]> {
  return async (dispatch) =>
    await dispatch(
      send("/file/shortlink", { method: "GET", params: { uri } }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

/**
 * Sets or clears the OPTIONAL password protection of a folder direct link.
 * An empty password clears it; links without protection keep working as
 * before. Fails when the admin switched the feature off. Mode: 0 = full
 * protection (default), 1 = listing only (child paths stay open).
 */
export function setFolderLinkPassword(
  directLinkID: string,
  password: string,
  mode?: number,
): ThunkResponse<{ protected: boolean; mode?: number }> {
  return async (dispatch) =>
    await dispatch(
      send(
        "/file/shortlink/folder/password",
        { method: "POST", data: { direct_link_id: directLinkID, password, mode } },
        { ...defaultOpts, bypassSnackbar: () => true },
      ),
    );
}

export function deleteFileShortLink(id: number): ThunkResponse<void> {
  // The dialog shows the failure itself; skip the global snackbar.
  return async (dispatch) =>
    await dispatch(
      send(`/file/shortlink/${id}`, { method: "DELETE" }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

/** Lists every short link owned by the current user. */
export function listMyShortLinks(params: {
  page?: number;
  page_size?: number;
  keyword?: string;
  status?: string;
  visit_range?: string;
}): ThunkResponse<ShortLinkList> {
  return async (dispatch) =>
    await dispatch(
      send("/file/shortlink/list", { method: "GET", params }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

/** Edits a short link of the current user, including pointing it at another file. */
export function updateFileShortLink(
  id: number,
  data: {
    slug?: string;
    enabled?: boolean;
    force_download?: boolean;
    uri?: string;
    remark?: string;
    domain_id?: number;
    /** RFC3339 stamp; empty string clears the expiry. */
    expires_at?: string;
    max_visits?: number;
    /** Hotlink guard: "" = off; domains are one host per line. */
    hotlink_mode?: string;
    hotlink_domains?: string;
    hotlink_allow_empty?: boolean;
  },
): ThunkResponse<ShortLink> {
  return async (dispatch) =>
    await dispatch(send(`/file/shortlink/${id}`, { method: "PATCH", data }, { ...defaultOpts }));
}

/** Slug and remark rules for the current user's dialogs. */
export function getShortLinkPolicy(): ThunkResponse<ShortLinkPolicy> {
  return async (dispatch) =>
    await dispatch(send("/file/shortlink/policy", { method: "GET" }, { ...defaultOpts, bypassSnackbar: () => true }));
}

/** Downloads the filtered admin list as JSON or CSV with the auth header. */
export function exportShortLinks(
  params: Omit<ShortLinkFilterParams, "page" | "page_size">,
  format: "json" | "csv",
): ThunkResponse<void> {
  return async (dispatch) =>
    await dispatch(
      downloadResponse("/admin/shortlink/export", `shortlinks.${format}`, {
        method: "GET",
        params: { ...params, format },
      }),
    );
}

/** Downloads the visit history of one short link. */
export function exportShortLinkVisits(
  id: number,
  params: { since?: string; until?: string; keyword?: string },
): ThunkResponse<void> {
  return async (dispatch) =>
    await dispatch(
      downloadResponse(`/admin/shortlink/${id}/visits/export`, `shortlink-${id}-visits.json`, {
        method: "GET",
        params,
      }),
    );
}

// --- block rules (access control) ---

/** One comparison inside a block rule. */
export interface ShortLinkBlockCondition {
  field: "ip" | "ua" | "referer";
  match: "exact" | "contains" | "prefix";
  value: string;
}

/**
 * One block rule; logic "all" requires every condition, "any" one of them.
 * Kind "black" blocks matching visitors, "white" exempts them (white wins).
 */
export interface ShortLinkBlockRule {
  id: number;
  owner_id: number;
  kind: "black" | "white";
  name: string;
  logic: "all" | "any";
  conditions: ShortLinkBlockCondition[];
  created_at: string;
}

export interface ShortLinkBlockRuleInput {
  id?: number;
  kind?: "black" | "white";
  name?: string;
  logic: "all" | "any";
  conditions: ShortLinkBlockCondition[];
}

/** One blocked access attempt. */
export interface ShortLinkBlockHit {
  id: number;
  owner_id: number;
  rule_id: number;
  rule_summary: string;
  slug: string;
  short_link_id: number;
  ip: string;
  user_agent: string;
  referer: string;
  created_at: string;
}

export interface ShortLinkBlockHitList {
  items: ShortLinkBlockHit[];
  total: number;
  page: number;
  page_size: number;
}

function blockPayload(rule: ShortLinkBlockRuleInput) {
  return {
    id: rule.id || undefined,
    kind: rule.kind || undefined,
    name: rule.name?.trim() || undefined,
    logic: rule.logic,
    conditions: rule.conditions,
  };
}

/* User scope: rules apply to the user's own links only. */
export function listFileBlockRules(): ThunkResponse<ShortLinkBlockRule[]> {
  return async (dispatch) =>
    await dispatch(send("/file/shortlink/block", { method: "GET" }, { ...defaultOpts, bypassSnackbar: () => true }));
}

export function saveFileBlockRule(rule: ShortLinkBlockRuleInput): ThunkResponse<ShortLinkBlockRule> {
  // The block manager renders its own error alert; skip the global snackbar.
  return async (dispatch) =>
    await dispatch(
      send("/file/shortlink/block", { method: "POST", data: blockPayload(rule) }, {
        ...defaultOpts,
        bypassSnackbar: () => true,
      }),
    );
}

export function deleteFileBlockRules(ids: number[]): ThunkResponse<{ affected: number }> {
  return async (dispatch) =>
    await dispatch(
      send("/file/shortlink/block/delete", { method: "POST", data: { ids } }, {
        ...defaultOpts,
        bypassSnackbar: () => true,
      }),
    );
}

export function listFileBlockHits(page = 1, pageSize = 20): ThunkResponse<ShortLinkBlockHitList> {
  return async (dispatch) =>
    await dispatch(
      send(
        "/file/shortlink/block/hits",
        { method: "GET", params: { page, page_size: pageSize } },
        { ...defaultOpts, bypassSnackbar: () => true },
      ),
    );
}

export function clearFileBlockHits(): ThunkResponse<{ affected: number }> {
  // The block manager renders its own error alert; skip the global snackbar.
  return async (dispatch) =>
    await dispatch(
      send("/file/shortlink/block/hits/clear", { method: "POST" }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

/* Admin scope: global rules and the whole log. */
export function listAdminBlockRules(): ThunkResponse<ShortLinkBlockRule[]> {
  return async (dispatch) =>
    await dispatch(send("/admin/shortlink/block", { method: "GET" }, { ...defaultOpts, bypassSnackbar: () => true }));
}

export function saveAdminBlockRule(rule: ShortLinkBlockRuleInput): ThunkResponse<ShortLinkBlockRule> {
  // The block manager renders its own error alert; skip the global snackbar.
  return async (dispatch) =>
    await dispatch(
      send("/admin/shortlink/block", { method: "POST", data: blockPayload(rule) }, {
        ...defaultOpts,
        bypassSnackbar: () => true,
      }),
    );
}

export function deleteAdminBlockRules(ids: number[]): ThunkResponse<{ affected: number }> {
  return async (dispatch) =>
    await dispatch(
      send("/admin/shortlink/block/delete", { method: "POST", data: { ids } }, {
        ...defaultOpts,
        bypassSnackbar: () => true,
      }),
    );
}

export function listAdminBlockHits(page = 1, pageSize = 20): ThunkResponse<ShortLinkBlockHitList> {
  return async (dispatch) =>
    await dispatch(
      send(
        "/admin/shortlink/block/hits",
        { method: "GET", params: { page, page_size: pageSize } },
        { ...defaultOpts, bypassSnackbar: () => true },
      ),
    );
}

export function clearAdminBlockHits(): ThunkResponse<{ affected: number }> {
  // The block manager renders its own error alert; skip the global snackbar.
  return async (dispatch) =>
    await dispatch(
      send("/admin/shortlink/block/hits/clear", { method: "POST" }, { ...defaultOpts, bypassSnackbar: () => true }),
    );
}

export function exportAdminBlockHits(): ThunkResponse<void> {
  return async (dispatch) =>
    await dispatch(
      downloadResponse("/admin/shortlink/block/hits/export", "shortlink-block-hits.json", { method: "GET" }),
    );
}

/* Scope-wide default deny mode ("only allow whitelisted visitors"). */
export function getFileBlockMode(): ThunkResponse<{ deny_all: boolean }> {
  return async (dispatch) =>
    await dispatch(send("/file/shortlink/block/mode", { method: "GET" }, { ...defaultOpts, bypassSnackbar: () => true }));
}

export function saveFileBlockMode(denyAll: boolean): ThunkResponse<{ deny_all: boolean }> {
  return async (dispatch) =>
    await dispatch(send("/file/shortlink/block/mode", { method: "POST", data: { deny_all: denyAll } }, { ...defaultOpts }));
}

export function getAdminBlockMode(): ThunkResponse<{ deny_all: boolean }> {
  return async (dispatch) =>
    await dispatch(send("/admin/shortlink/block/mode", { method: "GET" }, { ...defaultOpts, bypassSnackbar: () => true }));
}

export function saveAdminBlockMode(denyAll: boolean): ThunkResponse<{ deny_all: boolean }> {
  return async (dispatch) =>
    await dispatch(send("/admin/shortlink/block/mode", { method: "POST", data: { deny_all: denyAll } }, { ...defaultOpts }));
}
