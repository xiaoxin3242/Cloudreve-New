import {
  Box,
  Chip,
  DialogContent,
  Link,
  MenuItem,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
  useMediaQuery,
  useTheme,
} from "@mui/material";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { DenseFilledTextField, SecondaryButton, StyledTableContainerPaper } from "../../Common/StyledComponents";
import DraggableDialog from "../../Dialogs/DraggableDialog";
import TablePagination from "../Common/TablePagination";
import UserDialog from "../User/UserDialog/UserDialog.tsx";
import { refundAdminList, refundAdminQRCodePreview, refundAdminResolve } from "../../../api/refund";
import QRCodePreview from "../../Common/QRCodePreview";

/**
 * Ellipsis-clamped cell content that never stretches the row height.
 *
 * maxWidth is 100% rather than a pixel value: the column width is already
 * decided by the table's fixed layout, and a pixel cap that exceeded the column
 * (200px in a 110px column) let the text overflow into the neighbour instead of
 * being clamped, which is what made rows look uneven.
 */
const ClampedText = ({ text, maxWidth = "100%" }: { text?: string; maxWidth?: number | string }) => (
  <Tooltip title={text || ""} disableHoverListener={!text} enterDelay={400}>
    <Typography noWrap sx={{ maxWidth, fontSize: "inherit", lineHeight: "inherit" }}>
      {text || "-"}
    </Typography>
  </Tooltip>
);

const AdminDetailItem = ({ label, value }: { label: string; value?: string }) => (
  <Box sx={{ minWidth: 0 }}>
    <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
      {label}
    </Typography>
    <Typography variant="body2" noWrap title={value || undefined}>
      {value || "-"}
    </Typography>
  </Box>
);

/** Detail item whose value opens the admin user dialog when clicked. */
const ClickableUserDetailItem = ({
  label,
  value,
  onClick,
}: {
  label: string;
  value?: string;
  onClick: () => void;
}) => (
  <Box sx={{ minWidth: 0 }}>
    <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
      {label}
    </Typography>
    {value ? (
      <Link
        component="button"
        type="button"
        variant="body2"
        underline="hover"
        onClick={onClick}
        sx={{ textAlign: "left", maxWidth: "100%", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}
      >
        {value}
      </Link>
    ) : (
      <Typography variant="body2" noWrap>
        -
      </Typography>
    )}
  </Box>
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
  const theme = useTheme();
  // Seven columns cannot fit a phone. Below md the channel/account columns are
  // dropped and the remaining ones share the width; without this the table
  // squeezed every column to ~50px, where a translated status label ("退款审核中")
  // wrapped onto three lines and stretched that row.
  const isNarrow = useMediaQuery(theme.breakpoints.down("md"));
  const currencyUnit =
    Number(useAppSelector((state) => state.siteConfig.vas?.config?.payment?.currency_unit)) || 100;
  const priceMark = useAppSelector(
    (state) => state.siteConfig.vas?.config?.payment?.currency_mark ?? "¥",
  );
  // Provider ids are opaque (UUID for custom channels); resolve them to the
  // configured display name so the detail dialog shows "微信支付", not a UUID.
  const paymentProviders = useAppSelector((state) => state.siteConfig.vas?.config?.payment?.providers);
  const providerDisplayName = useCallback(
    (id?: string) => {
      if (!id) return undefined;
      if (id === "points") return t("application:vas.points");
      return paymentProviders?.find((p) => p.id === id)?.name || id;
    },
    [paymentProviders, t],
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
  const [detail, setDetail] = useState<any>();
  // Admin user whose profile dialog is opened from the refund detail view.
  const [detailUserId, setDetailUserId] = useState<number>();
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
      <TableContainer component={StyledTableContainerPaper} sx={{ overflowX: "auto" }}>
        {/*
          Two things were stretching rows:

          1. No minWidth. tableLayout:"fixed" makes the browser honour the column
             percentages exactly, so on a phone the seven columns were each ~50px
             wide. A status chip labelled "退款审核中" cannot shrink below its text,
             so it wrapped (and in some locales, e.g. "Refund rejected", pushed the
             cell to three lines) while every other row stayed one line.
          2. The action column held two medium Buttons. MUI's default Button has
             min-width 64px and its own padding, so the column could not contain
             them and the cell grew instead.

          minWidth gives narrow screens a horizontal scroll; size="small" plus
          minWidth:0 keeps the buttons on one line; the status chip ellipsizes
          instead of wrapping.
        */}
        <Table
          size="small"
          stickyHeader
          sx={{ width: "100%", minWidth: isNarrow ? 640 : 920, tableLayout: "fixed" }}
        >
          <TableHead>
            <TableRow>
              {/* Narrow percentages deliberately stop at 78%, because the action
                  column is a fixed 120px: 78% of the 640px minWidth plus 120px
                  lands at 619px. Letting the percentages add to 100% made the
                  declared widths exceed the table, and the browser then shrank
                  every column proportionally — including the action column, which
                  is the one that cannot afford to shrink.

                  The amount column keeps 16% because "¥1234.56" is ~60px and a
                  12% share left only 35px of usable width after cell padding. */}
              <TableCell sx={{ width: isNarrow ? "20%" : "22%" }}>
                {t("settings.refundAuditPayment")}
              </TableCell>
              <TableCell sx={{ width: isNarrow ? "22%" : "17%" }}>
                {t("application:login.email")}
              </TableCell>
              <TableCell sx={{ width: isNarrow ? "16%" : "10%" }} align="right">
                {t("settings.refundAuditAmount")}
              </TableCell>
              <TableCell sx={{ width: isNarrow ? "20%" : "11%" }}>
                {t("settings.refundAuditStatus")}
              </TableCell>
              {!isNarrow && <TableCell sx={{ width: "13%" }}>{t("settings.refundAuditChannel")}</TableCell>}
              {!isNarrow && <TableCell sx={{ width: "13%" }}>{t("settings.refundAuditAccount")}</TableCell>}
              <TableCell sx={{ width: isNarrow ? 120 : "14%" }} align="right">
                {t("settings.actions")}
              </TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {(requests ?? []).map((r) => (
              <TableRow key={r.id} hover sx={{ "& td": { verticalAlign: "middle" } }}>
                <TableCell>
                  <ClampedText text={r.payment?.name ?? `#${r.payment_id}`} />
                  <Typography noWrap variant="caption" color="text.secondary" sx={{ display: "block" }}>
                    {r.payment?.trade_no}
                  </Typography>
                  {isNarrow && (
                    <Typography noWrap variant="caption" color="text.secondary" sx={{ display: "block" }}>
                      {[r.channel_name, r.account_info].filter(Boolean).join(" · ")}
                    </Typography>
                  )}
                </TableCell>
                <TableCell>
                  <ClampedText text={r.email} />
                </TableCell>
                <TableCell align="right" sx={{ whiteSpace: "nowrap" }}>
                  {formatAmount(r.payment, r.amount)}
                </TableCell>
                <TableCell sx={{ overflow: "hidden" }}>
                  <Chip
                    size="small"
                    label={t("application:refund.status." + r.status)}
                    color={statusColor(r.status)}
                    sx={{ maxWidth: "100%", "& .MuiChip-label": { overflow: "hidden", textOverflow: "ellipsis" } }}
                  />
                </TableCell>
                {!isNarrow && (
                  <TableCell>
                    <ClampedText text={r.channel_name} />
                  </TableCell>
                )}
                {!isNarrow && (
                  <TableCell>
                    <ClampedText text={r.account_info} />
                  </TableCell>
                )}
                <TableCell align="right" sx={{ whiteSpace: "nowrap" }}>
                  <Box sx={{ display: "flex", alignItems: "center", justifyContent: "flex-end", gap: 0.5 }}>
                    <SecondaryButton size="small" variant="text" sx={{ minWidth: 0, px: 0.75 }} onClick={() => setDetail(r)}>
                      {t("settings.refundDetailView")}
                    </SecondaryButton>
                    {r.status === "pending" ? (
                      <SecondaryButton
                        size="small"
                        variant="text"
                        sx={{ minWidth: 0, px: 0.75 }}
                        onClick={() => {
                          setResolving(r);
                          setDecision("approve");
                          setAmount(r.amount / unitOf(r.payment));
                          setReason("");
                        }}
                      >
                        {t("settings.refundAuditReview")}
                      </SecondaryButton>
                    ) : null}
                  </Box>
                </TableCell>
              </TableRow>
            ))}
            {requests && requests.length === 0 && (
              <TableRow>
                <TableCell colSpan={isNarrow ? 5 : 7} align="center">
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

      {detail && (
        <DraggableDialog
          title={t("settings.refundDetailTitle")}
          hideOk
          showActions
          showCancel
          dialogProps={{
            open: true,
            onClose: () => setDetail(undefined),
            fullWidth: true,
            maxWidth: "sm",
          }}
        >
          <DialogContent sx={{ px: 3, pb: 1 }}>
            <Box sx={{ display: "flex", flexDirection: "column", gap: 2, mt: 1 }}>
              <Box>
                <Typography variant="subtitle2" sx={{ mb: 1 }}>
                  {t("settings.refundDetailPayment")}
                </Typography>
                <Box
                  sx={{
                    display: "grid",
                    gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))" },
                    gap: 1.5,
                  }}
                >
                  <AdminDetailItem label={t("settings.refundAuditPayment")} value={detail.payment?.name} />
                  <AdminDetailItem label={t("settings.refundDetailOrderNo")} value={detail.payment?.trade_no} />
                  <AdminDetailItem
                    label={t("settings.refundAuditAmount")}
                    value={formatAmount(detail.payment, Number(detail.payment?.amount ?? 0))}
                  />
                  <AdminDetailItem
                    label={t("settings.refundDetailProvider")}
                    value={providerDisplayName(detail.payment?.provider_id)}
                  />
                  <AdminDetailItem
                    label={t("settings.refundDetailCreatedAt")}
                    value={detail.payment?.created_at ? new Date(detail.payment.created_at).toLocaleString() : undefined}
                  />
                  <ClickableUserDetailItem
                    label={t("application:login.email")}
                    value={detail.email}
                    onClick={() => detail.user_id && setDetailUserId(detail.user_id)}
                  />
                </Box>
              </Box>              <Box sx={{ borderTop: "1px solid", borderColor: "divider", pt: 2 }}>
                <Typography variant="subtitle2" sx={{ mb: 1 }}>
                  {t("settings.refundDetailRefund")}
                </Typography>
                <Box
                  sx={{
                    display: "grid",
                    gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))" },
                    gap: 1.5,
                  }}
                >
                  <AdminDetailItem
                    label={t("settings.refundAuditStatus")}
                    value={t("application:refund.status." + detail.status)}
                  />
                  <AdminDetailItem
                    label={t("settings.refundAuditAmount")}
                    value={formatAmount(detail.payment, Number(detail.amount ?? 0))}
                  />
                  <AdminDetailItem label={t("settings.refundAuditChannel")} value={detail.channel_name || detail.channel_id} />
                  <AdminDetailItem label={t("settings.refundAuditAccount")} value={detail.account_info} />
                  <AdminDetailItem
                    label={t("settings.refundDetailAppliedAt")}
                    value={detail.created_at ? new Date(detail.created_at).toLocaleString() : undefined}
                  />
                  <AdminDetailItem
                    label={t("settings.refundDetailHandledAt")}
                    value={detail.handled_at ? new Date(detail.handled_at).toLocaleString() : undefined}
                  />
                  <ClickableUserDetailItem
                    label={t("settings.refundDetailHandler")}
                    value={detail.handled_by ? String(detail.handled_by) : undefined}
                    onClick={() => detail.handled_by && setDetailUserId(detail.handled_by)}
                  />
                  <AdminDetailItem label={t("settings.refundAuditUserNote")} value={detail.user_note} />
                  <AdminDetailItem label={t("settings.refundAuditReason")} value={detail.admin_note} />
                </Box>
                {detail.qrcode_id ? (
                  <Box sx={{ mt: 2 }}>
                    <Typography variant="caption" color="text.secondary">
                      {t("settings.refundDetailQrcode")}
                    </Typography>
                    <Box sx={{ mt: 1 }}>
                      <QRCodePreview id={detail.qrcode_id} loader={loadQRCodeUrl} size={160} caption={detail.qrcode_path} />
                    </Box>
                  </Box>
                ) : null}
              </Box>
            </Box>
          </DialogContent>
        </DraggableDialog>
      )}

      {detailUserId !== undefined && (
        <UserDialog open onClose={() => setDetailUserId(undefined)} userID={detailUserId} />
      )}
    </>
  );
};

export default RefundRequests;