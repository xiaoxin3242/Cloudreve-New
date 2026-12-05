import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
  DialogContent,
  MenuItem,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Tooltip,
  Typography,
} from "@mui/material";
import { LoadingButton } from "@mui/lab";
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { useSnackbar } from "notistack";
import { resumePayment } from "../../../api/api.ts";
import { promotionConfirmOrder } from "../../../api/promotion.ts";
import { Payment, PaymentStatus } from "../../../api/dashboard.ts";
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
import { NoWrapTypography, StyledTableContainerPaper } from "../../Common/StyledComponents.tsx";
import { DefaultCloseAction } from "../../Common/Snackbar/snackbar.tsx";
import QRCodePreview from "../../Common/QRCodePreview.tsx";

type OrderFilter =
  | "all"
  | "paid"
  | "unpaid"
  | "failed"
  | "refund_pending"
  | "refund_rejected"
  | "refunded";

const ORDER_FILTERS: { value: OrderFilter; labelKey: string }[] = [
  { value: "all", labelKey: "application:refund.filterAll" },
  { value: "paid", labelKey: "application:vas.paid" },
  { value: "unpaid", labelKey: "application:vas.unpaid" },
  { value: "failed", labelKey: "application:refund.filterFailed" },
  { value: "refund_pending", labelKey: "application:refund.statusPending" },
  { value: "refund_rejected", labelKey: "application:refund.filterRejected" },
  { value: "refunded", labelKey: "application:vas.refunded" },
];

const FILTER_COLORS: Record<OrderFilter, "default" | "success" | "error" | "warning"> = {
  all: "default",
  paid: "success",
  unpaid: "default",
  failed: "error",
  refund_pending: "warning",
  refund_rejected: "error",
  refunded: "success",
};

// Map the payment status and the newest refund request to the seven buckets
// shown in the filter bar. Paid includes paid/fulfilling/fulfilled, which are
// all "money received" states; refund states take priority so a fulfilled
// order with a pending request appears under refund review.
const orderFilterOf = (order: RefundOrderView): OrderFilter => {
  const paymentStatus = order.payment.status;
  const refundStatus = order.refund_status;
  if (refundStatus === "pending") return "refund_pending";
  if (refundStatus === "rejected" || refundStatus === "canceled") return "refund_rejected";
  if (paymentStatus === "refunded" || refundStatus === "approved") return "refunded";
  if (paymentStatus === "created") return "unpaid";
  if (paymentStatus === "fulfill_failed" || paymentStatus === "canceled") return "failed";
  return "paid";
};

/** Resolves a payment provider id to its configured display name. */
const useProviderDisplay = (provider?: string): string => {
  const { t } = useTranslation();
  const providers = useAppSelector((state) => state.siteConfig.vas?.config?.payment?.providers);
  return useMemo(() => {
    if (provider === "points") return t("application:vas.points");
    return (
      providers?.find((p) => p.id === provider)?.name ||
      provider ||
      t("application:refund.providerUnknown")
    );
  }, [provider, providers, t]);
};

const statusViewOf = (order: RefundOrderView): { labelKey: string; color: "default" | "success" | "error" | "warning" } => {
  const filter = orderFilterOf(order);
  if (filter === "refunded") return { labelKey: "application:vas.refunded", color: "success" };
  if (filter === "refund_pending") return { labelKey: "application:refund.statusPending", color: "warning" };
  if (filter === "refund_rejected") {
    return {
      labelKey: order.refund_status === "canceled" ? "application:refund.statusCanceled" : "application:refund.statusRejected",
      color: order.refund_status === "canceled" ? "default" : "error",
    };
  }
  if (filter === "unpaid") return { labelKey: "application:vas.unpaid", color: "default" };
  if (filter === "failed") return { labelKey: "application:refund.filterFailed", color: "error" };
  return { labelKey: "application:vas.paid", color: "success" };
};

// Admin-customizable notices fall back to localized built-in defaults.

// Admin notices are HTML; tooltips need plain text.
const htmlToPlainText = (html?: string): string => {
  if (!html) return "";
  return html
    .replace(/<br\s*\/?>/gi, " ")
    .replace(/<[^>]*>/g, "")
    .replace(/&nbsp;/g, " ")
    .replace(/\s+/g, " ")
    .trim();
};

/**
 * Confirm dialog for referred orders. Warns the invitee that confirming
 * permanently closes the refund window, then settles the promoter's rewards.
 */
const ConfirmOrderDialog = ({
  open,
  order,
  noticeHTML,
  onClose,
  onDone,
}: {
  open: boolean;
  order: RefundOrderView;
  noticeHTML?: string;
  onClose: () => void;
  onDone: () => void;
}) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const { enqueueSnackbar } = useSnackbar();
  const [submitting, setSubmitting] = useState(false);

  const confirm = () => {
    setSubmitting(true);
    dispatch(promotionConfirmOrder(order.payment.id))
      .then(() => {
        onDone();
        enqueueSnackbar({
          variant: "success",
          message: t("application:promotion.confirmSuccess"),
          action: DefaultCloseAction,
        });
      })
      .catch((e: Error) => {
        enqueueSnackbar({
          variant: "error",
          message: e.message || t("application:promotion.confirmFailed"),
          action: DefaultCloseAction,
        });
      })
      .finally(() => setSubmitting(false));
  };

  return (
    <DraggableDialog
      title={t("application:promotion.confirmAction")}
      loading={submitting}
      showActions
      showCancel
      onAccept={confirm}
      okText={t("application:promotion.confirmAction")}
      dialogProps={{ open, onClose, fullWidth: true, maxWidth: "xs" }}
    >
      <DialogContent sx={{ px: 3, pb: 1 }}>
        <Stack spacing={1.5} sx={{ pt: 1 }}>
          <Typography variant="body2" color="text.secondary">
            {t("application:promotion.confirmOrderHint", { name: order.payment.name })}
          </Typography>
          <Box
            sx={{
              border: "1px solid",
              borderColor: "warning.main",
              bgcolor: "warning.light",
              borderRadius: 1.5,
              p: 1.5,
              fontSize: "0.85rem",
              wordBreak: "break-word",
              "& img": { maxWidth: "100%" },
            }}
            dangerouslySetInnerHTML={{
              __html: sanitizeHtml(noticeHTML || t("application:promotion.defaultConfirmNoticeHTML")),
            }}
          />
        </Stack>
      </DialogContent>
    </DraggableDialog>
  );
};

const OrdersPanel = ({
  refreshKey = 0,
  onResumePayment,
}: {
  refreshKey?: number;
  onResumePayment?: (payment: Payment) => void;
}) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const { enqueueSnackbar } = useSnackbar();
  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<RefundOrdersResponse>();
  const [refundTarget, setRefundTarget] = useState<RefundOrderView>();
  const [detailOrder, setDetailOrder] = useState<RefundOrderView>();
  const [confirmTarget, setConfirmTarget] = useState<RefundOrderView>();
  const [resuming, setResuming] = useState(false);
  const [statusFilter, setStatusFilter] = useState<OrderFilter>("all");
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
      .catch(() => undefined)
      .finally(() => {
        if (seq === loadSeq.current) setLoading(false);
      });
  }, [dispatch]);

  useEffect(() => {
    load();
  }, [load, refreshKey]);

  // "||" (not "??"): points-settled orders carry an empty price_mark.
  const currencyMark =
    data?.orders?.find((order) => order.payment.price_mark)?.payment.price_mark || "¥";
  const currencyUnit =
    Number(useAppSelector((state) => state.siteConfig.vas?.config?.payment?.currency_unit)) || 100;
  const filteredOrders = useMemo(
    () => (data?.orders ?? []).filter((order) => statusFilter === "all" || orderFilterOf(order) === statusFilter),
    [data, statusFilter],
  );

  const loadQRCodeUrl = useCallback(
    (id: number) =>
      dispatch(refundQRCodePreview(id)).then((res) =>
        res?.url ? { url: res.url, expires: res.expires } : undefined,
      ),
    [dispatch],
  );

  const resume = () => {
    if (!detailOrder || !onResumePayment) return;
    setResuming(true);
    dispatch(resumePayment(detailOrder.payment.id))
      .then((payment) => {
        setDetailOrder(undefined);
        onResumePayment(payment);
      })
      .catch((e: Error) => {
        enqueueSnackbar({
          variant: "error",
          message: e.message || t("application:refund.resumeFailed"),
          action: DefaultCloseAction,
        });
      })
      .finally(() => setResuming(false));
  };

  return (
    <Box sx={{ mt: 2 }}>
      {data?.notice && data.enabled ? (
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
          {t("application:share.pleaseLogin")}
        </Typography>
      ) : !data?.orders?.length ? (
        <Typography color="text.secondary" sx={{ py: 4, textAlign: "center" }}>
          {t("application:refund.noOrders")}
        </Typography>
      ) : (
        <>
          <Box sx={{ display: "flex", flexWrap: "wrap", gap: 1, mb: 2 }}>
            {ORDER_FILTERS.map((filter) => (
              <Chip
                key={filter.value}
                size="small"
                label={t(filter.labelKey)}
                color={statusFilter === filter.value ? "primary" : "default"}
                variant={statusFilter === filter.value ? "filled" : "outlined"}
                onClick={() => setStatusFilter(filter.value)}
              />
            ))}
          </Box>
          <TableContainer component={StyledTableContainerPaper}>
            {/* The old 900px budget gave the status column 9% (81px) and the
                actions column 12% (108px), which cannot hold a translated status
                chip plus a promotion badge, or two buttons plus a hint. Those
                cells wrapped and made the rows taller than their neighbours, so
                the percentages now reserve room for the widest content and the
                total is pinned by minWidth: 1060 instead of 900. */}
            <Table size="small" stickyHeader sx={{ minWidth: 1060, tableLayout: "fixed" }}>
              <TableHead>
                <TableRow sx={{ bgcolor: "action.hover" }}>
                  <TableCell sx={{ width: "19%", px: 1, py: 1 }}>
                    <NoWrapTypography variant="body2" fontWeight={600}>
                      {t("application:refund.orderName")}
                    </NoWrapTypography>
                  </TableCell>
                  <TableCell sx={{ width: "18%", px: 1, py: 1 }}>
                    <NoWrapTypography variant="body2" fontWeight={600}>
                      {t("application:refund.orderNo")}
                    </NoWrapTypography>
                  </TableCell>
                  <TableCell sx={{ width: "10%", px: 1, py: 1 }}>
                    <NoWrapTypography variant="body2" fontWeight={600}>
                      {t("application:refund.amount")}
                    </NoWrapTypography>
                  </TableCell>
                  <TableCell sx={{ width: "15%", px: 1, py: 1 }}>
                    <NoWrapTypography variant="body2" fontWeight={600}>
                      {t("application:refund.statusLabel")}
                    </NoWrapTypography>
                  </TableCell>
                  <TableCell sx={{ width: "10%", px: 1, py: 1 }}>
                    <NoWrapTypography variant="body2" fontWeight={600}>
                      {t("application:refund.provider")}
                    </NoWrapTypography>
                  </TableCell>
                  <TableCell sx={{ width: "13%", px: 1, py: 1 }}>
                    <NoWrapTypography variant="body2" fontWeight={600}>
                      {t("application:refund.createdAt")}
                    </NoWrapTypography>
                  </TableCell>
                  <TableCell sx={{ width: "15%", px: 1, py: 1 }}>
                    <NoWrapTypography variant="body2" fontWeight={600}>
                      {t("application:refund.actions")}
                    </NoWrapTypography>
                  </TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {filteredOrders.length === 0 ? (
                  <TableRow sx={{ height: 48 }}>
                    <TableCell colSpan={7} align="center" sx={{ height: 48 }}>
                      <Typography variant="body2" color="text.secondary">
                        {t("application:setting.listEmpty")}
                      </Typography>
                    </TableCell>
                  </TableRow>
                ) : (
                  filteredOrders.map((order) => (
                    <OrderRow
                      key={order.payment.id}
                      order={order}
                      currencyMark={currencyMark}
                      currencyUnit={currencyUnit}
                      noRefundNotice={
                        htmlToPlainText(data?.promotion_no_refund_notice_html) ||
                        t("application:promotion.defaultNoRefundNotice")
                      }
                      onOpen={() => setDetailOrder(order)}
                      onRefund={() => setRefundTarget(order)}
                      onRefunded={load}
                      onConfirm={() => setConfirmTarget(order)}
                    />
                  ))
                )}
              </TableBody>
            </Table>
          </TableContainer>
        </>
      )}
      {detailOrder && (
        <OrderDetailDialog
          open
          order={detailOrder}
          currencyMark={currencyMark}
          currencyUnit={currencyUnit}
          qrLoader={loadQRCodeUrl}
          resuming={resuming}
          canResume={!!onResumePayment && detailOrder.payment.status === PaymentStatus.created}
          noRefundNotice={
            htmlToPlainText(data?.promotion_no_refund_notice_html) ||
            t("application:promotion.defaultNoRefundNotice")
          }
          onClose={() => setDetailOrder(undefined)}
          onResume={resume}
          onRefund={() => {
            setDetailOrder(undefined);
            setRefundTarget(detailOrder);
          }}
        />
      )}
      {confirmTarget && (
        <ConfirmOrderDialog
          open
          order={confirmTarget}
          noticeHTML={data?.promotion_confirm_notice_html}
          onClose={() => setConfirmTarget(undefined)}
          onDone={() => {
            setConfirmTarget(undefined);
            // Reflect confirmed state and settled rewards immediately.
            if (detailOrder?.payment.id === confirmTarget.payment.id) {
              setDetailOrder({
                ...detailOrder,
                promotion_confirm_status: "confirmed",
              });
            }
            load();
          }}
        />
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
  noRefundNotice,
  onOpen,
  onRefund,
  onRefunded,
  onConfirm,
}: {
  order: RefundOrderView;
  currencyMark: string;
  currencyUnit: number;
  noRefundNotice: string;
  onOpen: () => void;
  onRefund: () => void;
  onRefunded: () => void;
  onConfirm: () => void;
}) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const [canceling, setCanceling] = useState(false);
  const payment = order.payment;
  // 积分单的 amount 是积分数量（单位为 1），不能按货币最小单位（如 100）换算，标记也不该是货币符号。
  const isPoints = payment.provider === "points";
  const providerDisplay = useProviderDisplay(payment.provider);
  const priceUnit = isPoints ? 1 : currencyUnit;
  const priceMark = payment.price_mark || (isPoints ? t("application:vas.points") : currencyMark);
  const status = statusViewOf(order);
  const createdAt = new Date(payment.created_at).toLocaleString();
  const ineligibleReason = order.calc_reason
    ? t("application:refund.notEligible", {
        reason: t("application:refund.reason." + order.calc_reason, { defaultValue: order.calc_reason }),
      })
    : "";

  const cancel = () => {
    if (!order.refund_id) return;
    setCanceling(true);
    dispatch(refundCancelRequest(order.refund_id))
      .then(() => onRefunded())
      .finally(() => setCanceling(false));
  };

  return (
    <TableRow
      sx={{ cursor: "pointer", "&:hover": { bgcolor: "action.hover" } }}
      onClick={onOpen}
    >
      <TableCell sx={{ px: 1, py: 0.75 }}>
        <Tooltip title={payment.name} enterDelay={400}>
          <NoWrapTypography variant="body2" fontWeight={600} sx={{ fontSize: "inherit", lineHeight: "inherit" }}>
            {payment.name}
          </NoWrapTypography>
        </Tooltip>
      </TableCell>
      <TableCell sx={{ px: 1 }}>
        <Tooltip title={payment.trade_no} enterDelay={400}>
          <NoWrapTypography variant="body2" color="text.secondary" sx={{ fontSize: "inherit", lineHeight: "inherit" }}>
            {payment.trade_no}
          </NoWrapTypography>
        </Tooltip>
      </TableCell>
      <TableCell sx={{ px: 1 }}>
        <NoWrapTypography variant="body2" fontWeight={600} sx={{ fontSize: "inherit", lineHeight: "inherit" }}>
          {formatPrice(priceMark, payment.amount, priceUnit)}
        </NoWrapTypography>
      </TableCell>
      <TableCell sx={{ px: 1 }}>
        {/* flexWrap:"wrap" made the promotion badge drop to a second line inside
            the cell on narrow screens, which doubled the height of exactly those
            rows. The chips are clipped instead of wrapped so every row keeps the
            same height. */}
        <Stack direction="row" alignItems="center" spacing={0.5} useFlexGap sx={{ minWidth: 0 }}>
          <Chip
            size="small"
            color={status.color}
            label={t(status.labelKey)}
            sx={{ maxWidth: "100%", "& .MuiChip-label": { overflow: "hidden", textOverflow: "ellipsis" } }}
          />
          {order.promotion_confirm_status === "pending" ? (
            <Tooltip
              title={
                order.promotion_confirm_expires
                  ? t("application:promotion.confirmPendingHint", {
                      date: new Date(order.promotion_confirm_expires).toLocaleDateString(),
                    })
                  : t("application:promotion.confirmPending")
              }
              enterDelay={400}
            >
              <Chip
                size="small"
                variant="outlined"
                color="warning"
                label={t("application:promotion.confirmPending")}
                sx={{ flexShrink: 0 }}
              />
            </Tooltip>
          ) : null}
          {order.promotion_confirm_status === "confirmed" ? (
            <Chip
              size="small"
              variant="outlined"
              color="success"
              label={t("application:promotion.confirmed")}
              sx={{ flexShrink: 0 }}
            />
          ) : null}
        </Stack>
      </TableCell>
      <TableCell sx={{ px: 1 }}>
        <Tooltip title={providerDisplay} enterDelay={400}>
          <NoWrapTypography variant="body2" sx={{ fontSize: "inherit", lineHeight: "inherit" }}>
            {providerDisplay}
          </NoWrapTypography>
        </Tooltip>
      </TableCell>
      <TableCell sx={{ px: 1 }}>
        <Tooltip title={createdAt} enterDelay={400}>
          <NoWrapTypography variant="body2" sx={{ fontSize: "inherit", lineHeight: "inherit" }}>
            {createdAt}
          </NoWrapTypography>
        </Tooltip>
      </TableCell>
      <TableCell sx={{ px: 1 }} onClick={(event) => event.stopPropagation()}>
        {/* Only one action is ever rendered at a time (the conditions below are
            mutually exclusive), so wrapping was never needed - but it still
            kicked in once the translated button label exceeded the column and
            pushed the row to two lines. nowrap keeps the row single-height. */}
        <Stack direction="row" spacing={0.5} alignItems="center" useFlexGap sx={{ flexWrap: "nowrap", minWidth: 0 }}>
          {order.refund_status === "pending" && order.refund_id ? (
            <LoadingButton size="small" variant="outlined" loading={canceling} onClick={cancel} sx={{ flexShrink: 0 }}>
              {t("application:refund.cancelRequest")}
            </LoadingButton>
          ) : null}
          {order.promotion_confirm_status === "pending" && !order.refund_status ? (
            <Button size="small" variant="outlined" color="primary" onClick={onConfirm} sx={{ flexShrink: 0 }}>
              {t("application:promotion.confirmAction")}
            </Button>
          ) : null}
          {order.promotion_confirm_status === "confirmed" && !order.refund_status ? (
            <Tooltip title={noRefundNotice} enterDelay={400}>
              <Chip
                size="small"
                variant="outlined"
                color="success"
                label={t("application:promotion.confirmedNoRefund")}
                sx={{ maxWidth: "100%", "& .MuiChip-label": { overflow: "hidden", textOverflow: "ellipsis" } }}
              />
            </Tooltip>
          ) : null}
          {!order.refund_status && order.calc_eligible && order.promotion_confirm_status !== "confirmed" ? (
            <Button size="small" variant="contained" onClick={onRefund} sx={{ flexShrink: 0 }}>
              {t("application:refund.requestRefund")}
            </Button>
          ) : null}
          {!order.refund_status && !order.calc_eligible && order.promotion_confirm_status !== "confirmed" && ineligibleReason ? (
            <Tooltip title={ineligibleReason} enterDelay={400}>
              <NoWrapTypography
                variant="caption"
                color="text.secondary"
                sx={{ maxWidth: 140, fontSize: "inherit", lineHeight: "inherit" }}
              >
                {ineligibleReason}
              </NoWrapTypography>
            </Tooltip>
          ) : null}
          {order.refund_status === "rejected" && order.refund_reason ? (
            <Tooltip title={order.refund_reason} enterDelay={400}>
              <NoWrapTypography
                variant="caption"
                color="error"
                sx={{ maxWidth: 140, fontSize: "inherit", lineHeight: "inherit" }}
              >
                {order.refund_reason}
              </NoWrapTypography>
            </Tooltip>
          ) : null}
        </Stack>
      </TableCell>
    </TableRow>
  );
};

const DetailItem = ({ label, value }: { label: string; value?: ReactNode }) => (
  <Box sx={{ minWidth: 0 }}>
    <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
      {label}
    </Typography>
    <Typography variant="body2" noWrap title={typeof value === "string" ? value : undefined}>
      {value || "-"}
    </Typography>
  </Box>
);

const OrderDetailDialog = ({
  open,
  order,
  currencyMark,
  currencyUnit,
  qrLoader,
  resuming,
  canResume,
  noRefundNotice,
  onClose,
  onResume,
  onRefund,
}: {
  open: boolean;
  order: RefundOrderView;
  currencyMark: string;
  currencyUnit: number;
  qrLoader: (id: number) => Promise<{ url: string; expires: number } | undefined>;
  resuming: boolean;
  canResume: boolean;
  noRefundNotice: string;
  onClose: () => void;
  onResume: () => void;
  onRefund: () => void;
}) => {
  const { t } = useTranslation();
  const payment = order.payment;
  const isPoints = payment.provider === "points";
  const providerDisplay = useProviderDisplay(payment.provider);
  const unit = isPoints ? 1 : currencyUnit;
  const mark = payment.price_mark || (isPoints ? t("application:vas.points") : currencyMark);
  const status = statusViewOf(order);
  const formatDate = (value?: string) => (value ? new Date(value).toLocaleString() : "-");
  const refund = order.refund;
  // Anonymous purchases record no buyer email; fall back to the session user.
  const email = payment.anonymous_email || SessionManager.currentLoginOrNull()?.user?.email;
  const refundBlocked = order.promotion_confirm_status === "confirmed";
  const canRequestRefund = !order.refund_status && !refundBlocked && order.calc_eligible;
  const ineligibleReason = !order.refund_status && !refundBlocked && !order.calc_eligible && order.calc_reason
    ? t("application:refund.notEligible", {
        reason: t("application:refund.reason." + order.calc_reason, { defaultValue: order.calc_reason }),
      })
    : "";

  return (
    <DraggableDialog
      title={t("application:refund.orderDetail")}
      hideOk
      dialogProps={{ open, onClose, fullWidth: true, maxWidth: "sm" }}
    >
      <DialogContent sx={{ px: 3, pb: 2 }}>
        <Stack spacing={2} sx={{ pt: 1 }}>
          <Box>
            <Typography variant="subtitle2" sx={{ mb: 1 }}>
              {t("application:refund.paymentInfo")}
            </Typography>
            <Box
              sx={{
                display: "grid",
                gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))" },
                gap: 1.5,
              }}
            >
              <DetailItem label={t("application:refund.productName")} value={payment.name} />
              <DetailItem label={t("application:refund.orderNo")} value={payment.trade_no} />
              <DetailItem label={t("application:refund.orderStatus")} value={t(status.labelKey)} />
              {order.promotion_confirm_status === "pending" && (
                <DetailItem
                  label={t("application:promotion.confirmPending")}
                  value={
                    order.promotion_confirm_expires
                      ? t("application:promotion.confirmPendingHint", {
                          date: new Date(order.promotion_confirm_expires).toLocaleDateString(),
                        })
                      : "-"
                  }
                />
              )}
              {order.promotion_confirm_status === "confirmed" && (
                <DetailItem label={t("application:promotion.confirmed")} value={t("application:promotion.confirmedNoRefund")} />
              )}
              <DetailItem label={t("application:refund.orderAmount")} value={formatPrice(mark, payment.amount, unit)} />
              <DetailItem label={t("application:refund.paidWith")} value={providerDisplay} />
              <DetailItem label={t("application:refund.providerRef")} value={payment.provider_reference_id} />
              <DetailItem label={t("application:refund.createdAt")} value={formatDate(payment.created_at)} />
              <DetailItem label={t("application:refund.updatedAt")} value={formatDate(payment.updated_at)} />
              <DetailItem label={t("application:refund.email")} value={email} />
              <DetailItem label={t("application:refund.language")} value={payment.language} />
            </Box>
          </Box>

          {refund && (
            <Box sx={{ borderTop: "1px solid", borderColor: "divider", pt: 2 }}>
              <Typography variant="subtitle2" sx={{ mb: 1 }}>
                {t("application:refund.refundInfo")}
              </Typography>
              <Box
                sx={{
                  display: "grid",
                  gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))" },
                  gap: 1.5,
                }}
              >
                <DetailItem label={t("application:refund.orderStatus")} value={t("application:refund.status." + refund.status)} />
                <DetailItem label={t("application:refund.refundAmount")} value={formatPrice(mark, refund.amount, unit)} />
                <DetailItem label={t("application:refund.refundChannel")} value={refund.channel_name || refund.channel_id} />
                <DetailItem label={t("application:refund.refundAccount")} value={refund.account_info} />
                <DetailItem label={t("application:refund.appliedAt")} value={formatDate(refund.created_at)} />
                <DetailItem label={t("application:refund.handledAt")} value={formatDate(refund.handled_at)} />
                <DetailItem label={t("application:refund.userNote")} value={refund.user_note} />
                <DetailItem label={t("application:refund.adminNote")} value={refund.admin_note} />
              </Box>
              {refund.qrcode_id ? (
                <Box sx={{ mt: 2 }}>
                  <Typography variant="caption" color="text.secondary">
                    {t("application:refund.qrcode")}
                  </Typography>
                  <Box sx={{ mt: 1 }}>
                    <QRCodePreview
                      id={refund.qrcode_id}
                      loader={qrLoader}
                      size={140}
                      caption={refund.qrcode_path}
                    />
                  </Box>
                </Box>
              ) : null}
            </Box>
          )}

          <Stack direction="row" spacing={1} justifyContent="flex-end" alignItems="center" sx={{ pt: 1 }}>
            {ineligibleReason ? (
              <Tooltip title={ineligibleReason} enterDelay={400}>
                <Typography
                  variant="caption"
                  color="text.secondary"
                  sx={{ mr: "auto", overflowWrap: "anywhere", textAlign: "left" }}
                >
                  {ineligibleReason}
                </Typography>
              </Tooltip>
            ) : null}
            {refundBlocked && !order.refund_status ? (
              <Tooltip title={noRefundNotice} enterDelay={400}>
                <Chip
                  size="small"
                  variant="outlined"
                  color="success"
                  label={t("application:promotion.confirmedNoRefund")}
                />
              </Tooltip>
            ) : null}
            {canRequestRefund && (
              <LoadingButton variant="contained" onClick={onRefund}>
                {t("application:refund.requestRefund")}
              </LoadingButton>
            )}
            {canResume && (
              <LoadingButton variant="contained" loading={resuming} onClick={onResume}>
                {t("application:refund.resumePayment")}
              </LoadingButton>
            )}
            <Button variant="outlined" onClick={onClose}>
              {t("application:refund.close")}
            </Button>
          </Stack>
        </Stack>
      </DialogContent>
    </DraggableDialog>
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
