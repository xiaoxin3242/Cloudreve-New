import { EncryptionCipher, EntityType, PaginationResults, PolicyType } from "./explorer.ts";
import { Capacity } from "./user.ts";
import { TaskStatus, TaskSummary, TaskType } from "./workflow.ts";

export interface MetricsSummary {
  dates: string[];
  files: number[];
  users: number[];
  shares: number[];
  file_total: number;
  user_total: number;
  share_total: number;
  entities_total: number;
  generated_at: string;
}

export interface Version {
  version: string;
  pro: boolean;
  commit: string;
}

export interface License {
  expired_at: string;
  domains: string[];
  vol_domains: string[];
}

export interface HomepageSummary {
  metrics_summary?: MetricsSummary;
  site_urls: string[];
  version: Version;
  license?: License;
}

export interface ManualRefreshLicenseService {
  license: string;
}

export interface GetSettingService {
  keys: string[];
}

export interface SetSettingService {
  settings: {
    [key: string]: string;
  };
}

export interface GroupEnt extends CommonMixin {
  name: string;
  max_storage?: number;
  speed_limit?: number;
  permissions?: string;
  edges: {
    storage_policies?: StoragePolicy[];
  };
  storage_policy_ids?: number[];
  total_users?: number;
  settings?: GroupSetting;
}

export function groupStoragePolicies(group?: GroupEnt): StoragePolicy[] {
  const policies = group?.edges?.storage_policies as StoragePolicy[] | StoragePolicy | undefined;
  if (!policies) {
    return [];
  }
  return Array.isArray(policies) ? policies : [policies];
}

export interface GroupSetting {
  compress_size?: number;
  decompress_size?: number;
  remote_download_options?: Record<string, any>;
  source_batch?: number;
  aria2_batch?: number;
  max_walked_files?: number;
  trash_retention?: number;
  redirected_source?: boolean;
  default_pinned_shares?: PinnedShareSetting[];
  available_nodes?: number[];
  webdav_nodes?: number[];
  ftp_nodes?: number[];
  realname_template_id?: number;
  realname_legacy_exempt?: boolean;
  realname_legacy_cutoff?: string;
  realname_legacy_webdav?: boolean;
  realname_upgrade_group_id?: number;
  realname_upgrade_paid_only?: boolean;
}

export interface PinnedShareSetting {
  share_id: number;
  name?: string;
}

export interface AdminListGroupResponse {
  groups: GroupEnt[];
  pagination: PaginationResults;
}

export interface QQConnectConfig {
  app_id?: string;
  app_secret?: string;
  direct_sign_in?: boolean;
}

export interface LogtoConfig {
  endpoint?: string;
  app_id?: string;
  app_secret?: string;
  direct_sign_in?: boolean;
  display_name?: string;
  direct_sso?: string;
}

export interface FetchWOPIDiscoveryService {
  endpoint: string;
}

export interface ThumbGeneratorTestService {
  name: string;
  executable: string;
}

export interface TestSMTPService {
  to: string;
  settings: {
    [key: string]: string;
  };
}

export enum QueueType {
  IO_INTENSE = "io_intense",
  MEDIA_META = "media_meta",
  RECYCLE = "recycle",
  THUMB = "thumb",
  REMOTE_DOWNLOAD = "remote_download",
}

export interface QueueMetric {
  name: QueueType;
  busy_workers: number;
  success_tasks: number;
  failure_tasks: number;
  submitted_tasks: number;
  suspending_tasks: number;
}

export interface CommonMixin {
  id: number;
  created_at?: string;
  updated_at?: string;
  deleted_at?: string;
}

export interface StoragePolicy extends CommonMixin {
  name: string;
  type: PolicyType;
  server?: string;
  bucket_name?: string;
  is_private?: boolean;
  access_key?: string;
  secret_key?: string;
  max_size?: number;
  auto_rename?: boolean;
  dir_name_rule?: string;
  file_name_rule?: string;
  settings?: PolicySetting;
  node_id?: number;
  edges: {
    users?: User[];
    groups?: GroupEnt[];
    storage_policies?: StoragePolicy[];
    node?: Node;
  };
  entities_count?: number;
  entities_size?: number;
  hash_id?: string;
}

export enum NodeType {
  master = "master",
  slave = "slave",
}

export interface ListNodeResponse {
  nodes: Node[];
  pagination: PaginationResults;
}

export interface Node extends CommonMixin {
  name?: string;
  status?: NodeStatus;
  type?: NodeType;
  server?: string;
  slave_key?: string;
  capabilities?: string;
  weight?: number;
  settings?: NodeSetting;
  edges: {
    storage_policy?: StoragePolicy[];
  };
}

export enum DownloaderProvider {
  qbittorrent = "qbittorrent",
  aria2 = "aria2",
}

export interface QBittorrentSetting {
  server?: string;
  user?: string;
  password?: string;
  options?: Record<string, string>;
  temp_path?: string;
}

export interface Aria2Setting {
  server?: string;
  token?: string;
  options?: Record<string, string>;
  temp_path?: string;
}

export interface URLValidationSetting {
  disabled?: boolean;
  allowed_hosts?: string[];
  allowed_cidrs?: string[];
}

export interface NodeFtpConfigSetting {
  ftp_port?: number;
  ftp_passive_port_start?: number;
  ftp_passive_port_end?: number;
  ftp_public_ip?: string;
  ftp_tls?: boolean;
  ftp_max_connections?: number;
  ftp_idle_timeout?: number;
  ftp_public_url?: string;
}

export interface NodeSetting {
  provider?: DownloaderProvider;
  qbittorrent?: QBittorrentSetting;
  aria2?: Aria2Setting;
  interval?: number;
  wait_for_seeding?: boolean;
  url_validation?: URLValidationSetting;
  webdav_public_url?: string;
  ftp?: NodeFtpConfigSetting;
}

export enum NodeStatus {
  active = "active",
  suspended = "suspended",
}

export interface PolicySetting {
  token?: string;
  file_type?: string[];
  is_file_type_deny_list?: boolean;
  file_regexp?: string;
  is_name_regexp_deny_list?: boolean;
  od_redirect?: string;
  custom_proxy?: boolean;
  proxy_server?: string;
  internal_proxy?: boolean;
  od_driver?: string;
  region?: string;
  server_side_endpoint?: string;
  chunk_size?: number;
  tps_limit?: number;
  tps_limit_burst?: number;
  s3_path_style?: boolean;
  thumb_exts?: string[];
  thumb_support_all_exts?: boolean;
  thumb_max_size?: number;
  relay?: boolean;
  pre_allocate?: boolean;
  media_meta_exts?: string[];
  media_meta_generator_proxy?: boolean;
  thumb_generator_proxy?: boolean;
  native_media_processing?: boolean;
  s3_delete_batch_size?: number;
  stream_saver?: boolean;
  use_cname?: boolean;
  source_auth?: boolean;
  qiniu_upload_cdn?: boolean;
  chunk_concurrency?: number;
  encryption?: boolean;
}

/** 用户实名认证状态摘要（管理端用户详情） */
export interface UserRealnameSummary {
  status: string;
  verified_at?: string;
  expires_at?: string;
  real_name_mask?: string;
  id_card_mask?: string;
  fail_reason?: string;
}

export interface User extends CommonMixin {
  email: string;
  nick: string;
  password?: string;
  settings?: UserSetting;
  status?: UserStatus;
  storage?: number;
  avatar?: string;
  credit?: number;
  group_expires?: string;
  notify_date?: string;
  group_users?: number;
  previous_group?: number;
  unmanaged_email?: boolean;
  edges: {
    group?: GroupEnt;
    storage_policy?: StoragePolicy;
    openid?: OpenID[];
    passkey?: Passkey[];
  };
  /** 实名认证状态，仅用户详情接口返回 */
  realname?: UserRealnameSummary;

  hash_id?: string;
  two_fa_enabled?: boolean;
  capacity?: Capacity;
}

export interface OpenID extends CommonMixin {
  provider?: number;
}

export interface Passkey extends CommonMixin {
  name?: string;
}

export enum UserStatus {
  active = "active",
  inactive = "inactive",
  manual_banned = "manual_banned",
  sys_banned = "sys_banned",
}

export interface UserSetting {
  profile_off?: boolean;
  preferred_policy?: number;
  preferred_theme?: string;
  version_retention?: boolean;
  version_retention_ext?: string[];
  version_retention_max?: number;
  pined?: PinedFile[];
  language?: string;
}

export interface PinedFile {
  uri: string;
  name?: string;
}

export interface ListStoragePolicyResponse {
  policies: StoragePolicy[];
  pagination: PaginationResults;
}

export interface AdminListService {
  page: number;
  page_size: number;
  next_page_token?: string;
  order_by: string;
  order_direction: string;
  conditions?: Record<string, string>;
  searches?: Record<string, string>;
}

export enum ProductType {
  share_link = 1,
  group = 2,
  storage = 3,
  points = 4,
  realname = 5,
}

export enum GiftCodeProductType {
  share = 1,
  group = 2,
  storage = 3,
  points = 4,
}

export enum PaymentStatus {
  canceled = "canceled",
  created = "created",
  paid = "paid",
  // fulfilling is the transient state between claiming an order and finishing
  // fulfilment. The status endpoint can return it while another worker is
  // granting the product; the money is already received, so the UI must treat
  // it as "paid, still processing", not as "not paid yet".
  fulfilling = "fulfilling",
  fulfilled = "fulfilled",
  fulfill_failed = "fulfill_failed",
  refunded = "refunded",
}

export interface Payment {
  id: number;
  created_at: string;
  trade_no: string;
  product_type: ProductType;
  product_props?: Record<string, any>;
  provider_id?: string;
  name: string;
  price_unit: number;
  price_mark?: string;
  price_id?: string;
  price_one_unit: number;
  qyt: number;
  status: PaymentStatus;
  anonymous_email?: string;
  creator_hash_id?: string;
  creator_id?: number;
  creator_nick?: string;
  user_hash_id?: string;
  edges?: {
    user?: {
      id: number;
      nick: string;
      created_at: string;
    };
  };
  payment_url?: string;
  qr_code?: string;
  payment_sign?: string;
  provider_reference_id?: string;
  // Promotion confirm state for referred orders: "" = not referred,
  // "pending" = awaiting confirmation, "confirmed" = confirmed.
  promotion_confirm_status?: string;
  payment?: {
    id: number;
    trade_no: string;
    status: PaymentStatus;
  };
  request?: {
    payment_needed: boolean;
    url?: string;
    qr_code_preferred: boolean;
  };
}

export interface ListPaymentResponse {
  payments: Payment[];
  pagination: PaginationResults;
  next_page_token?: string;
}

export interface CreditResponse {
  credit: number;
  credit_enabled: boolean;
  per_unit: number;
}

export interface CreditChange {
  id: number;
  created_at: string;
  changed_at?: string;
  change: number;
  diff?: number;
  reason: string;
  detail?: string;
}

export interface ListCreditChangesResponse {
  changes?: CreditChange[];
  credit_changes?: CreditChange[];
  pagination: PaginationResults;
}

export interface GiftCodeProduct {
  type: GiftCodeProductType;
  sku_id?: string;
  amount?: number;
  days?: number;
  group?: number;
  name?: string;
}

export interface GiftCode {
  id: number;
  code: string;
  used: boolean;
  qyt: number;
  product: GiftCodeProduct;
  product_props?: GiftCodeProduct;
  used_by?: number;
  user_hash_id?: string;
  edges?: {
    user?: GiftCodeUser;
  };
  created_at: string;
}

export interface GiftCodeUser {
  id: string;
  nick: string;
  created_at: string;
}

export interface ListGiftCodeResponse {
  gift_codes: GiftCode[];
  pagination: PaginationResults;
}

export interface CreateGiftCodesService {
  num: number;
  qyt: number;
  product: GiftCodeProduct;
}

export interface UpdateGiftCodeService {
  id: number;
  qyt: number;
  product: GiftCodeProduct;
}

export interface GiftCodeRedeemResponse {
  product?: GiftCodeProduct;
  type?: GiftCodeProductType;
  sku_id?: string;
  name?: string;
  duration?: number;
  amount?: number;
  group?: number;
  qyt?: number;
  credit?: number;
  message?: string;
}

export interface StoragePackProduct {
  id: string;
  name: string;
  size: number;
  price: number;
  duration: number;
  time?: number;
  points?: number;
  chip?: string;
}

export interface StoragePack {
  id: number;
  name: string;
  size: number;
  active_since?: string;
  expire_at?: string;
  /** Spec the pack was bought from; only a same-SKU pack can be renewed. */
  sku_id?: string;
  /** Whole days until expire_at, floored at zero. 0 for a permanent pack. */
  remain_days?: number;
}

export interface ListStoragePackResponse {
  packs: StoragePack[];
  total: number;
}

/**
 * What the shop needs to know about the buyer's current membership. `sku` is
 * empty when the subscription predates the group_sku column (or was granted by
 * a gift code), which means "cannot compare" — the shop treats that as a plain
 * renewal so the buyer is never asked to give up something it cannot identify.
 */
export interface MembershipSnapshot {
  groupID?: number;
  sku?: string;
  expiresAt?: string;
}

export interface PurchaseShareResponse {
  ticket: string;
  credits: number;
}

export interface CreatePaymentService {
  product_type?: ProductType;
  product_props?: Record<string, any>;
  provider_id?: string;
  type?: ProductType;
  sku_id?: string;
  /** Selected duration spec (the spec's day count as a string). */
  spec?: string;
  name?: string;
  price_unit?: number;
  price_mark?: string;
  price_id?: string;
  qyt?: number;
  quantity?: number;
  anonymous_email?: string;
  email?: string;
  language?: string;
  use_points?: boolean;
  payment_method?: string;
  /**
   * Storage only: "renew" extends the pack named by pack_id. Only that literal
   * is accepted — the server rejects any other value, so "stack a new pack" is
   * expressed by omitting both fields rather than by sending a "new" marker.
   * A renewal always covers exactly one pack so a refund of the order can be
   * reversed precisely.
   */
  pack_mode?: "renew";
  pack_id?: number;
  /**
   * Acknowledges giving up the remaining days of an active membership that is
   * not the same subscription (a different group, or the same group with a
   * different spec). The server refuses such an order without this flag.
   */
  confirm_switch?: boolean;
  product?: {
    type: ProductType;
    sku_id?: string;
  };
}

export interface UpsertStoragePolicyService {
  policy: StoragePolicy;
}

export interface CreateStoragePolicyCorsService {
  policy: StoragePolicy;
}

export interface OauthCredentialStatus {
  last_refresh_time: string;
  valid: boolean;
}

export interface GetOauthRedirectService {
  id: number;
  secret: string;
  app_id: string;
}

export interface FinishOauthCallbackService {
  code: string;
  state: string;
}

export interface UpsertGroupService {
  group: GroupEnt;
  storage_policy_ids?: number[];
}

export interface TestNodeService {
  node: Node;
}

export interface TestNodeDownloaderService extends TestNodeService {}

export interface UpsertNodeService extends TestNodeService {}

export interface ListUserResponse {
  users: User[];
  pagination: PaginationResults;
}

export interface UpsertUserService {
  user: User;
  password?: string;
  two_fa?: string;
  credit?: number;
  group_expires?: string;
  previous_group?: number;
}

export interface BatchIDService {
  ids: number[];
  force?: boolean;
}

/*
FilePermissions struct {
		Groups map[int]*boolset.BooleanSet `json:"groups,omitempty"`
		Users  map[int]*boolset.BooleanSet `json:"users,omitempty"`
	}

*/

export interface File extends CommonMixin {
  type?: number;
  name?: string;
  owner_id?: number;
  size?: number;
  primary_entity?: number;
  file_children?: number;
  is_symbolic?: boolean;
  storage_policy_files?: number;
  edges: {
    owner?: User;
    storage_policies?: StoragePolicy;
    metadata?: Metadata[];
    entities?: Entity[];
    direct_links?: DirectLink[];
    shares?: Share[];
  };

  user_hash_id?: string;
  file_hash_id?: string;
  direct_link_map?: Record<number, string>;
}

export interface DirectLink extends CommonMixin {
  name?: string;
  downloads?: number;
  speed?: number;
}

export interface Entity extends CommonMixin {
  type?: EntityType;
  source?: string;
  size?: number;
  reference_count?: number;
  storage_policy_entities?: number;
  upload_session_id?: string;
  edges: {
    user?: User;
    storage_policy?: StoragePolicy;
    file?: File[];
  };
  props?: EntityProps;

  user_hash_id?: string;
  user_hash_id_map?: Record<number, string>;
}

export interface EntityProps {
  encrypt_metadata?: EncryptMetadata;
}

export interface EncryptMetadata {
  algorithm: EncryptionCipher;
}

export interface Metadata extends CommonMixin {
  name?: string;
  value?: string;
  is_public?: boolean;
}

export interface ListFileResponse {
  files: File[];
  pagination: PaginationResults;
}

export interface AdminFolderChildrenResponse {
  folder?: File;
  children: File[];
  pagination?: PaginationResults;
}

export interface UpsertFileService {
  file: File;
}

export interface ListEntityResponse {
  entities: Entity[];
  pagination: PaginationResults;
}

export interface LogEntry {
  category: number;
  failed?: boolean;
  error?: string;
  user_agent?: string;
  is_system?: boolean;
  reason?: string;
  email_to?: string;
  email_title?: string;
  original_name?: string;
  new_name?: string;
  from?: string;
  to?: string;
  entity_create_time?: string;
  storage_policy_id?: string;
  storage_policy_name?: string;
  account_id?: number;
  account?: string;
  account_uri?: string;
  payment_id?: number;
  points_change?: number;
  sku?: string;
  storage_size?: number;
  expire?: string;
  group_id?: number;
  group_id_from?: number;
  direct_link_id?: string;
  openid_provider?: number;
  sub?: string;
  name?: string;
  passkey_id?: number;
  exts?: Record<string, string>;
}

export interface AuditLog extends CommonMixin {
  type?: number;
  correlation_id?: string;
  ip?: string;
  content?: LogEntry;
  edges: {
    user?: User;
    file?: File;
    entity?: Entity;
    share?: Share;
  };

  user_hash_id?: string;
}

export interface ListAuditLogResponse {
  logs: AuditLog[];
  pagination: PaginationResults;
}

export interface ArchiveEventsService {
  not_before: string;
  not_after: string;
  categories?: number[];
}

export interface CleanupEventsService {
  not_after: string;
  categories?: number[];
}

export interface ArchiveJob {
  id: string;
  status: "pending" | "running" | "completed" | "failed";
  url?: string;
  error?: string;
  expires: string;
  size?: number;
  not_before: string;
  not_after: string;
}

export interface TaskPublicState {
  error?: string;
  error_history?: string[];
  executed_duration?: number;
  retry_count?: number;
  resume_time?: number;
  slave_task_props?: SlaveTaskProps;
}

export interface SlaveTaskProps {
  node_id?: number;
  master_site_url?: string;
  master_site_id?: string;
  master_site_version?: string;
}

export interface Task extends CommonMixin {
  type?: string;
  status?: TaskStatus;
  public_state?: TaskPublicState;
  private_state?: string;
  correlation_id?: string;
  user_tasks?: number;
  edges: {
    user?: User;
  };

  user_hash_id?: string;
  task_hash_id?: string;
  summary?: TaskSummary;
  node?: Node;
}

export interface ListTaskResponse {
  tasks: Task[];
  pagination: PaginationResults;
}

export interface Share extends CommonMixin {
  password?: string;
  views?: number;
  downloads?: number;
  expires?: string;
  remain_downloads?: number;
  price?: number;
  purchased?: boolean;
  edges: {
    user?: User;
    file?: File;
  };

  user_hash_id?: string;
  share_link?: string;
}

export interface ListShareResponse {
  shares: Share[];
  pagination: PaginationResults;
}

export interface AbuseReport extends CommonMixin {
  file_uri?: string;
  category: number;
  description?: string;
  share_id?: number;
  reported_user_id?: number;
  reporter_id?: number;
  user_hash_id?: string;
  reporter_hash_id?: string;
  reported_user_hash_id?: string;
  share_hash_id?: string;
  edges?: {
    share?: Share;
    reported_user?: User;
    reporter?: User;
  };
}

export interface ListAbuseReportResponse {
  reports: AbuseReport[];
  pagination: PaginationResults;
}

export interface CleanupTaskService {
  not_after: string;
  types?: TaskType[];
  status?: TaskStatus[];
}

export interface OAuthClientProps {
  icon?: string;
  refresh_token_ttl?: number;
}

export interface OAuthClient extends CommonMixin {
  guid?: string;
  secret?: string;
  name?: string;
  homepage_url?: string; // Not used
  redirect_uris?: string[];
  scopes?: string[];
  props?: OAuthClientProps;
  is_enabled?: boolean;
}

export interface GetOAuthClientResponse extends OAuthClient {
  is_system?: boolean;
  total_grants?: number;
}

export interface ListOAuthClientResponse {
  clients: GetOAuthClientResponse[];
  pagination: PaginationResults;
}

export interface UpsertOAuthClientService {
  client: OAuthClient;
}
