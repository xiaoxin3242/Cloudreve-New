import { useAppSelector } from "../redux/hooks.ts";

/**
 * In-app "learn more" link topics.
 *
 * Every one of these used to be a literal https://docs.cloudreve.org/... in the
 * component that renders the help icon, which meant a self-hosted instance
 * always sent its admins to upstream's documentation — often describing a UI
 * that does not match what they are looking at. Operators can now override each
 * topic separately (admin → settings → site information), because the topics
 * point at genuinely different pages and a single global URL cannot serve them.
 *
 * The key strings must stay in sync with setting.HelpDocTopic on the backend;
 * the topics are the wire format between them.
 */
export type HelpDocTopic =
  | "gateway"
  | "mcp"
  | "fulltext_search"
  | "file_encryption"
  | "master_key"
  | "wopi"
  | "remote_download"
  | "slave_node"
  | "thumbnails"
  | "media_meta"
  | "oidc"
  | "custom_payment"
  | "storage_compare";

/**
 * Upstream documentation page per topic. Used when the backend response is not
 * loaded yet (or is an older server that does not send help_docs_url at all),
 * so a help icon never renders with an empty href.
 */
export const defaultHelpDocs: Record<HelpDocTopic, string> = {
  gateway: "https://docs.cloudreve.org",
  // MCP is a feature of this fork, so upstream has no dedicated page. The docs
  // root keeps the icon useful until an operator sets a real guide above.
  mcp: "https://docs.cloudreve.org",
  fulltext_search: "https://docs.cloudreve.org/usage/search/fts",
  file_encryption: "https://docs.cloudreve.org/usage/file-encryption",
  master_key: "https://docs.cloudreve.org/usage/file-encryption#rotate-master-encryption-key",
  wopi: "https://docs.cloudreve.org/usage/wopi",
  remote_download: "https://docs.cloudreve.org/usage/remote-download",
  slave_node: "https://docs.cloudreve.org/usage/slave-node",
  thumbnails: "https://docs.cloudreve.org/usage/thumbnails",
  media_meta: "https://docs.cloudreve.org/usage/media-meta",
  oidc: "https://docs.cloudreve.org/usage/oidc",
  custom_payment: "https://docs.cloudreve.org/payment/custom",
  storage_compare: "https://docs.cloudreve.org/usage/storage/",
};

/**
 * useHelpDoc returns the resolved URL for one help topic: the operator's
 * override when configured, otherwise upstream's page.
 */
export const useHelpDoc = (topic: HelpDocTopic): string => {
  const resolved = useAppSelector((state) => state.siteConfig.basic.config.help_docs_url);
  return resolved?.[topic] || defaultHelpDocs[topic];
};

/** Non-hook variant for code paths that already hold the resolved map. */
export const resolveHelpDoc = (
  resolved: Partial<Record<HelpDocTopic, string>> | undefined,
  topic: HelpDocTopic,
): string => resolved?.[topic] || defaultHelpDocs[topic];
