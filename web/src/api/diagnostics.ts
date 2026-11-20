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

export function listDiagnosticErrors(params: {
  page?: number;
  page_size?: number;
  code?: number;
  level?: string;
  keyword?: string;
  days?: number;
}): ThunkResponse<DiagnosticErrorList> {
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