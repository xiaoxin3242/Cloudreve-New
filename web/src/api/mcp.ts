// MCP agent token API. The whole feature is gated on the group's `mcp`
// permission bit; when that bit is clear the backend reports enabled: false and
// the UI renders nothing MCP-related at all.

export interface AgentTokenView {
  id: string;
  // Operator-visible label typed at creation; cosmetic only.
  name?: string;
  created_at: string;
  // Empty means the token never expires.
  expires_at?: string;
  expired: boolean;
  scopes: string[];
  roots: string[];
}

export interface AgentTokenList {
  enabled: boolean;
  tokens: AgentTokenView[];
  scopes: string[];
  // Absolute URL a client should be pointed at.
  endpoint: string;
}

export interface CreateAgentTokenService {
  name?: string;
  // 0 means never expires.
  expires_in_days: number;
  scopes?: string[];
  roots?: string[];
}

export interface CreateAgentTokenResponse {
  // Shown exactly once; the UI must not fetch it again.
  token: string;
  token_info: AgentTokenView;
}

export interface UpdateAgentTokenService {
  id: string;
  expires_in_days?: number;
  scopes?: string[];
  roots?: string[];
}

export interface RevokeAgentTokenService {
  id: string;
}
