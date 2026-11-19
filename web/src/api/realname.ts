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
}

export interface SubmitRealnameRequest {
  method: string;
  name: string;
  idcard: string;
  h5_type?: string;
  verification_id?: number;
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
  items: (RealnameVerification & {
    user_id?: number;
    template_name?: string;
    user_name?: string;
    user_email?: string;
  })[];
  total: number;
  page: number;
  page_size: number;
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

export function batchRealname(payload: {
  ids: number[];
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