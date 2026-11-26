import { defaultOpts, send, ThunkResponse } from "./request.ts";

/** Fine-grained permission flags of one audit record. */
export interface FileAuditPermissions {
  download?: boolean;
  direct_link?: boolean;
  shortlink?: boolean;
  preview?: boolean;
  webdav_visible?: boolean;
  webdav_download?: boolean;
  webdav_modify?: boolean;
}

export interface FileAuditRecord {
  id: number;
  file_id: number;
  owner_id?: number;
  status: "normal" | "violation";
  reason?: string;
  permissions?: string;
  marked_by?: number;
  marked_at?: string;
  created_at: string;
  updated_at?: string;
}

export interface FileAuditAppealImage {
  id: number;
  user_id: number;
  file_id: number;
  path: string;
  size: number;
  mime: string;
  created_at: string;
}

export interface FileAuditAppeal {
  id: number;
  record_id?: number;
  file_id: number;
  user_id: number;
  status: "pending" | "approved" | "rejected";
  reason: string;
  attachments?: string;
  admin_note?: string;
  handled_by?: number;
  handled_at?: string;
  created_at: string;
  updated_at?: string;
}

export interface FileAuditAppealRow extends FileAuditAppeal {
  email?: string;
  file_name?: string;
  violation?: FileAuditRecord;
  images?: FileAuditAppealImage[];
}

export interface FileAuditStatusItem {
  file_id: string;
  violated: boolean;
  reason?: string;
  appeal_id?: number;
  appealing?: boolean;
  notice_html?: string;
}

export interface FileAuditStatusResponse {
  items: FileAuditStatusItem[];
  enabled: boolean;
  intro_html?: string;
  reasons?: string[];
  image_max?: number;
  image_max_size?: number;
}

export interface FileAuditRecordsResponse {
  records: Record<string, FileAuditRecord>;
}

export interface FileAuditAppealsResponse {
  appeals: FileAuditAppealRow[];
  page: number;
  page_size: number;
  total: number;
}

export function fileAuditStatus(fileIds: string[]): ThunkResponse<FileAuditStatusResponse> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/file/audit/status`, { method: "POST", data: { file_ids: fileIds } }, { ...defaultOpts }),
    );
  };
}

export function fileAuditNotice(): ThunkResponse<{
  enabled: boolean;
  notice_html?: string;
  intro_html?: string;
  reasons?: string[];
  image_max?: number;
  image_max_size?: number;
}> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/file/audit/notice`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function fileAuditCreateAppeal(req: {
  file_id: string;
  reason: string;
  image_ids?: number[];
}): ThunkResponse<FileAuditAppeal> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/file/audit/appeal`, { method: "POST", data: req }, { ...defaultOpts }));
  };
}

export function fileAuditListMyAppeals(): ThunkResponse<
  (FileAuditAppeal & { file_name?: string; images?: FileAuditAppealImage[] })[]
> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/file/audit/appeals`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function fileAuditUploadImage(file: File): ThunkResponse<FileAuditAppealImage> {
  const form = new FormData();
  form.append("file", file);
  return async (dispatch, _getState) => {
    return await dispatch(send(`/file/audit/image`, { method: "POST", data: form }, { ...defaultOpts }));
  };
}

export function fileAuditImagePreview(id: number): ThunkResponse<{ url: string; expires?: string }> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/file/audit/image/${id}/preview`, { method: "GET" }, { ...defaultOpts }));
  };
}

export function fileAuditAdminRecords(fileIds: number[]): ThunkResponse<FileAuditRecordsResponse> {
  const query = new URLSearchParams({ file_ids: fileIds.join(",") });
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/file/audit/records?${query.toString()}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function fileAuditAdminListRecords(
  page: number,
  pageSize: number,
  status?: string,
  fileID?: number,
): ThunkResponse<{ records: FileAuditRecord[]; page: number; page_size: number; total: number }> {
  const query = new URLSearchParams({ page: String(page), page_size: String(pageSize) });
  if (status) {
    query.set("status", status);
  }
  if (fileID && fileID > 0) {
    query.set("file_id", String(fileID));
  }
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/file/audit/records?${query.toString()}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function fileAuditAdminMark(req: {
  file_ids: number[];
  status: "normal" | "violation";
  reason?: string;
  permissions?: FileAuditPermissions;
}): ThunkResponse<void> {
  return async (dispatch, _getState) => {
    return await dispatch(send(`/admin/file/audit/mark`, { method: "POST", data: req }, { ...defaultOpts }));
  };
}

export function fileAuditAdminAppeals(
  page: number,
  pageSize: number,
  status?: string,
): ThunkResponse<FileAuditAppealsResponse> {
  const query = new URLSearchParams({ page: String(page), page_size: String(pageSize) });
  if (status) {
    query.set("status", status);
  }
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/file/audit/appeals?${query.toString()}`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}

export function fileAuditAdminResolve(req: {
  id: number;
  decision: "approve" | "reject";
  admin_note?: string;
}): ThunkResponse<void> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/file/audit/appeals/${req.id}/resolve`, { method: "POST", data: req }, { ...defaultOpts }),
    );
  };
}

export function fileAuditAdminImagePreview(id: number): ThunkResponse<{ url: string; expires?: string }> {
  return async (dispatch, _getState) => {
    return await dispatch(
      send(`/admin/file/audit/image/${id}/preview`, { method: "GET" }, { ...defaultOpts }),
    );
  };
}
