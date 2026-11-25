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
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { DenseFilledTextField, SecondaryButton, StyledTableContainerPaper } from "../../Common/StyledComponents";
import DraggableDialog from "../../Dialogs/DraggableDialog";
import PageHeader from "../../Pages/PageHeader";
import { refundAdminList, refundAdminResolve } from "../../../api/refund";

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

  const [requests, setRequests] = useState<any[]>();
  const [page, setPage] = useState(0);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const pageSize = 20;
  const [statusFilter, setStatusFilter] = useState("");
  const [resolving, setResolving] = useState<any>();
  const [decision, setDecision] = useState<"approve" | "reject">("approve");
  const [amount, setAmount] = useState<number>(0);
  const [reason, setReason] = useState("");
  const loadSeq = useRef(0);

  const loadRequests = useCallback(() => {
    const seq = ++loadSeq.current;
    setLoading(true);
    dispatch(refundAdminList(page + 1, pageSize, statusFilter || undefined))
      .then((res) => {
        if (seq !== loadSeq.current) return;
        setRequests(res?.requests ?? []);
        setTotal(res?.pagination?.total_items ?? res?.requests?.length ?? 0);
      })
      .finally(() => {
        if (seq === loadSeq.current) setLoading(false);
      });
  }, [dispatch, page, statusFilter]);

  useEffect(() => {
    loadRequests();
  }, [loadRequests]);

  const resolve = () => {
    if (!resolving) return;
    setLoading(true);
    dispatch(
      refundAdminResolve({ id: resolving.id, decision, amount: Math.round(amount * currencyUnit), reason }),
    )
      .then(() => {
        setResolving(undefined);
        loadRequests();
      })
      .finally(() => setLoading(false));
  };

  const pages = Math.max(1, Math.ceil(total / pageSize));

  return (
    <>
      <PageHeader title={t("settings.refundAuditTitle")} />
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
        <Table size="small" sx={{ minWidth: 760, tableLayout: "fixed" }}>
          <TableHead>
            <TableRow>
              <TableCell sx={{ width: "24%" }}>{t("settings.refundAuditPayment")}</TableCell>
              <TableCell sx={{ width: "18%" }}>{t("application:login.email")}</TableCell>
              <TableCell sx={{ width: "10%" }}>{t("settings.refundAuditAmount")}</TableCell>
              <TableCell sx={{ width: "11%" }}>{t("settings.refundAuditStatus")}</TableCell>
              <TableCell sx={{ width: "15%" }}>{t("settings.refundAuditChannel")}</TableCell>
              <TableCell sx={{ width: "14%" }}>{t("settings.refundAuditAccount")}</TableCell>
              <TableCell sx={{ width: "8%" }}>{t("settings.actions")}</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {(requests ?? []).map((r) => (
              <TableRow key={r.id} hover>
                <TableCell>
                  <ClampedText text={r.payment?.name ?? `#${r.payment_id}`} maxWidth={170} />
                  <Typography
                    noWrap
                    variant="caption"
                    color="text.secondary"
                    sx={{ display: "block", maxWidth: 170 }}
                    title={r.payment?.trade_no}
                  >
                    {r.payment?.trade_no}
                  </Typography>
                </TableCell>
                <TableCell>
                  <ClampedText text={r.email} maxWidth={130} />
                </TableCell>
                <TableCell>{format(r.amount)}</TableCell>
                <TableCell>
                  <Chip
                    size="small"
                    label={t("application:refund.status." + r.status)}
                    color={statusColor(r.status)}
                  />
                </TableCell>
                <TableCell>
                  <ClampedText text={r.channel_name} maxWidth={110} />
                </TableCell>
                <TableCell>
                  <ClampedText text={r.account_info} maxWidth={100} />
                </TableCell>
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
      <Box sx={{ display: "flex", alignItems: "center", justifyContent: "flex-end", gap: 1, mt: 1 }}>
        <Typography variant="caption" color="text.secondary">
          {t("settings.refundAuditTotal", {
            count: total,
            page: page + 1,
            pages,
          })}
        </Typography>
        <SecondaryButton size="small" variant="text" disabled={page === 0} onClick={() => setPage((p) => Math.max(0, p - 1))}>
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
              {resolving.qrcode_path ? (
                <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
                  {t("settings.refundAuditQrcode")}: <code>{resolving.qrcode_path}</code>
                </Typography>
              ) : resolving.qrcode_id ? (
                <Typography variant="body2">{t("settings.refundAuditQrcode")}</Typography>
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

export default RefundRequests;
