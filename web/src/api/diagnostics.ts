import { defaultOpts, send, ThunkResponse } from "./request.ts";

export interface DiagnosticErrorLog {
  id: number;
  created_at: string;
  code: number;
  message: string;
  detail?: string;
  path?: string;
  method?: string;
  user_id?: number;
  /** 账号邮箱/昵称，读取日志时由服务端补齐，用于跳转到用户列表 */
  user_email?: string;
  user_nick?: string;
  correlation_id?: string;
  ip?: string;
  user_agent?: string;
  /** http / logger / panic */
  source?: string;
  /** error / warning / panic */
  level?: string;
  /** 仅 panic 记录：完整调用栈 */
  stack?: string;
  /** 脱敏后的请求查询参数 */
  query?: string;
}

export interface DiagnosticErrorList {
  items: DiagnosticErrorLog[];
  total: number;
  page: number;
  page_size: number;
}

/** Filters accepted by both the list and the JSON export. */
export interface DiagnosticFilterParams {
  page?: number;
  page_size?: number;
  code?: number;
  level?: string;
  /** 来源：http / logger / panic / webdav / ftp / extract */
  source?: string;
  keyword?: string;
  /** 相对范围：最近 N 天，与 from/to 同时给出时以 from/to 为准 */
  days?: number;
  /** 绝对范围，ISO 8601 */
  from?: string;
  to?: string;
  user_id?: number;
  username?: string;
  email?: string;
}

export interface DiagnosticExport {
  items: DiagnosticErrorLog[];
  total: number;
  truncated: boolean;
  generated_at: string;
  since?: string;
  until?: string;
}

export interface NotFoundPath {
  path: string;
  count: number;
  first_seen: string;
  last_seen: string;
  rule_id?: number;
  target_url?: string;
  /** False when the rule exists but is switched off. */
  rule_enabled?: boolean;
}

export interface NotFoundList {
  items: NotFoundPath[];
  total: number;
  page: number;
  page_size: number;
}

export interface RedirectRule {
  id: number;
  source_path: string;
  target_url: string;
  created_at: string;
  updated_at: string;
}

export function listDiagnosticErrors(params: DiagnosticFilterParams): ThunkResponse<DiagnosticErrorList> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/diagnostics/errors",
        {
          method: "GET",
          params,
        },
        {
          ...defaultOpts,
          bypassSnackbar: () => true,
        },
      ),
    );
  };
}

export function getDiagnosticError(id: number): ThunkResponse<DiagnosticErrorLog> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        `/admin/diagnostics/errors/${id}`,
        {
          method: "GET",
        },
        {
          ...defaultOpts,
          bypassSnackbar: () => true,
        },
      ),
    );
  };
}

/**
 * Returns every entry matching the filters. The caller turns the payload into a
 * downloadable .json file; keeping the transfer as plain JSON lets the existing
 * request layer handle authentication and error reporting.
 */
export function exportDiagnosticErrors(params: DiagnosticFilterParams): ThunkResponse<DiagnosticExport> {
  return async (dispatch, _getState) => {
    const { page: _page, page_size: _pageSize, ...rest } = params;
    return await dispatch(
      send(
        "/admin/diagnostics/export",
        {
          method: "GET",
          params: rest,
        },
        {
          ...defaultOpts,
          bypassSnackbar: () => true,
        },
      ),
    );
  };
}

/** days = 0 表示清空全部 */
export function clearDiagnosticErrors(days: number): ThunkResponse<{ deleted: number }> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/diagnostics/errors/clear",
        {
          method: "POST",
          params: { days },
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

export function deleteDiagnosticErrors(ids: number[]): ThunkResponse<{ deleted: number }> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/diagnostics/errors/delete",
        {
          method: "POST",
          data: { ids },
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

/** 404 paths aggregated by hit count, most requested first. */
export function listNotFoundPaths(params: {
  page?: number;
  page_size?: number;
  keyword?: string;
  days?: number;
  from?: string;
  to?: string;
}): ThunkResponse<NotFoundList> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/diagnostics/not-found",
        {
          method: "GET",
          params,
        },
        {
          ...defaultOpts,
          bypassSnackbar: () => true,
        },
      ),
    );
  };
}

export function listRedirectRules(): ThunkResponse<{ items: RedirectRule[] }> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/diagnostics/redirects",
        {
          method: "GET",
        },
        {
          ...defaultOpts,
          bypassSnackbar: () => true,
        },
      ),
    );
  };
}

/** Creates or updates one 302 rule per item; a batch shares the same target. */
export function upsertRedirectRules(
  items: { source_path: string; target_url: string }[],
): ThunkResponse<{ saved: number }> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/diagnostics/redirects",
        {
          method: "POST",
          data: { items },
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

export function deleteRedirectRules(ids: number[]): ThunkResponse<{ deleted: number }> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/diagnostics/redirects/delete",
        {
          method: "POST",
          data: { ids },
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

/**
 * Enables or disables rules. An empty id list applies to every rule, which is
 * what the one-click "enable all" button sends.
 */
export function setRedirectRulesEnabled(ids: number[], enabled: boolean): ThunkResponse<{ updated: number }> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/diagnostics/redirects/status",
        {
          method: "POST",
          data: { ids, enabled },
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}

/** Removes every redirect rule at once (the one-click "clear all" action). */
export function clearRedirectRules(): ThunkResponse<{ deleted: number }> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(
        "/admin/diagnostics/redirects/clear",
        {
          method: "POST",
        },
        {
          ...defaultOpts,
        },
      ),
    );
  };
}
