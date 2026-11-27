import { PaymentStatus } from "./dashboard.ts";
import { defaultOpts, send, ThunkResponse } from "./request.ts";

export interface RefundChannel {
  id: string;
  name: string;
  method: "qrcode" | "account";
  placeholder?: string;
}

export interface RefundOrderPayment {
  id: number;
  trade_no: string;
  name: string;
  status: PaymentStatus;
  amount: number;
  price_mark: string;
  price_id?: string;
  price_one_unit?: number;
  qyt?: number;
  product_type?: number;
  provider: string;
  provider_id?: string;
  provider_reference_id?: string;
  anonymous_email?: string;
  language?: string;
  created_at: string;
  updated_at?: string;
}

export interface RefundDetail {
  id: number;
  status: "pending" | "approved" | "rejected" | "canceled";
  amount: number;
  channel_id?: string;
  channel_name?: string;
  account_info?: string;
  qrcode_id?: number;
  qrcode_path?: string;
  user_note?: string;
  admin_note?: string;
  calc_snapshot?: string;
  handled_by?: number;
  handled_at?: string;
  created_at: string;
  updated_at: string;
}

export interface RefundOrderView {
  payment: RefundOrderPayment;
  refund_status?: "pending" | "approved" | "rejected" | "canceled";
  refund_id?: number;
  refund_reason?: string;
  refund?: RefundDetail;
  calc_eligible: boolean;
  calc_amount: number;
  calc_reason?: string;
  // Referral-program order confirmation state: absent = not a referred order,
  // "pending" = awaiting confirmation (refund still allowed),
  // "confirmed" = rewards settled, refund is blocked.
  promotion_confirm_status?: "pending" | "confirmed";
  promotion_confirm_expires?: string;
}

export interface RefundOrdersResponse {
  orders: RefundOrderView[];
  enabled: boolean;
  notice?: string;
  terms?: string;
  channels: RefundChannel[];
  cancel_membership: boolean;
  cancel_storage: boolean;
  promotion_confirm_notice_html?: string;
  promotion_no_refund_notice_html?: string;
}

export interface RefundQRCode {
  id: number;
  created_at: string;
  file_id: number;
  path: string;
  size: number;
  mime: string;
}

export interface RefundRequestRecord {
  id: number;
  payment_id: number;
  status: string;
  amount: number;
  channel_id?: string;
  channel_name?: string;
  account_info?: string;
  qrcode_id?: number;
  user_note?: string;
  admin_note?: string;
  calc_snapshot?: string;
  handled_by?: number;
  created_at: string;
  updated_at?: string;
  handled_at?: string;
}

export function refundListOrders(): ThunkResponse<RefundOrdersResponse> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/refund/orders`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function refundCreateRequest(req: {
  payment_id: number;
  channel_id?: string;
  account_info?: string;
  qrcode_id?: number;
  note?: string;
}): ThunkResponse<RefundRequestRecord> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/refund/request`, { method: "POST", data: req }, { ...defaultOpts }),
    );
  };
}

export function refundCancelRequest(id: number): ThunkResponse<void> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/refund/cancel`, { method: "POST", data: { id } }, { ...defaultOpts }));
  };
}

export function refundListQRCodes(): ThunkResponse<{
  codes: RefundQRCode[];
  max_size: number;
  max_per_user: number;
}> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/refund/qrcodes`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function refundDeleteQRCode(id: number): ThunkResponse<void> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/refund/qrcodes/delete`, { method: "POST", data: { id } }, { ...defaultOpts }),
    );
  };
}

export function refundAdminList(
  page: number,
  pageSize: number,
  status?: string,
): ThunkResponse<{
  requests: (RefundRequestRecord & {
    payment?: { id: number; name: string; trade_no: string; amount: number };
    email?: string;
    qrcode_path?: string;
  })[];
  pagination: { page: number; page_size: number; total_items?: number };
}> {
  const query = new URLSearchParams({ page: String(page), page_size: String(pageSize) });
  if (status) {
    query.set("status", status);
  }
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/refund/list?${query.toString()}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function refundAdminResolve(req: {
  id: number;
  decision: "approve" | "reject";
  amount?: number;
  reason?: string;
}): ThunkResponse<void> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/admin/refund/resolve`, { method: "POST", data: req }, { ...defaultOpts }));
  };
}

export function refundUploadQRCode(file: File): ThunkResponse<RefundQRCode> {
  const form = new FormData();
  form.append("file", file);
  return async (dispatch, _getState) => {
    return await dispatch(send(`/refund/qrcodes`, { method: "POST", data: form }, { ...defaultOpts }));
  };
}

export interface RefundQRCodePreview {
  url: string;
  expires: number;
}

export function refundQRCodePreview(id: number): ThunkResponse<RefundQRCodePreview> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/refund/qrcodes/${id}/preview`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function refundAdminQRCodePreview(id: number): ThunkResponse<RefundQRCodePreview> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/refund/qrcodes/${id}/preview`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}
