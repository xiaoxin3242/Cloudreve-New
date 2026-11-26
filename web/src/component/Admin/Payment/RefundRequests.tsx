import {
  Box,
  Chip,
  DialogContent,
  MenuItem,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
} from "@mui/material";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { DenseFilledTextField, SecondaryButton, StyledTableContainerPaper } from "../../Common/StyledComponents";
import DraggableDialog from "../../Dialogs/DraggableDialog";
import TablePagination from "../Common/TablePagination";
import { refundAdminList, refundAdminQRCodePreview, refundAdminResolve } from "../../../api/refund";
import QRCodePreview from "../../Common/QRCodePreview";

/** Ellipsis-clamped cell content that never stretches the row height. */
const ClampedText = ({ text, maxWidth }: { text?: string; maxWidth: number }) => (
  <Tooltip title={text || ""} disableHoverListener={!text} enterDelay={400}>
    <Typography noWrap sx={{ maxWidth, fontSize: "inherit", lineHeight: "inherit" }}>
      {text || "-"}
    </Typography>
  </Tooltip>
);

const statusColor = (status: string): "success" | "error" | "warning" | "default" => {
  switch (status) {
    case "approved":
      return "success";
    case "rejected":
      return "error";
    case "pending":
      return "warning";
    default:
      return "default";
  }
};

const RefundRequests = () => {
  const { t } = useTranslation("dashboard");
  const dispatch = useAppDispatch();
  const currencyUnit =
    Number(useAppSelector((state) => state.siteConfig.vas?.config?.payment?.currency_unit)) || 100;
  const priceMark = useAppSelector(
    (state) => state.siteConfig.vas?.config?.payment?.currency_mark ?? "¥",
  );
  const format = (min: number) => `${priceMark}${(min / currencyUnit).toFixed(2)}`;

  const loadQRCodeUrl = useCallback(
    (id: number) =>
      dispatch(refundAdminQRCodePreview(id)).then((res) =>
        res?.url ? { url: res.url, expires: res.expires } : undefined,
      ),
    [dispatch],
  );

  const [requests, setRequests] = useState<any[]>();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [statusFilter, setStatusFilter] = useState("");
  const [resolving, setResolving] = useState<any>();
  const [decision, setDecision] = useState<"approve" | "reject">("approve");
  const [amount, setAmount] = useState<number>(0);
  // 订单实付金额（元）；未知时退回申请金额，避免上限为 0 卡死审核。
  // 积分订单的 “amount” 是积分数量而不是分，换算单位不同。
  const unitOf = useCallback(
    (payment?: any) => (payment?.provider_id === "points" ? 1 : currencyUnit),
    [currencyUnit],
  );
  const markOf = useCallback(
    (payment?: any) =>
      payment?.provider_id === "points"
        ? t("application:vas.points")
        : payment?.price_mark || priceMark,
    [t, priceMark],
  );
  const formatAmount = useCallback(
    (payment: any, value: number) =>
      `${markOf(payment)}${(value / unitOf(payment)).toFixed(
        payment?.provider_id === "points" ? 0 : 2,
      )}`,
    [markOf, unitOf],
  );
  const maxAmount = useMemo(() => {
    const paid = Number(resolving?.payment?.amount ?? 0) / unitOf(resolving?.payment);
    return paid > 0 ? paid : amount;
  }, [resolving, unitOf, amount]);
  const maxAmountLabel = useMemo(
    () =>
      `${markOf(resolving?.payment)}${maxAmount.toFixed(
        resolving?.payment?.provider_id === "points" ? 0 : 2,
      )}`,
    [markOf, resolving, maxAmount],
  );
  const [reason, setReason] = useState("");
  const loadSeq = useRef(0);

  const loadRequests = useCallback(() => {
    const seq = ++loadSeq.current;
    setLoading(true);
    dispatch(refundAdminList(page, pageSize, statusFilter || undefined))
      .then((res) => {
        if (seq !== loadSeq.current) return;
        setRequests(res?.requests ?? []);
        setTotal(res?.pagination?.total_items ?? 0);
      })
      .finally(() => {
        if (seq === loadSeq.current) setLoading(false);
      });
  }, [dispatch, page, pageSize, statusFilter]);

  useEffect(() => {
    loadRequests();
  }, [loadRequests]);

  const resolve = () => {
    if (!resolving) return;
    setLoading(true);
    dispatch(
      refundAdminResolve({ id: resolving.id, decision, amount: Math.round(amount * unitOf(resolving?.payment)), reason }),
    )
      .then(() => {
        setResolving(undefined);
        loadRequests();
      })
      .catch(() => {
        // The request row moved on (another admin, or the buyer withdrew it).
        // Re-read so the table shows the real state instead of a stale pending row.
        loadRequests();
      })
      .finally(() => setLoading(false));
  };

  return (
    <>
      <Box sx={{ display: "flex", gap: 1, mb: 1.5, alignItems: "center", flexWrap: "wrap" }}>
        {["", "pending", "approved", "rejected"].map((st) => (
          <Chip
            key={st || "all"}
            label={st ? t("application:refund.status." + st) : t("settings.refundAuditAll")}
            color={statusFilter === st ? "primary" : "default"}
            onClick={() => {
              setStatusFilter(st);
              setPage(1);
            }}
            variant={statusFilter === st ? "filled" : "outlined"}
          />
        ))}
        <SecondaryButton variant="outlined" onClick={loadRequests}>
          {t("application:refund.refresh")}
        </SecondaryButton>
      </Box>
      <TableContainer component={StyledTableContainerPaper}>
        <Table size="small" stickyHeader sx={{ width: "100%", tableLayout: "fixed" }}>
          <TableHead>
            <TableRow>
              <TableCell sx={{ width: "24%" }}>{t("settings.refundAuditPayment")}</TableCell>
              <TableCell sx={{ width: "17%" }}>{t("application:login.email")}</TableCell>
              <TableCell sx={{ width: "10%" }}>{t("settings.refundAuditAmount")}</TableCell>
              <TableCell sx={{ width: "11%" }}>{t("settings.refundAuditStatus")}</TableCell>
              <TableCell sx={{ width: "13%" }}>{t("settings.refundAuditChannel")}</TableCell>
              <TableCell sx={{ width: "13%" }}>{t("settings.refundAuditAccount")}</TableCell>
              <TableCell sx={{ width: "12%" }}>{t("settings.actions")}</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {(requests ?? []).map((r) => (
              <TableRow key={r.id} hover>
                <TableCell>
                  <ClampedText text={r.payment?.name ?? `#${r.payment_id}`} maxWidth={200} />
                  <Typography
                    noWrap
                    variant="caption"
                    color="text.secondary"
                    sx={{ display: "block", maxWidth: 200 }}
                  >
                    {r.payment?.trade_no}
                  </Typography>
                </TableCell>
                <TableCell>
                  <ClampedText text={r.email} maxWidth={160} />
                </TableCell>
                <TableCell>{formatAmount(r.payment, r.amount)}</TableCell>
                <TableCell>
                  <Chip size="small" label={t("application:refund.status." + r.status)} color={statusColor(r.status)} />
                </TableCell>
                <TableCell>
                  <ClampedText text={r.channel_name} maxWidth={120} />
                </TableCell>
                <TableCell>
                  <ClampedText text={r.account_info} maxWidth={120} />
                </TableCell>
                <TableCell>
                  {r.status === "pending" ? (
                    <SecondaryButton
                      variant="text"
                      onClick={() => {
                        setResolving(r);
                        setDecision("approve");
                        setAmount(r.amount / unitOf(r.payment));
                        setReason("");
                      }}
                    >
                      {t("settings.refundAuditReview")}
                    </SecondaryButton>
                  ) : (
                    <Typography variant="caption" color="text.secondary">
                      {r.admin_note || "-"}
                    </Typography>
                  )}
                </TableCell>
              </TableRow>
            ))}
            {requests && requests.length === 0 && (
              <TableRow>
                <TableCell colSpan={7} align="center">
                  <Typography variant="caption" color="text.secondary">
                    {t("application:setting.listEmpty")}
                  </Typography>
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
      {total > 0 && (
        <Box sx={{ mt: 1 }}>
          <TablePagination
            page={page}
            totalItems={total}
            rowsPerPage={pageSize}
            rowsPerPageOptions={[10, 25, 50, 100]}
            onRowsPerPageChange={(size) => {
              setPageSize(size);
              setPage(1);
            }}
            onChange={(_e, value) => setPage(value)}
          />
        </Box>
      )}

      <DraggableDialog
        title={t("settings.refundAuditReview")}
        showActions
        showCancel
        loading={loading}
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
            <Box sx={{ display: "flex", flexDirection: "column", gap: 2, mt: 1, minWidth: 0 }}>
              <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
                {t("settings.refundAuditPayment")}: {resolving.payment?.name}（{resolving.payment?.trade_no}）
              </Typography>
              <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
                {t("settings.refundAuditUser")}: {resolving.email}
              </Typography>
              {resolving.account_info ? (
                <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
                  {t("settings.refundAuditAccount")}: {resolving.account_info}
                </Typography>
              ) : null}
              {resolving.qrcode_id ? (
                <Box sx={{ display: "flex", flexDirection: "column", gap: 1, alignItems: "flex-start" }}>
                  <Typography variant="body2">{t("settings.refundAuditQrcode")}</Typography>
                  <QRCodePreview id={resolving.qrcode_id} loader={loadQRCodeUrl} size={160} />
                  {resolving.qrcode_path ? (
                    <Typography variant="caption" color="text.secondary" sx={{ wordBreak: "break-all" }}>
                      {resolving.qrcode_path}
                    </Typography>
                  ) : null}
                </Box>
              ) : null}
              {resolving.user_note ? (
                <Typography variant="body2" color="text.secondary" sx={{ wordBreak: "break-all" }}>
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
                  label={`${t("settings.refundAuditAmount")} (${markOf(resolving?.payment)})`}
                  type="number"
                  value={amount}
                  onChange={(e) => setAmount(parseFloat(e.target.value) || 0)}
                  inputProps={{
                    step: resolving?.payment?.provider_id === "points" ? "1" : "0.01",
                    min: 0,
                    max: maxAmount,
                  }}
                  helperText={`${t("settings.refundAuditAmountMax")}: ${maxAmountLabel}`}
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

export default RefundRequests;