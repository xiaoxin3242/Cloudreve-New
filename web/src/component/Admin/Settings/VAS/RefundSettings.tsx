import {
  Box,
  Chip,
  DialogContent,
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
  TextField,
  Typography,
} from "@mui/material";
import { LoadingButton } from "@mui/lab";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useAppDispatch, useAppSelector } from "../../../../redux/hooks.ts";
import { isTrueVal } from "../../../../session/utils";
import { DenseFilledTextField, SecondaryButton, StyledTableContainerPaper } from "../../../Common/StyledComponents";
import DraggableDialog from "../../../Dialogs/DraggableDialog";
import Add from "../../../Icons/Add";
import Delete from "../../../Icons/Delete";
import SettingForm from "../../../Pages/Setting/SettingForm";
import { sanitizeHtml } from "../../../../util/sanitizeHtml";
import { refundAdminList, refundAdminResolve } from "../../../../api/refund";

export interface RefundSettingsProps {
  settings: Record<string, string>;
  onChange: (values: Record<string, string>) => void;
  paymentProviders: { id: string; name?: string }[];
}

type Channel = { id: string; name: string; method: "qrcode" | "account"; placeholder?: string };
type Fee = { provider_id: string; fee_percent: number; fee_fixed?: number };

const parse = <T,>(raw: string | undefined, fallback: T): T => {
  try {
    const v = JSON.parse(raw || "");
    return v ?? fallback;
  } catch {
    return fallback;
  }
};

const RefundSettings = ({ settings, onChange, paymentProviders }: RefundSettingsProps) => {
  const { t } = useTranslation("dashboard");
  const dispatch = useAppDispatch();
  // Refund amounts are stored in the currency min unit (e.g. cents); render
  // them in the human currency unit so admins never misread 2850 as 2850 yuan.
  const currencyUnit =
    Number(useAppSelector((state) => state.siteConfig.vas?.config?.payment?.currency_unit)) || 100;
  const priceMark = useAppSelector(
    (state) => state.siteConfig.vas?.config?.payment?.currency_mark ?? "¥",
  );
  const format = (min: number) => `${priceMark}${(min / currencyUnit).toFixed(2)}`;
  const enabled = isTrueVal(settings["vas_refund_enabled"]);
  const calcMode = settings["vas_refund_calc_mode"] || "full";
  const fees = parse<Fee[]>(settings["vas_refund_fees"], []);
  const channels = parse<Channel[]>(settings["vas_refund_channels"], []);
  const [requests, setRequests] = useState<any[]>();
  const [page, setPage] = useState(0);
  const [total, setTotal] = useState(0);
  const pageSize = 50;
  const [statusFilter, setStatusFilter] = useState("");
  const [resolving, setResolving] = useState<any>();
  const [decision, setDecision] = useState<"approve" | "reject">("approve");
  const [amount, setAmount] = useState<number>(0);
  const [reason, setReason] = useState("");

  const set = (key: string, value: string) => onChange({ [key]: value });

  const loadRequests = useCallback(() => {
    dispatch(refundAdminList(page + 1, pageSize, statusFilter || undefined)).then((res) => {
      setRequests(res?.requests ?? []);
      setTotal(res?.pagination?.total_items ?? res?.requests?.length ?? 0);
    });
  }, [page, statusFilter]);

  useEffect(() => {
    loadRequests();
  }, [loadRequests]);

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

  const resolve = () => {
    if (!resolving) return;
    dispatch(
      refundAdminResolve({ id: resolving.id, decision, amount: Math.round(amount * currencyUnit), reason }),
    )
      .then(() => {
        setResolving(undefined);
        loadRequests();
      })
      .finally(() => setResolving(undefined));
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

          <SettingForm title={t("settings.refundMinAmount")} lgWidth={12}>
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
                        <TableCell>{provider.name || provider.id}</TableCell>
                        <TableCell>
                          <DenseFilledTextField
                            value={fee?.fee_percent ?? ""}
                            type="number"
                            inputProps={{ min: 0, max: 99 }}
                            fullWidth
                            onChange={(e) => updateFee(provider.id, { fee_percent: parseInt(e.target.value) || 0 })}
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

          <SettingForm title={t("settings.refundAuditTitle")} lgWidth={12}>
            <Box sx={{ display: "flex", gap: 1, mb: 1.5, alignItems: "center", flexWrap: "wrap" }}>
              {["", "pending", "approved", "rejected"].map((st) => (
                <Chip
                  key={st || "all"}
                  label={st ? t("application:refund.status." + st) : t("settings.refundAuditAll")}
                  color={statusFilter === st ? "primary" : "default"}
                  onClick={() => {
                    setStatusFilter(st);
                    setPage(0);
                  }}
                  variant={statusFilter === st ? "filled" : "outlined"}
                />
              ))}
              <SecondaryButton variant="outlined" onClick={loadRequests}>
                {t("application:refund.refresh")}
              </SecondaryButton>
            </Box>
            <TableContainer component={StyledTableContainerPaper} sx={{ overflowX: "auto" }}>
              <Table size="small" sx={{ minWidth: 640 }}>
                <TableHead>
                  <TableRow>
                    <TableCell>{t("settings.refundAuditPayment")}</TableCell>
                    <TableCell>{t("application:login.email")}</TableCell>
                    <TableCell sx={{ width: 100 }}>{t("settings.refundAuditAmount")}</TableCell>
                    <TableCell sx={{ width: 100 }}>{t("settings.refundAuditStatus")}</TableCell>
                    <TableCell>{t("settings.refundAuditChannel")}</TableCell>
                    <TableCell sx={{ width: 90 }}>{t("settings.actions")}</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {(requests ?? []).map((r) => (
                    <TableRow key={r.id} hover>
                      <TableCell>
                        {r.payment?.name ?? `#${r.payment_id}`}
                        <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
                          {r.payment?.trade_no}
                        </Typography>
                      </TableCell>
                      <TableCell>{r.email}</TableCell>
                      <TableCell>{format(r.amount)}</TableCell>
                      <TableCell>
                        <Chip
                          size="small"
                          label={t("application:refund.status." + r.status)}
                          color={
                            r.status === "approved"
                              ? "success"
                              : r.status === "rejected"
                                ? "error"
                                : r.status === "pending"
                                  ? "warning"
                                  : "default"
                          }
                        />
                      </TableCell>
                      <TableCell>{r.channel_name || "-"}</TableCell>
                      <TableCell>
                        {r.status === "pending" ? (
                          <SecondaryButton
                            variant="text"
                            onClick={() => {
                              setResolving(r);
                              setDecision("approve");
                              setAmount(r.amount / currencyUnit);
                              setReason("");
                            }}
                          >
                            {t("settings.refundAuditReview")}
                          </SecondaryButton>
                        ) : null}
                      </TableCell>
                    </TableRow>
                  ))}
                  {requests && requests.length === 0 && (
                    <TableRow>
                      <TableCell colSpan={6} align="center">
                        <Typography variant="caption" color="text.secondary">
                          {t("application:setting.listEmpty")}
                        </Typography>
                      </TableCell>
                    </TableRow>
                  )}
                </TableBody>
              </Table>
            </TableContainer>
            <Box sx={{ display: "flex", alignItems: "center", justifyContent: "flex-end", gap: 1, mt: 1 }}>
              <Typography variant="caption" color="text.secondary">
                {t("settings.refundAuditTotal", {
                  count: total,
                  page: page + 1,
                  pages: Math.max(1, Math.ceil(total / pageSize)),
                })}
              </Typography>
              <SecondaryButton
                size="small"
                variant="text"
                disabled={page === 0}
                onClick={() => setPage((p) => Math.max(0, p - 1))}
              >
                {"<"}
              </SecondaryButton>
              <SecondaryButton
                size="small"
                variant="text"
                disabled={(page + 1) * pageSize >= total}
                onClick={() => setPage((p) => p + 1)}
              >
                {">"}
              </SecondaryButton>
            </Box>
          </SettingForm>
        </>
      )}

      <DraggableDialog
        title={t("settings.refundAuditReview")}
        showActions
        showCancel
        loading={resolving !== undefined && resolving.id !== undefined ? false : undefined}
        onAccept={resolve}
        dialogProps={{
          open: resolving !== undefined,
          onClose: () => setResolving(undefined),
          fullWidth: true,
          maxWidth: "sm",
        }}
      >
        <DialogContent>
          {resolving && (
            <Box sx={{ display: "flex", flexDirection: "column", gap: 2, mt: 1 }}>
              <Typography variant="body2">
                {t("settings.refundAuditPayment")}: {resolving.payment?.name}（{resolving.payment?.trade_no}）
              </Typography>
              <Typography variant="body2">
                {t("settings.refundAuditUser")}: {resolving.email}
              </Typography>
              {resolving.account_info ? (
                <Typography variant="body2">
                  {t("settings.refundAuditAccount")}: {resolving.account_info}
                </Typography>
              ) : null}
              {resolving.qrcode_path ? (
                <Typography variant="body2">
                  {t("settings.refundAuditQrcode")}: <code>{resolving.qrcode_path}</code>
                </Typography>
              ) : resolving.qrcode_id ? (
                <Typography variant="body2">{t("settings.refundAuditQrcode")}</Typography>
              ) : null}
              {resolving.user_note ? (
                <Typography variant="body2" color="text.secondary">
                  {t("settings.refundAuditUserNote")}: {resolving.user_note}
                </Typography>
              ) : null}
              <DenseFilledTextField
                select
                label={t("settings.refundAuditDecision")}
                value={decision}
                onChange={(e) => setDecision(e.target.value as "approve" | "reject")}
              >
                <MenuItem value="approve">{t("application:refund.status.approved")}</MenuItem>
                <MenuItem value="reject">{t("application:refund.status.rejected")}</MenuItem>
              </DenseFilledTextField>
              {decision === "approve" && (
                <DenseFilledTextField
                  label={`${t("settings.refundAuditAmount")} (${priceMark})`}
                  type="number"
                  value={amount}
                  onChange={(e) => setAmount(parseFloat(e.target.value) || 0)}
                  inputProps={{ step: "0.01", min: 0 }}
                />
              )}
              <DenseFilledTextField
                label={t("settings.refundAuditReason")}
                value={reason}
                multiline
                rows={2}
                onChange={(e) => setReason(e.target.value)}
              />
            </Box>
          )}
        </DialogContent>
      </DraggableDialog>
    </>
  );
};

export default RefundSettings;
