import {
  Box,
  FormControlLabel,
  IconButton,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
} from "@mui/material";
import { useCallback, useContext, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { isTrueVal } from "../../../../session/utils.ts";
import {
  DenseFilledTextField,
  NoWrapCell,
  NoWrapTableCell,
  SecondaryButton,
  StyledTableContainerPaper,
} from "../../../Common/StyledComponents.tsx";
import Add from "../../../Icons/Add.tsx";
import Delete from "../../../Icons/Delete.tsx";
import { SettingContext } from "../SettingWrapper.tsx";

interface McpNode {
  name: string;
  domain: string;
  enabled: boolean;
  fallback: string;
}

const COLUMN_WIDTHS = { name: 160, domain: 200, fallback: 320, enabled: 90, action: 56 };
const TABLE_MIN_WIDTH = Object.values(COLUMN_WIDTHS).reduce((a, b) => a + b, 0);

const emptyNode = (): McpNode => ({ name: "", domain: "", enabled: true, fallback: "" });

// Mirrors the server-side validation so the admin sees a conflict before
// saving. The server still enforces it: this is a hint, not the gate.
const bareHost = (value: string): string => {
  const trimmed = value.trim().toLowerCase();
  if (!trimmed) {
    return "";
  }
  try {
    const parsed = new URL(trimmed.includes("://") ? trimmed : `https://${trimmed}`);
    return parsed.hostname;
  } catch {
    return "";
  }
};

// Dedicated MCP endpoint hosts, mirroring StaticCdnSection: each custom host
// only serves /api/v4/mcp, everything else is 302'd to its fallback. The
// main-site endpoint can additionally be switched off entirely.
const McpDomainSection = () => {
  const { t } = useTranslation("dashboard");
  const { values, setSettings } = useContext(SettingContext);

  const domains = useMemo<McpNode[]>(() => {
    try {
      const parsed = JSON.parse(values.mcp_endpoint_domains || "[]");
      return Array.isArray(parsed) ? parsed : [];
    } catch {
      return [];
    }
  }, [values.mcp_endpoint_domains]);

  // The main-site endpoint stays enabled unless the operator has explicitly
  // turned it off; an unset value (fresh deployment before first save) means
  // enabled, matching the backend's default of "1".
  const defaultEnabled = values.mcp_endpoint_default_enabled === undefined
    ? true
    : isTrueVal(values.mcp_endpoint_default_enabled);

  const siteHosts = useMemo(() => {
    const hosts = new Set<string>();
    (values.siteURL || "").split(",").forEach((url) => {
      const host = bareHost(url);
      if (host) {
        hosts.add(host);
      }
    });
    return hosts;
  }, [values.siteURL]);

  const cdnHosts = useMemo(() => {
    const hosts = new Set<string>();
    domains.forEach((d) => {
      const host = bareHost(d.domain);
      if (host) {
        hosts.add(host);
      }
    });
    return hosts;
  }, [domains]);

  const persist = useCallback(
    (next: McpNode[]) => setSettings({ mcp_endpoint_domains: JSON.stringify(next) }),
    [setSettings],
  );

  const updateRow = useCallback(
    (index: number, patch: Partial<McpNode>) => {
      const next = domains.map((d, i) => (i === index ? { ...d, ...patch } : d));
      persist(next);
    },
    [domains, persist],
  );

  const addRow = useCallback(() => persist([...domains, emptyNode()]), [domains, persist]);

  const removeRow = useCallback(
    (index: number) => persist(domains.filter((_, i) => i !== index)),
    [domains, persist],
  );

  return (
    <>
      <Typography variant="h6" gutterBottom>
        {t("settings.mcpDomainTitle")}
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        {t("settings.mcpDomainDes")}
      </Typography>
      <FormControlLabel
        sx={{ mb: 2 }}
        control={
          <Switch
            checked={defaultEnabled}
            onChange={(e) => setSettings({ mcp_endpoint_default_enabled: e.target.checked ? "1" : "0" })}
          />
        }
        label={t("settings.mcpDomainEnableDefault")}
      />
      <StyledTableContainerPaper>
        <Box sx={{ overflowX: "auto" }}>
          <Table sx={{ minWidth: TABLE_MIN_WIDTH, tableLayout: "fixed" }} size="small">
            <TableHead>
              <TableRow>
                <NoWrapTableCell sx={{ width: COLUMN_WIDTHS.name }}>
                  {t("settings.mcpDomainName")}
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ width: COLUMN_WIDTHS.domain }}>
                  {t("settings.mcpDomainDomain")}
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ width: COLUMN_WIDTHS.fallback }}>
                  {t("settings.mcpDomainFallback")}
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ width: COLUMN_WIDTHS.enabled }}>
                  {t("settings.mcpDomainEnabled")}
                </NoWrapTableCell>
                <TableCell sx={{ width: COLUMN_WIDTHS.action }} align="right" />
              </TableRow>
            </TableHead>
            <TableBody>
              {domains.map((domain, index) => {
                const domainHost = bareHost(domain.domain);
                const domainConflict = !!domainHost && siteHosts.has(domainHost);
                const fallbackHost = bareHost(domain.fallback);
                const fallbackConflict = !!fallbackHost && cdnHosts.has(fallbackHost);
                return (
                  <TableRow key={index} hover>
                    <NoWrapCell>
                      <DenseFilledTextField
                        fullWidth
                        size="small"
                        value={domain.name ?? ""}
                        placeholder="加拿大1Gbps"
                        onChange={(e) => updateRow(index, { name: e.target.value })}
                      />
                    </NoWrapCell>
                    <NoWrapCell>
                      {/* A Tooltip is used instead of helperText on purpose:
                          helperText wraps and would stretch the row, which is
                          exactly what the fixed table layout must avoid. */}
                      <Tooltip
                        title={domainConflict ? t("settings.mcpDomainConflict") : ""}
                        disableHoverListener={!domainConflict}
                        arrow
                      >
                        <DenseFilledTextField
                          fullWidth
                          size="small"
                          value={domain.domain}
                          placeholder="mcp.example.com"
                          error={domainConflict}
                          inputProps={{ pattern: "[a-zA-Z0-9.-]+" }}
                          onChange={(e) => updateRow(index, { domain: e.target.value })}
                        />
                      </Tooltip>
                    </NoWrapCell>
                    <NoWrapCell>
                      <Tooltip
                        title={fallbackConflict ? t("settings.mcpDomainFallbackConflict") : ""}
                        disableHoverListener={!fallbackConflict}
                        arrow
                      >
                        <DenseFilledTextField
                          fullWidth
                          size="small"
                          required
                          type="url"
                          value={domain.fallback}
                          placeholder="https://www.example.com"
                          error={fallbackConflict}
                          onChange={(e) => updateRow(index, { fallback: e.target.value })}
                        />
                      </Tooltip>
                    </NoWrapCell>
                    <NoWrapCell align="center">
                      <Switch
                        size="small"
                        checked={domain.enabled}
                        onChange={(e) => updateRow(index, { enabled: e.target.checked })}
                        inputProps={{ "aria-label": t("settings.mcpDomainEnabled") }}
                      />
                    </NoWrapCell>
                    <NoWrapCell align="right">
                      <Tooltip title={t("settings.mcpDomainRemove")}>
                        <IconButton size="small" color="error" onClick={() => removeRow(index)}>
                          <Delete />
                        </IconButton>
                      </Tooltip>
                    </NoWrapCell>
                  </TableRow>
                );
              })}
              {domains.length === 0 && (
                <TableRow>
                  <TableCell colSpan={5} align="center">
                    <Typography variant="body2" color="text.secondary" sx={{ py: 1 }}>
                      {t("settings.mcpDomainEmpty")}
                    </Typography>
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </Box>
      </StyledTableContainerPaper>
      <SecondaryButton sx={{ mt: 2 }} startIcon={<Add />} onClick={addRow}>
        {t("settings.mcpDomainAdd")}
      </SecondaryButton>
      <Typography variant="body2" color="text.secondary" sx={{ mt: 2 }}>
        {t("settings.mcpDomainHint")}
      </Typography>
    </>
  );
};

export default McpDomainSection;
