import { defaultOpts, send, ThunkResponse } from "./request.ts";

export interface RealnameTemplate {
  id: number;
  name: string;
  description?: string;
  provider: string;
  methods: string[];
  price: number;
  price_unit: string;
  price_mark?: string;
  free_count: number;
  valid_months: number;
  h5_type?: number;
  notice?: string;
  sort: number;
  preview_required?: boolean;
  enabled: boolean;
}

export interface RealnameVerification {
  id?: number;
  template_id?: number;
  provider?: string;
  method?: string;
  status?: string;
  real_name_mask?: string;
  id_card_mask?: string;
  verified_at?: string;
  expires_at?: string;
  expiring_soon?: boolean;
  fail_reason?: string;
  created_at?: string;
  /** 进行中的会话到期时间；前端据此显示倒计时 */
  session_expires_at?: string;
  /** 该记录是否已经付过费（续办不会再次收费） */
  paid?: boolean;
}

export interface RealnameMethodInfo {
  provider: string;
  methods: string[];
}

export interface RealnameConfig {
  enabled: boolean;
  entry_visible: boolean;
  notice?: string;
  notify_login?: boolean;
  new_user_prompt: boolean;
  new_user_prompt_text?: string;
  template?: RealnameTemplate;
  verification?: RealnameVerification;
  free_remaining: number;
  price: number;
  price_unit: string;
  providers: RealnameMethodInfo[];
  /** 进行中认证的提示文案（可含 HTML） */
  in_progress_html?: string;
  /** 进行中会话的有效期（秒） */
  session_ttl_seconds?: number;
}

export interface SubmitRealnameRequest {
  method: string;
  name: string;
  idcard: string;
  h5_type?: string;
  verification_id?: number;
  /** 用户主动「重新填写身份」时丢弃仍在有效期内的旧会话 */
  force_new?: boolean;
}

export interface SubmitRealnameResponse {
  token?: string;
  url?: string;
  free: boolean;
  price: number;
  price_unit: string;
  require_payment?: boolean;
  verification_id?: number;
}

export interface AdminRealnameSettings {
  values: Record<string, string>;
  providers: RealnameMethodInfo[];
  key_set: boolean;
  keycode_set: boolean;
}

export interface AdminRealnameList {
  items: AdminRealnameVerificationItem[];
  total: number;
  page: number;
  page_size: number;
}

export interface RealnameOperationLog {
  id: number;
  /** 按用户聚合的日志接口会返回所属记录 id */
  verification_id?: number;
  created_at: string;
  action: string;
  detail?: string;
  operator_id?: number;
}

export type AdminRealnameVerificationItem = RealnameVerification & {
  user_id?: number;
  template_name?: string;
  user_name?: string;
  user_email?: string;
  /** 仅按用户聚合时返回：该用户当前是否仍持有有效实名 */
  has_valid_verification?: boolean;
  /** 付费状态：已支付 / 续办（沿用原订单） */
  paid?: boolean;
  paid_fee?: number;
  paid_order_id?: number;
  renewal?: boolean;
};

export interface AdminUserRealnameRecord {
  id: number;
  status: string;
  template_id: number;
  template_name?: string;
  method: string;
  provider: string;
  real_name_mask?: string;
  id_card_mask?: string;
  real_name?: string;
  id_card?: string;
  fail_reason?: string;
  created_at: string;
  verified_at?: string;
  expires_at?: string;
  /** 当前生效的那条记录 */
  valid?: boolean;
}

export interface AdminUserRealnameDetail {
  user_id: number;
  user_name?: string;
  user_email?: string;
  active_id?: number;
  records: AdminUserRealnameRecord[];
  logs: RealnameOperationLog[];
}

export interface AdminRealnameVerificationDetail extends AdminRealnameVerificationItem {
  real_name?: string;
  id_card?: string;
  decrypt_error?: string;
  logs: RealnameOperationLog[];
}

export function getRealnameConfig(): ThunkResponse<RealnameConfig> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/realname/config",
        {
          method: "GET",
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

export function getRealnameStatus(): ThunkResponse<RealnameVerification | null> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/realname/status",
        {
          method: "GET",
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

export function submitRealname(
  data: SubmitRealnameRequest,
  opts?: { bypassSnackbar?: () => boolean },
): ThunkResponse<SubmitRealnameResponse> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/realname/verify",
        {
          method: "POST",
          data,
        },
        {
          ...defaultOpts,
          ...opts,
        },
      ),
    );
  };
}

export function cancelRealname(verificationID: number): ThunkResponse<void> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/realname/cancel",
        {
          method: "POST",
          data: { verification_id: verificationID },
        },
        {
          ...defaultOpts,
          // 调用方会在页面内展示失败原因，避免再弹一条全局提示
          bypassSnackbar: () => true,
        },
      ),
    );
  };
}

export function queryRealname(token: string): ThunkResponse<RealnameVerification> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        `/realname/verify/${encodeURIComponent(token)}`,
        {
          method: "GET",
        },
        {
          ...defaultOpts,
          // Polling: a stale return code must not raise a global error toast,
          // the caller decides how to react (retry or show its own message).
          bypassSnackbar: () => true,
        },
      ),
    );
  };
}

export function getAdminRealnameSettings(): ThunkResponse<AdminRealnameSettings> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/realname/settings",
        {
          method: "GET",
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

export function saveAdminRealnameSettings(values: Record<string, string>): ThunkResponse<void> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/realname/settings",
        {
          method: "PATCH",
          data: values,
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

export function listRealnameTemplates(): ThunkResponse<RealnameTemplate[]> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/realname/template",
        {
          method: "GET",
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

export function saveRealnameTemplate(tpl: Partial<RealnameTemplate>): ThunkResponse<RealnameTemplate> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/realname/template",
        {
          method: tpl.id ? "PATCH" : "POST",
          data: tpl,
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

export function deleteRealnameTemplate(id: number): ThunkResponse<void> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        `/admin/realname/template/${id}`,
        {
          method: "DELETE",
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

export function listRealnameVerifications(params: {
  page?: number;
  page_size?: number;
  status?: string;
  template_id?: number;
  user_id?: number | string;
  keyword?: string;
  /** 默认 true：每个用户只返回一条（最新一次尝试） */
  group_by_user?: boolean;
}): ThunkResponse<AdminRealnameList> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/realname/list",
        {
          method: "GET",
          params,
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

export function getAdminRealnameVerification(
  id: number,
): ThunkResponse<AdminRealnameVerificationDetail> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        `/admin/realname/verification/${id}`,
        {
          method: "GET",
        },
        {
          ...defaultOpts,
          // 详情弹窗自行展示失败原因，避免和弹窗内容重复
          bypassSnackbar: () => true,
        },
      ),
    );
  };
}

export function getAdminUserRealname(
  userID: number,
): ThunkResponse<AdminUserRealnameDetail> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        `/admin/realname/user/${userID}`,
        {
          method: "GET",
        },
        {
          ...defaultOpts,
          // 弹窗自行展示失败原因，避免和弹窗内容重复
          bypassSnackbar: () => true,
        },
      ),
    );
  };
}

export function batchRealname(payload: {
  ids?: number[];
  /** 聚合视图按用户操作：后端会展开为对应记录 */
  user_ids?: number[];
  action: "verified" | "rejected" | "revoked" | "reset";
  mode?: "direct" | "order";
  reason?: string;
}): ThunkResponse<void> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/realname/batch",
        {
          method: "POST",
          data: payload,
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}