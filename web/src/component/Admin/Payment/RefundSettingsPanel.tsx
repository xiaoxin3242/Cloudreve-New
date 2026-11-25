import { Button, Stack, Typography } from "@mui/material";
import { LoadingButton } from "@mui/lab";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSnackbar } from "notistack";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { getSettings, sendSetSetting } from "../../../api/api.ts";
import { DefaultCloseAction } from "../../Common/Snackbar/snackbar.tsx";
import { SettingSection, SettingSectionContent } from "../Settings/Settings";
import { loadSiteConfig } from "../../../redux/thunks/site.ts";
import RefundSettings from "../Settings/VAS/RefundSettings";

/** All settings keys owned by the refund feature. */
const REFUND_SETTING_KEYS = [
  "vas_refund_enabled",
  "vas_refund_calc_mode",
  "vas_refund_min_amount",
  "vas_refund_fees",
  "vas_refund_channels",
  "vas_refund_cancel_membership",
  "vas_refund_cancel_storage",
  "vas_refund_mail_approved",
  "vas_refund_mail_rejected",
  "vas_refund_notice_html",
  "vas_refund_terms_html",
  "vas_refund_qrcode_owner_uid",
  "vas_refund_qrcode_folder",
  "vas_refund_qrcode_max_size",
  "vas_refund_qrcode_max_per_user",
];

/** Self-contained refund settings panel: loads its own values, saves on demand. */
const RefundSettingsPanel = () => {
  const { t } = useTranslation("dashboard");
  const dispatch = useAppDispatch();
  const { enqueueSnackbar } = useSnackbar();
  const payment = useAppSelector((state) => state.siteConfig.vas?.config?.payment);
  const [values, setValues] = useState<Record<string, string>>({});
  const [dirty, setDirty] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    dispatch(loadSiteConfig("vas"));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dispatch]);

  useEffect(() => {
    setLoading(true);
    dispatch(getSettings({ keys: REFUND_SETTING_KEYS }))
      .then((res) => setValues(res ?? {}))
      .finally(() => setLoading(false));
  }, [dispatch]);

  const onChange = useCallback((patch: Record<string, string>) => {
    setValues((prev) => ({ ...prev, ...patch }));
    setDirty((prev) => ({ ...prev, ...patch }));
  }, []);

  const paymentProviders = useMemo(() => payment?.providers ?? [], [payment]);
  const hasDirty = Object.keys(dirty).length > 0;

  const save = useCallback(() => {
    if (!hasDirty) return;
    setSaving(true);
    dispatch(sendSetSetting({ settings: dirty }))
      .then(() => {
        setDirty({});
        enqueueSnackbar({ variant: "success", message: t("settings.saved"), action: DefaultCloseAction });
      })
      .finally(() => setSaving(false));
  }, [dispatch, dirty, enqueueSnackbar, hasDirty, t]);

  const revert = useCallback(() => {
    setLoading(true);
    dispatch(getSettings({ keys: REFUND_SETTING_KEYS }))
      .then((res) => {
        setValues(res ?? {});
        setDirty({});
      })
      .finally(() => setLoading(false));
  }, [dispatch]);

  if (loading) {
    return (
      <Typography variant="body2" color="text.secondary" sx={{ py: 6, textAlign: "center" }}>
        {t("application:setting.loading")}
      </Typography>
    );
  }

  return (
    <>
      <SettingSection>
        <Typography variant="h6" gutterBottom>
          {t("settings.refundSectionTitle")}
        </Typography>
        <SettingSectionContent>
          <RefundSettings settings={values} onChange={onChange} paymentProviders={paymentProviders} />
        </SettingSectionContent>
      </SettingSection>
      <SettingSection>
        <SettingSectionContent>
          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
            <LoadingButton variant="contained" loading={saving} disabled={!hasDirty} onClick={save}>
              {t("settings.save")}
            </LoadingButton>
            <Button variant="text" disabled={!hasDirty} onClick={revert}>
              {t("settings.revert")}
            </Button>
            {hasDirty && (
              <Typography variant="caption" color="warning.main">
                {t("settings.unsavedChanges")}
              </Typography>
            )}
          </Stack>
        </SettingSectionContent>
      </SettingSection>
    </>
  );
};

export default RefundSettingsPanel;