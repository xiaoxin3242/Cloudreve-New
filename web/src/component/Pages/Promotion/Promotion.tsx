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
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Grid2,
  IconButton,
  MenuItem,
  OutlinedInput,
  Stack,
  Tab,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tabs,
  TextField,
  Tooltip,
  Typography,
} from "@mui/material";
import { QRCodeSVG } from "qrcode.react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router-dom";
import {
  promotionApply,
  promotionCreateWithdrawal,
  promotionListMyWithdrawals,
  promotionListRewards,
  promotionOverview,
  PromotionOverviewResponse,
  PromotionRankEntry,
  PromotionReward,
  promotionRank,
  PromotionWithdrawal,
} from "../../../api/promotion";
import { refundListQRCodes, refundQRCodePreview, refundUploadQRCode, RefundQRCode } from "../../../api/refund";
import { DenseFilledTextField, NoWrapTableCell, StyledTableContainerPaper } from "../../Common/StyledComponents";
import QRCodePreview from "../../Common/QRCodePreview";
import PageContainer from "../PageContainer";
import PageHeader from "../PageHeader";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { copyToClipboard, formatPrice } from "../../../util";
import { sanitizeHtml } from "../../../util/sanitizeHtml";
import DocumentCopyFilled from "../../Icons/DocumentCopyFilled";

const REWARD_STATUS_COLOR: Record<string, "default" | "warning" | "success" | "error" | "info"> = {
  frozen: "warning",
  pending: "warning",
  available: "success",
  granted: "success",
  locked: "info",
  paid: "default",
  reversed: "error",
  cancelled: "error",
};

const WITHDRAWAL_STATUS_COLOR: Record<string, "default" | "warning" | "success" | "error"> = {
  pending: "warning",
  approved: "success",
  rejected: "error",
};

const monthOptions = (): string[] => {
  const out: string[] = [];
  const now = new Date();
  for (let i = 0; i < 6; i++) {
    const d = new Date(now.getFullYear(), now.getMonth() - i, 1);
    out.push(`${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}`);
  }
  return out;
};

const StatCard = ({ label, value, hint }: { label: string; value: string; hint?: string }) => (
  <Card variant="outlined" sx={{ height: "100%" }}>
    <CardContent sx={{ py: 1.5, "&:last-child": { pb: 1.5 } }}>
      <Typography variant="caption" color="text.secondary">
        {label}
      </Typography>
      <Typography variant="h6" fontWeight={600}>
        {value}
      </Typography>
      {hint && (
        <Typography variant="caption" color="text.secondary">
          {hint}
        </Typography>
      )}
    </CardContent>
  </Card>
);

const Promotion = () => {
  const { t } = useTranslation("application");
  const dispatch = useAppDispatch();
  const navigate = useNavigate();

  const [data, setData] = useState<PromotionOverviewResponse>();
  const [loading, setLoading] = useState(true);
  const [applying, setApplying] = useState(false);
  const [applyError, setApplyError] = useState("");

  // Reward ledger
  const [rewards, setRewards] = useState<PromotionReward[]>([]);
  const [rewardPage, setRewardPage] = useState(1);
  const [rewardTotal, setRewardTotal] = useState(0);
  const [rewardsLoading, setRewardsLoading] = useState(false);

  // Withdrawals
  const [withdrawals, setWithdrawals] = useState<PromotionWithdrawal[]>([]);
  const [withdrawPage, setWithdrawPage] = useState(1);
  const [withdrawTotal, setWithdrawTotal] = useState(0);
  const [withdrawLoading, setWithdrawLoading] = useState(false);
  const [withdrawOpen, setWithdrawOpen] = useState(false);
  const [withdrawAmount, setWithdrawAmount] = useState("");
  const [withdrawError, setWithdrawError] = useState("");
  const [withdrawMethod, setWithdrawMethod] = useState("");
  const [withdrawAccount, setWithdrawAccount] = useState("");
  const [myCodes, setMyCodes] = useState<RefundQRCode[]>([]);
  const [qrMaxSize, setQrMaxSize] = useState<number>();
  const [withdrawQRID, setWithdrawQRID] = useState<number>();
  const [withdrawUploading, setWithdrawUploading] = useState(false);
  const [withdrawSubmitting, setWithdrawSubmitting] = useState(false);

  // Leaderboard
  const [rankMonth, setRankMonth] = useState("");
  const [rankEntries, setRankEntries] = useState<PromotionRankEntry[]>([]);
  const [rankLoading, setRankLoading] = useState(false);

  // Dashboard tab (invite / promo texts / rewards / rank)
  const [tab, setTab] = useState("invite");

  // Currency display mirrors the VAS payment config, matching OrdersPanel.
  const priceMark = useAppSelector((state) => state.siteConfig.vas?.config?.payment?.currency_mark) || "¥";
  const priceUnit = Number(useAppSelector((state) => state.siteConfig.vas?.config?.payment?.currency_unit)) || 100;
  const fmtMinor = (minor: number) => formatPrice(priceMark, minor, priceUnit);

  const loadOverview = useCallback(() => {
    setLoading(true);
    dispatch(promotionOverview())
      .then((res) => setData(res))
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [dispatch]);

  // Request sequence guards: rapid pagination must never let a stale
  // response overwrite a newer page's data.
  const rewardsSeq = useRef(0);
  const withdrawSeq = useRef(0);
  const rankSeq = useRef(0);

  const loadRewards = useCallback(
    (page: number) => {
      const seq = ++rewardsSeq.current;
      setRewardsLoading(true);
      dispatch(promotionListRewards(page, 10))
        .then((res) => {
          if (seq !== rewardsSeq.current) return;
          setRewards(res?.rewards ?? []);
          setRewardTotal(res?.total ?? 0);
        })
        .catch(() => undefined)
        .finally(() => {
          if (seq === rewardsSeq.current) setRewardsLoading(false);
        });
    },
    [dispatch],
  );

  const loadWithdrawals = useCallback(
    (page: number) => {
      const seq = ++withdrawSeq.current;
      setWithdrawLoading(true);
      dispatch(promotionListMyWithdrawals(page, 10))
        .then((res) => {
          if (seq !== withdrawSeq.current) return;
          setWithdrawals(res?.withdrawals ?? []);
          setWithdrawTotal(res?.total ?? 0);
        })
        .catch(() => undefined)
        .finally(() => {
          if (seq === withdrawSeq.current) setWithdrawLoading(false);
        });
    },
    [dispatch],
  );

  const loadRank = useCallback(
    (month: string) => {
      const seq = ++rankSeq.current;
      setRankLoading(true);
      dispatch(promotionRank(month || undefined))
        .then((res) => {
          if (seq !== rankSeq.current) return;
          setRankEntries(res?.entries ?? []);
        })
        .catch(() => {
          if (seq !== rankSeq.current) return;
          setRankEntries([]);
        })
        .finally(() => {
          if (seq === rankSeq.current) setRankLoading(false);
        });
    },
    [dispatch],
  );

  useEffect(() => {
    loadOverview();
  }, [loadOverview]);

  const active = data?.profile?.status === "active";

  useEffect(() => {
    if (active) {
      loadRewards(1);
      loadWithdrawals(1);
    }
  }, [active, loadRewards, loadWithdrawals]);

  useEffect(() => {
    if (data?.rank_enabled) {
      loadRank(rankMonth);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data?.rank_enabled, rankMonth, loadRank]);

  const apply = () => {
    setApplying(true);
    setApplyError("");
    dispatch(promotionApply())
      .then((res) => {
        if (res?.status) {
          loadOverview();
        } else {
          setApplyError(t("promotion.applyFailed"));
        }
      })
      .catch((e: Error) => setApplyError(e.message || t("promotion.applyFailed")))
      .finally(() => setApplying(false));
  };

  const copyText = (text: string) => {
    void copyToClipboard(text);
  };

  // Stable loader identity: QRCodePreview re-fetches whenever the loader
  // function reference changes, so an inline arrow would flash on every render.
  const qrLoader = useCallback((id: number) => dispatch(refundQRCodePreview(id)), [dispatch]);

  // ------------------------------------------------------------------
  // Withdrawal dialog
  // ------------------------------------------------------------------
  const openWithdrawDialog = () => {
    setWithdrawAmount("");
    setWithdrawError("");
    setWithdrawMethod(data?.withdraw_methods?.[0] ?? "");
    setWithdrawAccount("");
    setWithdrawQRID(undefined);
    setWithdrawOpen(true);
    dispatch(refundListQRCodes())
      .then((res) => {
        setMyCodes(res?.codes ?? []);
        setQrMaxSize(res?.max_size);
        if (res?.codes?.length) {
          setWithdrawQRID(res.codes[0].id);
        }
      })
      .catch(() => setMyCodes([]));
  };

  const uploadWithdrawQR = (file: File) => {
    if (qrMaxSize && file.size > qrMaxSize) {
      setWithdrawError(t("application:refund.qrcodeTooLarge"));
      return;
    }
    setWithdrawUploading(true);
    dispatch(refundUploadQRCode(file))
      .then((qr) => {
        if (qr?.id) {
          setMyCodes((prev) => [qr, ...prev]);
          setWithdrawQRID(qr.id);
        }
      })
      .catch(() => undefined)
      .finally(() => setWithdrawUploading(false));
  };

  const submitWithdrawal = () => {
    const amountYuan = Number(withdrawAmount);
    const available = data?.stats?.available_minor ?? 0;
    const minMinor = data?.withdraw_min_minor ?? 0;
    // Convert with the SAME currency unit used for display; a hardcoded *100
    // underpays when the site uses a different unit (e.g. 1000).
    const amountMinor = Math.round(amountYuan * priceUnit);
    if (!Number.isFinite(amountYuan) || amountYuan <= 0 || amountMinor <= 0) {
      setWithdrawError(t("promotion.withdrawInvalidAmount"));
      return;
    }
    if (amountMinor > available) {
      setWithdrawError(t("promotion.withdrawExceedsBalance"));
      return;
    }
    if (minMinor > 0 && amountMinor < minMinor) {
      setWithdrawError(t("promotion.withdrawThreshold", { min: fmtMinor(minMinor) }));
      return;
    }
    if (!withdrawMethod || !withdrawAccount.trim() || !withdrawQRID) {
      setWithdrawError(t("promotion.withdrawIncomplete"));
      return;
    }
    setWithdrawError("");
    setWithdrawSubmitting(true);
    dispatch(
      promotionCreateWithdrawal({
        amount_minor: amountMinor,
        method: withdrawMethod,
        account: withdrawAccount.trim(),
        qrcode_id: withdrawQRID,
      }),
    )
      .then(() => {
        setWithdrawOpen(false);
        setWithdrawPage(1);
        loadOverview();
        loadWithdrawals(1);
      })
      .catch((e: Error) => setWithdrawError(e.message || t("promotion.withdrawSubmitFailed")))
      .finally(() => setWithdrawSubmitting(false));
  };

  // ------------------------------------------------------------------
  // Render states
  // ------------------------------------------------------------------
  if (loading) {
    return (
      <PageContainer>
        <Box sx={{ display: "flex", justifyContent: "center", py: 8 }}>
          <CircularProgress />
        </Box>
      </PageContainer>
    );
  }

  if (data && !data.enabled) {
    return (
      <PageContainer>
        <Container maxWidth="lg">
          <PageHeader title={t("promotion.title")} />
          <Alert severity="info">{t("promotion.disabledNotice")}</Alert>
        </Container>
      </PageContainer>
    );
  }

  const profile = data?.profile;
  const statusNotices: Record<string, string> = {
    pending: t("promotion.statusPending"),
    rejected: t("promotion.statusRejected"),
    disabled: t("promotion.statusDisabled"),
  };

  const renderIntro = () => (
    <Stack spacing={2}>
      {profile?.status && statusNotices[profile.status] && (
        <Alert severity={profile.status === "pending" ? "info" : "warning"}>{statusNotices[profile.status]}</Alert>
      )}
      {profile?.status === "rejected" && profile?.disabled_reason && (
        <Alert severity="warning">{`${t("promotion.rejectReason")}: ${profile.disabled_reason}`}</Alert>
      )}
      {profile?.status === "disabled" && profile?.disabled_reason && (
        <Alert severity="warning">{`${t("promotion.disabledReason")}: ${profile.disabled_reason}`}</Alert>
      )}
      <Card variant="outlined">
        <CardContent>
          <Typography variant="h6" gutterBottom>
            {t("promotion.introTitle")}
          </Typography>
          {data?.intro_html ? (
            <Box
              sx={{
                fontSize: "0.875rem",
                overflowWrap: "anywhere",
                wordBreak: "break-word",
                "& img": { maxWidth: "100%", height: "auto" },
                "& table": { maxWidth: "100%", overflowX: "auto", display: "block" },
              }}
              dangerouslySetInnerHTML={{ __html: sanitizeHtml(data.intro_html) }}
            />
          ) : (
            <Typography variant="body2" color="text.secondary" sx={{ whiteSpace: "pre-wrap" }}>
              {t("promotion.introDefault")}
            </Typography>
          )}
          <Stack direction="row" spacing={1} sx={{ mt: 2 }}>
            {data?.cash_enabled && <Chip size="small" color="primary" label={t("promotion.modeCash")} />}
            {data?.days_enabled && <Chip size="small" color="secondary" label={t("promotion.modeDays")} />}
          </Stack>
        </CardContent>
      </Card>
      {profile?.require_realname && !profile?.realname_passed && (
        <Alert
          severity="warning"
          action={
            <Button size="small" onClick={() => navigate("/realname")}>
              {t("promotion.goRealname")}
            </Button>
          }
        >
          {t("promotion.realnameRequired")}
        </Alert>
      )}
      {applyError && <Alert severity="error">{applyError}</Alert>}
      <Box>
        <LoadingButton
          variant="contained"
          onClick={apply}
          loading={applying}
          disabled={profile?.status === "pending" || (!!profile?.require_realname && !profile?.realname_passed)}
        >
          {t("promotion.applyNow")}
        </LoadingButton>
      </Box>
      {data?.rank_enabled && renderRank()}
    </Stack>
  );

  const renderRank = () => (
    <Card variant="outlined">
      <CardContent>
        <Stack
          direction={{ xs: "column", sm: "row" }}
          alignItems={{ xs: "stretch", sm: "center" }}
          spacing={1}
          sx={{ mb: 1.5 }}
        >
          <Typography variant="h6" sx={{ flexShrink: 0 }}>
            {t("promotion.rankTitle")}
          </Typography>
          <Box sx={{ flexGrow: 1 }} />
          <TextField
            select
            size="small"
            value={rankMonth || monthOptions()[0]}
            onChange={(e) => setRankMonth(e.target.value === monthOptions()[0] ? "" : e.target.value)}
            sx={{ width: { xs: "100%", sm: 150 } }}
          >
            {monthOptions().map((m) => (
              <MenuItem key={m} value={m}>
                {m}
              </MenuItem>
            ))}
          </TextField>
        </Stack>
        {rankLoading ? (
          <Box sx={{ display: "flex", justifyContent: "center", py: 3 }}>
            <CircularProgress size={28} />
          </Box>
        ) : rankEntries.length === 0 ? (
          <Typography variant="body2" color="text.secondary">
            {t("promotion.rankEmpty")}
          </Typography>
        ) : (
          <TableContainer component={StyledTableContainerPaper} variant="outlined">
            <Table size="small" sx={{ minWidth: 560 }}>
              <TableHead>
                <TableRow>
                  <NoWrapTableCell>#</NoWrapTableCell>
                  <NoWrapTableCell>{t("promotion.rankPromoter")}</NoWrapTableCell>
                  <NoWrapTableCell align="right">{t("promotion.rankInvitees")}</NoWrapTableCell>
                  <NoWrapTableCell align="right">{t("promotion.rankCash")}</NoWrapTableCell>
                  <NoWrapTableCell align="right">{t("promotion.rankDays")}</NoWrapTableCell>
                  <NoWrapTableCell align="right">{t("promotion.rankScore")}</NoWrapTableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {rankEntries.map((e) => (
                  <TableRow key={e.rank}>
                    <NoWrapTableCell>{e.rank}</NoWrapTableCell>
                    <NoWrapTableCell
                      sx={{ maxWidth: 160, overflow: "hidden", textOverflow: "ellipsis" }}
                      title={e.name}
                    >
                      {e.name}
                    </NoWrapTableCell>
                    <NoWrapTableCell align="right">{e.invitees}</NoWrapTableCell>
                    <NoWrapTableCell align="right">{fmtMinor(e.cash_minor)}</NoWrapTableCell>
                    <NoWrapTableCell align="right">{t("promotion.daysUnit", { count: e.days })}</NoWrapTableCell>
                    <NoWrapTableCell align="right">{fmtMinor(e.score_minor)}</NoWrapTableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableContainer>
        )}
      </CardContent>
    </Card>
  );

  const renderInviteTab = () => {
    const stats = data?.stats;
    return (
      <Stack spacing={2}>
        {/* Stats */}
        <Grid2 container spacing={1.5}>
          <Grid2 size={{ xs: 6, sm: 4, md: 2 }}>
            <StatCard label={t("promotion.statVisits")} value={`${stats?.uv ?? 0}/${stats?.pv ?? 0}`} hint="UV/PV" />
          </Grid2>
          <Grid2 size={{ xs: 6, sm: 4, md: 2 }}>
            <StatCard label={t("promotion.statRegistrations")} value={`${stats?.registrations ?? 0}`} />
          </Grid2>
          <Grid2 size={{ xs: 6, sm: 4, md: 2 }}>
            <StatCard label={t("promotion.statPaid")} value={`${stats?.paid ?? 0}`} />
          </Grid2>
          <Grid2 size={{ xs: 6, sm: 6, md: 3 }}>
            <StatCard
              label={t("promotion.statAvailable")}
              value={fmtMinor(stats?.available_minor ?? 0)}
              hint={
                (stats?.frozen_minor ?? 0) > 0
                  ? `${t("promotion.statFrozen")}: ${fmtMinor(stats?.frozen_minor ?? 0)}`
                  : undefined
              }
            />
          </Grid2>
          <Grid2 size={{ xs: 12, sm: 6, md: 3 }}>
            <StatCard
              label={t("promotion.statDaysGranted")}
              value={t("promotion.daysUnit", { count: stats?.days_granted ?? 0 })}
              hint={
                (stats?.days_pending ?? 0) > 0
                  ? `${t("promotion.statDaysPending")}: ${t("promotion.daysUnit", { count: stats?.days_pending ?? 0 })}`
                  : undefined
              }
            />
          </Grid2>
        </Grid2>

        {/* Invite card */}
        <Card variant="outlined">
          <CardContent>
            <Stack spacing={1.5} direction={{ xs: "column", sm: "row" }} alignItems={{ sm: "center" }}>
              <Stack spacing={1} sx={{ flexGrow: 1, minWidth: 0 }}>
                <Stack direction="row" spacing={0.5} alignItems="center" sx={{ minWidth: 0 }}>
                  <OutlinedInput
                    readOnly
                    size="small"
                    value={profile?.invite_link ?? ""}
                    sx={{
                      flexGrow: 1,
                      minWidth: 0,
                      fontSize: "0.8125rem",
                      bgcolor: "action.hover",
                      borderRadius: 1,
                      "& .MuiOutlinedInput-input": { py: 0.75, px: 1.25, userSelect: "all" },
                    }}
                  />
                  <Tooltip title={t("promotion.copy")}>
                    <IconButton size="small" onClick={() => copyText(profile?.invite_link ?? "")}>
                      <DocumentCopyFilled />
                    </IconButton>
                  </Tooltip>
                </Stack>
                <Stack direction="row" spacing={0.5} alignItems="center" sx={{ minWidth: 0, flexWrap: "wrap" }}>
                  <Chip
                    size="small"
                    label={profile?.referral_code}
                    sx={{ fontWeight: 600, letterSpacing: 2, userSelect: "all", maxWidth: "100%" }}
                  />
                  <Tooltip title={t("promotion.copy")}>
                    <IconButton size="small" onClick={() => copyText(profile?.referral_code ?? "")}>
                      <DocumentCopyFilled />
                    </IconButton>
                  </Tooltip>
                </Stack>
              </Stack>
              <Box
                sx={{
                  p: 0.75,
                  bgcolor: "#fff",
                  borderRadius: 1,
                  border: (theme) => `1px solid ${theme.palette.divider}`,
                  flexShrink: 0,
                  alignSelf: { xs: "center", sm: "flex-start" },
                }}
              >
                {profile?.invite_link && <QRCodeSVG value={profile.invite_link} size={96} />}
              </Box>
            </Stack>
          </CardContent>
        </Card>
      </Stack>
    );
  };

  const renderPromoTextsTab = () => {
    if ((data?.promo_texts?.length ?? 0) === 0) return null;
    return (
      <Card variant="outlined">
        <CardContent>
          <Stack spacing={1.5}>
            {data!.promo_texts.map((text) => (
              <Box
                key={text.id}
                sx={{ p: 1.5, border: (theme) => `1px solid ${theme.palette.divider}`, borderRadius: 1 }}
              >
                <Stack
                  direction="row"
                  alignItems="center"
                  spacing={0.5}
                  sx={{ mb: 0.5, minWidth: 0, flexWrap: "wrap" }}
                >
                  <Typography variant="subtitle2" fontWeight={600} noWrap sx={{ minWidth: 0 }}>
                    {text.title}
                  </Typography>
                  <Tooltip title={t("promotion.copy")}>
                    <IconButton size="small" sx={{ flexShrink: 0 }} onClick={() => copyText(text.content)}>
                      <DocumentCopyFilled />
                    </IconButton>
                  </Tooltip>
                </Stack>
                <Typography
                  variant="body2"
                  color="text.secondary"
                  sx={{
                    whiteSpace: "pre-wrap",
                    overflowWrap: "anywhere",
                    wordBreak: "break-word",
                    maxHeight: 160,
                    overflow: "auto",
                  }}
                >
                  {text.content}
                </Typography>
              </Box>
            ))}
          </Stack>
        </CardContent>
      </Card>
    );
  };

  const renderRewardsTab = () => (
    <Stack spacing={2}>
      {data?.cash_enabled && (
        <Card variant="outlined">
          <CardContent>
            <Stack
              direction={{ xs: "column", sm: "row" }}
              alignItems={{ xs: "stretch", sm: "center" }}
              spacing={1}
              sx={{ mb: 1 }}
            >
              <Typography variant="h6" sx={{ flexShrink: 0 }}>
                {t("promotion.withdrawTitle")}
              </Typography>
              <Box sx={{ flexGrow: 1 }} />
              <Button
                variant="contained"
                sx={{ flexShrink: 0 }}
                onClick={openWithdrawDialog}
                disabled={(data?.stats?.available_minor ?? 0) <= 0 || (data?.withdraw_methods?.length ?? 0) === 0}
              >
                {t("promotion.withdrawApply")}
              </Button>
            </Stack>
            <Typography variant="body2" color="text.secondary">
              {(data?.withdraw_min_minor ?? 0) > 0
                ? t("promotion.withdrawThreshold", { min: fmtMinor(data!.withdraw_min_minor) })
                : t("promotion.withdrawNoThreshold")}
            </Typography>
            {withdrawals.length > 0 && (
              <TableContainer component={StyledTableContainerPaper} variant="outlined" sx={{ mt: 1.5 }}>
                <Table size="small" sx={{ minWidth: 620 }}>
                  <TableHead>
                    <TableRow>
                      <NoWrapTableCell>{t("promotion.withdrawTime")}</NoWrapTableCell>
                      <NoWrapTableCell align="right">{t("promotion.withdrawAmount")}</NoWrapTableCell>
                      <NoWrapTableCell>{t("promotion.withdrawMethod")}</NoWrapTableCell>
                      <NoWrapTableCell>{t("promotion.status")}</NoWrapTableCell>
                      <NoWrapTableCell>{t("promotion.adminNote")}</NoWrapTableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {withdrawals.map((w) => (
                      <TableRow key={w.id}>
                        <NoWrapTableCell>{new Date(w.created_at).toLocaleString()}</NoWrapTableCell>
                        <NoWrapTableCell align="right">{fmtMinor(w.amount_minor)}</NoWrapTableCell>
                        <NoWrapTableCell
                          sx={{ maxWidth: 100, overflow: "hidden", textOverflow: "ellipsis" }}
                          title={w.method}
                        >
                          {w.method}
                        </NoWrapTableCell>
                        <NoWrapTableCell>
                          <Chip
                            size="small"
                            color={WITHDRAWAL_STATUS_COLOR[w.status] ?? "default"}
                            label={t(`promotion.wd_${w.status}`)}
                          />
                        </NoWrapTableCell>
                        <NoWrapTableCell
                          sx={{ maxWidth: 160, overflow: "hidden", textOverflow: "ellipsis" }}
                          title={w.admin_note || undefined}
                        >
                          {w.admin_note || "-"}
                        </NoWrapTableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TableContainer>
            )}
            {withdrawTotal > 10 && (
              <Stack direction="row" justifyContent="flex-end" sx={{ mt: 1 }}>
                <Button
                  size="small"
                  disabled={withdrawPage <= 1 || withdrawLoading}
                  onClick={() => {
                    const p = withdrawPage - 1;
                    setWithdrawPage(p);
                    loadWithdrawals(p);
                  }}
                >
                  {t("promotion.prevPage")}
                </Button>
                <Button
                  size="small"
                  disabled={withdrawPage * 10 >= withdrawTotal || withdrawLoading}
                  onClick={() => {
                    const p = withdrawPage + 1;
                    setWithdrawPage(p);
                    loadWithdrawals(p);
                  }}
                >
                  {t("promotion.nextPage")}
                </Button>
              </Stack>
            )}
          </CardContent>
        </Card>
      )}

      {/* Reward ledger */}
      <Card variant="outlined">
        <CardContent>
          <Typography variant="h6" gutterBottom>
            {t("promotion.rewardsTitle")}
          </Typography>
          {rewardsLoading ? (
            <Box sx={{ display: "flex", justifyContent: "center", py: 3 }}>
              <CircularProgress size={28} />
            </Box>
          ) : rewards.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              {t("promotion.rewardsEmpty")}
            </Typography>
          ) : (
            <>
              <TableContainer component={StyledTableContainerPaper} variant="outlined">
                <Table size="small" sx={{ minWidth: 620 }}>
                  <TableHead>
                    <TableRow>
                      <NoWrapTableCell>{t("promotion.rewardTime")}</NoWrapTableCell>
                      <NoWrapTableCell>{t("promotion.rewardInvitee")}</NoWrapTableCell>
                      <NoWrapTableCell>{t("promotion.rewardProduct")}</NoWrapTableCell>
                      <NoWrapTableCell align="right">{t("promotion.rewardAmount")}</NoWrapTableCell>
                      <NoWrapTableCell>{t("promotion.status")}</NoWrapTableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {rewards.map((r) => (
                      <TableRow key={r.id}>
                        <NoWrapTableCell>{new Date(r.created_at).toLocaleString()}</NoWrapTableCell>
                        <NoWrapTableCell
                          sx={{ maxWidth: 120, overflow: "hidden", textOverflow: "ellipsis" }}
                          title={r.invitee?.name || undefined}
                        >
                          {r.invitee?.name || "-"}
                        </NoWrapTableCell>
                        <NoWrapTableCell
                          sx={{ maxWidth: 160, overflow: "hidden", textOverflow: "ellipsis" }}
                          title={r.product_name || undefined}
                        >
                          {r.product_name || "-"}
                        </NoWrapTableCell>
                        <NoWrapTableCell align="right">
                          {r.type === "cash"
                            ? fmtMinor(r.cash_amount_minor ?? 0)
                            : t("promotion.daysUnit", { count: r.days ?? 0 })}
                          {r.type === "cash" && (r.cash_percent ?? 0) > 0 && (
                            <Typography variant="caption" color="text.secondary" sx={{ ml: 0.5 }}>
                              {`(${r.cash_percent}%)`}
                            </Typography>
                          )}
                        </NoWrapTableCell>
                        <NoWrapTableCell>
                          <Chip
                            size="small"
                            color={REWARD_STATUS_COLOR[r.status] ?? "default"}
                            label={t(`promotion.rs_${r.status}`)}
                          />
                        </NoWrapTableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </TableContainer>
              <Stack direction="row" justifyContent="flex-end" sx={{ mt: 1 }}>
                <Button
                  size="small"
                  disabled={rewardPage <= 1 || rewardsLoading}
                  onClick={() => {
                    const p = rewardPage - 1;
                    setRewardPage(p);
                    loadRewards(p);
                  }}
                >
                  {t("promotion.prevPage")}
                </Button>
                <Button
                  size="small"
                  disabled={rewardPage * 10 >= rewardTotal || rewardsLoading}
                  onClick={() => {
                    const p = rewardPage + 1;
                    setRewardPage(p);
                    loadRewards(p);
                  }}
                >
                  {t("promotion.nextPage")}
                </Button>
              </Stack>
            </>
          )}
        </CardContent>
      </Card>
    </Stack>
  );

  const renderDashboard = () => {
    const tabDefs = [
      { value: "invite", label: t("promotion.inviteTitle"), node: renderInviteTab() },
      {
        value: "texts",
        label: t("promotion.promoTextsTitle"),
        node: renderPromoTextsTab(),
        show: (data?.promo_texts?.length ?? 0) > 0,
      },
      { value: "rewards", label: t("promotion.rewardsTitle"), node: renderRewardsTab() },
      { value: "rank", label: t("promotion.rankTitle"), node: renderRank(), show: data?.rank_enabled ?? false },
    ].filter((d) => d.show !== false);
    const current = tabDefs.find((d) => d.value === tab) ?? tabDefs[0];
    return (
      <Stack spacing={2}>
        <Tabs
          value={current.value}
          onChange={(_, v: string) => setTab(v)}
          variant="scrollable"
          scrollButtons="auto"
          sx={{ borderBottom: 1, borderColor: "divider" }}
        >
          {tabDefs.map((d) => (
            <Tab key={d.value} value={d.value} label={d.label} disableRipple />
          ))}
        </Tabs>
        {current.node}
      </Stack>
    );
  };

  return (
    <PageContainer>
      <Container maxWidth="md">
        <PageHeader title={t("promotion.title")} onRefresh={loadOverview} loading={loading} />
        {active ? renderDashboard() : renderIntro()}
      </Container>

      {/* Withdrawal dialog */}
      <Dialog open={withdrawOpen} onClose={() => setWithdrawOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{t("promotion.withdrawApply")}</DialogTitle>
        <DialogContent sx={{ maxHeight: "70vh", overflowY: "auto" }}>
          <Stack spacing={2} sx={{ pt: 0.5 }}>
            <Typography variant="body2" color="text.secondary">
              {t("promotion.withdrawAvailable")}: <b>{fmtMinor(data?.stats?.available_minor ?? 0)}</b>
            </Typography>
            {withdrawError && <Alert severity="error">{withdrawError}</Alert>}
            <DenseFilledTextField
              label={t("promotion.withdrawAmountLabel")}
              type="number"
              value={withdrawAmount}
              onChange={(e) => {
                setWithdrawAmount(e.target.value);
                setWithdrawError("");
              }}
              fullWidth
              InputProps={{ inputProps: { min: 0, step: 1 / priceUnit } }}
              helperText={t("promotion.withdrawAmountUnit")}
            />
            <DenseFilledTextField
              select
              label={t("promotion.withdrawMethodLabel")}
              value={withdrawMethod}
              onChange={(e) => setWithdrawMethod(e.target.value)}
              fullWidth
            >
              {(data?.withdraw_methods ?? []).map((m) => (
                <MenuItem key={m} value={m}>
                  {m}
                </MenuItem>
              ))}
            </DenseFilledTextField>
            <DenseFilledTextField
              label={t("promotion.withdrawAccountLabel")}
              value={withdrawAccount}
              onChange={(e) => setWithdrawAccount(e.target.value)}
              fullWidth
              multiline
            />
            <Box>
              <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
                {t("promotion.withdrawQRLabel")}
              </Typography>
              <Stack direction="row" spacing={1.5} alignItems="center" flexWrap="wrap" useFlexGap>
                {myCodes.map((qr) => (
                  <Box
                    key={qr.id}
                    onClick={() => setWithdrawQRID(qr.id)}
                    sx={{
                      p: 0.5,
                      borderRadius: 1,
                      cursor: "pointer",
                      border: (theme) =>
                        withdrawQRID === qr.id
                          ? `2px solid ${theme.palette.primary.main}`
                          : `1px solid ${theme.palette.divider}`,
                    }}
                  >
                    <QRCodePreview id={qr.id} loader={qrLoader} size={64} />
                  </Box>
                ))}
                <Button component="label" variant="outlined" size="small" disabled={withdrawUploading}>
                  {withdrawUploading ? <CircularProgress size={18} /> : t("promotion.withdrawQRUpload")}
                  <input
                    type="file"
                    accept="image/png,image/jpeg"
                    hidden
                    onChange={(e) => {
                      const file = e.target.files?.[0];
                      if (file) uploadWithdrawQR(file);
                      e.target.value = "";
                    }}
                  />
                </Button>
              </Stack>
              <Typography variant="caption" color="text.secondary">
                {t("promotion.withdrawQRHint")}
              </Typography>
            </Box>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setWithdrawOpen(false)}>{t("promotion.cancel")}</Button>
          <LoadingButton
            variant="contained"
            loading={withdrawSubmitting}
            disabled={!withdrawAmount || !withdrawMethod || !withdrawAccount || !withdrawQRID}
            onClick={submitWithdrawal}
          >
            {t("promotion.withdrawSubmit")}
          </LoadingButton>
        </DialogActions>
      </Dialog>
    </PageContainer>
  );
};

export default Promotion;
