import { Alert, Box, Button, Chip, CircularProgress, DialogContent, MenuItem, Stack, TextField, Typography } from "@mui/material";
import { LoadingButton } from "@mui/lab";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSnackbar } from "notistack";
import {
  refundCancelRequest,
  refundCreateRequest,
  refundDeleteQRCode,
  refundListOrders,
  refundListQRCodes,
  refundQRCodePreview,
  refundUploadQRCode,
  RefundChannel,
  RefundOrderView,
  RefundOrdersResponse,
  RefundQRCode,
} from "../../../api/refund.ts";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { formatPrice } from "../../../util/index.ts";
import { sanitizeHtml } from "../../../util/sanitizeHtml.ts";
import SessionManager from "../../../session";
import DraggableDialog from "../../Dialogs/DraggableDialog.tsx";
import { DefaultCloseAction } from "../../Common/Snackbar/snackbar.tsx";
import QRCodePreview from "../../Common/QRCodePreview.tsx";

const REFUND_STATUS_KEYS: Record<string, string> = {
  pending: "application:refund.statusPending",
  approved: "application:refund.statusApproved",
  rejected: "application:refund.statusRejected",
  canceled: "application:refund.statusCanceled",
};

const STATUS_COLORS: Record<string, "warning" | "success" | "error" | "default"> = {
  pending: "warning",
  approved: "success",
  rejected: "error",
  canceled: "default",
};

const OrdersPanel = () => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const { enqueueSnackbar } = useSnackbar();
  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<RefundOrdersResponse>();
  const [refundTarget, setRefundTarget] = useState<RefundOrderView>();
  const loadSeq = useRef(0);
  // The shop page is reachable for guests; show a login hint instead of a
  // failed API call snackbar.
  const loggedIn = useMemo(() => !!SessionManager.currentLoginOrNull(), []);

  const load = useCallback(() => {
    if (!SessionManager.currentLoginOrNull()) {
      setLoading(false);
      return;
    }
    const seq = ++loadSeq.current;
    setLoading(true);
    dispatch(refundListOrders())
      .then((res) => {
        // Guard against a stale response arriving after a newer refresh.
        if (seq === loadSeq.current) setData(res);
      })
      .finally(() => {
        if (seq === loadSeq.current) setLoading(false);
      });
  }, [dispatch]);

  useEffect(() => {
    load();
  }, [load]);

  // "||" (not "??"): points-settled orders carry an empty price_mark.
  const currencyMark = data?.orders?.[0]?.payment?.price_mark || "¥";
  const currencyUnit =
    Number(useAppSelector((state) => state.siteConfig.vas?.config?.payment?.currency_unit)) || 100;

  return (
    <Box sx={{ mt: 2 }}>
      {data?.notice ? (
        <Box
          sx={{
            border: "1px solid",
            borderColor: "divider",
            borderRadius: 1.5,
            p: 1.5,
            mb: 2,
            fontSize: "0.85rem",
            wordBreak: "break-word",
            "& img": { maxWidth: "100%" },
          }}
          dangerouslySetInnerHTML={{ __html: sanitizeHtml(data.notice) }}
        />
      ) : null}
      {loading ? (
        <Box sx={{ py: 6, textAlign: "center" }}>
          <CircularProgress size={28} />
        </Box>
      ) : !loggedIn ? (
        <Typography color="text.secondary" sx={{ py: 4, textAlign: "center" }}>
          {t("application:login.pleaseLogin")}
        </Typography>
      ) : !data?.enabled ? (
        <Typography color="text.secondary" sx={{ py: 4, textAlign: "center" }}>
          {t("application:refund.disabled")}
        </Typography>
      ) : data.orders.length === 0 ? (
        <Typography color="text.secondary" sx={{ py: 4, textAlign: "center" }}>
          {t("application:refund.noOrders")}
        </Typography>
      ) : (
        <Stack spacing={1.5}>
          {data.orders.map((order) => (
            <OrderRow
              key={order.payment.id}
              order={order}
              currencyMark={currencyMark}
              currencyUnit={currencyUnit}
              onRefund={() => setRefundTarget(order)}
              onRefunded={load}
            />
          ))}
        </Stack>
      )}
      {refundTarget && data && (
        <RefundDialog
          open
          order={refundTarget}
          channels={data.channels}
          terms={data.terms}
          cancelMembership={data.cancel_membership}
          cancelStorage={data.cancel_storage}
          onClose={() => setRefundTarget(undefined)}
          onDone={() => {
            setRefundTarget(undefined);
            enqueueSnackbar({
              variant: "success",
              message: t("application:refund.submitted"),
              action: DefaultCloseAction,
            });
            load();
          }}
        />
      )}
    </Box>
  );
};

const OrderRow = ({
  order,
  currencyMark,
  currencyUnit,
  onRefund,
  onRefunded,
}: {
  order: RefundOrderView;
  currencyMark: string;
  currencyUnit: number;
  onRefund: () => void;
  onRefunded: () => void;
}) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const [canceling, setCanceling] = useState(false);
  const payment = order.payment;
  // 积分单的 amount 是积分数量（单位为 1），不能按货币最小单位（如 100）换算，标记也不该是货币符号。
  const isPoints = payment.provider === "points";
  const priceUnit = isPoints ? 1 : currencyUnit;
  const priceMark = payment.price_mark || (isPoints ? t("application:vas.points") : currencyMark);

  const cancel = () => {
    if (!order.refund_id) return;
    setCanceling(true);
    dispatch(refundCancelRequest(order.refund_id))
      .then(() => onRefunded())
      .finally(() => setCanceling(false));
  };

  return (
    <Box
      sx={{
        border: "1px solid",
        borderColor: "divider",
        borderRadius: 1.5,
        p: 1.5,
        display: "flex",
        alignItems: "center",
        gap: 1.5,
        flexWrap: "wrap",
      }}
    >
      <Box sx={{ flex: "1 1 200px", minWidth: 0 }}>
        <Typography variant="body2" fontWeight={600} noWrap>
          {payment.name}
        </Typography>
        <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
          {payment.trade_no}
        </Typography>
      </Box>
      <Typography variant="body2" sx={{ width: { xs: 80, sm: 110 } }} noWrap>
        {new Date(payment.created_at).toLocaleDateString()}
      </Typography>
      <Typography
        variant="caption"
        color="text.secondary"
        sx={{ display: { xs: "none", sm: "block" }, width: 150 }}
        noWrap
      >
        {new Date(payment.created_at).toLocaleString()}
      </Typography>
      <Typography variant="body2" fontWeight={600} sx={{ width: { xs: 80, sm: 90 } }}>
        {formatPrice(priceMark, payment.amount, priceUnit)}
      </Typography>
      <Box sx={{ width: 110 }}>
        {order.refund_status ? (
          <Chip
            size="small"
            color={STATUS_COLORS[order.refund_status] ?? "default"}
            label={t(REFUND_STATUS_KEYS[order.refund_status] ?? "application:refund.statusPending")}
          />
        ) : null}
      </Box>
      <Box sx={{ ml: "auto", display: "flex", gap: 1 }}>
        {order.refund_status === "pending" && order.refund_id ? (
          <LoadingButton size="small" variant="outlined" loading={canceling} onClick={cancel}>
            {t("application:refund.cancelRequest")}
          </LoadingButton>
        ) : null}
        {!order.refund_status && order.calc_eligible ? (
          <Button size="small" variant="contained" onClick={onRefund}>
            {t("application:refund.requestRefund")}
          </Button>
        ) : null}
        {!order.refund_status && !order.calc_eligible ? (
          <Typography variant="caption" color="text.secondary" sx={{ maxWidth: 180 }}>
            {order.calc_reason ? t("application:refund.notEligible", { reason: t("application:refund.reason." + order.calc_reason, { defaultValue: order.calc_reason }) }) : ""}
          </Typography>
        ) : null}
        {order.refund_status === "rejected" ? (
          <Typography variant="caption" color="error" sx={{ maxWidth: 200 }}>
            {order.refund_reason}
          </Typography>
        ) : null}
      </Box>
    </Box>
  );
};

const RefundDialog = ({
  open,
  order,
  channels,
  terms,
  cancelMembership,
  cancelStorage,
  onClose,
  onDone,
}: {
  open: boolean;
  order: RefundOrderView;
  channels: RefundChannel[];
  terms?: string;
  cancelMembership: boolean;
  cancelStorage: boolean;
  onClose: () => void;
  onDone: () => void;
}) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const { enqueueSnackbar } = useSnackbar();
  const currencyUnit =
    Number(useAppSelector((state) => state.siteConfig.vas?.config?.payment?.currency_unit)) || 100;
  const [channelID, setChannelID] = useState(channels[0]?.id ?? "");
  const [accountInfo, setAccountInfo] = useState("");
  const [note, setNote] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [uploading, setUploading] = useState(false);
  const loadQRCodeUrl = useCallback(
    (id: number) =>
      dispatch(refundQRCodePreview(id)).then((res) =>
        res?.url ? { url: res.url, expires: res.expires } : undefined,
      ),
    [dispatch],
  );
  const [codes, setCodes] = useState<RefundQRCode[]>();
  const [maxSize, setMaxSize] = useState<number>();
  const [selectedCode, setSelectedCode] = useState<RefundQRCode>();
  const [uploadSource, setUploadSource] = useState<"local" | "existing">("local");
  const fileRef = useRef<HTMLInputElement>(null);
  const isPoints = order.payment.provider === "points";
  const channel = channels.find((ch) => ch.id === channelID);

  useEffect(() => {
    if (open && uploadSource === "existing") {
      dispatch(refundListQRCodes()).then((res) => { setCodes(res?.codes ?? []); setMaxSize(res?.max_size); });
    }
  }, [dispatch, open, uploadSource]);

  const upload = (file: File) => {
    if (file.type !== "image/png" && file.type !== "image/jpeg") {
      enqueueSnackbar({
        variant: "error",
        message: t("application:refund.qrcodeFormat"),
        action: DefaultCloseAction,
      });
      return;
    }
    if (maxSize && file.size > maxSize) {
      enqueueSnackbar({
        variant: "error",
        message: t("application:refund.qrcodeTooLarge"),
        action: DefaultCloseAction,
      });
      return;
    }
    setUploading(true);
    dispatch(refundUploadQRCode(file))
      .then((code) => {
        setSelectedCode(code);
        enqueueSnackbar({ variant: "success", message: t("application:refund.qrcodeUploaded"), action: DefaultCloseAction });
        dispatch(refundListQRCodes()).then((res) => { setCodes(res?.codes ?? []); setMaxSize(res?.max_size); });
        setUploadSource("existing");
      })
      .finally(() => setUploading(false));
  };

  const deleteCode = (id: number) => {
    dispatch(refundDeleteQRCode(id)).then(() => {
      dispatch(refundListQRCodes()).then((res) => {
        setCodes(res?.codes ?? []);
        setSelectedCode(undefined);
      });
    });
  };

  const submit = () => {
    setSubmitting(true);
    dispatch(
      refundCreateRequest({
        payment_id: order.payment.id,
        channel_id: isPoints ? undefined : channelID,
        account_info: isPoints ? undefined : accountInfo,
        qrcode_id: isPoints ? undefined : selectedCode?.id,
        note,
      }),
    )
      .then(() => onDone())
      .finally(() => setSubmitting(false));
  };

  const canSubmit = isPoints || (channel?.method === "account" ? !!accountInfo : !!selectedCode);

  return (
    <DraggableDialog
      title={t("application:refund.dialogTitle", { name: order.payment.name })}
      hideOk
      dialogProps={{ open, onClose, fullWidth: true, maxWidth: "sm" }}
    >
      <DialogContent sx={{ px: 3, pb: 2 }}>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {!isPoints ? (
            <Typography variant="body2" color="text.secondary">
              {t("application:refund.estimatedRefund")}:{" "}
              <Typography component="span" fontWeight={600} color="primary">
                {formatPrice(order.payment.price_mark, order.calc_amount, currencyUnit)}
              </Typography>
            </Typography>
          ) : null}
          {terms ? (
            <Box
              sx={{
                border: "1px solid",
                borderColor: "divider",
                borderRadius: 1.5,
                p: 1.5,
                fontSize: "0.85rem",
                wordBreak: "break-word",
                "& img": { maxWidth: "100%" },
              }}
              dangerouslySetInnerHTML={{ __html: sanitizeHtml(terms) }}
            />
          ) : null}
          {!cancelMembership && !cancelStorage ? (
            <Alert severity="info">{t("application:refund.keepNotice")}</Alert>
          ) : (
            <Alert severity="info">
              {t("application:refund.cancelNotice", {
                what: [cancelMembership ? t("application:refund.membership") : null, cancelStorage ? t("application:refund.storage") : null]
                  .filter(Boolean)
                  .join(" / "),
              })}
            </Alert>
          )}

          {isPoints ? (
            <Typography variant="body2">{t("application:refund.pointsRefund")}</Typography>
          ) : (
            <>
              {channels.length === 0 ? (
                <Alert severity="warning">{t("application:refund.noChannels")}</Alert>
              ) : (
                <TextField
                  select
                  label={t("application:refund.channel")}
                  value={channelID}
                  onChange={(e) => {
                    setChannelID(e.target.value);
                    setSelectedCode(undefined);
                    setAccountInfo("");
                  }}
                  fullWidth
                >
                {channels.map((ch) => (
                  <MenuItem key={ch.id} value={ch.id}>
                    {ch.name}
                  </MenuItem>
                ))}
                </TextField>
              )}
              {channel?.method === "qrcode" && (
                <Stack spacing={1}>
                  <Box sx={{ display: "flex", gap: 1, alignItems: "center", flexWrap: "wrap" }}>
                    <Chip
                      label={t("application:refund.uploadLocal")}
                      color={uploadSource === "local" ? "primary" : "default"}
                      onClick={() => setUploadSource("local")}
                      variant={uploadSource === "local" ? "filled" : "outlined"}
                    />
                    <Chip
                      label={t("application:refund.useExisting")}
                      color={uploadSource === "existing" ? "primary" : "default"}
                      onClick={() => setUploadSource("existing")}
                      variant={uploadSource === "existing" ? "filled" : "outlined"}
                    />
                  </Box>
                  {uploadSource === "local" ? (
                    <Stack spacing={1}>
                      <input
                        ref={fileRef}
                        type="file"
                        accept="image/png,image/jpeg"
                        hidden
                        onChange={(e) => {
                          const file = e.target.files?.[0];
                          if (file) upload(file);
                          e.target.value = "";
                        }}
                      />
                      <LoadingButton
                        variant="outlined"
                        loading={uploading}
                        onClick={() => fileRef.current?.click()}
                      >
                        {t("application:refund.pickImage")}
                      </LoadingButton>
                      {selectedCode ? (
                        <Typography variant="caption" color="success.main">
                          {t("application:refund.qrcodeReady", { path: selectedCode.path })}
                          {" "}
                          {t("application:refund.qrcodeClickToZoom")}
                        </Typography>
                      ) : null}
                    </Stack>
                  ) : (
                    <Stack spacing={1}>
                      {codes === undefined ? (
                        <CircularProgress size={22} sx={{ mx: "auto" }} />
                      ) : codes.length === 0 ? (
                        <Typography variant="caption" color="text.secondary">
                          {t("application:refund.noExistingQrcode")}
                        </Typography>
                      ) : (
                        <Box sx={{ display: "flex", flexWrap: "wrap", gap: 1 }}>
                          {codes.map((code) => (
                            <Box
                              key={code.id}
                              onClick={() => setSelectedCode(code)}
                              sx={{
                                border: "1px solid",
                                borderColor: selectedCode?.id === code.id ? "primary.main" : "divider",
                                borderRadius: 1.5,
                                p: 1,
                                textAlign: "center",
                                cursor: "pointer",
                                width: 156,
                                display: "flex",
                                flexDirection: "column",
                                alignItems: "center",
                                gap: 0.5,
                              }}
                            >
                              <QRCodePreview id={code.id} loader={loadQRCodeUrl} size={120} caption={code.path} />
                              <Typography variant="caption" noWrap sx={{ display: "block", maxWidth: 140 }}>
                                {code.path.split("/").pop()}
                              </Typography>
                              <Typography variant="caption" color="text.secondary">
                                {new Date(code.created_at).toLocaleDateString()}
                              </Typography>
                            </Box>
                          ))}
                        </Box>
                      )}
                      {codes && codes.length > 0 && selectedCode ? (
                        <Button size="small" color="error" onClick={() => deleteCode(selectedCode.id)}>
                          {t("application:refund.deleteQrcode")}
                        </Button>
                      ) : null}
                    </Stack>
                  )}
                </Stack>
              )}
              {channel?.method === "account" && (
                <TextField
                  label={channel.placeholder || t("application:refund.accountInfo")}
                  value={accountInfo}
                  onChange={(e) => setAccountInfo(e.target.value)}
                  multiline
                  minRows={2}
                  fullWidth
                />
              )}
              <TextField
                label={t("application:refund.userNote")}
                value={note}
                onChange={(e) => setNote(e.target.value)}
                multiline
                minRows={2}
                fullWidth
              />
            </>
          )}

          <LoadingButton variant="contained" disabled={!canSubmit} loading={submitting} onClick={submit}>
            {t("application:refund.submitRequest")}
          </LoadingButton>
        </Stack>
      </DialogContent>
    </DraggableDialog>
  );
};

export default OrdersPanel;
