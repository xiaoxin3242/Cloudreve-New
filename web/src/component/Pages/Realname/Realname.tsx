import { LoadingButton } from "@mui/lab";
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Container,
  Divider,
  Grid2,
  MenuItem,
  Stack,
  TextField,
  Typography,
} from "@mui/material";
import { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useTranslation } from "react-i18next";
import {
  cancelRealname,
  getRealnameConfig,
  getRealnameStatus,
  queryRealname,
  RealnameConfig,
  RealnameVerification,
  submitRealname,
} from "../../../api/realname.ts";
import { ProductType } from "../../../api/dashboard.ts";
import { getUserMe } from "../../../api/api.ts";
import SessionManager from "../../../session";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { loadSiteConfig } from "../../../redux/thunks/site";
import { formatPrice } from "../../../util/index.ts";
import PurchaseDialog from "../Shop/PurchaseDialog.tsx";
import ShieldLock from "../../Icons/ShieldLock.tsx";
import PageContainer from "../PageContainer.tsx";
import PageHeader from "../PageHeader.tsx";
import RealnameAuthDialog from "./RealnameAuthDialog.tsx";

const methodKeys: Record<string, string> = {
  face: "realname.methodFace",
  video: "realname.methodVideo",
  face_video: "realname.methodFaceVideo",
  h5_authority: "realname.methodH5",
};

const statusKeys: Record<string, string> = {
  pending: "realname.statusPending",
  processing: "realname.statusProcessing",
  verified: "realname.statusVerified",
  rejected: "realname.statusRejected",
  expired: "realname.statusExpired",
  revoked: "realname.statusRevoked",
  pending_payment: "realname.statusPendingPayment",
};

const statusColors: Record<string, "default" | "warning" | "success" | "error" | "info"> = {
  pending: "info",
  processing: "warning",
  verified: "success",
  rejected: "error",
  expired: "default",
  revoked: "default",
};

const priceUnitKeys: Record<string, string> = {
  credit: "realname.priceCredit",
  balance: "realname.priceBalance",
  payment: "realname.pricePayment",
};

// formatCountdown renders the remaining session time as mm:ss (or hh:mm:ss).
const formatCountdown = (ms: number): string => {
  const total = Math.max(0, Math.ceil(ms / 1000));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  const pad = (value: number) => String(value).padStart(2, "0");
  return hours > 0 ? `${pad(hours)}:${pad(minutes)}:${pad(seconds)}` : `${pad(minutes)}:${pad(seconds)}`;
};

const Realname = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation();
  const paymentSetting = useAppSelector((state) => state.siteConfig.vas?.config?.payment);
  const [searchParams] = useSearchParams();
  const [config, setConfig] = useState<RealnameConfig>();
  const [verification, setVerification] = useState<RealnameVerification | null>();
  const [loading, setLoading] = useState(true);
  // A failed configuration load must not be rendered as "verification is not
  // required": that would tell the user everything is fine while the group may
  // actually still be restricted.
  const [loadFailed, setLoadFailed] = useState(false);
  const [reloadKey, setReloadKey] = useState(0);
  const [submitting, setSubmitting] = useState(false);
  const [name, setName] = useState("");
  const [idcard, setIdcard] = useState("");
  const [method, setMethod] = useState("");
  const [error, setError] = useState("");
  // Provider page shown in the dialog instead of navigating the whole tab away.
  const [authURL, setAuthURL] = useState("");
  const [paymentOpen, setPaymentOpen] = useState(false);
  const [paymentVerificationID, setPaymentVerificationID] = useState<number>();
  // Guards the "cancel pending payment" action: it disables the button while the
  // request is in flight so a double click cannot cancel twice.
  const [cancelling, setCancelling] = useState(false);

  const token = searchParams.get("code") ?? searchParams.get("token") ?? "";

  const availableMethods = useMemo(() => {
    return config?.template?.methods ?? [];
  }, [config]);

  // The provider hands back a single-use code/token in the URL. Removing it after
  // redemption stops a refresh (or a failed redemption) from querying a record
  // that no longer exists and logging another 41007.
  const stripReturnCode = () => {
    try {
      const url = new URL(window.location.href);
      let changed = false;
      for (const key of ["code", "token"]) {
        if (url.searchParams.has(key)) {
          url.searchParams.delete(key);
          changed = true;
        }
      }
      if (changed) {
        window.history.replaceState(null, "", url.toString());
      }
    } catch {
      // Ignore URL parsing failures, the page still works.
    }
  };

  useEffect(() => {
    // The price/currency shown here and in the purchase dialog come from the VAS
    // section, which this page never loaded before: the dialog could open with
    // no payment method at all.
    dispatch(loadSiteConfig("vas"));
    // The user's group may have been upgraded by the verification, so keep the
    // session copy fresh; otherwise in-app navigation keeps rendering the old
    // group's permissions until a full reload.
    dispatch(getUserMe())
      .then((u) => SessionManager.updateUserIfExist(u))
      .catch(() => undefined);
  }, [dispatch]);

  useEffect(() => {
    let alive = true;
    setLoading(true);
    setLoadFailed(false);
    dispatch(getRealnameConfig())
      .then((resp) => {
        if (!alive) return;
        setConfig(resp);
        setVerification(resp?.verification ?? null);
        if (resp?.template?.methods?.length) {
          setMethod((current) => current || resp.template!.methods[0]);
        }
      })
      .catch(() => {
        if (alive) {
          setLoadFailed(true);
        }
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [dispatch, reloadKey]);

  useEffect(() => {
    if (!token) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    // The provider token is handed back as a single-use return code, so only
    // the first tick can redeem it. Subsequent ticks read the latest record of
    // the logged-in user instead.
    let codeConsumed = false;
    let attempts = 0;
    // Follow the configured session lifetime instead of a fixed three minutes;
    // a long TTL would otherwise stop the page before the session ends.
    const maxAttempts = Math.max(20, Math.ceil((config?.session_ttl_seconds ?? 1800) / 3) + 5);

    const poll = async () => {
      try {
        const firstQuery = !codeConsumed;
        const v = firstQuery ? await dispatch(queryRealname(token)) : await dispatch(getRealnameStatus());
        codeConsumed = true;
        if (stopped) return;
        setVerification(v);
        // The return code is single-use: leaving it in the URL makes a reload ask
        // the server to redeem it again, which surfaces as a "not found" error
        // right after a successful verification.
        if (firstQuery && v && v.status !== "pending" && v.status !== "processing") {
          // Keep the code while the session is still running: a reload then
          // re-redeems it (one failed request) and continues polling the status.
          stripReturnCode();
        }
        if (v?.status === "verified") {
          // The verification may have upgraded the group server-side. Refresh the
          // session copy so the sidebar, quotas and permission checks match the new
          // group without forcing the user to reload the page manually.
          dispatch(getUserMe())
            .then((u) => SessionManager.updateUserIfExist(u))
            .catch(() => undefined);
        }
        if (!v || v.status === "pending" || v.status === "processing") {
          // Give up after roughly three minutes so a rejected or abandoned
          // session does not poll forever.
          attempts += 1;
          if (attempts < maxAttempts) {
            timer = setTimeout(poll, 3000);
          }
        }
      } catch {
        // The code may already have been redeemed (refresh, browser back) or
        // belong to a record that no longer exists; stop retrying it.
        if (!codeConsumed) {
          stripReturnCode();
        }
        codeConsumed = true;
        if (!stopped) timer = setTimeout(poll, 5000);
      }
    };
    poll();

    return () => {
      stopped = true;
      if (timer) clearTimeout(timer);
    };
  }, [dispatch, token, config?.session_ttl_seconds]);

  const onSubmit = async (forceNew = false) => {
    setError("");
    if (!name.trim()) {
      setError(t("realname.nameRequired"));
      return;
    }
    if (!idcard.trim()) {
      setError(t("realname.idcardRequired"));
      return;
    }
    if (!/^\d{17}[\dXx]$/.test(idcard.trim())) {
      setError(t("realname.idcardInvalid"));
      return;
    }
    setSubmitting(true);
    try {
      const resp = await dispatch(
        submitRealname({
          method,
          name: name.trim(),
          idcard: idcard.trim(),
          force_new: forceNew || undefined,
        }),
      );
      if (resp?.require_payment && resp.verification_id) {
        setPaymentVerificationID(resp.verification_id);
        setPaymentOpen(true);
        // Refresh the record so the "pending payment" banner (with the cancel
        // action) is visible even if the user closes the dialog without paying.
        // Without this a second submit would only hit the duplicate-order guard,
        // leaving the user with an error and no cancel affordance on screen.
        refreshVerification();
        return;
      }
      if (resp?.url) {
        setAuthURL(resp.url);
        refreshVerification();
        return;
      }
      setError(t("realname.noUrl"));
    } catch (e) {
      setError(e instanceof Error && e.message ? e.message : t("realname.submitFailed"));
    } finally {
      setSubmitting(false);
    }
  };

  const onPaymentCompleted = async () => {
    setPaymentOpen(false);
    if (!paymentVerificationID) return;
    setError("");
    // 履约与认证记录的状态同步是异步的，刚支付完成时后端可能仍认为记录处于
    // 待支付。这里退避重试，成功后自动进入认证，用户不需要再点一次「立即认证」。
    for (let attempt = 0; attempt < 8; attempt += 1) {
      try {
        const resp = await dispatch(
          submitRealname(
            { method, name: "", idcard: "", verification_id: paymentVerificationID },
            { bypassSnackbar: () => true },
          ),
        );
        if (resp?.url) {
          setAuthURL(resp.url);
          refreshVerification();
          return;
        }
        if (!resp?.require_payment) {
          setError(t("realname.noUrl"));
          return;
        }
      } catch (e) {
        const code = (e as { code?: number } | undefined)?.code;
        // 41006 = 记录仍处于待支付、41019 = 已支付但履约进行中，均可继续等待；
        // 41018（已支付但履约失败）等其余错误直接提示，避免重复扣款。
        if (code !== 41006 && code !== 41019) {
          setError(e instanceof Error && e.message ? e.message : t("realname.resumeFailed"));
          return;
        }
      }
      if (attempt === 7) {
        setError(t("realname.paymentProcessing"));
        return;
      }
      // The order is normally fulfilled before the dialog hands over, so the first
      // attempt already succeeds; this short backoff only covers the rare window
      // where the record is still being restored.
      await new Promise((resolve) => setTimeout(resolve, 800));
    }
  };

  const refreshSeq = useRef(0);

  const refreshVerification = () => {
    const seq = ++refreshSeq.current;
    dispatch(getRealnameConfig())
      .then((resp) => {
        // Several refreshes can be in flight at once (submit + provider
        // callback). Accept only the newest response: a slower earlier one used
        // to overwrite a just-verified state back to "in progress".
        if (seq !== refreshSeq.current) {
          return;
        }
        setConfig(resp);
        setVerification(resp?.verification ?? null);
      })
      .catch(() => undefined);
  };

  const onCancelPending = async (id?: number) => {
    if (!id || cancelling) {
      return;
    }
    setCancelling(true);
    setError("");
    try {
      await dispatch(cancelRealname(id));
      // 记录置为 expired 后表单会重新渲染，用户可以填写新的姓名与证件号
      refreshVerification();
    } catch (e) {
      setError(e instanceof Error && e.message ? e.message : t("realname.cancelFailed"));
    } finally {
      setCancelling(false);
    }
  };

  const current = verification ?? config?.verification ?? null;
  const sessionActive = current?.status === "pending" || current?.status === "processing";
  const [nowTick, setNowTick] = useState(() => Date.now());

  // The remaining validity of the in-flight session. The backend supplies an
  // absolute deadline; the configured TTL is only a fallback for older records.
  const sessionRemainingMs = useMemo(() => {
    if (!sessionActive) {
      return 0;
    }
    const explicit = current?.session_expires_at ? Date.parse(current.session_expires_at) : NaN;
    const fallback = current?.created_at
      ? Date.parse(current.created_at) + (config?.session_ttl_seconds ?? 0) * 1000
      : NaN;
    const deadline = Number.isFinite(explicit) ? explicit : fallback;
    return Number.isFinite(deadline) ? Math.max(0, deadline - nowTick) : 0;
  }, [sessionActive, current?.session_expires_at, current?.created_at, config?.session_ttl_seconds, nowTick]);

  const sessionExpired = sessionActive && sessionRemainingMs <= 0;

  // Tick the countdown only while it is actually counting down. The previous
  // version kept a one-second interval alive after expiry (the record stays
  // "pending" until the user acts), re-rendering the whole page forever, and it
  // started from a possibly minutes-old timestamp, so a fresh submission showed
  // an inflated remaining time for the first second.
  useEffect(() => {
    if (!sessionActive || sessionExpired) {
      return;
    }
    setNowTick(Date.now());
    const timer = window.setInterval(() => setNowTick(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [sessionActive, sessionExpired]);
  const inProgress = sessionActive && !sessionExpired;
  const paidSession = !!current?.paid;
  const pendingPaymentSession = current?.status === "pending_payment";
  // A timed-out session always falls back to the identity form so the user can
  // correct their details; already-paid records are re-created without charging
  // again. An unpaid application keeps its identity and offers "continue
  // payment" instead, because retiring it could orphan an open payment order.
  const showIdentityForm = !inProgress && !pendingPaymentSession;

  // Reuse the in-flight record so the provider issues a fresh QR code without
  // asking the user to type their name and ID card again.
  const onResume = async () => {
    if (!current?.id) {
      return;
    }
    setError("");
    setSubmitting(true);
    try {
      const resp = await dispatch(
        submitRealname({
          method: current.method || method,
          name: "",
          idcard: "",
          verification_id: current.id,
        }),
      );
      if (resp?.require_payment && resp.verification_id) {
        setPaymentVerificationID(resp.verification_id);
        setPaymentOpen(true);
        return;
      }
      if (resp?.url) {
        setAuthURL(resp.url);
        // The provider call refreshed the record, so reload the deadline to
        // restart the countdown.
        refreshVerification();
        return;
      }
      setError(t("realname.noUrl"));
    } catch (e) {
      setError(e instanceof Error && e.message ? e.message : t("realname.resumeFailed"));
    } finally {
      setSubmitting(false);
    }
  };

  if (loading) {
    return (
      <PageContainer>
        <Container maxWidth="md">
          <PageHeader title={t("realname.title")} />
          <Box sx={{ py: 10, display: "flex", justifyContent: "center" }}>
            <CircularProgress size={28} />
          </Box>
        </Container>
      </PageContainer>
    );
  }

  if (loadFailed && !config) {
    return (
      <PageContainer>
        <Container maxWidth="md">
          <PageHeader title={t("realname.title")} />
          <Alert
            severity="error"
            action={
              <Button size="small" onClick={() => setReloadKey((key) => key + 1)}>
                {t("realname.retry")}
              </Button>
            }
          >
            {t("realname.loadFailed")}
          </Alert>
        </Container>
      </PageContainer>
    );
  }

  if (config && !config.enabled) {
    return (
      <PageContainer>
        <Container maxWidth="md">
          <PageHeader title={t("realname.title")} />
          <Alert severity="info">{t("realname.disabled")}</Alert>
        </Container>
      </PageContainer>
    );
  }

  const verified = current?.status === "verified";
  const countdownText = formatCountdown(sessionRemainingMs);
  const inProgressNotice = (config?.in_progress_html || t("realname.inProgressFallback"))
    .split("{倒计时}")
    .join(countdownText)
    .split("{countdown}")
    .join(countdownText);

  return (
    <PageContainer>
      <Container maxWidth="md">
        <PageHeader title={t("realname.title")} />
        <Stack spacing={2.5}>
          {config?.notice && (
            <Alert severity="info" sx={{ "& a": { color: "inherit", textDecoration: "underline" } }}>
              <Box sx={{ overflowWrap: "break-word" }} dangerouslySetInnerHTML={{ __html: config.notice }} />
            </Alert>
          )}

          {current && (
            <Card variant="outlined">
              <CardContent>
                <Stack direction="row" spacing={2} alignItems="flex-start">
                  <Box
                    sx={{
                      width: 44,
                      height: 44,
                      flexShrink: 0,
                      borderRadius: 2,
                      display: "flex",
                      alignItems: "center",
                      justifyContent: "center",
                      bgcolor: "action.hover",
                      color: "text.secondary",
                    }}
                  >
                    <ShieldLock />
                  </Box>
                  <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                    <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap">
                      <Typography variant="subtitle2" color="text.secondary">
                        {t("realname.statusTitle")}
                      </Typography>
                      <Chip
                        size="small"
                        label={t(statusKeys[current.status ?? ""] ?? current.status ?? "")}
                        color={statusColors[current.status ?? ""] ?? "default"}
                      />
                      {current.method && (
                        <Chip
                          size="small"
                          variant="outlined"
                          label={t(methodKeys[current.method ?? ""] ?? current.method ?? "")}
                        />
                      )}
                    </Stack>

                    {current.status === "verified" && current.expiring_soon && (
                      <Alert severity="warning" sx={{ mt: 1.5 }}>
                        {t("realname.expiryLoginSoon")}
                      </Alert>
                    )}

                    {current.status === "verified" && (
                      <Grid2 container spacing={2} sx={{ mt: 1.5 }}>
                        {current.real_name_mask && (
                          <Grid2 size={{ xs: 12, sm: 6 }}>
                            <Typography variant="caption" color="text.secondary">
                              {t("realname.name")}
                            </Typography>
                            <Typography variant="body2">{current.real_name_mask}</Typography>
                          </Grid2>
                        )}
                        {current.id_card_mask && (
                          <Grid2 size={{ xs: 12, sm: 6 }}>
                            <Typography variant="caption" color="text.secondary">
                              {t("realname.idcard")}
                            </Typography>
                            <Typography variant="body2">{current.id_card_mask}</Typography>
                          </Grid2>
                        )}
                        {current.verified_at && (
                          <Grid2 size={{ xs: 12, sm: 6 }}>
                            <Typography variant="body2">
                              {t("realname.verifiedAt", { time: new Date(current.verified_at).toLocaleString() })}
                            </Typography>
                          </Grid2>
                        )}
                        {current.expires_at && (
                          <Grid2 size={{ xs: 12, sm: 6 }}>
                            <Typography variant="body2">
                              {t("realname.expiresAt", { date: new Date(current.expires_at).toLocaleDateString() })}
                            </Typography>
                          </Grid2>
                        )}
                      </Grid2>
                    )}

                    {current.fail_reason && current.status !== "verified" && (
                      <Alert severity="error" sx={{ mt: 1.5 }}>
                        {current.fail_reason}
                      </Alert>
                    )}
                  </Box>
                </Stack>
              </CardContent>
            </Card>
          )}

          {config && !config.template && <Alert severity="success">{t("realname.notRequired")}</Alert>}

          {config?.template && (
            <Card>
              <CardContent sx={{ p: { xs: 2, sm: 3 } }}>
                <Typography variant="h6" fontWeight={600}>
                  {config.template.name}
                </Typography>
                {config.template.description && (
                  <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>
                    {config.template.description}
                  </Typography>
                )}

                {!config.template.enabled && (
                  <Alert severity="warning" sx={{ mt: 2 }}>
                    {t("realname.templateDisabled")}
                  </Alert>
                )}

                <Box
                  sx={{
                    mt: 2,
                    p: 2,
                    borderRadius: 1,
                    bgcolor: "action.hover",
                    display: "grid",
                    gap: 2,
                    gridTemplateColumns: { xs: "1fr", sm: "repeat(3, 1fr)" },
                  }}
                >
                  <Box>
                    <Typography variant="caption" color="text.secondary">
                      {t("realname.feeLabel")}
                    </Typography>
                    <Typography variant="body1" fontWeight={600}>
                      {config.template.price === 0
                        ? t("realname.free")
                        : paidSession
                          ? t("realname.paid")
                          : config.template.price_unit === "payment"
                            ? formatPrice(
                                paymentSetting?.currency_mark ?? "¥",
                                config.template.price,
                                paymentSetting?.currency_unit ?? 100,
                              )
                            : `${config.template.price} ${t(priceUnitKeys[config.template.price_unit] ?? config.template.price_unit)}`}
                    </Typography>
                  </Box>
                  {config.template.price > 0 && (
                    <Box>
                      <Typography variant="caption" color="text.secondary">
                        {t("realname.freeLabel")}
                      </Typography>
                      <Typography variant="body1" fontWeight={600}>
                        {config.free_remaining}
                      </Typography>
                    </Box>
                  )}
                  {config.template.valid_months > 0 && (
                    <Box>
                      <Typography variant="caption" color="text.secondary">
                        {t("realname.validityLabel")}
                      </Typography>
                      <Typography variant="body1" fontWeight={600}>
                        {config.template.valid_months} {t("realname.monthsUnit")}
                      </Typography>
                    </Box>
                  )}
                </Box>

                {config.template.notice && (
                  <Box sx={{ mt: 2 }}>
                    <Typography variant="subtitle2" color="text.secondary" sx={{ mb: 0.5 }}>
                      {t("realname.noticeTitle")}
                    </Typography>
                    <Box
                      sx={{ overflowWrap: "break-word", "& a": { color: "primary.main" } }}
                      dangerouslySetInnerHTML={{ __html: config.template.notice }}
                    />
                  </Box>
                )}

                {current?.status === "pending_payment" && (
                  <Alert
                    severity="warning"
                    sx={{ mt: 2 }}
                    action={
                      <Button
                        size="small"
                        color="warning"
                        disabled={cancelling}
                        onClick={() => onCancelPending(current?.id)}
                      >
                        {t("realname.cancelPending")}
                      </Button>
                    }
                  >
                    {t("realname.pendingPaymentHint")}
                  </Alert>
                )}

                {/* 待支付时复用已有记录直接继续支付，避免重新填表后另开一单；
                有效期内也可以重新获取二维码，不必重填身份 */}
                {!verified && config.template.enabled && (
                  <>
                    <Divider sx={{ my: 2.5 }} />
                    <Stack spacing={2}>
                      {inProgress && (
                        <Alert severity="warning" sx={{ "& a": { color: "inherit" } }}>
                          <Box
                            sx={{ overflowWrap: "break-word" }}
                            dangerouslySetInnerHTML={{ __html: inProgressNotice }}
                          />
                        </Alert>
                      )}
                      {sessionExpired && (
                        <Alert severity="warning">
                          {paidSession ? t("realname.sessionTimeoutPaid") : t("realname.sessionTimeout")}
                        </Alert>
                      )}
                      {showIdentityForm && (
                        <>
                          <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
                            <TextField
                              label={t("realname.name")}
                              value={name}
                              onChange={(e) => setName(e.target.value)}
                              size="small"
                              fullWidth
                            />
                            <TextField
                              label={t("realname.idcard")}
                              value={idcard}
                              onChange={(e) => setIdcard(e.target.value)}
                              size="small"
                              fullWidth
                            />
                          </Stack>
                          <TextField
                            select
                            label={t("realname.method")}
                            value={method}
                            onChange={(e) => setMethod(e.target.value)}
                            size="small"
                            fullWidth
                          >
                            {availableMethods.map((m) => (
                              <MenuItem key={m} value={m}>
                                {t(methodKeys[m] ?? m)}
                              </MenuItem>
                            ))}
                          </TextField>
                        </>
                      )}
                      {error && <Alert severity="error">{error}</Alert>}
                      <Box>
                        <LoadingButton
                          variant="contained"
                          size="large"
                          loading={submitting}
                          onClick={
                            pendingPaymentSession
                              ? () => {
                                  // Re-open the payment sheet for the existing order: the
                                  // resume endpoint rejects an unpaid record, so "continue
                                  // payment" must not create a second order.
                                  if (current?.id) {
                                    setPaymentVerificationID(current.id);
                                    setPaymentOpen(true);
                                  }
                                }
                              : showIdentityForm
                                ? () => onSubmit(sessionActive)
                                : () => onResume()
                          }
                          disabled={pendingPaymentSession ? !current?.id : showIdentityForm ? !method : !current?.id}
                          sx={{ minWidth: 168 }}
                        >
                          {pendingPaymentSession
                            ? t("realname.continuePayment")
                            : showIdentityForm
                              ? t("realname.start")
                              : t("realname.refreshQr")}
                        </LoadingButton>
                      </Box>
                      <Typography variant="caption" color="text.secondary">
                        {t("realname.hint")}
                      </Typography>
                    </Stack>
                  </>
                )}

                {verified && (
                  <Alert severity="success" sx={{ mt: 2 }}>
                    {t("realname.verified")}
                  </Alert>
                )}
              </CardContent>
            </Card>
          )}
          {config?.template && paymentVerificationID ? (
            <PurchaseDialog
              open={paymentOpen}
              type={ProductType.realname}
              name={config.template.name}
              productId={String(paymentVerificationID)}
              priceCashUnit={config.template.price}
              pricePoints={0}
              duration={0}
              onClose={() => setPaymentOpen(false)}
              onPaymentCompleted={onPaymentCompleted}
            />
          ) : null}
        </Stack>
        <RealnameAuthDialog
          open={!!authURL}
          url={authURL}
          ttlSeconds={config?.session_ttl_seconds}
          onClose={() => setAuthURL("")}
          onCompleted={() => {
            refreshVerification();
            // 认证已完成，去掉一次性的返回码，避免刷新后再次尝试兑换。
            stripReturnCode();
            // 实名通过后用户组可能已被自动升级，重新加载页面以刷新登录会话中的
            // 用户信息，否则前端仍按旧组渲染，看不到新权限。
            window.setTimeout(() => window.location.reload(), 800);
          }}
        />
      </Container>
    </PageContainer>
  );
};

export default Realname;
