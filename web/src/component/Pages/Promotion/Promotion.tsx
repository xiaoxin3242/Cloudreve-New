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
import Close from "@mui/icons-material/Close";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router-dom";
import { useSnackbar } from "notistack";
import {
  promotionApply,
  promotionClaimReward,
  promotionCreateWithdrawal,
  promotionListMyClaims,
  promotionListMyWithdrawals,
  promotionListRewards,
  promotionOverview,
  PromotionClaim,
  PromotionClaimConfirmInfo,
  PromotionOverviewResponse,
  PromotionRankEntry,
  PromotionReward,
  promotionRank,
  promotionRewardPreview,
  PromotionRewardPreviewEntry,
  PromotionRewardPreviewGroup,
  promotionListQRCodes,
  promotionUploadQRCode,
  promotionDeleteQRCode,
  promotionQRCodePreview,
  PromotionQRCode,
  promotionChooseRewardType,
  PromotionWithdrawal,
} from "../../../api/promotion";
import { AppError } from "../../../api/request";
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
      <Typography variant="h6" fontWeight={600} sx={{ overflowWrap: "anywhere" }}>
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
  const [myCodes, setMyCodes] = useState<PromotionQRCode[]>([]);
  const [qrMaxSize, setQrMaxSize] = useState<number>();
  const [qrMaxPerUser, setQrMaxPerUser] = useState<number>();
  const [qrDeleting, setQrDeleting] = useState<number>();
  const [withdrawQRID, setWithdrawQRID] = useState<number>();
  const [withdrawUploading, setWithdrawUploading] = useState(false);
  const [withdrawSubmitting, setWithdrawSubmitting] = useState(false);

  // Leaderboard
  const [rankMonth, setRankMonth] = useState("");
  const [rankEntries, setRankEntries] = useState<PromotionRankEntry[]>([]);
  const [rankLoading, setRankLoading] = useState(false);

  // Value-pool claims
  const [claimTarget, setClaimTarget] = useState<PromotionReward | null>(null);
  const [claimConfirm, setClaimConfirm] = useState<PromotionClaimConfirmInfo | undefined>();
  const [claimError, setClaimError] = useState("");
  const [claimSubmitting, setClaimSubmitting] = useState(false);
  const [claims, setClaims] = useState<PromotionClaim[]>([]);
  const [claimPage, setClaimPage] = useState(1);
  const [claimTotal, setClaimTotal] = useState(0);
  const { enqueueSnackbar } = useSnackbar();

  // Reward rules preview (product/spec -> reward), visible pre-apply too.
  const [preview, setPreview] = useState<PromotionRewardPreviewEntry[]>();
  // Which reward modes the overview table should expose; mirrors the preview
  // response so the table never advertises a disabled reward type.
  const [previewCash, setPreviewCash] = useState(false);
  const [previewDays, setPreviewDays] = useState(false);
  // Admin-managed display groups (empty = automatic plans/storage grouping).
  const [previewGroups, setPreviewGroups] = useState<PromotionRewardPreviewGroup[]>();
  // Claim-choice mode: pending cash-vs-value-pool decision for one order.
  const [choiceTarget, setChoiceTarget] = useState<
    { orderId: number; choice: "cash" | "days"; productName?: string } | undefined
  >();
  const [choiceSubmitting, setChoiceSubmitting] = useState(false);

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
  const claimsSeq = useRef(0);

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

  const loadClaims = useCallback(
    (page: number) => {
      const seq = ++claimsSeq.current;
      dispatch(promotionListMyClaims(page, 10))
        .then((res) => {
          if (seq !== claimsSeq.current) return;
          setClaims(res?.claims ?? []);
          setClaimTotal(res?.total ?? 0);
        })
        .catch(() => undefined);
    },
    [dispatch],
  );

  useEffect(() => {
    loadOverview();
  }, [loadOverview]);

  useEffect(() => {
    dispatch(promotionRewardPreview())
      .then((res) => {
        setPreview(res?.entries ?? []);
        setPreviewCash(res?.cash_enabled === true);
        setPreviewDays(res?.days_enabled === true);
        setPreviewGroups(res?.groups);
      })
      .catch(() => setPreview([]));
  }, [dispatch]);

  const active = data?.profile?.status === "active";

  useEffect(() => {
    if (active) {
      loadRewards(1);
      loadWithdrawals(1);
      loadClaims(1);
    }
  }, [active, loadRewards, loadWithdrawals, loadClaims]);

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
  const qrLoader = useCallback((id: number) => dispatch(promotionQRCodePreview(id)), [dispatch]);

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
    // Payout QR codes use the dedicated promotion archive.
    dispatch(promotionListQRCodes())
      .then((res) => {
        setMyCodes(res?.codes ?? []);
        setQrMaxSize(res?.max_size);
        setQrMaxPerUser(res?.max_per_user);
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
    // Front-end mirror of the backend per-user cap: the upload button is also
    // disabled, so this is just a safety net against stale lists.
    if (qrMaxPerUser && qrMaxPerUser > 0 && myCodes.length >= qrMaxPerUser) {
      setWithdrawError(t("promotion.withdrawQRLimit", { max: qrMaxPerUser }));
      return;
    }
    setWithdrawUploading(true);
    dispatch(promotionUploadQRCode(file))
      .then((qr) => {
        if (qr?.id) {
          setMyCodes((prev) => [qr, ...prev]);
          setWithdrawQRID(qr.id);
        }
      })
      .catch(() => undefined)
      .finally(() => setWithdrawUploading(false));
  };

  // Remove one stored payout QR code; when the removed one was selected,
  // fall back to the first remaining code so the submit button stays honest.
  const deleteWithdrawQR = (id: number) => {
    setQrDeleting(id);
    dispatch(promotionDeleteQRCode(id))
      .then(() => {
        setMyCodes((prev) => {
          const next = prev.filter((q) => q.id !== id);
          if (withdrawQRID === id) {
            setWithdrawQRID(next[0]?.id);
          }
          return next;
        });
      })
      .catch(() => undefined)
      .finally(() => setQrDeleting(undefined));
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
  // Value-pool claim dialog
  // ------------------------------------------------------------------
  const openClaimDialog = (reward: PromotionReward) => {
    setClaimTarget(reward);
    setClaimConfirm(undefined);
    setClaimError("");
  };

  const doClaim = (entry: PromotionRewardPreviewEntry, confirmed: boolean) => {
    if (!claimTarget) return;
    setClaimSubmitting(true);
    setClaimError("");
    dispatch(
      promotionClaimReward({
        reward_id: claimTarget.id,
        product_type: entry.product_type,
        product_id: entry.product_id,
        spec_days: entry.spec_days,
        confirmed,
      }),
    )
      .then((res) => {
        enqueueSnackbar(
          t("promotion.claimSuccess", { name: res?.product_name || entry.product_name }),
          { variant: "success" },
        );
        setClaimTarget(null);
        loadRewards(1);
        loadClaims(1);
        loadOverview();
      })
      .catch((e: AppError) => {
        // 41012: claiming a different group replaces the current membership;
        // surface the admin-configured leftover-days policy for confirmation.
        const info = e?.response?.data as PromotionClaimConfirmInfo | undefined;
        if (e?.code === 41012 && info?.require_confirm) {
          setClaimConfirm(info);
          return;
        }
        setClaimError(e?.message || t("promotion.claimFailed"));
      })
      .finally(() => setClaimSubmitting(false));
  };

  // Claim-choice mode: forfeit one reward kind for the order and settle the
  // other. The backend validates the pair and rejects stale/consumed rewards.
  const doChoice = () => {
    if (!choiceTarget) return;
    setChoiceSubmitting(true);
    dispatch(promotionChooseRewardType({ order_id: choiceTarget.orderId, choice: choiceTarget.choice }))
      .then(() => {
        enqueueSnackbar(t("promotion.chooseDone"), { variant: "success" });
        setChoiceTarget(undefined);
        loadRewards(rewardPage);
        loadOverview();
      })
      .catch(() => undefined)
      .finally(() => setChoiceSubmitting(false));
  };

  // Claimable pool for the selected reward: every product/spec whose price
  // fits into the reward's remaining value. Unaffordable entries stay visible
  // but disabled, with the shortfall shown so users know how much is missing.
  const renderClaimDialog = () => {
    if (!claimTarget) return null;
    const remaining = claimTarget.value_remaining ?? 0;
    // Products without a duration (permanent offers) cannot be fulfilled by
    // the value pool, so they are excluded from the claimable list.
    const entries = (preview ?? []).filter((e) => e.days > 0);
    return (
      <Dialog
        open
        onClose={() => setClaimTarget(null)}
        fullWidth
        maxWidth="sm"
        PaperProps={{ sx: { maxHeight: "85vh" } }}
      >
        <DialogTitle>{t("promotion.claimDialogTitle")}</DialogTitle>
        <DialogContent dividers sx={{ pt: 1.5 }}>
          <Stack spacing={1.5}>
            <Box sx={{ display: "flex", flexWrap: "wrap", gap: 1, alignItems: "center" }}>
              <Typography variant="body2" sx={{ minWidth: 0 }}>
                {t("promotion.claimRewardLabel", { name: claimTarget.product_name || "-" })}
              </Typography>
              <Chip size="small" color="success" label={t("promotion.claimPoolBalance", { value: fmtMinor(remaining) })} />
              <Box sx={{ flexGrow: 1 }} />
            </Box>
            {claimConfirm && (
              <Alert severity="warning">
                <Typography variant="body2">
                  {t("promotion.claimSwitchWarn", { days: claimConfirm.leftover_days ?? 0 })}
                </Typography>
                <Typography variant="body2">
                  {(claimConfirm.claim_group_convert ?? true)
                    ? t("promotion.claimSwitchConvert")
                    : t("promotion.claimSwitchDiscard")}
                </Typography>
                <Typography variant="body2" fontWeight={600}>
                  {t("promotion.claimIrreversible")}
                </Typography>
              </Alert>
            )}
            {claimError && <Alert severity="error">{claimError}</Alert>}
            {entries.length === 0 ? (
              <Typography variant="body2" color="text.secondary">
                {t("promotion.claimPoolEmpty")}
              </Typography>
            ) : (
              <TableContainer component={StyledTableContainerPaper} variant="outlined">
                <Table size="small" sx={{ minWidth: 480 }}>
                  <TableHead>
                    <TableRow>
                      <NoWrapTableCell>{t("promotion.rewardPreviewProduct")}</NoWrapTableCell>
                      <NoWrapTableCell>{t("promotion.rewardPreviewSpec")}</NoWrapTableCell>
                      <NoWrapTableCell align="right">{t("promotion.claimCost")}</NoWrapTableCell>
                      <NoWrapTableCell align="right">{t("promotion.claimAction")}</NoWrapTableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {entries.map((e, idx) => {
                      const affordable = e.price_minor <= remaining;
                      const shortfall = e.price_minor - remaining;
                      return (
                        <TableRow key={`${e.product_type}-${e.product_id}-${e.spec_days}-${idx}`}>
                          <NoWrapTableCell
                            sx={{ maxWidth: 140, overflow: "hidden", textOverflow: "ellipsis" }}
                            title={e.product_name}
                          >
                            {e.product_name}
                          </NoWrapTableCell>
                          <NoWrapTableCell>{e.spec_days > 0 ? e.spec_label || `${e.spec_days}d` : "-"}</NoWrapTableCell>
                          <NoWrapTableCell align="right">
                            {fmtMinor(e.price_minor)}
                            {!affordable && (
                              <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
                                {t("promotion.claimShortfall", { value: fmtMinor(shortfall) })}
                              </Typography>
                            )}
                          </NoWrapTableCell>
                          <NoWrapTableCell align="right">
                            <Button
                              size="small"
                              variant="contained"
                              disabled={!affordable || claimSubmitting}
                              onClick={() => doClaim(e, claimConfirm !== undefined)}
                            >
                              {claimConfirm ? t("promotion.claimConfirmBtn") : t("promotion.claimBtn")}
                            </Button>
                          </NoWrapTableCell>
                        </TableRow>
                      );
                    })}
                  </TableBody>
                </Table>
              </TableContainer>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setClaimTarget(null)}>{t("promotion.close")}</Button>
        </DialogActions>
      </Dialog>
    );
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

  // Reward rules preview: every purchasable product/spec and its reward,
  // rendered in admin-managed groups (plans and storage packs always stay in
  // separate sections). The cash/days/value columns only appear when that
  // reward mode is actually enabled. Renders nothing while loading or when
  // nothing participates.
  const renderPreviewTable = (rows: PromotionRewardPreviewEntry[]) => (
    <TableContainer component={StyledTableContainerPaper} variant="outlined">
      <Table size="small" sx={{ minWidth: 560 }}>
        <TableHead>
          <TableRow>
            <NoWrapTableCell>{t("promotion.rewardPreviewProduct")}</NoWrapTableCell>
            <NoWrapTableCell>{t("promotion.rewardPreviewSpec")}</NoWrapTableCell>
            <NoWrapTableCell align="right">{t("promotion.rewardPreviewPrice")}</NoWrapTableCell>
            {previewCash && <NoWrapTableCell align="right">{t("promotion.rewardPreviewCash")}</NoWrapTableCell>}
            {previewDays && <NoWrapTableCell align="right">{t("promotion.rewardPreviewDays")}</NoWrapTableCell>}
            {previewDays && <NoWrapTableCell align="right">{t("promotion.rewardPreviewValue")}</NoWrapTableCell>}
          </TableRow>
        </TableHead>
        <TableBody>
          {rows.map((e, idx) => (
            <TableRow key={`${e.product_type}-${e.product_id}-${e.spec_days}-${idx}`}>
              <NoWrapTableCell
                sx={{ maxWidth: 180, overflow: "hidden", textOverflow: "ellipsis" }}
                title={e.product_name}
              >
                {e.product_name}
              </NoWrapTableCell>
              <NoWrapTableCell
                sx={{ maxWidth: 120, overflow: "hidden", textOverflow: "ellipsis" }}
                title={e.spec_label || undefined}
              >
                {e.spec_label || (e.spec_days > 0 ? t("promotion.daysUnit", { count: e.spec_days }) : t("promotion.specBase"))}
              </NoWrapTableCell>
              <NoWrapTableCell align="right">{fmtMinor(e.price_minor)}</NoWrapTableCell>
              {previewCash && (
                <NoWrapTableCell align="right">
                  {e.cash_reward_minor > 0 ? (
                    <>
                      {fmtMinor(e.cash_reward_minor)}
                      <Typography variant="caption" color="text.secondary" sx={{ ml: 0.5 }}>
                        {`(${e.cash_percent}%)`}
                      </Typography>
                    </>
                  ) : (
                    "-"
                  )}
                </NoWrapTableCell>
              )}
              {previewDays && (
                <NoWrapTableCell align="right">
                  {e.days_reward > 0 ? (
                    <>
                      {t("promotion.daysUnit", { count: e.days_reward })}
                      <Typography variant="caption" color="text.secondary" sx={{ ml: 0.5 }}>
                        {`(${e.days_percent}%)`}
                      </Typography>
                    </>
                  ) : (
                    "-"
                  )}
                </NoWrapTableCell>
              )}
              {previewDays && (
                <NoWrapTableCell align="right">
                  {e.reward_value_minor > 0 ? fmtMinor(e.reward_value_minor) : "-"}
                </NoWrapTableCell>
              )}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </TableContainer>
  );

  const renderRewardPreview = () => {
    if (!preview || preview.length === 0) return null;
    // Admin-configured groups render in admin order. Undefined = never
    // configured, fall back to two automatic sections; an empty array means
    // the admin disabled every group on purpose, so nothing renders.
    const groups =
      previewGroups && previewGroups.length > 0
        ? previewGroups
        : previewGroups === undefined
          ? [
              { name: "", type: "group" as const, product_ids: [] as string[] },
              { name: "", type: "storage" as const, product_ids: [] as string[] },
            ]
          : [];
    const sections = groups
      .map((g) => ({
        title:
          g.name ||
          (g.type === "group"
            ? t("promotion.previewGroupDefaultGroup")
            : t("promotion.previewGroupDefaultStorage")),
        rows: preview.filter(
          (e) => e.product_type === g.type && (g.product_ids.length === 0 || g.product_ids.includes(e.product_id)),
        ),
      }))
      .filter((s) => s.rows.length > 0);
    if (sections.length === 0) return null;
    return (
      <Card variant="outlined">
        <CardContent>
          <Typography variant="h6" gutterBottom>
            {t("promotion.rewardPreviewTitle")}
          </Typography>
          <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 1 }}>
            {t("promotion.rewardPreviewHint")}
          </Typography>
          <Stack spacing={2}>
            {sections.map((s, i) => (
              <Box key={`${s.title}-${i}`}>
                <Typography variant="subtitle2" sx={{ mb: 0.75 }}>
                  {s.title}
                </Typography>
                {renderPreviewTable(s.rows)}
              </Box>
            ))}
          </Stack>
        </CardContent>
      </Card>
    );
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
                  {/* Reward-kind columns follow the admin switches, mirroring
                      the overview table: a disabled kind shows no column. */}
                  {data?.cash_enabled && (
                    <NoWrapTableCell align="right">{t("promotion.rankCash")}</NoWrapTableCell>
                  )}
                  {data?.days_enabled && (
                    <NoWrapTableCell align="right">{t("promotion.rankDays")}</NoWrapTableCell>
                  )}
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
                    {data?.cash_enabled && (
                      <NoWrapTableCell align="right">{fmtMinor(e.cash_minor ?? 0)}</NoWrapTableCell>
                    )}
                    {data?.days_enabled && (
                      <NoWrapTableCell align="right">{t("promotion.daysUnit", { count: e.days ?? 0 })}</NoWrapTableCell>
                    )}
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
          {/* Cash-balance card only makes sense when cash rewards are on. */}
          {data?.cash_enabled && (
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
          )}
          {/* Days-granted card only makes sense when days rewards are on. */}
          {data?.days_enabled && (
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
          )}
        </Grid2>

        {/* Invite card */}
        <Card variant="outlined">
          <CardContent>
            <Stack spacing={1.5} direction={{ xs: "column", sm: "row" }} alignItems={{ sm: "center" }}>
              <Stack spacing={1.25} sx={{ flexGrow: 1, minWidth: 0 }}>
                <Stack spacing={0.5} sx={{ minWidth: 0 }}>
                  <Typography variant="caption" color="text.secondary">
                    {t("promotion.inviteLinkHint")}
                  </Typography>
                  <Tooltip title={t("promotion.clickToCopy")} arrow>
                    <OutlinedInput
                      readOnly
                      size="small"
                      value={profile?.invite_link ?? ""}
                      onClick={() => copyText(profile?.invite_link ?? "")}
                      sx={{
                        flexGrow: 1,
                        minWidth: 0,
                        fontSize: "0.8125rem",
                        bgcolor: "action.hover",
                        borderRadius: 1,
                        cursor: "pointer",
                        "& .MuiOutlinedInput-input": { py: 0.75, px: 1.25, userSelect: "all" },
                        "&:hover .MuiOutlinedInput-notchedOutline": {
                          borderColor: "primary.main",
                        },
                      }}
                    />
                  </Tooltip>
                </Stack>
                <Stack spacing={0.5} sx={{ minWidth: 0 }}>
                  <Typography variant="caption" color="text.secondary">
                    {t("promotion.inviteCodeHint")}
                  </Typography>
                  <Stack direction="row" spacing={0.5} alignItems="center" sx={{ minWidth: 0, flexWrap: "wrap" }}>
                    <Tooltip title={t("promotion.clickToCopy")} arrow>
                      <Chip
                        size="small"
                        color="primary"
                        variant="outlined"
                        label={profile?.referral_code}
                        onClick={() => copyText(profile?.referral_code ?? "")}
                        sx={{ fontWeight: 600, letterSpacing: 2, userSelect: "all", maxWidth: "100%", cursor: "pointer" }}
                      />
                    </Tooltip>
                    <Tooltip title={t("promotion.copy")}>
                      <IconButton size="small" onClick={() => copyText(profile?.referral_code ?? "")}>
                        <DocumentCopyFilled />
                      </IconButton>
                    </Tooltip>
                  </Stack>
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
            <Typography variant="caption" color="text.secondary">
              {t("promotion.promoTextClickHint")}
            </Typography>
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
                <Tooltip title={t("promotion.clickToCopy")} arrow>
                  <Typography
                    variant="body2"
                    color="text.secondary"
                    onClick={() => copyText(text.content)}
                    sx={{
                      whiteSpace: "pre-wrap",
                      overflowWrap: "anywhere",
                      wordBreak: "break-word",
                      maxHeight: 160,
                      overflow: "auto",
                      cursor: "pointer",
                      borderRadius: 1,
                      transition: "background-color 0.15s",
                      "&:hover": { bgcolor: "action.hover" },
                    }}
                  >
                    {text.content}
                  </Typography>
                </Tooltip>
              </Box>
            ))}
          </Stack>
        </CardContent>
      </Card>
    );
  };

  const renderRewardsTab = () => {
    // Claim-choice mode applies only when both reward kinds are enabled.
    const choiceOn = data?.claim_choice === true && data?.cash_enabled === true && data?.days_enabled === true;
    return (
    <Stack spacing={2}>
      {data?.days_enabled && (
        <Grid2 container spacing={1.5}>
          <Grid2 size={{ xs: 12, sm: 6 }}>
            <StatCard
              label={t("promotion.valuePoolClaimable")}
              value={fmtMinor(data?.stats?.claimable_value_minor ?? 0)}
              hint={t("promotion.valuePoolClaimableHint")}
            />
          </Grid2>
          <Grid2 size={{ xs: 12, sm: 6 }}>
            <StatCard
              label={t("promotion.valuePoolPending")}
              value={fmtMinor(data?.stats?.pending_value_minor ?? 0)}
              hint={t("promotion.valuePoolPendingHint")}
            />
          </Grid2>
        </Grid2>
      )}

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
                <Table size="small" sx={{ minWidth: 680 }}>
                  <TableHead>
                    <TableRow>
                      <NoWrapTableCell>{t("promotion.rewardTime")}</NoWrapTableCell>
                      <NoWrapTableCell>{t("promotion.rewardInvitee")}</NoWrapTableCell>
                      <NoWrapTableCell>{t("promotion.rewardProduct")}</NoWrapTableCell>
                      <NoWrapTableCell align="right">{t("promotion.rewardAmount")}</NoWrapTableCell>
                      <NoWrapTableCell>{t("promotion.status")}</NoWrapTableCell>
                      <NoWrapTableCell align="right">{t("promotion.rewardAction")}</NoWrapTableCell>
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
                          {r.type === "days" && (r.value_remaining ?? 0) > 0 && (
                            <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
                              {t("promotion.rewardValueRemaining", { value: fmtMinor(r.value_remaining ?? 0) })}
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
                        <NoWrapTableCell align="right">
                          {/* A row may hold both the claim and the choice-switch
                              action; wrap them on narrow screens instead of
                              stretching the column wider than the table. */}
                          <Stack
                            direction="row"
                            spacing={0.5}
                            justifyContent="flex-end"
                            alignItems="center"
                            useFlexGap
                            flexWrap="wrap"
                          >
                            {r.type === "days" && r.status === "available" && (r.value_remaining ?? 0) > 0 && (
                              <Button size="small" variant="outlined" onClick={() => openClaimDialog(r)}>
                                {t("promotion.claimBtn")}
                              </Button>
                            )}
                            {/* Claim-choice mode: switch this order to the other
                                reward kind. The per-row pair_switchable flag is
                                resolved server-side across pages, mirroring the
                                backend preconditions (cash held frozen by the
                                settle gate, pool untouched). */}
                            {choiceOn &&
                              !!r.order_id &&
                              r.type === "cash" &&
                              r.pair_switchable === true && (
                                <Button size="small" onClick={() => setChoiceTarget({ orderId: r.order_id!, choice: "days", productName: r.product_name })}>
                                  {t("promotion.chooseAsDays")}
                                </Button>
                              )}
                            {choiceOn &&
                              !!r.order_id &&
                              r.type === "days" &&
                              r.pair_switchable === true && (
                                <Button size="small" onClick={() => setChoiceTarget({ orderId: r.order_id!, choice: "cash", productName: r.product_name })}>
                                  {t("promotion.chooseAsCash")}
                                </Button>
                              )}
                          </Stack>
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

      {/* Claim history */}
      {claims.length > 0 && (
        <Card variant="outlined">
          <CardContent>
            <Typography variant="h6" gutterBottom>
              {t("promotion.claimsTitle")}
            </Typography>
            <TableContainer component={StyledTableContainerPaper} variant="outlined">
              <Table size="small" sx={{ minWidth: 560 }}>
                <TableHead>
                  <TableRow>
                    <NoWrapTableCell>{t("promotion.claimTime")}</NoWrapTableCell>
                    <NoWrapTableCell>{t("promotion.claimProduct")}</NoWrapTableCell>
                    <NoWrapTableCell align="right">{t("promotion.claimCost")}</NoWrapTableCell>
                    <NoWrapTableCell align="right">{t("promotion.claimConverted")}</NoWrapTableCell>
                    <NoWrapTableCell>{t("promotion.status")}</NoWrapTableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {claims.map((cl) => (
                    <TableRow key={cl.id}>
                      <NoWrapTableCell>{new Date(cl.created_at).toLocaleString()}</NoWrapTableCell>
                      <NoWrapTableCell
                        sx={{ maxWidth: 200, overflow: "hidden", textOverflow: "ellipsis" }}
                        title={cl.product_name || cl.product_id}
                      >
                        {cl.product_name || cl.product_id}
                        {cl.spec_days > 0 && (
                          <Typography variant="caption" color="text.secondary" sx={{ ml: 0.5 }}>
                            {`${cl.spec_days}d`}
                          </Typography>
                        )}
                      </NoWrapTableCell>
                      <NoWrapTableCell align="right">{fmtMinor(cl.value_spent)}</NoWrapTableCell>
                      <NoWrapTableCell align="right">{cl.converted_value > 0 ? fmtMinor(cl.converted_value) : "-"}</NoWrapTableCell>
                      <NoWrapTableCell>
                        <Chip
                          size="small"
                          color={cl.status === "active" ? "success" : "default"}
                          label={t(`promotion.claim_${cl.status}`)}
                        />
                      </NoWrapTableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
            {claimTotal > 10 && (
              <Stack direction="row" justifyContent="flex-end" sx={{ mt: 1 }}>
                <Button
                  size="small"
                  disabled={claimPage <= 1}
                  onClick={() => {
                    const p = claimPage - 1;
                    setClaimPage(p);
                    loadClaims(p);
                  }}
                >
                  {t("promotion.prevPage")}
                </Button>
                <Button
                  size="small"
                  disabled={claimPage * 10 >= claimTotal}
                  onClick={() => {
                    const p = claimPage + 1;
                    setClaimPage(p);
                    loadClaims(p);
                  }}
                >
                  {t("promotion.nextPage")}
                </Button>
              </Stack>
            )}
          </CardContent>
        </Card>
      )}
    </Stack>
    );
  };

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
        {/* Reward overview is pinned to the very bottom of the page so it is
            reachable from every view without scrolling through the dashboard. */}
        {renderRewardPreview()}
      </Container>

      {/* Value-pool claim dialog */}
      {claimTarget && renderClaimDialog()}

      {/* Claim-choice confirmation: one reward kind per order */}
      {choiceTarget && (
        <Dialog open onClose={() => setChoiceTarget(undefined)} fullWidth maxWidth="xs">
          <DialogTitle>{t("promotion.chooseTitle")}</DialogTitle>
          <DialogContent>
            <Stack spacing={1}>
              {choiceTarget.productName && (
                <Typography variant="body2" color="text.secondary">
                  {choiceTarget.productName}
                </Typography>
              )}
              <Typography variant="body2">
                {choiceTarget.choice === "days" ? t("promotion.chooseDaysHint") : t("promotion.chooseCashHint")}
              </Typography>
              <Typography variant="body2" fontWeight={600}>
                {t("promotion.chooseIrreversible")}
              </Typography>
            </Stack>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setChoiceTarget(undefined)}>{t("promotion.close")}</Button>
            <LoadingButton variant="contained" color="warning" loading={choiceSubmitting} onClick={doChoice}>
              {t("promotion.chooseConfirm")}
            </LoadingButton>
          </DialogActions>
        </Dialog>
      )}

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
                    sx={{ position: "relative", flexShrink: 0 }}
                  >
                    <Box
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
                    <Tooltip title={t("promotion.withdrawQRDelete")} arrow>
                      <IconButton
                        size="small"
                        aria-label={t("promotion.withdrawQRDelete")}
                        disabled={qrDeleting === qr.id}
                        onClick={() => deleteWithdrawQR(qr.id)}
                        sx={{
                          position: "absolute",
                          top: -8,
                          right: -8,
                          p: 0.4,
                          bgcolor: "background.paper",
                          border: (theme) => `1px solid ${theme.palette.divider}`,
                          "&:hover": { color: "error.main", borderColor: "error.main" },
                        }}
                      >
                        {qrDeleting === qr.id ? <CircularProgress size={12} /> : <Close sx={{ fontSize: 14 }} />}
                      </IconButton>
                    </Tooltip>
                  </Box>
                ))}
                <Tooltip
                  title={
                    qrMaxPerUser && qrMaxPerUser > 0 && myCodes.length >= qrMaxPerUser
                      ? t("promotion.withdrawQRLimit", { max: qrMaxPerUser })
                      : ""
                  }
                  disableHoverListener={!qrMaxPerUser || myCodes.length < qrMaxPerUser}
                  arrow
                >
                  <span>
                    <Button
                      component="label"
                      variant="outlined"
                      size="small"
                      disabled={withdrawUploading || (!!qrMaxPerUser && qrMaxPerUser > 0 && myCodes.length >= qrMaxPerUser)}
                    >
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
                  </span>
                </Tooltip>
              </Stack>
              <Typography variant="caption" color="text.secondary">
                {qrMaxPerUser && qrMaxPerUser > 0 && myCodes.length >= qrMaxPerUser
                  ? t("promotion.withdrawQRLimit", { max: qrMaxPerUser })
                  : t("promotion.withdrawQRHint")}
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
