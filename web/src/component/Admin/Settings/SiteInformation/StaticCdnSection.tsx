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

interface CdnDomain {
  domain: string;
  enabled: boolean;
  fallback: string;
}

const COLUMN_WIDTHS = { domain: 220, fallback: 360, enabled: 90, action: 56 };
const TABLE_MIN_WIDTH = Object.values(COLUMN_WIDTHS).reduce((a, b) => a + b, 0);

const emptyDomain = (): CdnDomain => ({ domain: "", enabled: true, fallback: "" });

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

const StaticCdnSection = () => {
  const { t } = useTranslation("dashboard");
  const { values, setSettings } = useContext(SettingContext);

  const domains = useMemo<CdnDomain[]>(() => {
    try {
      const parsed = JSON.parse(values.static_cdn_domains || "[]");
      return Array.isArray(parsed) ? parsed : [];
    } catch {
      return [];
    }
  }, [values.static_cdn_domains]);

  // The acceleration host must never be a site URL: the fail-closed 302 would
  // otherwise capture the whole site and usually redirect it to itself.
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
    (next: CdnDomain[]) => setSettings({ static_cdn_domains: JSON.stringify(next) }),
    [setSettings],
  );

  const updateRow = useCallback(
    (index: number, patch: Partial<CdnDomain>) => {
      const next = domains.map((d, i) => (i === index ? { ...d, ...patch } : d));
      persist(next);
    },
    [domains, persist],
  );

  const addRow = useCallback(() => persist([...domains, emptyDomain()]), [domains, persist]);

  const removeRow = useCallback(
    (index: number) => persist(domains.filter((_, i) => i !== index)),
    [domains, persist],
  );

  return (
    <>
      <Typography variant="h6" gutterBottom>
        {t("settings.staticCdnTitle")}
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        {t("settings.staticCdnDes")}
      </Typography>
      <FormControlLabel
        sx={{ mb: 2 }}
        control={
          <Switch
            checked={isTrueVal(values.static_cdn_enabled)}
            onChange={(e) => setSettings({ static_cdn_enabled: e.target.checked ? "1" : "0" })}
          />
        }
        label={t("settings.staticCdnEnable")}
      />
      <StyledTableContainerPaper>
        <Box sx={{ overflowX: "auto" }}>
          <Table sx={{ minWidth: TABLE_MIN_WIDTH, tableLayout: "fixed" }} size="small">
            <TableHead>
              <TableRow>
                <NoWrapTableCell sx={{ width: COLUMN_WIDTHS.domain }}>
                  {t("settings.staticCdnDomain")}
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ width: COLUMN_WIDTHS.fallback }}>
                  {t("settings.staticCdnFallback")}
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ width: COLUMN_WIDTHS.enabled }}>
                  {t("settings.staticCdnEnabled")}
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
                      {/* A Tooltip is used instead of helperText on purpose:
                          helperText wraps and would stretch the row, which is
                          exactly what the fixed table layout must avoid. */}
                      <Tooltip
                        title={domainConflict ? t("settings.staticCdnConflict") : ""}
                        disableHoverListener={!domainConflict}
                        arrow
                      >
                        <DenseFilledTextField
                          fullWidth
                          size="small"
                          value={domain.domain}
                          placeholder="cdn.example.com"
                          error={domainConflict}
                          inputProps={{ pattern: "[a-zA-Z0-9.-]+" }}
                          onChange={(e) => updateRow(index, { domain: e.target.value })}
                        />
                      </Tooltip>
                    </NoWrapCell>
                    <NoWrapCell>
                      <Tooltip
                        title={fallbackConflict ? t("settings.staticCdnFallbackConflict") : ""}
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
                        inputProps={{ "aria-label": t("settings.staticCdnEnabled") }}
                      />
                    </NoWrapCell>
                    <NoWrapCell align="right">
                      <Tooltip title={t("settings.staticCdnRemove")}>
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
                  <TableCell colSpan={4} align="center">
                    <Typography variant="body2" color="text.secondary" sx={{ py: 1 }}>
                      {t("settings.staticCdnEmpty")}
                    </Typography>
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </Box>
      </StyledTableContainerPaper>
      <SecondaryButton sx={{ mt: 2 }} startIcon={<Add />} onClick={addRow}>
        {t("settings.staticCdnAdd")}
      </SecondaryButton>
      <Typography variant="body2" color="text.secondary" sx={{ mt: 2 }}>
        {t("settings.staticCdnHint")}
      </Typography>
    </>
  );
};

export default StaticCdnSection;
