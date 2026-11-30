import {
  Box,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Grid2,
  Link,
  Stack,
  Typography,
} from "@mui/material";
import Button from "@mui/material/Button";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { adminGetPayment } from "../../../api/api";
import { Payment, PaymentStatus, ProductType } from "../../../api/dashboard";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { loadSiteConfig } from "../../../redux/thunks/site";
import { formatPrice } from "../../../util";
import TimeBadge from "../../Common/TimeBadge";
import UserAvatar from "../../Common/User/UserAvatar";
import { usePaymentLabels } from "./paymentLabels";

export interface PaymentDetailDialogProps {
  open: boolean;
  onClose: () => void;
  // Provide either a full payment object (from the list row) or just its id
  // (fetched on open, e.g. when drilling in from promotion rewards).
  payment?: Payment;
  paymentID?: number;
  // Opens the admin user dialog for the order owner.
  onOpenUser?: (id: number) => void;
}

/** Field-style label/value pair matching the promotion detail dialogs. */
const DetailField = ({ label, value }: { label: string; value?: React.ReactNode }) => (
  <Grid2 size={{ xs: 12, sm: 6 }} sx={{ minWidth: 0 }}>
    <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
      {label}
    </Typography>
    <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
      {value ?? "-"}
    </Typography>
  </Grid2>
);

const statusChipColor = (status?: PaymentStatus): "default" | "success" | "error" | "warning" | "info" => {
  switch (status) {
    case PaymentStatus.fulfilled:
      return "success";
    case PaymentStatus.paid:
    case PaymentStatus.fulfilling:
      return "info";
    case PaymentStatus.fulfill_failed:
      return "error";
    case PaymentStatus.refunded:
      return "warning";
    default:
      return "default";
  }
};

// PaymentDetailDialog renders one order in a read-only detail dialog. It is
// opened by clicking a row on /admin/payment or an order id link elsewhere
// (promotion reward detail).
const PaymentDetailDialog = ({ open, onClose, payment, paymentID, onOpenUser }: PaymentDetailDialogProps) => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const labels = usePaymentLabels();
  // 分/元换算单位来自站点支付配置，非人民币站点可能不是 100。
  const currencyUnit = useAppSelector((state) => state.siteConfig.vas.config?.payment?.currency_unit) ?? 100;
  const providers = useAppSelector((state) => state.siteConfig.vas.config?.payment?.providers ?? []);
  const [fetched, setFetched] = useState<Payment>();
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!open) {
      return;
    }
    // The payment method list lives in the vas site config; the dialog can be
    // opened from pages (e.g. promotion rewards) that never loaded it.
    dispatch(loadSiteConfig("vas"));
    if (payment) {
      setFetched(payment);
      return;
    }
    if (!paymentID) {
      return;
    }
    setLoading(true);
    setFetched(undefined);
    dispatch(adminGetPayment(paymentID))
      .then((res) => setFetched(res))
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [open, payment, paymentID, dispatch]);

  const p = fetched;
  const owner = p?.edges?.user;
  const fmtMoney = (minor: number) =>
    p?.price_mark ? formatPrice(p.price_mark, minor, currencyUnit) : `${minor}`;
  const unitPrice = p ? (p.qyt && p.qyt > 0 ? p.price_unit / p.qyt : p.price_unit) : 0;

  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{t("payment.detailTitle")}</DialogTitle>
      <DialogContent dividers>
        {loading && (
          <Stack alignItems="center" sx={{ py: 5 }}>
            <CircularProgress size={26} />
          </Stack>
        )}
        {!loading && p && (
          <Grid2 container spacing={1.5}>
            <DetailField label="ID" value={p.id} />
            <DetailField
              label={t("payment.status")}
              value={
                <Chip
                  size="small"
                  color={statusChipColor(p.status)}
                  label={labels.status[p.status ?? PaymentStatus.created]}
                />
              }
            />
            <DetailField label={t("vas.orderName")} value={p.name} />
            <DetailField label={t("vas.product")} value={labels.product[p.product_type ?? ProductType.points]} />
            <DetailField label={t("payment.tradeNo")} value={p.trade_no} />
            <DetailField
              label={t("payment.providerID")}
              value={
                p.provider_id
                  ? // Resolve the payment method display name from site config;
                    // fall back to the raw ID if the provider was removed.
                    providers.find((item) => item.id === p.provider_id)?.name || p.provider_id
                  : "-"
              }
            />
            <DetailField
              label={t("payment.detailUnitPrice")}
              value={
                p.price_mark
                  ? fmtMoney(unitPrice)
                  : t("application:vas.creditsTotalNum", { num: p.price_one_unit ?? 0 })
              }
            />
            <DetailField label={t("payment.detailQuantity")} value={`x ${p.qyt ?? 1}`} />
            <DetailField
              label={t("vas.amount")}
              value={p.price_mark ? fmtMoney(p.price_unit) : t("application:vas.creditsTotalNum", { num: p.price_unit ?? 0 })}
            />
            <DetailField
              label={t("vas.orderOwner")}
              value={
                owner ? (
                  <Box sx={{ display: "flex", alignItems: "center", gap: 1 }}>
                    <UserAvatar
                      sx={{ width: 24, height: 24 }}
                      overwriteTextSize
                      user={{ id: p.user_hash_id ?? "", nickname: owner.nick, created_at: owner.created_at }}
                    />
                    {onOpenUser && owner.id ? (
                      <Link
                        component="button"
                        variant="body2"
                        underline="hover"
                        onClick={() => onOpenUser(owner.id)}
                        sx={{ color: "primary.main" }}
                      >
                        {owner.nick}
                      </Link>
                    ) : (
                      <Typography variant="body2">{owner.nick}</Typography>
                    )}
                  </Box>
                ) : p.anonymous_email ? (
                  p.anonymous_email
                ) : (
                  "-"
                )
              }
            />
            {p.provider_reference_id && (
              <DetailField label={t("payment.detailProviderRef")} value={p.provider_reference_id} />
            )}
            {p.anonymous_email && <DetailField label={t("payment.detailAnonymous")} value={p.anonymous_email} />}
            {p.promotion_confirm_status && (
              <DetailField
                label={t("payment.detailPromotionConfirm")}
                value={
                  <Chip
                    size="small"
                    color={p.promotion_confirm_status === "confirmed" ? "success" : "warning"}
                    variant="outlined"
                    label={
                      p.promotion_confirm_status === "confirmed"
                        ? t("payment.detailPromotionConfirmed")
                        : t("payment.detailPromotionPending")
                    }
                  />
                }
              />
            )}
            <DetailField
              label={t("file.createdAt")}
              value={<TimeBadge datetime={p.created_at ?? ""} variant="inherit" timeAgoThreshold={0} />}
            />
          </Grid2>
        )}
        {!loading && !p && (
          <Typography variant="body2" color="text.secondary" sx={{ py: 4, textAlign: "center" }}>
            -
          </Typography>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t("promotion.close")}</Button>
      </DialogActions>
    </Dialog>
  );
};

export default PaymentDetailDialog;
