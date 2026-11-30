import { defaultOpts, send, ThunkResponse } from "./request.ts";

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

export interface PromotionProfile {
  status: "none" | "pending" | "active" | "rejected" | "disabled";
  referral_code?: string;
  invite_link?: string;
  applied_at?: string;
  reviewed_at?: string;
  disabled_reason?: string;
  realname_passed: boolean;
  require_realname: boolean;
}

export interface PromotionPromoText {
  id: string;
  title: string;
  content: string;
}

export interface PromotionStats {
  pv: number;
  uv: number;
  registrations: number;
  paid: number;
  available_minor: number;
  frozen_minor: number;
  locked_minor: number;
  paid_minor: number;
  days_granted: number;
  days_pending: number;
  claimable_value_minor: number;
  pending_value_minor: number;
}

export interface PromotionOverviewResponse {
  enabled: boolean;
  cash_enabled: boolean;
  days_enabled: boolean;
  apply_review: boolean;
  intro_html?: string;
  confirm_days: number;
  rank_enabled: boolean;
  rank_mask: boolean;
  withdraw_min_minor: number;
  withdraw_methods: string[];
  confirm_notice_html?: string;
  no_refund_notice_html?: string;
  claim_group_mode?: "convert" | "discard";
  claim_choice?: boolean;
  profile: PromotionProfile;
  promo_texts: PromotionPromoText[];
  stats?: PromotionStats;
}

export interface PromotionReward {
  id: number;
  created_at: string;
  type: "cash" | "days";
  order_id?: number;
  product_name?: string;
  cash_percent?: number;
  cash_amount_minor?: number;
  days?: number;
  value_minor?: number;
  value_remaining?: number;
  status: string;
  settled_at?: string;
  note?: string;
  // Referred-order confirmation info (admin view only): how the order was
  // confirmed (manual/auto), when, and when the confirm window would have
  // expired. Populated only when the reward is attached to a referred order.
  confirm_source?: "manual" | "auto";
  confirmed_at?: string;
  confirm_expires?: string;
  // True when the same order's counterpart reward (the other kind) is in the
  // state required by the reward-choice switch. Resolved server-side so the
  // button still renders when the pair spans a ledger page break.
  pair_switchable?: boolean;
  invitee: { id: string; name: string; masked?: boolean };
}

export interface PromotionRewardsResponse {
  rewards: PromotionReward[];
  page: number;
  page_size: number;
  total: number;
}

export interface PromotionWithdrawal {
  id: number;
  created_at: string;
  amount_minor: number;
  method: string;
  account: string;
  status: string;
  admin_note?: string;
  handled_at?: string;
  qrcode_id?: number;
}

export interface PromotionWithdrawalsResponse {
  withdrawals: PromotionWithdrawal[];
  page: number;
  page_size: number;
  total: number;
}

export interface PromotionRankEntry {
  rank: number;
  promoter_id: string;
  name: string;
  // cash_minor / days are omitted when the corresponding reward kind is
  // disabled; the score only accumulates enabled kinds.
  cash_minor?: number;
  days?: number;
  score_minor: number;
  invitees: number;
}

export interface PromotionRankResponse {
  month: string;
  day_value_minor: number;
  entries: PromotionRankEntry[];
}

export interface PromotionRewardPreviewEntry {
  product_type: "group" | "storage";
  product_id: string;
  product_name: string;
  spec_days: number;
  spec_label: string;
  price_minor: number;
  days: number;
  cash_percent: number;
  days_percent: number;
  cash_reward_minor: number;
  days_reward: number;
  day_value_minor: number;
  reward_value_minor: number;
}

export interface PromotionRewardPreviewGroup {
  name: string;
  type: "group" | "storage";
  product_ids: string[];
}

export interface PromotionRewardPreviewResponse {
  cash_enabled: boolean;
  days_enabled: boolean;
  entries: PromotionRewardPreviewEntry[];
  // Admin-managed display groups (enabled only, admin order preserved).
  // Absent (undefined) = never configured, the overview falls back to two
  // automatic groups; an empty array = every group disabled, hide the
  // overview entirely.
  groups?: PromotionRewardPreviewGroup[];
}

export interface PromotionClaim {
  id: number;
  created_at: string;
  reward_id: number;
  order_id?: number;
  product_type: string;
  product_id: string;
  product_name?: string;
  spec_days: number;
  value_spent: number;
  group_switch: boolean;
  converted_value: number;
  note?: string;
  status: string;
}

export interface PromotionClaimsResponse {
  claims: PromotionClaim[];
  page: number;
  page_size: number;
  total: number;
}

export interface PromotionClaimConfirmInfo {
  require_confirm: boolean;
  current_group_id?: number;
  leftover_days?: number;
  claim_group_mode?: "convert" | "discard";
  claim_group_convert?: boolean;
}

// ---------------------------------------------------------------------------
// User-side APIs
// ---------------------------------------------------------------------------

export function promotionRewardPreview(): ThunkResponse<PromotionRewardPreviewResponse> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/promotion/reward-preview`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function promotionOverview(): ThunkResponse<PromotionOverviewResponse> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/promotion/overview`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function promotionApply(): ThunkResponse<{ status?: string }> {
  return async (dispatch, _getState) => {
    // The intro page renders the failure inline; the real-name gate (41011)
    // still pops its own snackbar with a verify action in request.ts, but the
    // generic error snackbar would duplicate the inline alert.
    return await dispatch(
      send(`/promotion/apply`, { method: "POST" }, {
        ...defaultOpts,
        bypassSnackbar: () => true,
      }),
    );
  };
}

export function promotionReportVisit(
  code: string,
  referer: string,
  landing: string,
): ThunkResponse<Record<string, never>> {
  return async (dispatch, _getState) => {
    // Anonymous endpoint; failures are irrelevant by design.
    return await dispatch(
      send(`/promotion/visit`, { method: "POST", data: { code, referer, landing } }, {
        ...defaultOpts,
        noCredential: true,
        bypassSnackbar: () => true,
      }),
    );
  };
}

export function promotionListRewards(page: number, pageSize: number): ThunkResponse<PromotionRewardsResponse> {
  return async (dispatch, _getState) => {
    // Backend pagination is 0-based; the UI is 1-based.
    return await dispatch(
      send(`/promotion/rewards?page=${Math.max(0, page - 1)}&page_size=${pageSize}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function promotionConfirmOrder(paymentID: number): ThunkResponse<{ confirmed: boolean }> {
  return async (dispatch, _getState) => {
    // The caller renders its own error message in the confirm dialog; the
    // default snackbar would duplicate it.
    return await dispatch(
      send(`/promotion/confirm`, { method: "POST", data: { payment_id: paymentID } }, {
        ...defaultOpts,
        bypassSnackbar: () => true,
      }),
    );
  };
}

export function promotionCreateWithdrawal(body: {
  amount_minor: number;
  method: string;
  account: string;
  qrcode_id: number;
}): ThunkResponse<{ submitted: boolean }> {
  return async (dispatch, _getState) => {
    // The withdrawal dialog renders its own inline error alert; the default
    // snackbar would duplicate it.
    return await dispatch(
      send(`/promotion/withdrawal`, { method: "POST", data: body }, {
        ...defaultOpts,
        bypassSnackbar: () => true,
      }),
    );
  };
}

export function promotionListMyWithdrawals(page: number, pageSize: number): ThunkResponse<PromotionWithdrawalsResponse> {
  return async (dispatch, _getState) => {
    // Backend pagination is 0-based; the UI is 1-based.
    return await dispatch(
      send(`/promotion/withdrawals?page=${Math.max(0, page - 1)}&page_size=${pageSize}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function promotionRank(month?: string): ThunkResponse<PromotionRankResponse> {
  return async (dispatch, _getState) => {
    const suffix = month ? `?month=${encodeURIComponent(month)}` : "";
    return await dispatch(send(`/promotion/rank${suffix}`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function promotionClaimReward(body: {
  reward_id: number;
  product_type: string;
  product_id: string;
  spec_days: number;
  confirmed: boolean;
}): ThunkResponse<{ claim_id?: number; product_name?: string; spec_days?: number; value_spent?: number; converted_value?: number }> {
  return async (dispatch, _getState) => {
    // The claim dialog renders its own error handling, including the
    // group-switch confirmation flow (code 41012); the default snackbar
    // would duplicate it.
    return await dispatch(
      send(`/promotion/claim`, { method: "POST", data: body }, {
        ...defaultOpts,
        bypassSnackbar: () => true,
      }),
    );
  };
}

export function promotionListMyClaims(page: number, pageSize: number): ThunkResponse<PromotionClaimsResponse> {
  return async (dispatch, _getState) => {
    // Backend pagination is 0-based; the UI is 1-based.
    return await dispatch(
      send(`/promotion/claims?page=${Math.max(0, page - 1)}&page_size=${pageSize}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function promotionChooseRewardType(body: {
  order_id: number;
  choice: "cash" | "days";
}): ThunkResponse<{ chosen: string }> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/promotion/reward/choose`, { method: "POST", data: body }, { ...defaultOpts }),
    );
  };
}

// ---------------------------------------------------------------------------
// Admin-side APIs
// ---------------------------------------------------------------------------

/** Compact user identity from admin endpoints. user_id is the raw numeric id
 * (admin-scoped) used to drill into the user/realname detail dialogs. */
export interface AdminPromotionUser {
  id: string;
  user_id?: number;
  email?: string;
  name: string;
  banned?: boolean;
}

export interface AdminPromotionProfile {
  id: number;
  created_at: string;
  status: string;
  referral_code: string;
  realname: boolean;
  applied_at?: string;
  reviewed_at?: string;
  disabled_reason?: string;
  pv?: number;
  uv?: number;
  registrations?: number;
  paid?: number;
  summary?: {
    available_minor: number;
    locked_minor: number;
    paid_minor: number;
    reversed_minor: number;
    days_granted: number;
  };
  user: AdminPromotionUser;
}

export interface AdminListProfilesResponse {
  profiles: AdminPromotionProfile[];
  page: number;
  page_size: number;
  total: number;
}

export interface AdminPromotionReward {
  id: number;
  created_at: string;
  type: "cash" | "days";
  order_id?: number;
  product_name?: string;
  cash_percent?: number;
  cash_amount_minor?: number;
  days?: number;
  value_minor?: number;
  value_remaining?: number;
  status: string;
  settled_at?: string;
  reversed_at?: string;
  reversed_reason?: string;
  note?: string;
  // Referred-order confirmation info: how the order was confirmed
  // (manual/auto), when, and when the confirm window would have expired.
  confirm_source?: "manual" | "auto";
  confirmed_at?: string;
  confirm_expires?: string;
  promoter: AdminPromotionUser;
  invitee: AdminPromotionUser;
}

export interface AdminListRewardsResponse {
  rewards: AdminPromotionReward[];
  page: number;
  page_size: number;
  total: number;
}

export interface AdminPromotionWithdrawal {
  id: number;
  created_at: string;
  amount_minor: number;
  method: string;
  account: string;
  status: string;
  admin_note?: string;
  handled_at?: string;
  qrcode_id?: number;
  qrcode?: { id: number; path: string; mime?: string };
  // banned is set when the promoter's account has been suspended; the payout
  // dialog shows a warning so the reviewer knows before approving.
  promoter: AdminPromotionUser;
}

export interface AdminListWithdrawalsResponse {
  withdrawals: AdminPromotionWithdrawal[];
  page: number;
  page_size: number;
  total: number;
}

/** One invitee bound to a promoter, shown in the profile detail dialog. */
export interface AdminPromotionRegistration {
  id: number;
  created_at: string;
  user: AdminPromotionUser;
  code_used: string;
  suspicious: boolean;
}

export interface AdminListRegistrationsResponse {
  registrations: AdminPromotionRegistration[];
  page: number;
  page_size: number;
  total: number;
}

export function adminListPromotionProfiles(
  page: number,
  pageSize: number,
  status: string,
): ThunkResponse<AdminListProfilesResponse> {
  return async (dispatch, _getState) => {
    const params = new URLSearchParams({ page: `${Math.max(0, page - 1)}`, page_size: `${pageSize}` });
    if (status) params.set("status", status);
    return await dispatch(
      send(`/admin/promotion/profiles?${params.toString()}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function adminReviewPromotionProfile(id: number, approve: boolean, reason: string): ThunkResponse<unknown> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/promotion/profiles/review`, { method: "POST", data: { id, approve, reason } }, { ...defaultOpts }),
    );
  };
}

export function adminTogglePromotionProfile(id: number, disable: boolean, reason: string): ThunkResponse<unknown> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/promotion/profiles/toggle`, { method: "POST", data: { id, disable, reason } }, { ...defaultOpts }),
    );
  };
}

/**
 * Lists the invitees bound to one promoter, paginated. Backs the
 * "registrations" dialog opened from the profile detail. Takes the profile
 * id: the wire format hashes user ids, so the server resolves the promoter
 * from the profile itself.
 */
export function adminListPromoterRegistrations(
  profileId: number,
  page: number,
  pageSize: number,
): ThunkResponse<AdminListRegistrationsResponse> {
  return async (dispatch, _getState) => {
    const params = new URLSearchParams({
      profile_id: `${profileId}`,
      page: `${Math.max(0, page - 1)}`,
      page_size: `${pageSize}`,
    });
    return await dispatch(
      send(`/admin/promotion/registrations?${params.toString()}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function adminListPromotionRewards(
  page: number,
  pageSize: number,
  status: string,
): ThunkResponse<AdminListRewardsResponse> {
  return async (dispatch, _getState) => {
    const params = new URLSearchParams({ page: `${Math.max(0, page - 1)}`, page_size: `${pageSize}` });
    if (status) params.set("status", status);
    return await dispatch(
      send(`/admin/promotion/rewards?${params.toString()}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function adminReversePromotionReward(id: number, reason: string): ThunkResponse<unknown> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/promotion/rewards/reverse`, { method: "POST", data: { id, reason } }, { ...defaultOpts }),
    );
  };
}

/** Restore a wrongly reversed / cancelled reward to its pre-reversal state. */
export function adminUndoReversePromotionReward(id: number): ThunkResponse<unknown> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/promotion/rewards/undo-reverse`, { method: "POST", data: { id } }, { ...defaultOpts }),
    );
  };
}

export function adminListPromotionWithdrawals(
  page: number,
  pageSize: number,
  status: string,
): ThunkResponse<AdminListWithdrawalsResponse> {
  return async (dispatch, _getState) => {
    const params = new URLSearchParams({ page: `${Math.max(0, page - 1)}`, page_size: `${pageSize}` });
    if (status) params.set("status", status);
    return await dispatch(
      send(`/admin/promotion/withdrawals?${params.toString()}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function adminResolvePromotionWithdrawal(id: number, approve: boolean, note: string): ThunkResponse<unknown> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/promotion/withdrawals/resolve`, { method: "POST", data: { id, approve, note } }, { ...defaultOpts }),
    );
  };
}

export interface AdminListClaimsResponse {
  claims: PromotionClaim[];
  page: number;
  page_size: number;
  total: number;
}

export function adminListPromotionClaims(
  page: number,
  pageSize: number,
  status: string,
): ThunkResponse<AdminListClaimsResponse> {
  return async (dispatch, _getState) => {
    const params = new URLSearchParams({ page: `${Math.max(0, page - 1)}`, page_size: `${pageSize}` });
    if (status) params.set("status", status);
    return await dispatch(
      send(`/admin/promotion/claims?${params.toString()}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function adminRevokePromotionClaim(id: number): ThunkResponse<unknown> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/promotion/claims/revoke`, { method: "POST", data: { id } }, { ...defaultOpts }),
    );
  };
}

// ---------------------------------------------------------------------------
// Payout QR codes (promotion archive, independent from the refund one)
// ---------------------------------------------------------------------------

export interface PromotionQRCode {
  id: number;
  created_at: string;
  user_id: number;
  file_id: number;
  path: string;
  size: number;
  mime: string;
}

export function promotionListQRCodes(): ThunkResponse<{
  codes: PromotionQRCode[];
  max_size: number;
  max_per_user: number;
}> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/promotion/qrcodes`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function promotionUploadQRCode(file: File): ThunkResponse<PromotionQRCode> {
  const form = new FormData();
  form.append("file", file);
  return async (dispatch, _getState) => {
    return await dispatch(send(`/promotion/qrcodes`, { method: "POST", data: form }, { ...defaultOpts }));
  };
}

export function promotionDeleteQRCode(id: number): ThunkResponse<void> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/promotion/qrcodes/delete`, { method: "POST", data: { id } }, { ...defaultOpts }),
    );
  };
}

export interface PromotionQRCodePreview {
  url: string;
  expires: number;
}

export function promotionQRCodePreview(id: number): ThunkResponse<PromotionQRCodePreview> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/promotion/qrcodes/${id}/preview`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function promotionAdminQRCodePreview(id: number): ThunkResponse<PromotionQRCodePreview> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/promotion/qrcodes/${id}/preview`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}
