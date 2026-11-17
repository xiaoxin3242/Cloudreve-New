import { LoadingButton } from "@mui/lab";
import {
  Alert,
  Box,
  Card,
  CardContent,
  Chip,
  Divider,
  MenuItem,
  Stack,
  TextField,
  Typography,
} from "@mui/material";
import { useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useTranslation } from "react-i18next";
import {
  getRealnameConfig,
  getRealnameStatus,
  queryRealname,
  RealnameConfig,
  RealnameVerification,
  submitRealname,
} from "../../../api/realname.ts";
import { ProductType } from "../../../api/dashboard.ts";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { formatPrice } from "../../../util/index.ts";
import PurchaseDialog from "../Shop/PurchaseDialog.tsx";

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

const Realname = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation();
  const paymentSetting = useAppSelector((state) => state.siteConfig.vas?.config?.payment);
  const [searchParams] = useSearchParams();
  const [config, setConfig] = useState<RealnameConfig>();
  const [verification, setVerification] = useState<RealnameVerification | null>();
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [name, setName] = useState("");
  const [idcard, setIdcard] = useState("");
  const [method, setMethod] = useState("");
  const [error, setError] = useState("");
  const [paymentOpen, setPaymentOpen] = useState(false);
  const [paymentVerificationID, setPaymentVerificationID] = useState<number>();

  const token = searchParams.get("code") ?? searchParams.get("token") ?? "";

  const availableMethods = useMemo(() => {
    return config?.template?.methods ?? [];
  }, [config]);

  useEffect(() => {
    let alive = true;
    dispatch(getRealnameConfig())
      .then((resp) => {
        if (!alive) return;
        setConfig(resp);
        setVerification(resp?.verification ?? null);
        if (resp?.template?.methods?.length) {
          setMethod((current) => current || resp.template!.methods[0]);
        }
      })
      .catch(() => undefined)
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [dispatch]);

  useEffect(() => {
    if (!token) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    // The provider token is handed back as a single-use return code, so only
    // the first tick can redeem it. Subsequent ticks read the latest record of
    // the logged-in user instead.
    let codeConsumed = false;
    let attempts = 0;

    const poll = async () => {
      try {
        const v = codeConsumed ? await dispatch(getRealnameStatus()) : await dispatch(queryRealname(token));
        codeConsumed = true;
        if (stopped) return;
        setVerification(v);
        if (!v || v.status === "pending" || v.status === "processing") {
          // Give up after roughly three minutes so a rejected or abandoned
          // session does not poll forever.
          attempts += 1;
          if (attempts < 60) {
            timer = setTimeout(poll, 3000);
          }
        }
      } catch {
        codeConsumed = true;
        if (!stopped) timer = setTimeout(poll, 5000);
      }
    };
    poll();

    return () => {
      stopped = true;
      if (timer) clearTimeout(timer);
    };
  }, [dispatch, token]);

  const onSubmit = async () => {
    setError("");
    if (!name.trim() || !idcard.trim()) {
      setError(t("realname.nameRequired"));
      return;
    }
    setSubmitting(true);
    try {
      const resp = await dispatch(submitRealname({ method, name: name.trim(), idcard: idcard.trim() }));
      if (resp?.require_payment && resp.verification_id) {
        setPaymentVerificationID(resp.verification_id);
        setPaymentOpen(true);
        return;
      }
      if (resp?.url) {
        window.location.href = resp.url;
        return;
      }
      setError(t("realname.noUrl"));
    } catch (e) {
      setError(e instanceof Error ? e.message : t("realname.submitFailed"));
    } finally {
      setSubmitting(false);
    }
  };

  const onPaymentCompleted = async () => {
    setPaymentOpen(false);
    if (!paymentVerificationID) return;
    try {
      const resp = await dispatch(
        submitRealname({ method, name: "", idcard: "", verification_id: paymentVerificationID }),
      );
      if (resp?.url) {
        window.location.href = resp.url;
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : t("realname.resumeFailed"));
    }
  };

  if (loading) {
    return (
      <Box sx={{ p: 3 }}>
        <Typography>{t("realname.loading")}</Typography>
      </Box>
    );
  }

  if (config && !config.enabled) {
    return (
      <Box sx={{ p: 3 }}>
        <Alert severity="info">{t("realname.disabled")}</Alert>
      </Box>
    );
  }

  const current = verification ?? config?.verification ?? null;
  const verified = current?.status === "verified";

  return (
    <Box sx={{ p: { xs: 2, md: 4 }, maxWidth: 760, mx: "auto" }}>
      <Typography variant="h5" fontWeight={600} gutterBottom>
        {t("realname.title")}
      </Typography>
      {config?.notice && (
        <Alert severity="info" sx={{ mb: 2 }}>
          {config.notice}
        </Alert>
      )}

      {current && (
        <Card sx={{ mb: 2 }}>
          <CardContent>
            <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap">
              <Typography variant="subtitle1">{t("realname.statusLabel")}</Typography>
              <Chip
                size="small"
                label={t(statusKeys[current.status ?? ""] ?? current.status ?? "")}
                color={statusColors[current.status ?? ""] ?? "default"}
              />
              {current.method && (
                <Chip size="small" variant="outlined" label={t(methodKeys[current.method ?? ""] ?? current.method ?? "")} />
              )}
            </Stack>
            {current.status === "verified" && (
              <Stack spacing={0.5} sx={{ mt: 1.5 }}>
                {current.real_name_mask && (
                  <Typography variant="body2">{t("realname.name")}: {current.real_name_mask}</Typography>
                )}
                {current.id_card_mask && (
                  <Typography variant="body2">{t("realname.idcard")}: {current.id_card_mask}</Typography>
                )}
                {current.verified_at && (
                  <Typography variant="body2">
                    {t("realname.verifiedAt", { time: new Date(current.verified_at).toLocaleString() })}
                  </Typography>
                )}
                {current.expires_at && (
                  <Typography variant="body2">
                    {t("realname.expiresAt", { date: new Date(current.expires_at).toLocaleDateString() })}
                  </Typography>
                )}
              </Stack>
            )}
            {current.fail_reason && current.status !== "verified" && (
              <Typography variant="body2" color="error" sx={{ mt: 1 }}>
                {current.fail_reason}
              </Typography>
            )}
          </CardContent>
        </Card>
      )}

      {!config?.template && (
        <Alert severity="success">{t("realname.notRequired")}</Alert>
      )}

      {config?.template && (
        <Card>
          <CardContent>
            <Typography variant="subtitle1" fontWeight={600}>
              {config.template.name}
            </Typography>
            {config.template.description && (
              <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>
                {config.template.description}
              </Typography>
            )}
            <Divider sx={{ my: 1.5 }} />
            {!config.template.enabled && (
              <Alert severity="warning" sx={{ mb: 1.5 }}>
                {t("realname.templateDisabled")}
              </Alert>
            )}
            <Stack spacing={0.5}>
              <Typography variant="body2">
                {t("realname.fee")}
                {config.template.price === 0
                  ? t("realname.free")
                  : config.template.price_unit === "payment"
                    ? formatPrice(
                        paymentSetting?.currency_mark ?? "¥",
                        config.template.price,
                        paymentSetting?.currency_unit ?? 100,
                      )
                    : `${config.template.price} ${t(priceUnitKeys[config.template.price_unit] ?? config.template.price_unit)}`}
              </Typography>
              <Typography variant="body2">{t("realname.freeLeft", { count: config.free_remaining })}</Typography>
              {config.template.valid_months > 0 && (
                <Typography variant="body2">
                    {t("realname.validity", { count: config.template.valid_months })}
                  </Typography>
              )}
            </Stack>

            {!verified && config.template.enabled && (
              <Stack spacing={2} sx={{ mt: 2 }}>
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
                {error && <Alert severity="error">{error}</Alert>}
                <LoadingButton
                  variant="contained"
                  loading={submitting}
                  onClick={onSubmit}
                  disabled={!method}
                >
                  {t("realname.start")}
                </LoadingButton>
                <Typography variant="caption" color="text.secondary">
                  {t("realname.hint")}
                </Typography>
              </Stack>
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
    </Box>
  );
};

export default Realname;