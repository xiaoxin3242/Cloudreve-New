import { Box, FormControlLabel, Switch, Tooltip, Typography } from "@mui/material";
import { useCallback, useContext, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { isTrueVal } from "../../../../session/utils.ts";
import { DenseFilledTextField } from "../../../Common/StyledComponents.tsx";
import { SettingContext } from "../SettingWrapper.tsx";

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

const DavEndpointSection = () => {
  const { t } = useTranslation("dashboard");
  const { values, setSettings } = useContext(SettingContext);

  const enabled = isTrueVal(values.dav_endpoint_default_enabled);
  const redirect = values.dav_endpoint_redirect ?? "";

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

  const redirectConflict = useMemo(() => {
    const host = bareHost(redirect);
    return !!host && siteHosts.has(host);
  }, [redirect, siteHosts]);

  const persistRedirect = useCallback(
    (next: string) => setSettings({ dav_endpoint_redirect: next }),
    [setSettings],
  );

  return (
    <>
      <Typography variant="h6" gutterBottom>
        {t("settings.davEndpointTitle")}
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        {t("settings.davEndpointDes")}
      </Typography>
      <FormControlLabel
        sx={{ mb: 2 }}
        control={
          <Switch
            checked={enabled}
            onChange={(e) => setSettings({ dav_endpoint_default_enabled: e.target.checked ? "1" : "0" })}
          />
        }
        label={t("settings.davEndpointEnableDefault")}
      />
      {!enabled && (
        <Box sx={{ maxWidth: 520 }}>
          <Tooltip
            title={redirectConflict ? t("settings.davEndpointConflict") : ""}
            disableHoverListener={!redirectConflict}
            arrow
          >
            <DenseFilledTextField
              fullWidth
              size="small"
              type="url"
              value={redirect}
              error={redirectConflict}
              placeholder="https://webdav-ca.example.com"
              label={t("settings.davEndpointRedirect")}
              onChange={(e) => persistRedirect(e.target.value)}
            />
          </Tooltip>
          <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
            {t("settings.davEndpointHint")}
          </Typography>
        </Box>
      )}
    </>
  );
};

export default DavEndpointSection;
