import { PaginationResults } from "./explorer.ts";

export interface ListDavAccountsService {
  page_size: number;
  next_page_token?: string;
  protocol?: "webdav" | "ftp";
}

export interface DavAccount {
  id: string;
  created_at: string;
  name: string;
  uri: string;
  password: string;
  protocol?: "webdav" | "ftp";
  options?: string;
}

export interface ListDavAccountsResponse {
  accounts: DavAccount[];
  pagination?: PaginationResults;
}

export const DavAccountOption = {
  readonly: 0,
  proxy: 1,
  disable_sys_files: 2,
};

// WebDAV 从机网关
export interface DavGatewayNode {
  id: string;
  name: string;
  server_url: string;
  weight: number;
  preferred: boolean;
  available: boolean;
}

export interface DavGatewaySettings {
  enabled: boolean;
  nodes: DavGatewayNode[];
}

export interface CreateDavAccountService {
  name: string;
  uri: string;
  readonly?: boolean;
  proxy?: boolean;
  disable_sys_files?: boolean;
  protocol?: "webdav" | "ftp";
}
