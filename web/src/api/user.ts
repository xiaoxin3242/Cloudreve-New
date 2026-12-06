/**
 * UserLoginService 管理用户登录的服务
 */
export interface UserLoginService {
  email: string;
  password: string;
  otp?: string;
}

/**
 * User 用户序列化器
 */
export interface User {
  id: string;
  email?: string;
  nickname: string;
  status?: any /* user.Status */;
  avatar?: string;
  created_at: any /* time.Time */;
  preferred_theme?: string;
  anonymous?: boolean;
  group?: Group;
  pined?: PinedFile[];
  language?: string;
  disable_view_sync?: boolean;
  share_links_in_profile?: ShareLinksInProfileLevel;
}
export interface Group {
  id: string;
  name: string;
  permission?: string;
  direct_link_batch_size?: number;
  trash_retention?: number;
}

export interface PinedFile {
  uri: string;
  name?: string;
}

export interface PrepareLoginResponse {
  webauthn_enabled: boolean;
  sso_enabled: boolean;
  password_enabled: boolean;
  qq_enabled: boolean;
  openid_providers?: number[];
}

export interface CaptchaRequest {
  [key: string]: any;
}

export interface PasswordLoginRequest extends CaptchaRequest {
  email: string;
  password: string;
}

export interface Token {
  access_token: string;
  refresh_token: string;
  access_expires: string;
  refresh_expires: string;
}

export interface LoginResponse {
  user: User;
  token: Token;
}

export interface TwoFALoginRequest {
  otp: string;
  session_id: string;
}

export interface RefreshTokenRequest {
  refresh_token: string;
}

export interface Capacity {
  total: number;
  used: number;
  storage_pack_total?: number;
}

export const GroupPermission = {
  is_admin: 0,
  is_anonymous: 1,
  share: 2,
  webdav: 3,
  archive_download: 4,
  archive_task: 5,
  webdav_proxy: 6,
  share_download: 7,
  share_free: 8,
  remote_download: 9,
  relocate: 10,
  redirected_source: 11,
  advance_delete: 12,
  select_node: 13,
  set_anonymous_permission: 14,
  set_explicit_user_permission: 15,
  ignore_file_permission: 16,
  unique_direct_link: 17,
  folder_direct_link: 18,
  realname_required: 19,
  realname_share: 20,
  realname_share_download: 21,
  realname_direct_link: 22,
  realname_upload: 23,
  realname_download: 24,
  realname_webdav: 25,
  realname_remote_download: 26,
  ftp: 27,
  ftp_proxy: 28,
  realname_ftp: 29,
  mcp: 30,
  realname_mcp: 31,
};

export interface UserStoragePolicy {
  id: string;
  name: string;
  type: string;
  max_size: number;
}

export interface UserSettings {
  version_retention_enabled: boolean;
  version_retention_ext?: string[];
  version_retention_max?: number;
  passwordless: boolean;
  two_fa_enabled: boolean;
  passkeys?: Passkey[];
  disable_view_sync: boolean;
  share_links_in_profile: ShareLinksInProfileLevel;
  group_expires?: string;
  /** Id of the group the user currently belongs to. */
  group_users?: number;
  /**
   * Spec the active subscription was bought from. Empty/undefined for
   * subscriptions bought before the field existed or granted by a gift code;
   * the shop treats that as "cannot compare" and falls back to a plain renewal.
   */
  group_sku?: string;
  oauth_grants?: OAuthGrant[];
  open_id?: OpenIDLink[];
  login_activity?: LoginActivity[];
  storage_packs?: import("./dashboard").StoragePack[];
  credit?: number;
}

export interface LoginActivity {
  webdav?: boolean;
  login_with?: string;
  passkey?: string;
  open_id_provider?: number;
  success: boolean;
  browser?: string;
  os?: string;
  device?: string;
  ip?: string;
  created_at: string;
}

export interface OpenIDLink {
  id?: number;
  provider: number;
  sub?: string;
  email?: string;
  name?: string;
  avatar?: string;
  linked_at?: string;
}

export interface OAuthGrant {
  client_id: string;
  client_name: string;
  client_logo: string;
  scopes?: string[];
  last_used_at?: string;
}

export interface SSOStatus {
  enabled: boolean;
  name: string;
  provider_id?: number;
  login_url?: string;
  linked?: boolean;
  provider?: string;
  email?: string;
  avatar?: string;
  direct_sso?: string;
}

export interface PatchUserSetting {
  nick?: string;
  language?: string;
  preferred_theme?: string;
  version_retention_enabled?: boolean;
  version_retention_ext?: string[];
  version_retention_max?: number;
  current_password?: string;
  new_password?: string;
  two_fa_enabled?: boolean;
  two_fa_code?: string;
  disable_view_sync?: boolean;
  share_links_in_profile?: ShareLinksInProfileLevel;
  group_expires?: boolean;
}

export interface PasskeyCredentialOption {
  publicKey: {
    rp: {
      name: string;
      id: string;
    };
    user: {
      name: string;
      displayName: string;
      id: string;
    };
    challenge: string;
    pubKeyCredParams: {
      type: "public-key";
      alg: number;
    }[];
    timeout: number;
    excludeCredentials: {
      type: "public-key";
      id: string;
    }[];
    authenticatorSelection: {
      requireResidentKey: boolean;
      userVerification: UserVerificationRequirement;
    };
  };
}

export interface PasskeyCredentialLoginOption {
  publicKey: {
    challenge: string;
    timeout: number;
    rpId: string;
  };
}

export interface PreparePasskeyLoginResponse {
  options: PasskeyCredentialLoginOption;
  session_id: string;
}

export interface FinishPasskeyRegistrationService {
  response: string;
  name: string;
  ua: string;
}

export interface Passkey {
  id: string;
  name: string;
  created_at: string;
  used_at: string;
}

export interface FinishPasskeyLoginService {
  response: string;
  session_id: string;
}

export interface SignUpService extends CaptchaRequest {
  email: string;
  password: string;
  language: string;
  /** Optional referral code from the promotion program; ignored when invalid. */
  referral_code?: string;
}

export interface SendResetEmailService extends CaptchaRequest {
  email: string;
}

export interface ResetPasswordService {
  password: string;
  secret: string;
}

export enum ShareLinksInProfileLevel {
  public_share_only = "",
  all_share = "all_share",
  hide_share = "hide_share",
}

export interface AppRegistration {
  id: string;
  name: string;
  homepage_url?: string;
  description?: string;
  consented_scopes?: string[];
  icon?: string;
}

export interface GrantService {
  client_id: string;
  response_type: string;
  redirect_uri: string;
  state: string;
  scope: string;
  code_challenge?: string;
  code_challenge_method?: string;
}

export interface GrantResponse {
  code?: string;
  error?: string;
  state: string;
}
