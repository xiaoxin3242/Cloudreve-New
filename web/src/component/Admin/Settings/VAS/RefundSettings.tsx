import {
  Box,
  FormControl,
  FormControlLabel,
  MenuItem,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from "@mui/material";
import { useTranslation } from "react-i18next";
import { useAppSelector } from "../../../../redux/hooks.ts";
import { isTrueVal } from "../../../../session/utils";
import { DenseFilledTextField, SecondaryButton, StyledTableContainerPaper } from "../../../Common/StyledComponents";
import Add from "../../../Icons/Add";
import Delete from "../../../Icons/Delete";
import SettingForm from "../../../Pages/Setting/SettingForm";

export interface RefundSettingsProps {
  settings: Record<string, string>;
  onChange: (values: Record<string, string>) => void;
  paymentProviders: { id: string; name?: string }[];
}

export type Channel = { id: string; name: string; method: "qrcode" | "account"; placeholder?: string };
type Fee = { provider_id: string; fee_percent: number; fee_fixed?: number };

export const parseJson = <T,>(raw: string | undefined, fallback: T): T => {
  try {
    const v = JSON.parse(raw || "");
    return v ?? fallback;
  } catch {
    return fallback;
  }
};

const RefundSettings = ({ settings, onChange, paymentProviders }: RefundSettingsProps) => {
  const { t } = useTranslation("dashboard");
  const priceMark = useAppSelector(
    (state) => state.siteConfig.vas?.config?.payment?.currency_mark ?? "¥",
  );
  const enabled = isTrueVal(settings["vas_refund_enabled"]);
  const calcMode = settings["vas_refund_calc_mode"] || "full";
  const fees = parseJson<Fee[]>(settings["vas_refund_fees"], []);
  const channels = parseJson<Channel[]>(settings["vas_refund_channels"], []);

  const set = (key: string, value: string) => onChange({ [key]: value });

  const updateChannel = (index: number, patch: Partial<Channel>) => {
    const next = channels.map((ch, i) => (i === index ? { ...ch, ...patch } : ch));
    onChange({ vas_refund_channels: JSON.stringify(next) });
  };

  const addChannel = () => {
    onChange({
      vas_refund_channels: JSON.stringify([
        ...channels,
        { id: `channel_${Date.now().toString(36)}`, name: "", method: "account" },
      ]),
    });
  };

  const removeChannel = (index: number) => {
    onChange({ vas_refund_channels: JSON.stringify(channels.filter((_, i) => i !== index)) });
  };

  const updateFee = (providerID: string, patch: Partial<Fee>) => {
    const exists = fees.some((f) => f.provider_id === providerID);
    const next = exists
      ? fees.map((f) => (f.provider_id === providerID ? { ...f, ...patch, provider_id: providerID } : f))
      : [...fees, { provider_id: providerID, fee_percent: 0, fee_fixed: 0, ...patch }];
    onChange({ vas_refund_fees: JSON.stringify(next) });
  };

  return (
    <>
      <SettingForm title={t("settings.refundEnabled")} lgWidth={12}>
        <FormControl>
          <FormControlLabel
            control={<Switch checked={enabled} onChange={(e) => set("vas_refund_enabled", e.target.checked ? "1" : "0")} />}
            label={t("settings.refundEnabledLabel")}
          />
          <Typography variant="caption" color="text.secondary">
            {t("settings.refundEnabledHelp")}
          </Typography>
        </FormControl>
      </SettingForm>
      {enabled && (
        <>
          <SettingForm title={t("settings.refundCalcMode")} lgWidth={12}>
            <FormControl fullWidth>
              <DenseFilledTextField
                select
                value={calcMode}
                onChange={(e) => set("vas_refund_calc_mode", e.target.value)}
              >
                <MenuItem value="full">{t("settings.refundCalcFull")}</MenuItem>
                <MenuItem value="prorated">{t("settings.refundCalcProrated")}</MenuItem>
              </DenseFilledTextField>
            </FormControl>
          </SettingForm>

          <SettingForm title={t("settings.refundMinAmount", { mark: priceMark })} lgWidth={12}>
            <DenseFilledTextField
              value={settings["vas_refund_min_amount"] ?? "1"}
              type="number"
              inputProps={{ min: 0 }}
              helperText={t("settings.refundMinAmountHelp", { mark: priceMark })}
              onChange={(e) => set("vas_refund_min_amount", e.target.value)}
            />
          </SettingForm>

          <SettingForm title={t("settings.refundFees")} lgWidth={12}>
            <TableContainer component={StyledTableContainerPaper} sx={{ overflowX: "auto" }}>
              <Table size="small" sx={{ minWidth: 420 }}>
                <TableHead>
                  <TableRow>
                    <TableCell>{t("settings.refundFeeChannel")}</TableCell>
                    <TableCell sx={{ width: 130 }}>{t("settings.refundFeePercent")}</TableCell>
                    <TableCell sx={{ width: 130 }}>{t("settings.refundFeeFixed")}</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {paymentProviders.map((provider) => {
                    const fee = fees.find((f) => f.provider_id === provider.id);
                    return (
                      <TableRow key={provider.id}>
                        <TableCell sx={{ maxWidth: 220 }}>
                          <Typography noWrap title={provider.name || provider.id}>
                            {provider.name || provider.id}
                          </Typography>
                        </TableCell>
                        <TableCell>
                          <DenseFilledTextField
                            value={fee?.fee_percent ?? ""}
                            type="number"
                            inputProps={{ min: 0, max: 99.9, step: 0.1 }}
                            fullWidth
                            onChange={(e) =>
                              updateFee(provider.id, { fee_percent: parseFloat(e.target.value) || 0 })
                            }
                          />
                        </TableCell>
                        <TableCell>
                          <DenseFilledTextField
                            value={fee?.fee_fixed ?? ""}
                            type="number"
                            inputProps={{ min: 0 }}
                            fullWidth
                            onChange={(e) => updateFee(provider.id, { fee_fixed: parseInt(e.target.value) || 0 })}
                          />
                        </TableCell>
                      </TableRow>
                    );
                  })}
                  {paymentProviders.length === 0 && (
                    <TableRow>
                      <TableCell colSpan={3} align="center">
                        <Typography variant="caption" color="text.secondary">
                          {t("application:setting.listEmpty")}
                        </Typography>
                      </TableCell>
                    </TableRow>
                  )}
                </TableBody>
              </Table>
            </TableContainer>
            <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 1 }}>
              {t("settings.refundFeesHelp")}
            </Typography>
          </SettingForm>

          <SettingForm title={t("settings.refundChannels")} lgWidth={12}>
            <Stack spacing={1.5}>
              {channels.map((ch, index) => (
                <Box key={ch.id} sx={{ display: "flex", gap: 1, flexWrap: "wrap", alignItems: "center" }}>
                  <DenseFilledTextField
                    label={t("settings.refundChannelName")}
                    value={ch.name}
                    sx={{ width: 160 }}
                    onChange={(e) => updateChannel(index, { name: e.target.value })}
                  />
                  <DenseFilledTextField
                    select
                    label={t("settings.refundChannelMethod")}
                    value={ch.method}
                    sx={{ width: 170 }}
                    onChange={(e) => updateChannel(index, { method: e.target.value as Channel["method"] })}
                  >
                    <MenuItem value="qrcode">{t("settings.refundChannelQrcode")}</MenuItem>
                    <MenuItem value="account">{t("settings.refundChannelAccount")}</MenuItem>
                  </DenseFilledTextField>
                  <DenseFilledTextField
                    label={t("settings.refundChannelPlaceholder")}
                    value={ch.placeholder ?? ""}
                    sx={{ flex: "1 1 220px" }}
                    onChange={(e) => updateChannel(index, { placeholder: e.target.value })}
                  />
                  <SecondaryButton variant="text" color="error" startIcon={<Delete />} onClick={() => removeChannel(index)}>
                    {t("common:delete")}
                  </SecondaryButton>
                </Box>
              ))}
              <SecondaryButton variant="contained" startIcon={<Add />} onClick={addChannel}>
                {t("settings.refundAddChannel")}
              </SecondaryButton>
            </Stack>
          </SettingForm>

          <SettingForm title={t("settings.refundCancelTitle")} lgWidth={12}>
            <Stack spacing={1}>
              <FormControlLabel
                control={<Switch checked={isTrueVal(settings["vas_refund_cancel_membership"])} onChange={(e) => set("vas_refund_cancel_membership", e.target.checked ? "1" : "0")} />}
                label={t("settings.refundCancelMembership")}
              />
              <FormControlLabel
                control={<Switch checked={isTrueVal(settings["vas_refund_cancel_storage"])} onChange={(e) => set("vas_refund_cancel_storage", e.target.checked ? "1" : "0")} />}
                label={t("settings.refundCancelStorage")}
              />
              <Typography variant="caption" color="text.secondary">
                {t("settings.refundCancelHelp")}
              </Typography>
            </Stack>
          </SettingForm>

          <SettingForm title={t("settings.refundMails")} lgWidth={12}>
            <Stack spacing={1}>
              <FormControlLabel
                control={<Switch checked={isTrueVal(settings["vas_refund_mail_approved"])} onChange={(e) => set("vas_refund_mail_approved", e.target.checked ? "1" : "0")} />}
                label={t("settings.refundMailApproved")}
              />
              <FormControlLabel
                control={<Switch checked={isTrueVal(settings["vas_refund_mail_rejected"])} onChange={(e) => set("vas_refund_mail_rejected", e.target.checked ? "1" : "0")} />}
                label={t("settings.refundMailRejected")}
              />
              <Typography variant="caption" color="text.secondary">
                {t("settings.refundMailsHelp")}
              </Typography>
            </Stack>
          </SettingForm>

          <SettingForm title={t("settings.refundNoticeHtml")} lgWidth={12}>
            <DenseFilledTextField
              value={settings["vas_refund_notice_html"] ?? ""}
              onChange={(e) => set("vas_refund_notice_html", e.target.value)}
              multiline
              rows={3}
              fullWidth
            />
          </SettingForm>
          <SettingForm title={t("settings.refundTermsHtml")} lgWidth={12}>
            <DenseFilledTextField
              value={settings["vas_refund_terms_html"] ?? ""}
              onChange={(e) => set("vas_refund_terms_html", e.target.value)}
              multiline
              rows={3}
              fullWidth
            />
          </SettingForm>

          <SettingForm title={t("settings.refundQrcodeOwner")} lgWidth={12}>
            <Stack spacing={1}>
              <DenseFilledTextField
                value={settings["vas_refund_qrcode_owner_uid"] ?? "1"}
                type="number"
                inputProps={{ min: 1 }}
                onChange={(e) => set("vas_refund_qrcode_owner_uid", e.target.value)}
              />
              <DenseFilledTextField
                label={t("settings.refundQrcodeFolder")}
                value={settings["vas_refund_qrcode_folder"] ?? "/退款收款码"}
                onChange={(e) => set("vas_refund_qrcode_folder", e.target.value)}
                fullWidth
              />
              <Typography variant="caption" color="text.secondary">
                {t("settings.refundQrcodeOwnerHelp")}
              </Typography>
            </Stack>
          </SettingForm>
          <SettingForm title={t("settings.refundQrcodeMaxSize")} lgWidth={12}>
            <DenseFilledTextField
              value={settings["vas_refund_qrcode_max_size"] ?? "2097152"}
              type="number"
              inputProps={{ min: 1 }}
              onChange={(e) => set("vas_refund_qrcode_max_size", e.target.value)}
            />
          </SettingForm>
          <SettingForm title={t("settings.refundQrcodeMaxPerUser")} lgWidth={12}>
            <DenseFilledTextField
              value={settings["vas_refund_qrcode_max_per_user"] ?? "3"}
              type="number"
              inputProps={{ min: 1, max: 20 }}
              onChange={(e) => set("vas_refund_qrcode_max_per_user", e.target.value)}
            />
          </SettingForm>
        </>
      )}
    </>
  );
};

export default RefundSettings;
