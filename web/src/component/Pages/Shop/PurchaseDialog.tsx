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
  Typography,
  useMediaQuery,
  useTheme,
} from "@mui/material";
import i18next from "i18next";
import { QRCodeSVG } from "qrcode.react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { createPayment, getPaymentStatus } from "../../../api/api";
import { Payment, PaymentStatus, ProductType } from "../../../api/dashboard";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { loadSiteConfig } from "../../../redux/thunks/site";
import SessionManager from "../../../session";
import { formatPrice } from "../../../util";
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
  onClose: () => void;
  onPaymentCompleted?: (payment: Payment) => void;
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
  onClose,
  onPaymentCompleted,
}: PurchaseDialogProps) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const paymentSetting = useAppSelector((state) => state.siteConfig.vas?.config?.payment);
  const pointsEnabled = useAppSelector((state) => state.siteConfig.vas?.config?.point_enabled);
  const [step, setStep] = useState(0);
  const [quantity, setQuantity] = useState(1);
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

  const paymentOptions = useMemo<PaymentOption[]>(() => {
    let options: PaymentOption[] = [...(paymentSetting?.providers ?? [])].map((provider) => ({
      id: provider.id,
      name: provider.name || provider.id,
    }));
    if (type === ProductType.share_link) {
      options = [];
    }
    if (pricePoints > 0 && pointsEnabled) {
      options.push({
        id: "points",
        name: t("application:vas.payWithPoints"),
        points: pricePoints,
      });
    }
    return options;
  }, [paymentSetting, pointsEnabled, pricePoints, t, type]);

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
    setProviderID("");
    setEmail("");
    setPayment(undefined);
    setError("");
    setNotice("");
    setPolling(false);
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

  const theme = useTheme();
  // A phone cannot scan its own screen, so the dialog offers the app scheme or
  // the cashier link instead of a QR code there.
  const isMobile = useMediaQuery(theme.breakpoints.down("sm"));
  const rawLink = payment?.payment_url || payment?.request?.url || "";
  // Only http(s) targets can be opened in a new window; weixin:// style QR
  // payloads are scan-only.
  const linkURL = /^https?:\/\//i.test(rawLink) ? rawLink : "";
  const qrValue = payment?.qr_code || payment?.payment_url || payment?.request?.url || "";
  const mobileTarget = linkURL || qrValue;

  const startPayment = useCallback(
    (selectedProvider?: string) => {
      if (!paymentSetting) {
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
          quantity,
          email,
          provider_id: provider,
          use_points: provider === "points",
          payment_method: provider,
          language: i18next.language,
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
      paymentOptions,
      paymentSetting,
      pollPayment,
      productId,
      providerID,
      quantity,
      t,
      type,
    ],
  );

  useEffect(() => {
    if (!open) {
      reset();
      return;
    }
    // Once the order has been created, never re-run the setup steps below: a
    // rebuilt siteConfig / paymentOptions object used to reset `step` back to 1
    // and wipe the QR code while the dialog was waiting for payment.
    if (paymentStarted.current) {
      return;
    }
    // 积分充值与按时长计费的商品必须先让用户选择数量/时长，
    // 不能直接跳到支付方式，否则多渠道时会直接进入下单流程。
    const firstStep = type === ProductType.points || duration > 0 ? 0 : 1;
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
      setStep(4);
      setError(t("application:vas.noAvailableSharePurchaseMethod"));
      return;
    }
    setEmail("");
    setProviderID(paymentOptions[0]?.id ?? "");
    setStep(firstStep);
  }, [dispatch, duration, loggedIn, open, paymentOptions, paymentSetting, reset, t, type]);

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
    priceCashUnit * (Number.isNaN(quantity) ? 1 : quantity),
    paymentSetting?.currency_unit ?? 100,
  );

  return (
    <DraggableDialog
      title={t("application:vas.purchaseSomething", { name })}
      hideOk
      dialogProps={{ open, onClose: close, fullWidth: true, maxWidth: "xs" }}
    >
      <DialogContent sx={{ px: 3, pb: 2 }}>
        {step === 0 && !paymentSetting && (
          <Box sx={{ py: 6, textAlign: "center" }}>
            <CircularProgress size={24} />
          </Box>
        )}
        {step === 0 && paymentSetting && (
          <Stack spacing={2} sx={{ pt: 1 }}>
            {duration > 0 && (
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
            {pricePoints > 0 && pointsEnabled && (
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
            <Button variant="contained" disabled={!quantity || quantity <= 0} onClick={() => setStep(1)}>
              {t("application:vas.payAmount", { price: cashPrice })}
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
              <Button onClick={() => setStep(0)} variant="outlined" disabled={polling}>
                {t("application:login.back")}
              </Button>
              <Button
                onClick={() => startPayment()}
                variant="contained"
                sx={{ flexGrow: 1 }}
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
              {isMobile ? t("application:vas.tapToPay") : t("application:vas.scanToPay")}
            </Typography>
            {!isMobile && qrValue && (
              <Box sx={{ display: "flex", justifyContent: "center" }}>
                <QRCodeSVG value={qrValue} size={200} />
              </Box>
            )}
            {(linkURL || (isMobile && qrValue)) && (
              <Button
                variant="outlined"
                onClick={() => {
                  const target = isMobile ? mobileTarget : linkURL;
                  if (!target) return;
                  if (isMobile) {
                    window.location.href = target;
                  } else {
                    window.open(target, "_blank", "noopener,noreferrer");
                  }
                }}
              >
                {t("application:vas.openPaymentPage")}
              </Button>
            )}
            {!linkURL && qrValue && !isMobile && (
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
    </DraggableDialog>
  );
};

export default PurchaseDialog;
