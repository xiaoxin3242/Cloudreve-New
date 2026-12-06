import { LoadingButton } from "@mui/lab";
import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
  DialogContent,
  FormControl,
  InputAdornment,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from "@mui/material";
import i18next from "i18next";
import { QRCodeSVG } from "qrcode.react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { createPayment, getPaymentStatus } from "../../../api/api";
import { MembershipSnapshot, Payment, PaymentStatus, ProductType, StoragePack } from "../../../api/dashboard";
import { discountedSpecPrice, ProductSpec } from "../../../api/site";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { loadSiteConfig } from "../../../redux/thunks/site";
import SessionManager from "../../../session";
import { formatPrice, sizeToString } from "../../../util";
import { sanitizeHtml } from "../../../util/sanitizeHtml.ts";
import DraggableDialog from "../../Dialogs/DraggableDialog";
import CheckCircleFilled from "../../Icons/CheckCircleFilled";
import CoinStack from "../../Icons/CoinStack";

export interface PurchaseDialogProps {
  open: boolean;
  type: ProductType;
  name: string;
  productId?: string;
  priceCashUnit: number;
  pricePoints: number;
  duration: number;
  /** Selectable duration specs; when present the quantity input is replaced. */
  specs?: ProductSpec[];
  /** SKU-level discount rate (percent) applied to the spec list prices. */
  discount?: number;
  /** Optional sanitized HTML notice shown on the spec selection step. */
  purchaseNotice?: string;
  /** Group the SKU grants; used to tell a renewal from a group switch. */
  groupID?: number;
  /**
   * The buyer's own packs of this exact spec that are still running. Only these
   * can be renewed: a renewal must keep the spec and a permanent pack has no
   * term to extend. Empty means "no renewal offer, just stack a new pack".
   */
  renewablePacks?: StoragePack[];
  /** The buyer's active membership, if any. */
  membership?: MembershipSnapshot;
  /** Restored cashier session for an unpaid order; skips the setup steps. */
  initialPayment?: Payment;
  onClose: () => void;
  onPaymentCompleted?: (payment: Payment) => void;
}

/** How a purchase relates to what the buyer already owns. */
export enum PurchaseMode {
  /** No existing entitlement: a plain first purchase. */
  New = "new",
  /** Same group, same spec (or the current spec is unknown): term extends. */
  Renew = "renew",
  /** Different group: the remaining days are given up. */
  SwitchGroup = "switch_group",
  /** Same group, different spec: the remaining days are given up. */
  SwitchSku = "switch_sku",
}

interface PaymentOption {
  id: string;
  name: string;
  points?: number;
}

const PurchaseDialog = ({
  open,
  type,
  name,
  productId,
  priceCashUnit,
  pricePoints,
  duration,
  specs,
  discount,
  purchaseNotice,
  groupID,
  renewablePacks,
  membership,
  initialPayment,
  onClose,
  onPaymentCompleted,
}: PurchaseDialogProps) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const paymentSetting = useAppSelector((state) => state.siteConfig.vas?.config?.payment);
  const pointsEnabled = useAppSelector((state) => state.siteConfig.vas?.config?.point_enabled);
  const [step, setStep] = useState(0);
  const [quantity, setQuantity] = useState(1);
  const [selectedSpec, setSelectedSpec] = useState<ProductSpec>();
  const [providerID, setProviderID] = useState("");
  const [email, setEmail] = useState("");
  const [payment, setPayment] = useState<Payment>();
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [polling, setPolling] = useState(false);
  const pollTimer = useRef<ReturnType<typeof setInterval>>();
  // The success screen auto-closes after two seconds; skip the callback if the
  // user already dismissed the dialog in the meantime.
  const openRef = useRef(open);
  useEffect(() => {
    openRef.current = open;
  });
  const paymentRef = useRef<Payment>();
  const paymentStarted = useRef(false);
  // Guards the hand-over to the caller: a status request that was already in
  // flight when fulfilment was detected would otherwise fire the callback twice.
  const completedRef = useRef(false);
  const loggedIn = useMemo(() => !!SessionManager.currentLoginOrNull(), []);

  // Duration-spec mode replaces the quantity multiplier: the buyer picks one
  // priced spec instead of "N × base duration". Duration specs must win even
  // for permanent products (time=0) — otherwise the backend would reject the
  // purchase for a missing spec.
  const specsMode = useMemo(() => !!specs && specs.length > 0, [specs]);
  // Storage: "stack a new pack" (default) or "renew one of mine".
  const [packMode, setPackMode] = useState<"new" | "renew">("new");
  const [renewPackID, setRenewPackID] = useState<number>();
  // Group: set once the buyer has dismissed the "you will lose the remaining
  // days" warning, so the order can be submitted with confirm_switch.
  const [switchConfirmed, setSwitchConfirmed] = useState(false);
  const [switchDialogOpen, setSwitchDialogOpen] = useState(false);

  const activePacks = useMemo(() => renewablePacks ?? [], [renewablePacks]);
  const renewTarget = useMemo(
    () => activePacks.find((pack) => pack.id === renewPackID),
    [activePacks, renewPackID],
  );
  // The renewal offer only makes sense when the buyer actually owns a running
  // pack of this spec; otherwise the dialog stays exactly as before.
  const hasRenewOption = type === ProductType.storage && activePacks.length > 0;
  const renewing = hasRenewOption && packMode === "renew" && !!renewTarget;

  // A renewal keeps the existing term, so it always covers exactly one unit.
  // Pinning the quantity also keeps the displayed price honest.
  useEffect(() => {
    if (renewing) {
      setQuantity(1);
    }
  }, [renewing]);

  // The buyer's current membership, if it is still running.
  const membershipActive = useMemo(
    () => !!membership?.expiresAt && new Date(membership.expiresAt).getTime() > Date.now(),
    [membership],
  );
  const purchaseMode = useMemo<PurchaseMode>(() => {
    if (type !== ProductType.group || !membershipActive) {
      return PurchaseMode.New;
    }
    if (membership?.groupID !== groupID) {
      return PurchaseMode.SwitchGroup;
    }
    // An unknown current spec cannot be compared, so it degrades to a plain
    // renewal — the safe choice, because nothing is given up.
    if (!membership?.sku || !productId || membership.sku === productId) {
      return PurchaseMode.Renew;
    }
    return PurchaseMode.SwitchSku;
  }, [groupID, membership, membershipActive, productId, type]);
  const needConfirmSwitch =
    purchaseMode === PurchaseMode.SwitchGroup || purchaseMode === PurchaseMode.SwitchSku;
  const membershipRemainDays = useMemo(() => {
    if (!membershipActive || !membership?.expiresAt) {
      return 0;
    }
    return Math.max(
      0,
      Math.ceil((new Date(membership.expiresAt).getTime() - Date.now()) / 86400000),
    );
  }, [membership, membershipActive]);
  const effectivePriceUnit = useMemo(
    () =>
      specsMode && selectedSpec
        ? discountedSpecPrice(selectedSpec.price, selectedSpec.discount ?? discount)
        : priceCashUnit,
    [specsMode, selectedSpec, discount, priceCashUnit],
  );
  const effectivePoints = useMemo(() => {
    if (!specsMode) {
      return pricePoints;
    }
    if (!selectedSpec?.points) {
      return 0;
    }
    return discountedSpecPrice(selectedSpec.points, selectedSpec.discount ?? discount);
  }, [specsMode, selectedSpec, discount, pricePoints]);
  const specDisplayName = useMemo(
    () =>
      selectedSpec
        ? selectedSpec.label || t("application:vas.specDayUnit", { num: selectedSpec.days })
        : "",
    [selectedSpec, t],
  );
  // Keep the SKU name and the chosen spec visible in every step of the
  // purchase dialog, not only in the spec selector.
  const effectiveName = useMemo(
    () => (specsMode && specDisplayName ? `${name} ${specDisplayName}` : name),
    [specsMode, specDisplayName, name],
  );
  const safePurchaseNotice = useMemo(
    () => (purchaseNotice?.trim() ? sanitizeHtml(purchaseNotice) : ""),
    [purchaseNotice],
  );

  const paymentOptions = useMemo<PaymentOption[]>(() => {
    let options: PaymentOption[] = [...(paymentSetting?.providers ?? [])].map((provider) => ({
      id: provider.id,
      name: provider.name || provider.id,
    }));
    if (type === ProductType.share_link) {
      options = [];
    }
    if (effectivePoints > 0 && pointsEnabled) {
      options.push({
        id: "points",
        name: t("application:vas.payWithPoints"),
        points: effectivePoints,
      });
    }
    return options;
  }, [paymentSetting, pointsEnabled, effectivePoints, t, type]);

  const clearPolling = useCallback(() => {
    if (pollTimer.current) {
      clearInterval(pollTimer.current);
      pollTimer.current = undefined;
    }
  }, []);

  const reset = useCallback(() => {
    clearPolling();
    paymentRef.current = undefined;
    paymentStarted.current = false;
    completedRef.current = false;
    setStep(0);
    setQuantity(1);
    setSelectedSpec(undefined);
    setProviderID("");
    setEmail("");
    setPayment(undefined);
    setError("");
    setNotice("");
    setPolling(false);
    setPackMode("new");
    setRenewPackID(undefined);
    setSwitchConfirmed(false);
    setSwitchDialogOpen(false);
  }, [clearPolling]);

  const finishPayment = useCallback(
    (result: Payment) => {
      // The status endpoint only reports the order state, it does not repeat the
      // payment parameters. Merging is mandatory: replacing the record would
      // wipe the QR code and the cashier link while the order is still unpaid.
      const prev = paymentRef.current;
      const merged: Payment = {
        ...(prev ?? ({} as Payment)),
        ...result,
        qr_code: result.qr_code || prev?.qr_code,
        payment_url: result.payment_url || prev?.payment_url,
        request: result.request || prev?.request,
      };
      paymentRef.current = merged;
      setPayment(merged);
      setPolling(false);

      if (result.status === PaymentStatus.fulfilled) {
        clearPolling();
        setNotice("");
        setStep(3);
        // Hand over immediately: the order is already fulfilled server-side, so any
        // extra delay only postpones the product (a real-name QR code, for example).
        if (!completedRef.current) {
          completedRef.current = true;
          if (openRef.current) {
            onPaymentCompleted?.(result);
          }
        }
        return;
      }
      if (result.status === PaymentStatus.canceled || result.status === PaymentStatus.fulfill_failed) {
        clearPolling();
        setStep(4);
        setError(t("application:vas.fulfillFailed"));
        return;
      }
      if (result.status === PaymentStatus.paid || result.status === PaymentStatus.fulfilling) {
        // Money received, fulfilment still running: keep the QR code on screen
        // and keep polling until the order reaches a final state. "fulfilling"
        // is the same situation from the buyer's point of view.
        setNotice(t("application:vas.paymentReceived"));
        return;
      }
      // Still unpaid: leave the dialog exactly as it is and say so explicitly,
      // which is what used to be missing.
      setNotice(t("application:vas.notPaidYet"));
    },
    [clearPolling, onPaymentCompleted, t],
  );

  const pollPayment = useCallback(() => {
    const current = paymentRef.current;
    if (!current || !current.trade_no || current.status === PaymentStatus.fulfilled) {
      return;
    }
    if (!current.payment_sign) {
      // Without the poll signature the status endpoint rejects the request, so
      // the "I've paid" click used to do nothing at all. Surface the reason.
      setError(t("application:vas.statusSignMissing"));
      return;
    }
    setPolling(true);
    setError("");
    setNotice("");
    dispatch(getPaymentStatus(current.trade_no, current.payment_sign))
      .then((result) => {
        // finishPayment merges the status into the existing record and keeps the
        // QR code / cashier link, so it must not be overwritten beforehand.
        finishPayment(result);
      })
      .catch((e: Error) => {
        setNotice("");
        setError(e.message || t("application:vas.statusCheckFailed"));
      })
      .finally(() => setPolling(false));
  }, [dispatch, finishPayment, t]);

  // Both the QR code and the "open page" button are shown on every device: a
  // phone can open the cashier page too, and a desktop can scan the code.
  const rawLink = payment?.payment_url || payment?.request?.url || "";
  // Only http(s) targets can be opened in a new window; weixin:// style QR
  // payloads are scan-only.
  const linkURL = /^https?:\/\//i.test(rawLink) ? rawLink : "";
  const qrValue = payment?.qr_code || payment?.payment_url || payment?.request?.url || "";
  const openTarget = linkURL || qrValue;

  const startPayment = useCallback(
    (selectedProvider?: string, confirmedSwitch?: boolean) => {
      if (!paymentSetting) {
        return;
      }
      // A group switch discards the buyer's remaining days, so it may only be
      // submitted after the warning was accepted. The server enforces the same
      // rule; opening the warning here keeps the two in sync.
      if (needConfirmSwitch && !confirmedSwitch && !switchConfirmed) {
        setSwitchDialogOpen(true);
        return;
      }
      const provider = (selectedProvider || providerID || paymentOptions[0]?.id || "").replace(/\s/g, "");
      if (!provider) {
        return;
      }
      setPolling(true);
      setError("");
      setNotice("");
      dispatch(
        createPayment({
          product: {
            type,
            sku_id: productId,
          },
          type,
          sku_id: productId,
          spec: specsMode && selectedSpec ? String(selectedSpec.days) : undefined,
          quantity,
          email,
          provider_id: provider,
          use_points: provider === "points",
          payment_method: provider,
          language: i18next.language,
          // "renew" only when a target pack is actually selected. Choosing to
          // stack a new pack must send nothing at all: the server accepts only
          // "" (legacy: stack) and "renew", and would reject "new" with
          // "Invalid storage pack mode" — a validation error for a UI state the
          // dialog created itself.
          pack_mode: renewing ? "renew" : undefined,
          pack_id: renewing ? renewTarget?.id : undefined,
          confirm_switch: needConfirmSwitch ? true : undefined,
        }),
      )
        .then((result) => {
          paymentRef.current = result;
          setPayment(result);
          paymentStarted.current = true;
          clearPolling();
          if (!result.request?.payment_needed || result.status === PaymentStatus.fulfilled) {
            finishPayment(result);
            return;
          }
          setStep(2);
          // Never navigate away on our own: the dialog shows the QR code plus an
          // explicit "open in new window" action instead.
          // Poll fast while the user is likely paying (a status call also performs
          // fulfilment server-side, so this is what actually shortens the wait),
          // then fall back to the slow cadence for long-lived dialogs.
          let ticks = 0;
          pollTimer.current = setInterval(() => {
            ticks += 1;
            pollPayment();
            if (ticks === 20) {
              clearPolling();
              pollTimer.current = setInterval(pollPayment, 10000);
            }
          }, 3000);
        })
        .catch((e: Error) => {
          setStep(4);
          setError(e.message);
        })
        .finally(() => setPolling(false));
    },
    [
      clearPolling,
      dispatch,
      email,
      finishPayment,
      hasRenewOption,
      needConfirmSwitch,
      paymentOptions,
      paymentSetting,
      pollPayment,
      productId,
      providerID,
      quantity,
      renewTarget,
      renewing,
      specsMode,
      selectedSpec,
      switchConfirmed,
      t,
      type,
    ],
  );

  useEffect(() => {
    if (!open) {
      reset();
      return;
    }
    if (initialPayment) {
      paymentRef.current = initialPayment;
      setPayment(initialPayment);
      paymentStarted.current = true;
      completedRef.current = false;
      setStep(2);
      return;
    }
    // Once the order has been created, never re-run the setup steps below: a
    // rebuilt siteConfig / paymentOptions object used to reset `step` back to 1
    // and wipe the QR code while the dialog was waiting for payment.
    if (paymentStarted.current) {
      return;
    }
    // 积分充值与按时长计费的商品必须先让用户选择数量/时长/规格，
    // 不能直接跳到支付方式，否则多渠道时会直接进入下单流程。
    const firstStep = type === ProductType.points || duration > 0 || specsMode ? 0 : 1;
    // The dialog can be opened from pages that never load the VAS section (the
    // real-name page, for example). Without that section paymentSetting stays
    // undefined and the dialog showed an empty step with a disabled button, so
    // fetch it here to make every entry point work.
    if (!paymentSetting) {
      dispatch(loadSiteConfig("vas")).then((ok) => {
        if (!ok && open) {
          setStep(4);
          setError(t("application:vas.paymentConfigFailed"));
        }
      });
      setStep(0);
      return;
    }
    if (paymentOptions.length === 1 && loggedIn) {
      setProviderID(paymentOptions[0].id);
      setStep(firstStep);
      return;
    }
    if (paymentOptions.length === 0) {
      // Spec-priced products may carry a points price on the spec itself while
      // the SKU base price has none — the option list only fills in after the
      // buyer picks a spec. Failing here would make such products unpurchasable.
      if (specsMode) {
        setEmail("");
        setProviderID("");
        setStep(firstStep);
        return;
      }
      setStep(4);
      setError(t("application:vas.noAvailableSharePurchaseMethod"));
      return;
    }
    setEmail("");
    setProviderID(paymentOptions[0]?.id ?? "");
    setStep(firstStep);
  }, [dispatch, duration, initialPayment, loggedIn, open, paymentOptions, paymentSetting, reset, specsMode, t, type]);

  useEffect(() => {
    if (step === 1 && paymentOptions.length === 1 && loggedIn && !paymentStarted.current) {
      paymentStarted.current = true;
      startPayment(paymentOptions[0].id);
    }
  }, [loggedIn, paymentOptions, startPayment, step]);

  useEffect(() => clearPolling, [clearPolling]);

  // A cashier page opened in a new window leaves this tab idle. When the user
  // comes back (window focus or tab visible) query the order right away instead
  // of waiting for the next poll tick, so the product opens immediately.
  useEffect(() => {
    if (!open) {
      return;
    }
    const checkNow = () => {
      if (document.visibilityState !== "visible") {
        return;
      }
      // Skip terminal orders: re-polling a canceled/fulfilled one on every focus
      // would just repeat the same answer.
      const current = paymentRef.current;
      if (
        !current ||
        current.status === PaymentStatus.fulfilled ||
        current.status === PaymentStatus.canceled ||
        current.status === PaymentStatus.fulfill_failed
      ) {
        return;
      }
      pollPayment();
    };
    window.addEventListener("focus", checkNow);
    document.addEventListener("visibilitychange", checkNow);
    return () => {
      window.removeEventListener("focus", checkNow);
      document.removeEventListener("visibilitychange", checkNow);
    };
  }, [open, pollPayment]);

  const close = () => {
    // Closing must always work. An in-flight status query used to lock the X
    // button for a second or two, which reads as a frozen dialog. The order
    // lives on the server, so leaving does not lose anything.
    clearPolling();
    onClose();
  };

  const cashPrice = formatPrice(
    paymentSetting?.currency_mark ?? "¥",
    specsMode
      ? effectivePriceUnit
      : priceCashUnit * (Number.isNaN(quantity) ? 1 : quantity),
    paymentSetting?.currency_unit ?? 100,
  );
  const specCurrencyUnit = paymentSetting?.currency_unit ?? 100;
  const specCurrencyMark = paymentSetting?.currency_mark ?? "¥";

  return (
    <DraggableDialog
      title={t("application:vas.purchaseSomething", { name: effectiveName })}
      hideOk
      dialogProps={{
        open,
        onClose: close,
        fullWidth: true,
        maxWidth: "xs",
        PaperProps: { sx: { borderRadius: 2.5, overflow: "hidden" } },
      }}
    >
      <DialogContent sx={{ px: 3, pb: 2 }}>
        {step === 0 && !paymentSetting && (
          <Box sx={{ py: 6, textAlign: "center" }}>
            <CircularProgress size={24} />
          </Box>
        )}
        {step === 0 && paymentSetting && (
          <Stack spacing={2} sx={{ pt: 1 }}>
            {safePurchaseNotice && (
              <Box
                sx={{
                  border: "1px solid",
                  borderColor: "divider",
                  borderRadius: 1.5,
                  bgcolor: "action.hover",
                  p: 1.5,
                  fontSize: "0.85rem",
                  wordBreak: "break-word",
                  "& p": { m: 0 },
                  "& p + p": { mt: 1 },
                  "& img": { maxWidth: "100%", height: "auto" },
                }}
                dangerouslySetInnerHTML={{ __html: safePurchaseNotice }}
              />
            )}
            {hasRenewOption && (
              <Stack
                spacing={1.5}
                sx={{
                  p: 1.5,
                  borderRadius: 2,
                  border: "1px solid",
                  borderColor: "divider",
                  bgcolor: "action.hover",
                }}
              >
                <Typography variant="body2" color="text.secondary">
                  {t("application:vas.packPurchaseModeHint")}
                </Typography>
                <Stack direction="row" spacing={1}>
                  <Chip
                    label={t("application:vas.packModeRenew")}
                    clickable
                    color={packMode === "renew" ? "primary" : "default"}
                    variant={packMode === "renew" ? "filled" : "outlined"}
                    onClick={() => {
                      setPackMode("renew");
                      setRenewPackID((prev) => prev ?? activePacks[0]?.id);
                    }}
                  />
                  <Chip
                    label={t("application:vas.packModeNew")}
                    clickable
                    color={packMode === "new" ? "primary" : "default"}
                    variant={packMode === "new" ? "filled" : "outlined"}
                    onClick={() => {
                      setPackMode("new");
                      setRenewPackID(undefined);
                    }}
                  />
                </Stack>
                {packMode === "renew" && (
                  <FormControl variant="outlined" fullWidth size="small">
                    <InputLabel>{t("application:vas.packRenewTarget")}</InputLabel>
                    <Select
                      variant="outlined"
                      label={t("application:vas.packRenewTarget")}
                      value={renewPackID ?? ""}
                      onChange={(event) => setRenewPackID(Number(event.target.value))}
                    >
                      {activePacks.map((pack) => (
                        <MenuItem dense key={pack.id} value={pack.id}>
                          {t("application:vas.packRenewTargetItem", {
                            name: pack.name,
                            size: sizeToString(pack.size),
                            days: pack.remain_days ?? 0,
                          })}
                        </MenuItem>
                      ))}
                    </Select>
                  </FormControl>
                )}
                {packMode === "renew" && renewTarget && (
                  <Typography variant="caption" color="text.secondary">
                    {t("application:vas.packRenewHint", {
                      expire: renewTarget.expire_at
                        ? new Date(renewTarget.expire_at).toLocaleDateString()
                        : "-",
                      days: renewTarget.remain_days ?? 0,
                    })}
                  </Typography>
                )}
              </Stack>
            )}
            {specsMode && (
              <Stack
                spacing={1.5}
                sx={{
                  p: 1.5,
                  borderRadius: 2,
                  border: "1px solid",
                  borderColor: "divider",
                  bgcolor: "action.hover",
                }}
              >
                <Typography variant="body2" color="text.secondary">
                  {t("application:vas.selectDurationSpec")}
                </Typography>
                <Box
                  sx={{
                    display: "grid",
                    gridTemplateColumns: "repeat(auto-fit, minmax(120px, 1fr))",
                    gap: 1,
                    width: "100%",
                  }}
                >
                {specs!.map((spec) => {
                  const effDiscount = spec.discount ?? discount ?? 0;
                  const discounted = effDiscount > 0 && effDiscount < 100;
                  const finalPrice = discountedSpecPrice(spec.price, effDiscount);
                  const specPoints = spec.points ? discountedSpecPrice(spec.points, effDiscount) : 0;
                  const selected = selectedSpec?.days === spec.days;
                  const rate = effDiscount / 10;
                  const discountBadge = t("application:vas.discountBadge", {
                    rate: Number.isInteger(rate) ? rate : rate.toFixed(1),
                    percent: 100 - effDiscount,
                  });
                  return (
                    <Box
                      key={spec.days}
                      onClick={() => setSelectedSpec(spec)}
                      sx={{
                        position: "relative",
                        minWidth: 0,
                        minHeight: 96,
                        px: 1.5,
                        pt: discounted ? 2.5 : 1.5,
                        pb: 1.5,
                        borderRadius: 2,
                        textAlign: "center",
                        cursor: "pointer",
                        border: "1px solid",
                        borderColor: selected ? "primary.main" : "divider",
                        bgcolor: selected ? "primary.main" : "background.paper",
                        color: selected ? "primary.contrastText" : "text.primary",
                        boxShadow: selected ? 2 : "none",
                        transition: (theme) => theme.transitions.create(["background-color", "border-color", "box-shadow"]),
                        "&:hover": { borderColor: "primary.main" },
                      }}
                    >
                      {discounted && (
                        <Tooltip
                          title={t("application:vas.discountSaved", {
                            price: formatPrice(specCurrencyMark, spec.price - finalPrice, specCurrencyUnit),
                          })}
                          enterDelay={300}
                        >
                          <Chip
                            size="small"
                            label={discountBadge}
                            sx={{
                              position: "absolute",
                              top: 4,
                              right: 4,
                              height: 20,
                              fontSize: 11,
                              fontWeight: 700,
                              bgcolor: selected ? "rgba(255,255,255,0.24)" : "error.main",
                              color: selected ? "primary.contrastText" : "common.white",
                              "& .MuiChip-label": { px: 0.75 },
                            }}
                          />
                        </Tooltip>
                      )}
                      <Typography variant="body2" fontWeight={600} noWrap>
                        {spec.label || t("application:vas.specDayUnit", { num: spec.days })}
                      </Typography>
                      <Typography variant="body2" fontWeight={600}>
                        {formatPrice(specCurrencyMark, finalPrice, specCurrencyUnit)}
                      </Typography>
                      {discounted && (
                        <Typography
                          variant="caption"
                          sx={{
                            textDecoration: "line-through",
                            color: selected ? "primary.contrastText" : "text.secondary",
                            opacity: selected ? 0.8 : 1,
                          }}
                        >
                          {formatPrice(specCurrencyMark, spec.price, specCurrencyUnit)}
                        </Typography>
                      )}
                      {specPoints > 0 && pointsEnabled && (
                        <Box
                          component="span"
                          sx={{
                            display: "inline-flex",
                            alignItems: "center",
                            gap: 0.5,
                            ml: 0.5,
                            color: selected ? "primary.contrastText" : "text.secondary",
                          }}
                        >
                          <CoinStack sx={{ fontSize: 14 }} />
                          <Typography variant="caption" component="span">
                            {specPoints}
                          </Typography>
                        </Box>
                      )}
                    </Box>
                  );
                })}
                </Box>
              </Stack>
            )}
            {duration > 0 && !specsMode && !renewing && (
              <TextField
                label={t("application:vas.purchaseDuration")}
                type="number"
                variant="filled"
                value={quantity}
                onChange={(event) => setQuantity(parseInt(event.target.value) || 0)}
                slotProps={{
                  htmlInput: { step: 1, min: 1, max: Math.pow(2, 31) - 1 },
                  input: {
                    endAdornment: (
                      <InputAdornment position="end">
                        <Typography sx={{ pt: "10px" }}>
                          x{" "}
                          {t("application:vas.validDurationDays", {
                            num: Math.ceil(duration / 86400),
                          })}
                        </Typography>
                      </InputAdornment>
                    ),
                  },
                }}
              />
            )}
            {type === ProductType.points && (
              <>
                <TextField
                  label={t("application:vas.creditsNum")}
                  type="number"
                  variant="filled"
                  value={quantity}
                  onChange={(event) => setQuantity(parseInt(event.target.value) || 0)}
                  slotProps={{
                    htmlInput: { step: 1, min: 1, max: Math.pow(2, 31) - 1 },
                  }}
                />
                <Stack direction="row" spacing={1} sx={{ flexWrap: "wrap", gap: 1 }}>
                  {[1, 5, 10, 50, 100, 500].map((preset) => (
                    <Chip
                      key={preset}
                      label={preset}
                      clickable
                      onClick={() => setQuantity(preset)}
                      color={quantity === preset ? "primary" : "default"}
                      variant={quantity === preset ? "filled" : "outlined"}
                    />
                  ))}
                </Stack>
              </>
            )}
            {pricePoints > 0 && pointsEnabled && !specsMode && (
              <Typography
                variant="caption"
                color="text.secondary"
                sx={{ display: "flex", alignItems: "center", gap: 0.5 }}
              >
                <Trans
                  i18nKey="application:vas.pointsPayAvailable"
                  components={[
                    <Box key="points" component="span" sx={{ display: "inline-flex", alignItems: "center", gap: 0.5 }}>
                      <CoinStack sx={{ fontSize: 16 }} />
                      {pricePoints * (Number.isNaN(quantity) ? 1 : quantity)}
                    </Box>,
                  ]}
                />
              </Typography>
            )}
            {specsMode && effectivePoints > 0 && pointsEnabled && (
              <Typography
                variant="caption"
                color="text.secondary"
                sx={{ display: "flex", alignItems: "center", gap: 0.5 }}
              >
                <Trans
                  i18nKey="application:vas.pointsPayAvailable"
                  components={[
                    <Box key="points" component="span" sx={{ display: "inline-flex", alignItems: "center", gap: 0.5 }}>
                      <CoinStack sx={{ fontSize: 16 }} />
                      {effectivePoints}
                    </Box>,
                  ]}
                />
              </Typography>
            )}
            {specsMode && selectedSpec && paymentOptions.length === 0 && (
              <Alert severity="error">{t("application:vas.noAvailableSharePurchaseMethod")}</Alert>
            )}
            <Button
              variant="contained"
              size="large"
              disabled={
                // A renewal pins quantity to 1 (see the effect above), so the
                // quantity branch already passes; it still has to honour the
                // spec and payment-method requirements, otherwise the buyer can
                // reach the cashier with no spec and get "Duration spec is
                // required" back from the server.
                specsMode
                  ? !selectedSpec || paymentOptions.length === 0
                  : !quantity || quantity <= 0
              }
              onClick={() => setStep(1)}
              sx={{ mt: 0.5, borderRadius: 2, py: 1.2, fontWeight: 700, boxShadow: 2 }}
            >
              {needConfirmSwitch
                ? t("application:vas.switchContinue", { price: cashPrice })
                : t("application:vas.payAmount", { price: cashPrice })}
            </Button>
          </Stack>
        )}

        {step === 1 && (
          <Stack spacing={3} sx={{ pt: 1 }}>
            {paymentOptions.length > 1 && (
              <FormControl variant="outlined" fullWidth>
                <InputLabel>{t("application:vas.paymentMethod")}</InputLabel>
                <Select
                  variant="outlined"
                  label={t("application:vas.paymentMethod")}
                  value={providerID}
                  onChange={(event) => setProviderID(event.target.value)}
                >
                  {paymentOptions.map((option) => (
                    <MenuItem dense key={option.id} value={option.id}>
                      {option.points ? (
                        <Box component="span" sx={{ display: "inline-flex", alignItems: "center", gap: 0.5 }}>
                          <CoinStack sx={{ fontSize: 18 }} />
                          {quantity * option.points}
                        </Box>
                      ) : (
                        option.name
                      )}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            )}
            {!loggedIn && (
              <TextField
                variant="outlined"
                value={email}
                onChange={(event) => setEmail(event.target.value)}
                label={t("application:login.email")}
                helperText={t("application:vas.paymentEmailHelper")}
                fullWidth
              />
            )}
            <Stack direction="row" spacing={1}>
              <Button onClick={() => setStep(0)} variant="outlined" size="large" disabled={polling} sx={{ borderRadius: 2 }}>
                {t("application:login.back")}
              </Button>
              <Button
                onClick={() => startPayment()}
                variant="contained"
                size="large"
                sx={{ flexGrow: 1, borderRadius: 2, py: 1.1, fontWeight: 700 }}
                disabled={(!loggedIn && !email) || !providerID || polling}
              >
                {t("application:login.continue")}
              </Button>
            </Stack>
          </Stack>
        )}

        {step === 2 && payment?.request && (
          <Stack spacing={2} sx={{ pt: 1 }}>
            {error && <Alert severity="error">{error}</Alert>}
            {notice && <Alert severity="warning">{notice}</Alert>}
            <Typography variant="body2" color="text.secondary">
              {t("application:vas.scanToPay")}
            </Typography>
            {qrValue && (
              <Box sx={{ display: "flex", justifyContent: "center" }}>
                <QRCodeSVG value={qrValue} size={200} />
              </Box>
            )}
            {openTarget && (
              <Button
                variant="outlined"
                onClick={() => {
                  window.open(openTarget, "_blank", "noopener,noreferrer");
                }}
              >
                {t("application:vas.openPaymentPage")}
              </Button>
            )}
            {!linkURL && qrValue && (
              <Typography variant="caption" color="text.secondary" textAlign="center">
                {t("application:vas.scanOnlyHint")}
              </Typography>
            )}
            <LoadingButton onClick={pollPayment} variant="contained" loading={polling}>
              {t("application:vas.paidButton")}
            </LoadingButton>
          </Stack>
        )}

        {step === 3 && (
          <Stack sx={{ display: "flex", alignItems: "center", pt: 7, pb: 9 }}>
            <CheckCircleFilled fontSize="large" color="success" />
            <Typography variant="h6" color="success.main" sx={{ mt: 1 }}>
              {t("application:vas.paymentSuccess")}
            </Typography>
          </Stack>
        )}

        {step === 4 && (
          <Alert severity="error" sx={{ mt: 2 }}>
            <Typography variant="inherit" fontWeight={600}>
              {t("application:vas.paymentFailedTitle")}
            </Typography>
            {error}
          </Alert>
        )}
      </DialogContent>
      {/* The two switch cases share one dialog and differ only in wording: the
          buyer is either leaving a group or replacing a spec within the same
          group, and in both cases the remaining days are forfeited. */}
      <DraggableDialog
        title={
          purchaseMode === PurchaseMode.SwitchSku
            ? t("application:vas.switchSkuTitle")
            : t("application:vas.switchGroupTitle")
        }
        hideOk
        dialogProps={{
          open: switchDialogOpen,
          onClose: () => setSwitchDialogOpen(false),
          fullWidth: true,
          maxWidth: "xs",
          PaperProps: { sx: { borderRadius: 2.5 } },
        }}
      >
        <DialogContent sx={{ px: 3, pb: 2 }}>
          <Stack spacing={2} sx={{ pt: 1 }}>
            <Alert severity="warning" sx={{ alignItems: "flex-start" }}>
              <Stack spacing={0.5}>
                <Typography variant="body2">
                  {purchaseMode === PurchaseMode.SwitchSku
                    ? t("application:vas.switchSkuWarning", { name: effectiveName })
                    : t("application:vas.switchGroupWarning", {
                        group: membership?.groupID ?? "-",
                      })}
                </Typography>
                {membership?.expiresAt && (
                  <Typography variant="body2">
                    {t("application:vas.switchExpireInfo", {
                      expire: new Date(membership.expiresAt).toLocaleDateString(),
                      days: membershipRemainDays,
                    })}
                  </Typography>
                )}
                <Typography variant="body2" fontWeight={600}>
                  {t("application:vas.switchLoseWarning")}
                </Typography>
              </Stack>
            </Alert>
            <Stack direction="row" spacing={1}>
              <Button
                onClick={() => setSwitchDialogOpen(false)}
                variant="outlined"
                size="large"
                sx={{ borderRadius: 2 }}
              >
                {t("application:vas.switchCancel")}
              </Button>
              <Button
                onClick={() => {
                  setSwitchConfirmed(true);
                  setSwitchDialogOpen(false);
                  // Continue straight into the cashier: the buyer already
                  // answered the only question the dialog was going to ask.
                  startPayment(undefined, true);
                }}
                variant="contained"
                color="warning"
                size="large"
                sx={{ flexGrow: 1, borderRadius: 2, py: 1.1, fontWeight: 700 }}
              >
                {purchaseMode === PurchaseMode.SwitchSku
                  ? t("application:vas.switchSkuConfirm")
                  : t("application:vas.switchGroupConfirm")}
              </Button>
            </Stack>
          </Stack>
        </DialogContent>
      </DraggableDialog>
    </DraggableDialog>
  );
};

export default PurchaseDialog;
