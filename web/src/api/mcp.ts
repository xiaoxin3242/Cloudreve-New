// MCP agent token API. The whole feature is gated on the group's `mcp`
// permission bit; when that bit is clear the backend reports enabled: false and
// the UI renders nothing MCP-related at all.

// One folder restriction row. `enabled` lets the owner suspend a single folder
// without deleting it, so its position in the list survives a temporary pause.
export interface AgentRootView {
  path: string;
  enabled: boolean;
}

export interface AgentTokenView {
  id: string;
  // Operator-visible label typed at creation; cosmetic only.
  name?: string;
  created_at: string;
  // Empty means the token never expires.
  expires_at?: string;
  expired: boolean;
  // Paused by the owner. Reversible, unlike expired.
  disabled: boolean;
  scopes: string[];
  roots: AgentRootView[];
}

export interface AgentTokenList {
  enabled: boolean;
  tokens: AgentTokenView[];
  scopes: string[];
  // Absolute URL a client should be pointed at. Equals endpoints[0]?.url,
  // kept as a flat field for older frontends.
  endpoint: string;
  // Every reachable MCP endpoint: the main-site endpoint first (when the
  // administrator has not disabled it), then each enabled dedicated host.
  endpoints: AgentEndpointView[];
}

// One reachable MCP endpoint, rendered like a WebDAV gateway node card.
// Exactly one entry has default: true — the main-site endpoint — the rest are
// operator-configured dedicated nodes.
export interface AgentEndpointView {
  url: string;
  default: boolean;
  // Operator label of a dedicated node; the main-site endpoint has none and
  // the UI renders its own label.
  name?: string;
  // Reachability probe result of a dedicated node; unset for the main-site
  // endpoint (this very instance serves the page, probing it adds nothing).
  available?: boolean;
}

// The server also accepts a bare string for a root, but the UI always sends the
// object form so it can carry the per-folder enabled flag.
export interface AgentRootInput {
  path: string;
  enabled: boolean;
}

export interface CreateAgentTokenService {
  name?: string;
  // 0 means never expires.
  expires_in_days: number;
  scopes?: string[];
  roots?: AgentRootInput[];
}

export interface CreateAgentTokenResponse {
  // Shown exactly once; the UI must not fetch it again.
  token: string;
  token_info: AgentTokenView;
}

export interface UpdateAgentTokenService {
  id: string;
  name?: string;
  expires_in_days?: number;
  disabled?: boolean;
  scopes?: string[];
  roots?: AgentRootInput[];
}

export interface RevokeAgentTokenService {
  id: string;
}
