import axios, { AxiosRequestConfig } from "axios";
import { enqueueSnackbar, SnackbarAction } from "notistack";
import {
  DefaultCloseAction,
  ErrorListDetailAction,
  RealnameRequiredAction,
} from "../component/Common/Snackbar/snackbar.tsx";
import i18n from "../i18n.ts";
import { AppThunk } from "../redux/store.ts";
import { showViolationDialog } from "../redux/fileAuditSlice";
import { openLockConflictDialog } from "../redux/thunks/dialog.ts";
import { router } from "../router";
import SessionManager from "../session";
import { ErrNames } from "../session/errors.ts";
import { sendRefreshToken } from "./api.ts";

export interface requestOpts {
  errorSnackbarMsg: (e: Error) => string;
  bypassSnackbar?: (e: Error) => boolean;
  noCredential: boolean;
  skipBatchError?: boolean;
  skipLockConflict?: boolean;
  skipRealnameAction?: boolean;
  withHost?: boolean;
  acceptBatchPartialSuccess?: boolean;
  withPurchaseTicket?: boolean;
}

export const defaultOpts: requestOpts = {
  errorSnackbarMsg: (e) => e.message,
  noCredential: false,
  skipBatchError: false,
};

export const ApiPrefix = "/api/v4";

const purchaseTicketPrefix = "purchase_ticket_";

export function rememberPurchaseTicket(shareID: string, ticket: string) {
  try {
    sessionStorage.setItem(purchaseTicketPrefix + shareID, ticket);
  } catch {
    // Server-side purchase ownership still applies when storage is unavailable.
  }
}

export function getPurchaseTicket(shareID?: string): string | undefined {
  try {
    if (shareID) {
      return sessionStorage.getItem(purchaseTicketPrefix + shareID) ?? undefined;
    }
    const shareMatch = window.location.pathname.match(/\/s\/([^/?#]+)/);
    return shareMatch?.[1] ? (sessionStorage.getItem(purchaseTicketPrefix + shareMatch[1]) ?? undefined) : undefined;
  } catch {
    return undefined;
  }
}

const instance = axios.create({
  baseURL: ApiPrefix,
});
export interface AggregatedError<T> {
  [key: string]: Response<T>;
}

export interface Response<T> {
  data: T;
  code: number;
  msg: string;
  error?: string;
  correlation_id?: string;
  aggregated_error?: AggregatedError<T>;
}

export class AppError extends Error {
  public code: any;
  public cid: string | undefined = undefined;
  public aggregatedError: AggregatedError<any> | undefined = undefined;
  public rawMessage: string = "";
  public error?: string = undefined;
  public response: Response<any>;

  constructor(resp: Response<any>) {
    const message = resp.msg;
    const code = resp.code;
    super(message);

    this.response = resp;
    this.code = code;
    const error = resp.error;
    this.cid = resp.correlation_id;
    this.aggregatedError = resp.aggregated_error;
    this.rawMessage = message;
    this.error = error;

    if (i18n.exists(`errors.${code}`, { ns: "common" })) {
      this.message = i18n.t(`errors.${code}`, {
        ns: "common",
        message,
      });
    } else if (i18n.exists(`errors.${code}`, { ns: "dashboard" })) {
      this.message = i18n.t(`errors.${code}`, {
        ns: "dashboard",
        message,
      });
    } else {
      this.message = message || i18n.t("unknownError", { ns: "common" });
    }

    this.message += error && !this.message.includes(error) ? ` (${error})` : "";
    this.stack = new Error().stack;
  }

  ErrorResponse = (): Response<any> => {
    return this.response;
  };
}
//
// instance.interceptors.response.use(
//     function (response: any) {
//         response.rawData = response.data;
//         response.data = response.data.data;
//         if (
//             response.rawData.code !== undefined &&
//             response.rawData.code !== 0 &&
//             response.rawData.code !== 203
//         ) {
//             // Login expired
//             if (response.rawData.code === 401) {
//                 Auth.signout();
//                 window.location.href =
//                     "/login?redirect=" +
//                     encodeURIComponent(
//                         window.location.pathname + window.location.search
//                     );
//             }
//
//             // Non-admin
//             if (response.rawData.code === 40008) {
//                 window.location.href = "/home";
//             }
//
//             // Not binding mobile phone
//             if (response.rawData.code === 40010) {
//                 window.location.href = "/setting?modal=phone";
//             }
//             throw new AppError(
//                 response.rawData.msg,
//                 response.rawData.code,
//                 response.rawData.error
//             );
//         }
//         return response;
//     },
//     function (error) {
//         return Promise.reject(error);
//     }
// );

export type ThunkResponse<T = any> = AppThunk<Promise<T>>;

export const Code = {
  Success: 0,
  Continue: 203,
  CredentialInvalid: 40020,
  InsufficientCredit: 40062,
  IncorrectPassword: 40069,
  LockConflict: 40073,
  StaleVersion: 40076,
  BatchOperationNotFullyCompleted: 40081,
  PurchaseRequired: 40083,
  DomainNotLicensed: 40087,
  AnonymouseAccessDenied: 40088,
  CodeLoginRequired: 401,
  PermissionDenied: 403,
  NodeFound: 404,
  RealnameRequired: 41011,
  FileViolated: 40090,
};

const FileViolatedCode = Code.FileViolated;

// Opens the violation notice dialog for a CodeFileViolated error. Prefers the
// structured detail (hashid file id + reason) carried in the response data;
// falls back to parsing the reason from the raw message. The file id enables
// the direct appeal entry inside the notice dialog.
function showFileViolationDialog(dispatch: any, e: AppError) {
  const detail = (e.response?.data ?? {}) as { file_id?: string; reason?: string };
  const raw = e.rawMessage ?? "";
  const marker = "flagged as violating";
  const idx = raw.toLowerCase().indexOf(marker);
  const reason =
    detail.reason ?? (idx >= 0 ? raw.slice(idx + marker.length).replace(/^\s*:\s*/, "") : "");
  dispatch(showViolationDialog({ reason, fileID: detail.file_id }));
}

export const CrHeaderPrefix = "X-Cr-";
export const CrHeaders = {
  context_hint: CrHeaderPrefix + "Context-Hint",
};

function getAccessToken(): AppThunk<Promise<string | undefined>> {
  return async (dispatch, _getState) => {
    try {
      const accessToken = await SessionManager.getAccessToken();
      return `Bearer ${accessToken}`;
    } catch (e) {
      if (!(e instanceof Error)) {
        throw e;
      }
      switch (e.name) {
        case ErrNames.ErrNoAvailableSession:
        case ErrNames.ErrRefreshTokenExpired:
        case ErrNames.ErrNoSesssionSelected:
          return undefined;
        case ErrNames.ErrAccessTokenExpired:
          // try to refresh token
          console.log("refresh access token");
          const newToken = await dispatch(refreshToken());
          return `Bearer ${newToken}`;
      }

      throw e;
    }
  };
}

function refreshToken(): AppThunk<Promise<string>> {
  return async (dispatch, _getState) => {
    const user = SessionManager.currentLogin();
    const token = await dispatch(sendRefreshToken({ refresh_token: user.token.refresh_token }));
    SessionManager.refreshToken(user.user.id, token);
    return token.access_token;
  };
}

let signOutLock = false;

export function send<T = any>(
  url: string,
  config?: AxiosRequestConfig,
  opts: requestOpts = defaultOpts,
): ThunkResponse<T> {
  return async (dispatch, _getState) => {
    try {
      let axiosConf: AxiosRequestConfig = {
        ...config,
        headers: {
          ...config?.headers,
        },
        url,
      };

      if (!opts.noCredential) {
        const token = await dispatch(getAccessToken());
        if (token && axiosConf.headers) {
          axiosConf.headers["Authorization"] = token;
        }
      }
      if (opts.withPurchaseTicket) {
        const ticket = getPurchaseTicket();
        if (ticket && axiosConf.headers) {
          axiosConf.headers["X-Cr-Purchase-Ticket"] = ticket;
        }
      }

      const resp = await instance.request<Response<T>>(axiosConf);

      if (resp.data.code !== undefined && resp.data.code !== Code.Success) {
        switch (resp.data.code) {
          case Code.CredentialInvalid:
          case Code.CodeLoginRequired:
            if (!signOutLock) {
              SessionManager.signOutCurrent();
              router.navigate(
                "/session?redirect=" + encodeURIComponent(window.location.pathname + window.location.search),
              );
            }
            signOutLock = true;
        }

        throw new AppError(resp.data);
      }
      return resp.data.data;
    } catch (e) {
      let partialSuccessResponse: any = undefined;
      if (e instanceof Error) {
        // Handle lock conflict error
        if (e instanceof AppError && e.code == Code.LockConflict && !opts.skipLockConflict) {
          let rejected = false;
          try {
            await dispatch(openLockConflictDialog(e.response));
          } catch (e) {
            rejected = true;
          }
          if (!rejected) {
            return await dispatch(send(url, config, opts));
          }
        }

        // The real-name gate must always surface a way forward, even for endpoints
        // that normally swallow their errors (for example the upload session
        // request, which sets bypassSnackbar to true).
        if (e instanceof AppError && e.code == Code.RealnameRequired && !opts.skipRealnameAction) {
          enqueueSnackbar({
            message: e.message,
            variant: "error",
            action: RealnameRequiredAction,
          });
          throw e;
        }

        // The file audit gate: a violating file blocked at download / preview /
        // direct link opens the violation notice dialog instead of a snackbar.
        // The reason travels in the raw message ("...: <reason>") and, since
        // 4.21.52, a structured detail (hashid file id + reason) in the
        // response data enables the direct appeal entry.
        if (e instanceof AppError && e.code == FileViolatedCode) {
          showFileViolationDialog(dispatch, e);
          throw e;
        }

        if (opts.bypassSnackbar && opts.bypassSnackbar(e)) {
          throw e;
        }

        let action: SnackbarAction = DefaultCloseAction;
        // Handle aggregated error
        if (e instanceof AppError && e.code == Code.BatchOperationNotFullyCompleted) {
          if (!opts.skipBatchError) {
            action = ErrorListDetailAction(e.ErrorResponse());
            if (opts.acceptBatchPartialSuccess) {
              partialSuccessResponse = e.response.data;
            }
          } else {
            const inner = e.aggregatedError?.[Object.keys(e.aggregatedError)[0]];
            e = inner?.code ? new AppError(inner) : e;
          }
        }

        // A one-file batch (e.g. getting the direct link of a single file)
        // wraps the violating error in the aggregate shape; after unwrapping,
        // the violation dialog still takes precedence over a raw snackbar.
        if (e instanceof AppError && e.code == FileViolatedCode) {
          showFileViolationDialog(dispatch, e);
          throw e;
        }

        if (e instanceof Error) {
          enqueueSnackbar({
            message: opts.errorSnackbarMsg(e),
            variant: "error",
            action,
          });
        }
      }

      if (partialSuccessResponse) {
        return partialSuccessResponse;
      }
      throw e;
    }
  };
}

export const isRequestAbortedError = (e: Error) => {
  return e.message == "Request aborted";
};

/**
 * Downloads a file answer from the API. The export endpoints reply with the file
 * itself instead of the {code,data,msg} envelope, so `send` cannot unwrap them,
 * and opening the URL in a new tab would lose the Authorization header.
 */
export function downloadResponse(url: string, filename: string, config?: AxiosRequestConfig): ThunkResponse<void> {
  return async (dispatch) => {
    const axiosConf: AxiosRequestConfig = {
      ...config,
      url,
      responseType: "blob",
      headers: { ...config?.headers },
    };
    const token = await dispatch(getAccessToken());
    if (token && axiosConf.headers) {
      axiosConf.headers["Authorization"] = token;
    }

    const resp = await instance.request<Blob>(axiosConf);
    const objectUrl = URL.createObjectURL(resp.data);
    const link = document.createElement("a");
    link.href = objectUrl;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    // Revoking synchronously can cancel the download on some browsers.
    window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000);
  };
}
