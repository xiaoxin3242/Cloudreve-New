import { LoadingButton } from "@mui/lab";
import { ArrowDownward, ArrowUpward } from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
  Container,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControlLabel,
  Grid2,
  IconButton,
  Link,
  MenuItem,
  Stack,
  Switch,
  Tab,
  Tabs,
  Table,
  Tooltip,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Typography,
} from "@mui/material";
import type * as React from "react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useQueryState } from "nuqs";
import { getSettings, sendSetSetting } from "../../../api/api";
import {
  adminListPromotionClaims,
  adminListPromoterRegistrations,
  adminListPromotionProfiles,
  adminListPromotionRewards,
  adminListPromotionWithdrawals,
  adminResolvePromotionWithdrawal,
  adminReviewPromotionProfile,
  adminReversePromotionReward,
  adminUndoReversePromotionReward,
  adminRevokePromotionClaim,
  adminTogglePromotionProfile,
  AdminListClaimsResponse,
  AdminPromotionProfile,
  AdminPromotionRegistration,
  AdminPromotionReward,
  AdminPromotionUser,
  AdminPromotionWithdrawal,
  PromotionClaim,
} from "../../../api/promotion";
import { promotionAdminQRCodePreview } from "../../../api/promotion";
import { isTrueVal } from "../../../session/utils";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { ConfigLoadState } from "../../../redux/siteConfigSlice";
import { loadSiteConfig } from "../../../redux/thunks/site";
import {
  DenseFilledTextField,
  NoWrapTypography,
  NoWrapTableCell,
  SecondaryButton,
  StyledTableContainerPaper,
} from "../../Common/StyledComponents";
import QRCodePreview from "../../Common/QRCodePreview";
import PageContainer from "../../Pages/PageContainer";
import PageHeader from "../../Pages/PageHeader";
import TablePagination from "../Common/TablePagination";
import UserDialog from "../User/UserDialog/UserDialog";
import { UserRealnameDialog } from "../Realname/RealnameSetting";
import PaymentDetailDialog from "../Payment/PaymentDetailDialog";
import Add from "../../Icons/Add";
import Delete from "../../Icons/Delete";
import Edit from "../../Icons/Edit";

const PromotionTabQuery = "promotion_tab";

const PROMO_SETTING_KEYS = [
  "promotion_enabled",
  "promotion_nav_enabled",
  "promotion_cash_enabled",
  "promotion_days_enabled",
  "promotion_require_realname",
  "promotion_apply_review",
  "promotion_intro_html",
  "promotion_confirm_days",
  "promotion_mask_invitee",
  "promotion_ban_silent",
  "promotion_blacklist",
  "promotion_preview_groups",
  "promotion_cash_percent",
  "promotion_withdraw_min_minor",
  "promotion_withdraw_methods",
  "promotion_qrcode_folder",
  "promotion_qrcode_owner_uid",
  "promotion_qrcode_max_size",
  "promotion_qrcode_max_per_user",
  "promotion_days_percent",
  "promotion_days_cap",
  "promotion_days_permanent_mode",
  "promotion_days_permanent_group",
  "promotion_claim_group_mode",
  "promotion_claim_choice",
  "promotion_confirm_notice_html",
  "promotion_no_refund_notice_html",
  "promotion_rank_enabled",
  "promotion_rank_top_n",
  "promotion_rank_day_value",
  "promotion_rank_mask",
  "promotion_register_cookie_days",
];

const PROMO_TEXTS_KEY = "promotion_promo_texts";

interface PromoTextEntry {
  id: string;
  title: string;
  content: string;
  enabled: boolean;
  sort: number;
}

const parsePromoTexts = (raw?: string): PromoTextEntry[] => {
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.map((e, idx) => ({
      id: String(e?.id ?? `entry_${idx}`),
      title: String(e?.title ?? ""),
      content: String(e?.content ?? ""),
      enabled: e?.enabled !== false,
      sort: Number(e?.sort ?? idx),
    }));
  } catch {
    return [];
  }
};

interface BlacklistEntry {
  type?: string; // "" = any, "group", "storage"
  product_id: string;
  spec_days?: number[];
}

const parseBlacklist = (raw?: string): BlacklistEntry[] => {
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed
      .filter((e) => e && typeof e.product_id === "string" && e.product_id !== "")
      .map((e) => ({
        type: typeof e.type === "string" ? e.type : "",
        product_id: String(e.product_id),
        spec_days: Array.isArray(e.spec_days)
          ? e.spec_days.map((d: unknown) => Number(d)).filter((d: number) => Number.isFinite(d) && d > 0)
          : [],
      }));
  } catch {
    return [];
  }
};

/**
 * Admin-configurable referral blacklist: excluded SKUs (optionally restricted
 * to selected duration specs) never earn rewards and never show up in the
 * reward preview or the claimable pool. Rules render as wrapping cards so the
 * editor stays usable on narrow screens without stretching a table.
 */
/**
 * Product options for the promotion editors, built from the "vas" site config
 * section. That section is only fetched by shop/payment pages, so load it on
 * mount — otherwise every saved product id looks "(deleted)" and validity
 * checks silently fail against an empty list.
 */
const useVasProducts = () => {
  const dispatch = useAppDispatch();
  const groupProducts = useAppSelector((state) => state.siteConfig.vas?.config?.group_skus) ?? [];
  const storageProducts = useAppSelector((state) => state.siteConfig.vas?.config?.storage_products) ?? [];
  const vasLoaded =
    (useAppSelector((state) => state.siteConfig.vas?.loaded) ?? ConfigLoadState.NotLoaded) !== ConfigLoadState.NotLoaded;

  useEffect(() => {
    if (!vasLoaded) {
      dispatch(loadSiteConfig("vas"));
    }
  }, [dispatch, vasLoaded]);

  const productOptions = useMemo(() => {
    const opts: { type: string; id: string; name: string }[] = [];
    for (const p of groupProducts as { id: string; name?: string }[]) {
      if (p?.id) opts.push({ type: "group", id: p.id, name: p.name || p.id });
    }
    for (const p of storageProducts as { id: string; name?: string }[]) {
      if (p?.id) opts.push({ type: "storage", id: p.id, name: p.name || p.id });
    }
    return opts;
  }, [groupProducts, storageProducts]);

  return { productOptions, vasLoaded };
};

const BlacklistEditor = ({ value, onChange }: { value?: string; onChange: (v: string) => void }) => {
  const { t } = useTranslation("dashboard");
  const { productOptions, vasLoaded } = useVasProducts();
  const [entries, setEntries] = useState<BlacklistEntry[]>(() => parseBlacklist(value));
  // Raw spec input drafts: keeps half-typed separators ("3,") visible while
  // the parsed day list only holds complete numbers. Cleared on blur.
  const [specDrafts, setSpecDrafts] = useState<Record<number, string>>({});

  useEffect(() => {
    setEntries(parseBlacklist(value));
  }, [value]);

  const update = (next: BlacklistEntry[]) => {
    setEntries(next);
    // A rule without a product would be interpreted by the backend as
    // "every product" (no scoping at all); never serialize such drafts.
    onChange(JSON.stringify(next.filter((e) => e.product_id !== "")));
  };

  return (
    <Stack spacing={1.5}>
      <Typography variant="caption" color="text.secondary">
        {t("promotion.blacklistHint")}
      </Typography>
      {entries.length === 0 && (
        <Typography variant="body2" color="text.secondary">
          {t("promotion.blacklistEmpty")}
        </Typography>
      )}
      {entries.map((entry, idx) => {
        // Only report "(deleted)" once the vas config has actually loaded;
        // before that the empty product list would mislabel every entry.
        const known = vasLoaded && productOptions.some((p) => p.id === entry.product_id);
        const options = [
          ...productOptions.filter((p) => !entry.type || p.type === entry.type || p.id === entry.product_id),
          ...(known || !vasLoaded
            ? []
            : [{ type: entry.type ?? "", id: entry.product_id, name: `${entry.product_id} (${t("promotion.blacklistDeleted")})` }]),
        ];
        return (
          <Box
            key={idx}
            sx={{
              p: 1.25,
              border: (theme) => `1px solid ${theme.palette.divider}`,
              borderRadius: 1,
              display: "flex",
              flexWrap: "wrap",
              alignItems: "center",
              gap: 1,
              minWidth: 0,
            }}
          >
            <DenseFilledTextField
              select
              size="small"
              label={t("promotion.blacklistType")}
              value={entry.type ?? ""}
              onChange={(e) => {
                const type = e.target.value;
                // Before the vas config loads the product list is empty; keep
                // the stored product_id instead of silently clearing it.
                const stillValid = !vasLoaded || productOptions.some((p) => p.id === entry.product_id && (!type || p.type === type));
                update(
                  entries.map((en, i) => (i === idx ? { ...en, type, product_id: stillValid ? en.product_id : "" } : en)),
                );
              }}
              sx={{ width: 150, flexShrink: 0 }}
            >
              <MenuItem value="">{t("promotion.blacklistTypeAll")}</MenuItem>
              <MenuItem value="group">{t("promotion.blacklistTypeGroup")}</MenuItem>
              <MenuItem value="storage">{t("promotion.blacklistTypeStorage")}</MenuItem>
            </DenseFilledTextField>
            <DenseFilledTextField
              select
              size="small"
              label={t("promotion.blacklistProduct")}
              value={entry.product_id}
              sx={{ minWidth: 200, flex: "1 1 220px" }}
              onChange={(e) => update(entries.map((en, i) => (i === idx ? { ...en, product_id: e.target.value } : en)))}
            >
              <MenuItem value="" disabled>
                {t("promotion.blacklistProduct")}
              </MenuItem>
              {options.map((p) => (
                <MenuItem key={`${p.type}-${p.id}`} value={p.id}>
                  {p.name}
                </MenuItem>
              ))}
            </DenseFilledTextField>
            <DenseFilledTextField
              size="small"
              label={t("promotion.blacklistSpecs")}
              placeholder={t("promotion.blacklistSpecsPlaceholder")}
              value={specDrafts[idx] ?? (entry.spec_days ?? []).join(",")}
              onChange={(e) => {
                const raw = e.target.value;
                setSpecDrafts({ ...specDrafts, [idx]: raw });
                const days = raw
                  .split(/[,，\s]+/)
                  .map((s) => parseInt(s, 10))
                  .filter((d) => Number.isFinite(d) && d > 0);
                update(entries.map((en, i) => (i === idx ? { ...en, spec_days: days } : en)));
              }}
              onBlur={() => {
                const next = { ...specDrafts };
                delete next[idx];
                setSpecDrafts(next);
              }}
              sx={{ width: 190, flexShrink: 0 }}
            />
            <IconButton
              size="small"
              onClick={() => {
                update(entries.filter((_, i) => i !== idx));
                // Row indices shift after removal; drafts are transient
                // mid-edit state and are dropped wholesale.
                setSpecDrafts({});
              }}
            >
              <Delete fontSize="small" />
            </IconButton>
          </Box>
        );
      })}
      <Box>
        <SecondaryButton
          size="small"
          startIcon={<Add />}
          onClick={() => update([...entries, { product_id: "", spec_days: [] }])}
        >
          {t("promotion.blacklistAdd")}
        </SecondaryButton>
      </Box>
    </Stack>
  );
};

interface PreviewGroup {
  name: string;
  type: "group" | "storage";
  enabled: boolean;
  product_ids: string[];
}

const parsePreviewGroups = (raw?: string): PreviewGroup[] => {
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.map((g) => ({
      name: String(g?.name ?? ""),
      type: g?.type === "storage" ? "storage" : "group",
      enabled: g?.enabled !== false,
      product_ids: Array.isArray(g?.product_ids)
        ? g.product_ids.map((id: unknown) => String(id)).filter((id: string) => id !== "")
        : [],
    }));
  } catch {
    return [];
  }
};

/**
 * Admin-managed display groups for the user-side reward overview. Each group
 * has a custom name, an on/off toggle ("上架/下架") and a freely composed
 * product list of one kind, so plans and storage packs always render in
 * separate sections. Products left out of every enabled group stay hidden
 * from the overview; blacklisted products are always hidden.
 */
const PreviewGroupsEditor = ({ value, onChange }: { value?: string; onChange: (v: string) => void }) => {
  const { t } = useTranslation("dashboard");
  const { productOptions } = useVasProducts();
  const [groups, setGroups] = useState<PreviewGroup[]>(() => parsePreviewGroups(value));
  // Index of the card currently dragged; null when no drag is in flight.
  const [dragIndex, setDragIndex] = useState<number | null>(null);

  useEffect(() => {
    setGroups(parsePreviewGroups(value));
  }, [value]);

  const update = (next: PreviewGroup[]) => {
    setGroups(next);
    onChange(JSON.stringify(next));
  };

  const move = (from: number, to: number) => {
    if (from === to || to < 0 || to >= groups.length) return;
    const next = [...groups];
    const [moved] = next.splice(from, 1);
    next.splice(to, 0, moved);
    update(next);
  };

  const nameFor = (id: string) => productOptions.find((p) => p.id === id)?.name ?? id;

  return (
    <Stack spacing={1.5}>
      <Typography variant="caption" color="text.secondary">
        {t("promotion.previewGroupsHint")}
      </Typography>
      {groups.length === 0 && (
        <Typography variant="body2" color="text.secondary">
          {t("promotion.previewGroupsEmpty")}
        </Typography>
      )}
      {groups.map((g, idx) => {
        const candidates = productOptions.filter((p) => p.type === g.type && !g.product_ids.includes(p.id));
        return (
          <Box
            key={idx}
            draggable
            onDragStart={(e) => {
              // Text selection inside the name/product inputs must not start a
              // card drag; only drags originating from the card surface count.
              const target = e.target as HTMLElement | null;
              if (target && ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName)) {
                e.preventDefault();
                setDragIndex(null);
                return;
              }
              setDragIndex(idx);
              e.dataTransfer.effectAllowed = "move";
              try {
                e.dataTransfer.setData("text/plain", String(idx));
              } catch {
                // Older engines only; dragIndex state covers the drop.
              }
            }}
            onDragOver={(e) => e.preventDefault()}
            onDrop={(e) => {
              e.preventDefault();
              const from = dragIndex;
              setDragIndex(null);
              if (from === null || from === idx) return;
              move(from, idx);
            }}
            onDragEnd={() => setDragIndex(null)}
            sx={{
              p: 1.25,
              border: (theme) => `1px solid ${theme.palette.divider}`,
              borderRadius: 1,
              display: "flex",
              flexDirection: "column",
              gap: 1,
              minWidth: 0,
              opacity: dragIndex === idx ? 0.5 : g.enabled ? 1 : 0.6,
              "& .MuiInputBase-root, & .MuiButtonBase-root": { cursor: "auto" },
              cursor: "grab",
            }}
          >
            <Box sx={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: 1, minWidth: 0 }}>
              <DenseFilledTextField
                size="small"
                label={t("promotion.previewGroupsName")}
                value={g.name}
                onChange={(e) => update(groups.map((gr, i) => (i === idx ? { ...gr, name: e.target.value } : gr)))}
                sx={{ minWidth: 160, flex: "1 1 180px" }}
              />
              <DenseFilledTextField
                select
                size="small"
                label={t("promotion.previewGroupsType")}
                value={g.type}
                onChange={(e) =>
                  update(
                    groups.map((gr, i) =>
                      i === idx
                        ? { ...gr, type: e.target.value as "group" | "storage", product_ids: [] }
                        : gr,
                    ),
                  )
                }
                sx={{ width: 150, flexShrink: 0 }}
              >
                <MenuItem value="group">{t("promotion.blacklistTypeGroup")}</MenuItem>
                <MenuItem value="storage">{t("promotion.blacklistTypeStorage")}</MenuItem>
              </DenseFilledTextField>
              <FormControlLabel
                sx={{ flexShrink: 0 }}
                control={
                  <Switch
                    size="small"
                    checked={g.enabled}
                    onChange={(e) => update(groups.map((gr, i) => (i === idx ? { ...gr, enabled: e.target.checked } : gr)))}
                  />
                }
                label={<Typography variant="body2">{t("promotion.previewGroupsEnabled")}</Typography>}
              />
              <Box sx={{ flexGrow: 1 }} />
              <Tooltip title={t("promotion.previewGroupsMoveUp")}>
                <span>
                  <IconButton size="small" disabled={idx === 0} onClick={() => move(idx, idx - 1)}>
                    <ArrowUpward fontSize="small" />
                  </IconButton>
                </span>
              </Tooltip>
              <Tooltip title={t("promotion.previewGroupsMoveDown")}>
                <span>
                  <IconButton size="small" disabled={idx === groups.length - 1} onClick={() => move(idx, idx + 1)}>
                    <ArrowDownward fontSize="small" />
                  </IconButton>
                </span>
              </Tooltip>
              <Tooltip title={t("promotion.previewGroupsDelete")}>
                <IconButton size="small" onClick={() => update(groups.filter((_, i) => i !== idx))}>
                  <Delete fontSize="small" />
                </IconButton>
              </Tooltip>
            </Box>
            <Box sx={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: 0.75, minWidth: 0 }}>
              {g.product_ids.map((id) => (
                <Chip
                  key={id}
                  size="small"
                  label={nameFor(id)}
                  onDelete={() =>
                    update(groups.map((gr, i) => (i === idx ? { ...gr, product_ids: gr.product_ids.filter((pid) => pid !== id) } : gr)))
                  }
                  sx={{ maxWidth: "100%" }}
                />
              ))}
              {candidates.length > 0 ? (
                <DenseFilledTextField
                  select
                  size="small"
                  label={t("promotion.previewGroupsAddProduct")}
                  value=""
                  sx={{ minWidth: 150, flex: "0 1 180px" }}
                  onChange={(e) => {
                    const id = e.target.value;
                    if (id && !g.product_ids.includes(id)) {
                      update(groups.map((gr, i) => (i === idx ? { ...gr, product_ids: [...gr.product_ids, id] } : gr)));
                    }
                  }}
                >
                  <MenuItem value="" disabled>
                    {t("promotion.previewGroupsAddProduct")}
                  </MenuItem>
                  {candidates.map((p) => (
                    <MenuItem key={p.id} value={p.id}>
                      {p.name}
                    </MenuItem>
                  ))}
                </DenseFilledTextField>
              ) : (
                g.product_ids.length === 0 && (
                  <Typography variant="caption" color="text.secondary">
                    {t("promotion.previewGroupsNoProducts")}
                  </Typography>
                )
              )}
            </Box>
          </Box>
        );
      })}
      <Box>
        <SecondaryButton
          size="small"
          startIcon={<Add />}
          onClick={() => update([...groups, { name: "", type: "group", enabled: true, product_ids: [] }])}
        >
          {t("promotion.previewGroupsAdd")}
        </SecondaryButton>
      </Box>
    </Stack>
  );
};

const profileStatusColor = (status: string): "default" | "warning" | "success" | "error" => {
  switch (status) {
    case "active":
      return "success";
    case "pending":
      return "warning";
    case "rejected":
    case "disabled":
      return "error";
    default:
      return "default";
  }
};

const rewardStatusColor = (status: string): "default" | "warning" | "success" | "error" | "info" => {
  switch (status) {
    case "available":
    case "granted":
      return "success";
    case "frozen":
    case "pending":
      return "warning";
    case "locked":
      return "info";
    case "reversed":
    case "cancelled":
      return "error";
    default:
      return "default";
  }
};

const fmtMinor = (minor: number, mark = "¥", unit = 100) => `${mark}${((minor ?? 0) / unit).toFixed(2)}`;

// Format minor units with the site's configured currency, matching the shop.
const useFmtMinor = () => {
  const mark = useAppSelector((state) => state.siteConfig.vas?.config?.payment?.currency_mark) || "¥";
  const unit = Number(useAppSelector((state) => state.siteConfig.vas?.config?.payment?.currency_unit)) || 100;
  return (minor: number) => fmtMinor(minor, mark, unit);
};

const userName = (u?: { email?: string; name: string }) => u?.name || u?.email || "-";

const fmtTime = (v?: string) => (v ? new Date(v).toLocaleString() : undefined);

/** One label/value cell of the admin detail dialog. */
const DetailItem = ({ label, value }: { label: string; value?: React.ReactNode }) => (
  <Grid2 size={{ xs: 12, sm: 6 }} sx={{ minWidth: 0 }}>
    <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
      {label}
    </Typography>
    <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
      {value ?? "-"}
    </Typography>
  </Grid2>
);

/** Read-only record dialog shared by the three promotion admin lists. */
const DetailDialog = ({
  open,
  onClose,
  title,
  children,
  actions,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  children: React.ReactNode;
  actions?: React.ReactNode;
}) => (
  <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
    <DialogTitle>{title}</DialogTitle>
    <DialogContent dividers>
      <Grid2 container spacing={1.5}>
        {children}
      </Grid2>
    </DialogContent>
    {actions && <DialogActions>{actions}</DialogActions>}
  </Dialog>
);

/** Clickable user identity that opens the admin user dialog when the raw
 * numeric id (user_id, admin-scoped) is available; falls back to plain text. */
const UserLink = ({
  user,
  onOpen,
}: {
  user?: AdminPromotionUser;
  onOpen: (id: number) => void;
}) => {
  const { t } = useTranslation("dashboard");
  if (!user) {
    return <Typography variant="body2">-</Typography>;
  }
  const label = user.email ? `${userName(user)} (${user.email})` : userName(user);
  if (!user.user_id) {
    return <Typography variant="body2">{label}</Typography>;
  }
  return (
    <Tooltip title={t("promotion.viewUser")}>
      <Link
        component="button"
        variant="body2"
        underline="hover"
        onClick={(e) => {
          e.stopPropagation();
          onOpen(user.user_id!);
        }}
        sx={{ color: "primary.main", textAlign: "left", wordBreak: "break-all" }}
      >
        {label}
      </Link>
    </Tooltip>
  );
};

const PromotionSetting = () => {
  const { t } = useTranslation("dashboard");
  const [tab, setTab] = useQueryState(PromotionTabQuery, { defaultValue: "settings" });

  return (
    <PageContainer>
      <Container maxWidth="xl" sx={{ px: { xs: 1, sm: 2, md: 3 } }}>
        <PageHeader title={t("nav.promotion")} />
        <Tabs
          value={tab}
          onChange={(_, v) => setTab(v)}
          variant="scrollable"
          scrollButtons="auto"
          allowScrollButtonsMobile
          sx={{ mb: 2 }}
        >
          <Tab value="settings" label={t("promotion.tabSettings")} />
          <Tab value="profiles" label={t("promotion.tabProfiles")} />
          <Tab value="withdrawals" label={t("promotion.tabWithdrawals")} />
          <Tab value="rewards" label={t("promotion.tabRewards")} />
          <Tab value="claims" label={t("promotion.tabClaims")} />
          <Tab value="texts" label={t("promotion.tabTexts")} />
        </Tabs>
        {tab === "settings" && <SettingsTab />}
        {tab === "profiles" && <ProfilesTab />}
        {tab === "withdrawals" && <WithdrawalsTab />}
        {tab === "rewards" && <RewardsTab />}
        {tab === "claims" && <ClaimsTab />}
        {tab === "texts" && <PromoTextsTab />}
      </Container>
    </PageContainer>
  );
};

// ---------------------------------------------------------------------------
// Settings tab
// ---------------------------------------------------------------------------
const SettingsTab = () => {
  const { t } = useTranslation("dashboard");
  const dispatch = useAppDispatch();
  const [settings, setSettings] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setLoading(true);
    dispatch(getSettings({ keys: PROMO_SETTING_KEYS }))
      .then((res) => setSettings(res ?? {}))
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [dispatch]);

  const setValue = (key: string, value: string) => {
    setSettings((prev) => ({ ...prev, [key]: value }));
    setDirty(true);
  };

  const setBool = (key: string, checked: boolean) => setValue(key, checked ? "1" : "0");

  const save = () => {
    // Clamp numeric fields on save. The backend clamps too; doing it here
    // keeps the visible form values and the stored values consistent instead
    // of silently storing e.g. 1000% cashback.
    const clamped: Record<string, string> = { ...settings };
    const ranges: Record<string, [number, number]> = {
      promotion_cash_percent: [0, 100],
      promotion_days_percent: [0, 100],
      promotion_withdraw_min_minor: [0, Number.MAX_SAFE_INTEGER],
      promotion_days_cap: [0, Number.MAX_SAFE_INTEGER],
      promotion_confirm_days: [1, Number.MAX_SAFE_INTEGER],
      promotion_register_cookie_days: [1, 365],
      promotion_rank_top_n: [1, Number.MAX_SAFE_INTEGER],
      promotion_rank_day_value: [0, Number.MAX_SAFE_INTEGER],
      promotion_days_permanent_group: [0, Number.MAX_SAFE_INTEGER],
    };
    for (const [key, [min, max]] of Object.entries(ranges)) {
      const raw = clamped[key];
      if (raw === undefined || raw === "") continue;
      const n = Number(raw);
      if (Number.isFinite(n)) clamped[key] = String(Math.min(max, Math.max(min, Math.round(n))));
    }
    setSettings(clamped);
    setSaving(true);
    dispatch(sendSetSetting({ settings: clamped }))
      .then(() => setDirty(false))
      .catch(() => undefined)
      .finally(() => setSaving(false));
  };

  const boolSwitch = (key: string, label: string, hint?: string) => (
    <Grid2 size={{ xs: 12, sm: 6, md: 4 }}>
      <FormControlLabel
        control={<Switch checked={isTrueVal(settings[key] ?? "")} onChange={(e) => setBool(key, e.target.checked)} />}
        label={
          <Stack>
            <Typography variant="body2">{label}</Typography>
            {hint && (
              <Typography variant="caption" color="text.secondary">
                {hint}
              </Typography>
            )}
          </Stack>
        }
      />
    </Grid2>
  );

  const numField = (key: string, label: string, min?: number, max?: number, hint?: string) => (
    <Grid2 size={{ xs: 12, sm: 6, md: 4 }}>
      <DenseFilledTextField
        label={label}
        type="number"
        value={settings[key] ?? ""}
        onChange={(e) => setValue(key, e.target.value)}
        inputProps={{ min, max }}
        helperText={hint}
        fullWidth
      />
    </Grid2>
  );

  return (
    <Stack spacing={2}>
      <Box>
        <Grid2 container spacing={2}>
          {boolSwitch("promotion_enabled", t("promotion.setEnabled"), t("promotion.setEnabledHint"))}
          {boolSwitch("promotion_nav_enabled", t("promotion.setNav"), t("promotion.setNavHint"))}
          {boolSwitch("promotion_cash_enabled", t("promotion.setCash"), t("promotion.setCashHint"))}
          {boolSwitch("promotion_days_enabled", t("promotion.setDays"), t("promotion.setDaysHint"))}
          {boolSwitch("promotion_require_realname", t("promotion.setRealname"))}
          {boolSwitch("promotion_apply_review", t("promotion.setReview"), t("promotion.setReviewHint"))}
        </Grid2>
      </Box>
      <Divider />
      <Typography variant="subtitle2">{t("promotion.sectionCash")}</Typography>
      <Grid2 container spacing={2}>
        {numField("promotion_cash_percent", t("promotion.setCashPercent"), 0, 100, t("promotion.setCashPercentHint"))}
        {numField("promotion_withdraw_min_minor", t("promotion.setWithdrawMin"), 0, undefined, t("promotion.setWithdrawMinHint"))}
        <Grid2 size={{ xs: 12, sm: 6, md: 4 }}>
          <DenseFilledTextField
            label={t("promotion.setWithdrawMethods")}
            value={settings["promotion_withdraw_methods"] ?? ""}
            onChange={(e) => setValue("promotion_withdraw_methods", e.target.value)}
            helperText={t("promotion.setWithdrawMethodsHint")}
            fullWidth
          />
        </Grid2>
      </Grid2>
      <Divider />
      <Typography variant="subtitle2">{t("promotion.sectionQrcode")}</Typography>
      <Grid2 container spacing={2}>
        <Grid2 size={{ xs: 12, sm: 6, md: 4 }}>
          <DenseFilledTextField
            label={t("promotion.setQrcodeFolder")}
            value={settings["promotion_qrcode_folder"] ?? ""}
            onChange={(e) => setValue("promotion_qrcode_folder", e.target.value)}
            helperText={t("promotion.setQrcodeFolderHint")}
            fullWidth
          />
        </Grid2>
        {numField("promotion_qrcode_owner_uid", t("promotion.setQrcodeOwner"), 1, undefined, t("promotion.setQrcodeOwnerHint"))}
        {numField("promotion_qrcode_max_size", t("promotion.setQrcodeMaxSize"), 1, undefined, t("promotion.setQrcodeMaxSizeHint"))}
        {numField("promotion_qrcode_max_per_user", t("promotion.setQrcodeMaxPerUser"), 1, undefined, t("promotion.setQrcodeMaxPerUserHint"))}
      </Grid2>
      <Divider />
      <Typography variant="subtitle2">{t("promotion.sectionDays")}</Typography>
      <Grid2 container spacing={2}>
        {numField("promotion_days_percent", t("promotion.setDaysPercent"), 0, 100, t("promotion.setDaysPercentHint"))}
        {numField("promotion_days_cap", t("promotion.setDaysCap"), 1, undefined, t("promotion.setDaysCapHint"))}
        <Grid2 size={{ xs: 12, sm: 6, md: 4 }}>
          <DenseFilledTextField
            select
            label={t("promotion.setPermanentMode")}
            value={settings["promotion_days_permanent_mode"] || "skip"}
            onChange={(e) => setValue("promotion_days_permanent_mode", e.target.value)}
            helperText={t("promotion.setPermanentModeHint")}
            fullWidth
          >
            <MenuItem value="skip">{t("promotion.permanentSkip")}</MenuItem>
            <MenuItem value="group">{t("promotion.permanentGroup")}</MenuItem>
          </DenseFilledTextField>
        </Grid2>
        <Grid2 size={{ xs: 12, sm: 6, md: 4 }}>
          <DenseFilledTextField
            label={t("promotion.setPermanentGroup")}
            type="number"
            value={settings["promotion_days_permanent_group"] ?? "0"}
            onChange={(e) => setValue("promotion_days_permanent_group", e.target.value)}
            helperText={t("promotion.setPermanentGroupHint")}
            fullWidth
          />
        </Grid2>
        <Grid2 size={{ xs: 12, sm: 6, md: 4 }}>
          <DenseFilledTextField
            select
            label={t("promotion.setClaimGroupMode")}
            value={settings["promotion_claim_group_mode"] || "convert"}
            onChange={(e) => setValue("promotion_claim_group_mode", e.target.value)}
            helperText={t("promotion.setClaimGroupModeHint")}
            fullWidth
          >
            <MenuItem value="convert">{t("promotion.claimGroupConvert")}</MenuItem>
            <MenuItem value="discard">{t("promotion.claimGroupDiscard")}</MenuItem>
          </DenseFilledTextField>
        </Grid2>
        {boolSwitch("promotion_claim_choice", t("promotion.setClaimChoice"), t("promotion.setClaimChoiceHint"))}
      </Grid2>
      <Divider />
      <Typography variant="subtitle2">{t("promotion.sectionConfirm")}</Typography>
      <Grid2 container spacing={2}>
        {numField("promotion_confirm_days", t("promotion.setConfirmDays"), 1, undefined, t("promotion.setConfirmDaysHint"))}
        {numField("promotion_register_cookie_days", t("promotion.setCookieDays"), 1, 365, t("promotion.setCookieDaysHint"))}
        {boolSwitch("promotion_mask_invitee", t("promotion.setMaskInvitee"), t("promotion.setMaskInviteeHint"))}
        {boolSwitch("promotion_ban_silent", t("promotion.setBanSilent"), t("promotion.setBanSilentHint"))}
      </Grid2>
      <Grid2 container spacing={2}>
        <Grid2 size={{ xs: 12, md: 6 }}>
          <DenseFilledTextField
            label={t("promotion.setConfirmNotice")}
            value={settings["promotion_confirm_notice_html"] ?? ""}
            onChange={(e) => setValue("promotion_confirm_notice_html", e.target.value)}
            helperText={t("promotion.setNoticeHtmlHint")}
            fullWidth
            multiline
            minRows={3}
          />
        </Grid2>
        <Grid2 size={{ xs: 12, md: 6 }}>
          <DenseFilledTextField
            label={t("promotion.setNoRefundNotice")}
            value={settings["promotion_no_refund_notice_html"] ?? ""}
            onChange={(e) => setValue("promotion_no_refund_notice_html", e.target.value)}
            helperText={t("promotion.setNoticeHtmlHint")}
            fullWidth
            multiline
            minRows={3}
          />
        </Grid2>
      </Grid2>
      <Grid2 container spacing={2}>
        <Grid2 size={{ xs: 12, md: 6 }}>
          <DenseFilledTextField
            label={t("promotion.setIntro")}
            value={settings["promotion_intro_html"] ?? ""}
            onChange={(e) => setValue("promotion_intro_html", e.target.value)}
            helperText={t("promotion.setNoticeHtmlHint")}
            fullWidth
            multiline
            minRows={3}
          />
        </Grid2>
      </Grid2>
      <Divider />
      <Typography variant="subtitle2">{t("promotion.sectionRank")}</Typography>
      <Grid2 container spacing={2}>
        {boolSwitch("promotion_rank_enabled", t("promotion.setRankEnabled"))}
        {boolSwitch("promotion_rank_mask", t("promotion.setRankMask"))}
        {numField("promotion_rank_top_n", t("promotion.setRankTopN"), 1, 200)}
        {numField("promotion_rank_day_value", t("promotion.setRankDayValue"), 0, undefined, t("promotion.setRankDayValueHint"))}
      </Grid2>
      <Divider />
      <Typography variant="subtitle2">{t("promotion.blacklistSection")}</Typography>
      <BlacklistEditor value={settings["promotion_blacklist"] ?? "[]"} onChange={(v) => setValue("promotion_blacklist", v)} />
      <Typography variant="subtitle2">{t("promotion.previewGroupsSection")}</Typography>
      <PreviewGroupsEditor
        value={settings["promotion_preview_groups"] ?? "[]"}
        onChange={(v) => setValue("promotion_preview_groups", v)}
      />
      <Stack direction="row" justifyContent="flex-end" alignItems="center" spacing={1}>
        {dirty && (
          <Typography variant="caption" color="warning.main">
            {t("promotion.unsavedChanges")}
          </Typography>
        )}
        <LoadingButton variant="contained" onClick={save} loading={saving}>
          {t("promotion.save")}
        </LoadingButton>
      </Stack>
    </Stack>
  );
};

// ---------------------------------------------------------------------------
// Profiles tab
// ---------------------------------------------------------------------------
const ProfilesTab = () => {
  const { t } = useTranslation("dashboard");
  const money = useFmtMinor();
  const dispatch = useAppDispatch();
  const [profiles, setProfiles] = useState<AdminPromotionProfile[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [loading, setLoading] = useState(false);
  const [reviewing, setReviewing] = useState<AdminPromotionProfile>();
  const [reviewApprove, setReviewApprove] = useState(true);
  const [reviewNote, setReviewNote] = useState("");
  const [reviewLoading, setReviewLoading] = useState(false);
  const [toggling, setToggling] = useState<AdminPromotionProfile>();
  const [toggleDisable, setToggleDisable] = useState(true);
  const [toggleReason, setToggleReason] = useState("");
  const [toggleLoading, setToggleLoading] = useState(false);
  const [detail, setDetail] = useState<AdminPromotionProfile>();

  // Cross-drill dialogs: the profile user, the realname archive of that user,
  // and any user appearing in the registrations list.
  const [detailUserID, setDetailUserID] = useState<number>();
  const [realnameUserID, setRealnameUserID] = useState<number>();

  // Registrations dialog: the invitees bound to the profile being inspected.
  const [regsProfile, setRegsProfile] = useState<AdminPromotionProfile>();
  const [regs, setRegs] = useState<AdminPromotionRegistration[]>([]);
  const [regsTotal, setRegsTotal] = useState(0);
  const [regsPage, setRegsPage] = useState(1);
  const [regsLoading, setRegsLoading] = useState(false);

  const loadRegs = useCallback(
    (profileId: number, page: number) => {
      setRegsLoading(true);
      dispatch(adminListPromoterRegistrations(profileId, page, 20))
        .then((res) => {
          setRegs(res?.registrations ?? []);
          setRegsTotal(res?.total ?? 0);
        })
        .catch(() => undefined)
        .finally(() => setRegsLoading(false));
    },
    [dispatch],
  );

  useEffect(() => {
    if (regsProfile) {
      loadRegs(regsProfile.id, regsPage);
    }
  }, [regsProfile, regsPage, loadRegs]);

  const load = useCallback(() => {
    setLoading(true);
    dispatch(adminListPromotionProfiles(page, pageSize, ""))
      .then((res) => {
        setProfiles(res?.profiles ?? []);
        setTotal(res?.total ?? 0);
      })
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [dispatch, page, pageSize]);

  useEffect(() => {
    load();
  }, [load]);

  const submitReview = () => {
    if (!reviewing) return;
    setReviewLoading(true);
    dispatch(adminReviewPromotionProfile(reviewing.id, reviewApprove, reviewNote))
      .then(() => {
        setReviewing(undefined);
        load();
      })
      .catch(() => undefined)
      .finally(() => setReviewLoading(false));
  };

  const submitToggle = () => {
    if (!toggling) return;
    setToggleLoading(true);
    dispatch(adminTogglePromotionProfile(toggling.id, toggleDisable, toggleReason))
      .then(() => {
        setToggling(undefined);
        load();
      })
      .catch(() => undefined)
      .finally(() => setToggleLoading(false));
  };

  return (
    <Stack spacing={1}>
      <TableContainer component={StyledTableContainerPaper} variant="outlined">
        <Table size="small" sx={{ minWidth: 1180 }}>
          <TableHead>
            <TableRow>
              <NoWrapTableCell>ID</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colUser")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colCode")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.colUV")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.colRegs")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.colPaid")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.colAvailable")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colStatus")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.colActions")}</NoWrapTableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {profiles.map((p) => (
              <TableRow
                key={p.id}
                hover
                onClick={() => setDetail(p)}
                sx={{ cursor: "pointer" }}
              >
                <NoWrapTableCell>{p.id}</NoWrapTableCell>
                <NoWrapTableCell sx={{ maxWidth: 160, overflow: "hidden", textOverflow: "ellipsis" }}>
                  <Tooltip title={p.user?.email && p.user.email !== p.user.name ? `${userName(p.user)} (${p.user.email})` : userName(p.user)} enterDelay={400}>
                    <NoWrapTypography variant="body2">{userName(p.user)}</NoWrapTypography>
                  </Tooltip>
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ letterSpacing: 1, maxWidth: 120, overflow: "hidden", textOverflow: "ellipsis" }} title={p.referral_code}>{p.referral_code}</NoWrapTableCell>
                <NoWrapTableCell align="right">{`${p.uv ?? 0}/${p.pv ?? 0}`}</NoWrapTableCell>
                <NoWrapTableCell align="right">{p.registrations ?? 0}</NoWrapTableCell>
                <NoWrapTableCell align="right">{p.paid ?? 0}</NoWrapTableCell>
                <NoWrapTableCell align="right">{money(p.summary?.available_minor ?? 0)}</NoWrapTableCell>
                <NoWrapTableCell>
                  <Chip size="small" color={profileStatusColor(p.status)} label={t(`promotion.pst_${p.status}`)} />
                </NoWrapTableCell>
                <NoWrapTableCell align="right" onClick={(e) => e.stopPropagation()}>
                  <Stack direction="row" spacing={0.5} justifyContent="flex-end">
                    {p.status === "pending" && (
                      <>
                        <SecondaryButton
                          size="small"
                          onClick={() => {
                            setReviewing(p);
                            setReviewApprove(true);
                            setReviewNote("");
                          }}
                        >
                          {t("promotion.approve")}
                        </SecondaryButton>
                        <SecondaryButton
                          size="small"
                          onClick={() => {
                            setReviewing(p);
                            setReviewApprove(false);
                            setReviewNote("");
                          }}
                        >
                          {t("promotion.reject")}
                        </SecondaryButton>
                      </>
                    )}
                    {p.status === "active" && (
                      <SecondaryButton
                        size="small"
                        onClick={() => {
                          setToggling(p);
                          setToggleDisable(true);
                          setToggleReason("");
                        }}
                      >
                        {t("promotion.disable")}
                      </SecondaryButton>
                    )}
                    {p.status === "disabled" && (
                      <SecondaryButton
                        size="small"
                        onClick={() => {
                          setToggling(p);
                          setToggleDisable(false);
                          setToggleReason("");
                        }}
                      >
                        {t("promotion.enable")}
                      </SecondaryButton>
                    )}
                  </Stack>
                </NoWrapTableCell>
              </TableRow>
            ))}
            {profiles.length === 0 && !loading && (
              <TableRow>
                <TableCell colSpan={9} align="center">
                  <Typography variant="body2" color="text.secondary">
                    {t("promotion.emptyRows")}
                  </Typography>
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
      <TablePagination
        page={page}
        rowsPerPage={pageSize}
        totalItems={total}
        onRowsPerPageChange={(v) => {
          setPageSize(v);
          setPage(1);
        }}
        onChange={(_, v) => setPage(v)}
      />

      {/* Review dialog */}
      <Dialog open={!!reviewing} onClose={() => setReviewing(undefined)} maxWidth="xs" fullWidth>
        <DialogTitle>{reviewApprove ? t("promotion.approve") : t("promotion.reject")}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 0.5 }}>
            <Typography variant="body2">{userName(reviewing?.user)}</Typography>
            {!reviewApprove && (
              <DenseFilledTextField
                label={t("promotion.rejectReasonLabel")}
                value={reviewNote}
                onChange={(e) => setReviewNote(e.target.value)}
                fullWidth
                multiline
                minRows={2}
              />
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setReviewing(undefined)}>{t("promotion.cancel")}</Button>
          <LoadingButton
            variant="contained"
            loading={reviewLoading}
            disabled={!reviewApprove && !reviewNote.trim()}
            onClick={submitReview}
          >
            {t("promotion.confirmAction")}
          </LoadingButton>
        </DialogActions>
      </Dialog>

      {/* Toggle dialog */}
      <Dialog open={!!toggling} onClose={() => setToggling(undefined)} maxWidth="xs" fullWidth>
        <DialogTitle>{toggleDisable ? t("promotion.disable") : t("promotion.enable")}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 0.5 }}>
            <Typography variant="body2">{userName(toggling?.user)}</Typography>
            {toggleDisable && (
              <DenseFilledTextField
                label={t("promotion.disableReasonLabel")}
                value={toggleReason}
                onChange={(e) => setToggleReason(e.target.value)}
                fullWidth
                multiline
                minRows={2}
              />
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setToggling(undefined)}>{t("promotion.cancel")}</Button>
          <LoadingButton
            variant="contained"
            color={toggleDisable ? "error" : "primary"}
            loading={toggleLoading}
            disabled={toggleDisable && !toggleReason}
            onClick={submitToggle}
          >
            {t("promotion.confirmAction")}
          </LoadingButton>
        </DialogActions>
      </Dialog>

      {/* Profile detail dialog */}
      <DetailDialog
        open={!!detail}
        onClose={() => setDetail(undefined)}
        title={t("promotion.detailTitle")}
        actions={
          detail && (
            <>
              <Button onClick={() => setDetail(undefined)}>{t("promotion.cancel")}</Button>
              {detail.status === "pending" && (
                <>
                  <LoadingButton
                    variant="contained"
                    color="success"
                    onClick={() => {
                      setDetail(undefined);
                      setReviewing(detail);
                      setReviewApprove(true);
                      setReviewNote("");
                    }}
                  >
                    {t("promotion.approve")}
                  </LoadingButton>
                  <LoadingButton
                    variant="contained"
                    color="error"
                    onClick={() => {
                      setDetail(undefined);
                      setReviewing(detail);
                      setReviewApprove(false);
                      setReviewNote("");
                    }}
                  >
                    {t("promotion.reject")}
                  </LoadingButton>
                </>
              )}
              {detail.status === "active" && (
                <LoadingButton
                  variant="contained"
                  color="error"
                  onClick={() => {
                    setDetail(undefined);
                    setToggling(detail);
                    setToggleDisable(true);
                    setToggleReason("");
                  }}
                >
                  {t("promotion.disable")}
                </LoadingButton>
              )}
              {detail.status === "disabled" && (
                <LoadingButton
                  variant="contained"
                  onClick={() => {
                    setDetail(undefined);
                    setToggling(detail);
                    setToggleDisable(false);
                    setToggleReason("");
                  }}
                >
                  {t("promotion.enable")}
                </LoadingButton>
              )}
            </>
          )
        }
      >
        {detail && (
          <>
            <DetailItem label="ID" value={detail.id} />
            <DetailItem label={t("promotion.colStatus")} value={<Chip size="small" color={profileStatusColor(detail.status)} label={t(`promotion.pst_${detail.status}`)} />} />
            <DetailItem
              label={t("promotion.colUser")}
              value={<UserLink user={detail.user} onOpen={setDetailUserID} />}
            />
            <DetailItem label={t("promotion.colCode")} value={detail.referral_code} />
            <DetailItem
              label={t("promotion.realnameStatus")}
              value={
                detail.user?.user_id ? (
                  <Tooltip title={t("promotion.viewRealname")}>
                    <Link
                      component="button"
                      variant="body2"
                      underline="hover"
                      sx={{ color: detail.realname ? "success.main" : "text.secondary", textAlign: "left" }}
                      onClick={(e) => {
                        e.stopPropagation();
                        setRealnameUserID(detail.user.user_id!);
                      }}
                    >
                      {detail.realname ? t("promotion.realnameYes") : t("promotion.realnameNo")}
                    </Link>
                  </Tooltip>
                ) : detail.realname ? (
                  t("promotion.realnameYes")
                ) : (
                  t("promotion.realnameNo")
                )
              }
            />
            <DetailItem label={t("promotion.appliedAt")} value={fmtTime(detail.applied_at)} />
            <DetailItem label={t("promotion.reviewedAt")} value={fmtTime(detail.reviewed_at)} />
            <DetailItem label={t("promotion.createdAt")} value={fmtTime(detail.created_at)} />
            {detail.disabled_reason && (
              <DetailItem label={detail.status === "rejected" ? t("promotion.rejectReasonLabel") : t("promotion.disableReasonLabel")} value={detail.disabled_reason} />
            )}
            <DetailItem label={t("promotion.colUV")} value={`${detail.uv ?? 0} / ${detail.pv ?? 0}`} />
            <DetailItem
              label={t("promotion.colRegs")}
              value={
                // Registrations are one of the two "who exactly" questions an
                // admin asks about a promoter; make the count clickable when
                // there is something to show.
                (detail.registrations ?? 0) > 0 ? (
                  <Link
                    component="button"
                    variant="body2"
                    underline="hover"
                    onClick={(e) => {
                      e.stopPropagation();
                      setRegsPage(1);
                      setRegsProfile(detail);
                    }}
                    sx={{ color: "primary.main", textAlign: "left" }}
                  >
                    {detail.registrations} · {t("promotion.viewRegistrations")}
                  </Link>
                ) : (
                  0
                )
              }
            />
            <DetailItem label={t("promotion.colPaid")} value={detail.paid ?? 0} />
            <DetailItem label={t("promotion.colAvailable")} value={money(detail.summary?.available_minor ?? 0)} />
            <DetailItem label={t("promotion.summaryLocked")} value={money(detail.summary?.locked_minor ?? 0)} />
            <DetailItem label={t("promotion.summaryPaid")} value={money(detail.summary?.paid_minor ?? 0)} />
            <DetailItem label={t("promotion.summaryReversed")} value={money(detail.summary?.reversed_minor ?? 0)} />
            <DetailItem label={t("promotion.summaryDays")} value={t("promotion.daysUnit", { count: detail.summary?.days_granted ?? 0 })} />
          </>
        )}
      </DetailDialog>

      {/* Registrations dialog: every invitee bound to the inspected promoter,
      newest first. Bound forever by design, so the list is read-only. */}
      <Dialog
        open={!!regsProfile}
        onClose={() => setRegsProfile(undefined)}
        fullWidth
        maxWidth="sm"
      >
        <DialogTitle>{t("promotion.regsDialogTitle")}</DialogTitle>
        <DialogContent dividers>
          {regsProfile && (
            <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 1 }}>
              {t("promotion.regsDialogHint", {
                name: regsProfile.user?.email ? `${userName(regsProfile.user)} (${regsProfile.user.email})` : userName(regsProfile.user),
              })}
            </Typography>
          )}
          <TableContainer sx={{ maxHeight: 420 }}>
            <Table size="small" stickyHeader>
              <TableHead>
                <TableRow>
                  <TableCell>{t("promotion.regsColTime")}</TableCell>
                  <TableCell>{t("promotion.regsColUser")}</TableCell>
                  <TableCell>{t("promotion.regsColMark")}</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {regsLoading ? (
                  <TableRow>
                    <TableCell colSpan={3} align="center" sx={{ py: 5 }}>
                      <CircularProgress size={22} />
                    </TableCell>
                  </TableRow>
                ) : regs.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={3} align="center" sx={{ py: 5 }}>
                      <Typography variant="body2" color="text.secondary">
                        {t("promotion.regsEmpty")}
                      </Typography>
                    </TableCell>
                  </TableRow>
                ) : (
                  regs.map((reg) => (
                    <TableRow key={reg.id} sx={{ "&:last-child td": { borderBottom: 0 } }}>
                      <TableCell sx={{ whiteSpace: "nowrap" }}>
                        <Typography variant="body2" fontFamily="monospace" color="text.secondary">
                          {fmtTime(reg.created_at)}
                        </Typography>
                      </TableCell>
                      <TableCell sx={{ maxWidth: 0 }}>
                        <UserLink user={reg.user} onOpen={setDetailUserID} />
                      </TableCell>
                      <TableCell>
                        {reg.suspicious ? (
                          <Chip size="small" color="warning" variant="outlined" label={t("promotion.regsSuspicious")} />
                        ) : (
                          <Typography variant="body2" color="text.disabled">
                            -
                          </Typography>
                        )}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </TableContainer>
        </DialogContent>
        <DialogActions sx={{ justifyContent: "space-between", px: 2 }}>
          <TablePagination
            page={regsPage}
            rowsPerPage={20}
            totalItems={regsTotal}
            onChange={(_, value) => setRegsPage(value)}
            rowsPerPageOptions={[20]}
          />
          <Button onClick={() => setRegsProfile(undefined)}>{t("promotion.close")}</Button>
        </DialogActions>
      </Dialog>

      {/* User / realname detail dialogs opened from profile & registrations. */}
      <UserDialog
        open={detailUserID !== undefined}
        onClose={() => setDetailUserID(undefined)}
        userID={detailUserID}
      />
      {realnameUserID !== undefined && (
        <UserRealnameDialog userId={realnameUserID} onClose={() => setRealnameUserID(undefined)} />
      )}
    </Stack>
  );
};

// ---------------------------------------------------------------------------
// Withdrawals tab
// ---------------------------------------------------------------------------
const WithdrawalsTab = () => {
  const { t } = useTranslation("dashboard");
  const money = useFmtMinor();
  const dispatch = useAppDispatch();
  const qrLoader = useCallback((id: number) => dispatch(promotionAdminQRCodePreview(id)), [dispatch]);
  const [withdrawals, setWithdrawals] = useState<AdminPromotionWithdrawal[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [loading, setLoading] = useState(false);
  const [resolving, setResolving] = useState<AdminPromotionWithdrawal>();
  const [approve, setApprove] = useState(true);
  const [note, setNote] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [detail, setDetail] = useState<AdminPromotionWithdrawal>();
  // Drilling into the promoter's user dialog from the detail dialog.
  const [detailUserID, setDetailUserID] = useState<number>();

  const load = useCallback(() => {
    setLoading(true);
    dispatch(adminListPromotionWithdrawals(page, pageSize, ""))
      .then((res) => {
        setWithdrawals(res?.withdrawals ?? []);
        setTotal(res?.total ?? 0);
      })
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [dispatch, page, pageSize]);

  useEffect(() => {
    load();
  }, [load]);

  const submit = () => {
    if (!resolving) return;
    setSubmitting(true);
    dispatch(adminResolvePromotionWithdrawal(resolving.id, approve, note))
      .then(() => {
        setResolving(undefined);
        load();
      })
      .catch(() => undefined)
      .finally(() => setSubmitting(false));
  };

  return (
    <Stack spacing={1}>
      <TableContainer component={StyledTableContainerPaper} variant="outlined">
        <Table size="small" sx={{ minWidth: 1180 }}>
          <TableHead>
            <TableRow>
              <NoWrapTableCell>ID</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colUser")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.withdrawAmount")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.withdrawMethod")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.withdrawAccount")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colQrcode")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colStatus")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.adminNote")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.colActions")}</NoWrapTableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {withdrawals.map((w) => (
              <TableRow
                key={w.id}
                hover
                onClick={() => setDetail(w)}
                sx={{ cursor: "pointer" }}
              >
                <NoWrapTableCell>{w.id}</NoWrapTableCell>
                <NoWrapTableCell sx={{ maxWidth: 130, overflow: "hidden", textOverflow: "ellipsis" }} title={userName(w.promoter)}>{userName(w.promoter)}</NoWrapTableCell>
                <NoWrapTableCell align="right">{money(w.amount_minor)}</NoWrapTableCell>
                <NoWrapTableCell>{w.method}</NoWrapTableCell>
                <NoWrapTableCell sx={{ maxWidth: 180, overflow: "hidden", textOverflow: "ellipsis" }} title={w.account}>{w.account}</NoWrapTableCell>
                <NoWrapTableCell>
                  {w.qrcode_id ? <QRCodePreview id={w.qrcode_id} loader={qrLoader} size={64} /> : "-"}
                </NoWrapTableCell>
                <NoWrapTableCell>
                  <Chip
                    size="small"
                    color={w.status === "approved" ? "success" : w.status === "rejected" ? "error" : "warning"}
                    label={t(`promotion.wd_${w.status}`)}
                  />
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ maxWidth: 160, overflow: "hidden", textOverflow: "ellipsis" }} title={w.admin_note || undefined}>{w.admin_note || "-"}</NoWrapTableCell>
                <NoWrapTableCell align="right" onClick={(e) => e.stopPropagation()}>
                  {w.status === "pending" && (
                    <Stack direction="row" spacing={0.5} justifyContent="flex-end">
                      <SecondaryButton
                        size="small"
                        onClick={() => {
                          setResolving(w);
                          setApprove(true);
                          setNote("");
                        }}
                      >
                        {t("promotion.markPaid")}
                      </SecondaryButton>
                      <SecondaryButton
                        size="small"
                        onClick={() => {
                          setResolving(w);
                          setApprove(false);
                          setNote("");
                        }}
                      >
                        {t("promotion.reject")}
                      </SecondaryButton>
                    </Stack>
                  )}
                </NoWrapTableCell>
              </TableRow>
            ))}
            {withdrawals.length === 0 && !loading && (
              <TableRow>
                <TableCell colSpan={9} align="center">
                  <Typography variant="body2" color="text.secondary">
                    {t("promotion.emptyRows")}
                  </Typography>
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
      <TablePagination
        page={page}
        rowsPerPage={pageSize}
        totalItems={total}
        onRowsPerPageChange={(v) => {
          setPageSize(v);
          setPage(1);
        }}
        onChange={(_, v) => setPage(v)}
      />

      <Dialog open={!!resolving} onClose={() => setResolving(undefined)} maxWidth="xs" fullWidth>
        <DialogTitle>{approve ? t("promotion.markPaid") : t("promotion.reject")}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 0.5 }}>
            {resolving && (
              <Typography variant="body2">
                {`${userName(resolving.promoter)} · ${money(resolving.amount_minor)} · ${resolving.method}`}
              </Typography>
            )}
            {resolving?.promoter?.banned && <Alert severity="warning">{t("promotion.bannedWarn")}</Alert>}
            {resolving?.qrcode_id ? (
              <Box sx={{ display: "flex", justifyContent: "center" }}>
                <QRCodePreview id={resolving.qrcode_id} loader={qrLoader} size={180} />
              </Box>
            ) : null}
            {!approve && (
              <DenseFilledTextField
                label={t("promotion.rejectReasonLabel")}
                value={note}
                onChange={(e) => setNote(e.target.value)}
                fullWidth
                multiline
                minRows={2}
              />
            )}
            {approve && (
              <DenseFilledTextField
                label={t("promotion.paidNoteLabel")}
                value={note}
                onChange={(e) => setNote(e.target.value)}
                fullWidth
                multiline
                minRows={2}
              />
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setResolving(undefined)}>{t("promotion.cancel")}</Button>
          <LoadingButton
            variant="contained"
            color={approve ? "success" : "error"}
            loading={submitting}
            disabled={!approve && !note}
            onClick={submit}
          >
            {t("promotion.confirmAction")}
          </LoadingButton>
        </DialogActions>
      </Dialog>

      {/* Withdrawal detail dialog */}
      <DetailDialog
        open={!!detail}
        onClose={() => setDetail(undefined)}
        title={t("promotion.detailTitle")}
        actions={
          detail?.status === "pending" && (
            <>
              <Button onClick={() => setDetail(undefined)}>{t("promotion.cancel")}</Button>
              <LoadingButton
                variant="contained"
                color="success"
                onClick={() => {
                  setDetail(undefined);
                  setResolving(detail);
                  setApprove(true);
                  setNote("");
                }}
              >
                {t("promotion.markPaid")}
              </LoadingButton>
              <LoadingButton
                variant="contained"
                color="error"
                onClick={() => {
                  setDetail(undefined);
                  setResolving(detail);
                  setApprove(false);
                  setNote("");
                }}
              >
                {t("promotion.reject")}
              </LoadingButton>
            </>
          )
        }
      >
        {detail && (
          <>
            <DetailItem label="ID" value={detail.id} />
            <DetailItem
              label={t("promotion.colStatus")}
              value={
                <Chip
                  size="small"
                  color={detail.status === "approved" ? "success" : detail.status === "rejected" ? "error" : "warning"}
                  label={t(`promotion.wd_${detail.status}`)}
                />
              }
            />
            <DetailItem
              label={t("promotion.colUser")}
              value={<UserLink user={detail.promoter} onOpen={setDetailUserID} />}
            />
            <DetailItem label={t("promotion.withdrawAmount")} value={money(detail.amount_minor)} />
            <DetailItem label={t("promotion.withdrawMethod")} value={detail.method} />
            <DetailItem label={t("promotion.withdrawAccount")} value={detail.account} />
            <DetailItem label={t("promotion.createdAt")} value={fmtTime(detail.created_at)} />
            <DetailItem label={t("promotion.wdHandledAt")} value={fmtTime(detail.handled_at)} />
            <DetailItem label={t("promotion.adminNote")} value={detail.admin_note || undefined} />
            {detail.promoter?.banned && (
              <Grid2 size={{ xs: 12 }}>
                <Alert severity="warning">{t("promotion.bannedWarn")}</Alert>
              </Grid2>
            )}
            {detail.qrcode_id && (
              <Grid2 size={{ xs: 12 }}>
                <Typography variant="caption" color="text.secondary">
                  {t("promotion.colQrcode")}
                </Typography>
                <Box sx={{ mt: 1, display: "flex", justifyContent: "center" }}>
                  <QRCodePreview id={detail.qrcode_id} loader={qrLoader} size={180} />
                </Box>
              </Grid2>
            )}
          </>
        )}
      </DetailDialog>

      <UserDialog
        open={detailUserID !== undefined}
        onClose={() => setDetailUserID(undefined)}
        userID={detailUserID}
      />
    </Stack>
  );
};

// ---------------------------------------------------------------------------
// Rewards tab
// ---------------------------------------------------------------------------
const RewardsTab = () => {
  const { t } = useTranslation("dashboard");
  const money = useFmtMinor();
  const dispatch = useAppDispatch();
  const [rewards, setRewards] = useState<AdminPromotionReward[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [loading, setLoading] = useState(false);
  const [reversing, setReversing] = useState<AdminPromotionReward>();
  const [reason, setReason] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [undoing, setUndoing] = useState<AdminPromotionReward>();
  const [undoSubmitting, setUndoSubmitting] = useState(false);
  const [detail, setDetail] = useState<AdminPromotionReward>();
  // Cross-drill dialogs: promoter/invitee user dialog and the referred order.
  const [detailUserID, setDetailUserID] = useState<number>();
  const [detailOrderID, setDetailOrderID] = useState<number>();

  const load = useCallback(() => {
    setLoading(true);
    dispatch(adminListPromotionRewards(page, pageSize, ""))
      .then((res) => {
        setRewards(res?.rewards ?? []);
        setTotal(res?.total ?? 0);
      })
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [dispatch, page, pageSize]);

  useEffect(() => {
    load();
  }, [load]);

  const submit = () => {
    if (!reversing || !reason) return;
    setSubmitting(true);
    dispatch(adminReversePromotionReward(reversing.id, reason))
      .then(() => {
        setReversing(undefined);
        load();
      })
      .catch(() => undefined)
      .finally(() => setSubmitting(false));
  };

  // Undo a reversal / pre-confirmation cancel (misjudged violation etc.).
  const submitUndo = () => {
    if (!undoing) return;
    setUndoSubmitting(true);
    dispatch(adminUndoReversePromotionReward(undoing.id))
      .then(() => {
        setUndoing(undefined);
        setDetail(undefined);
        load();
      })
      .catch(() => undefined)
      .finally(() => setUndoSubmitting(false));
  };

  return (
    <Stack spacing={1}>
      <TableContainer component={StyledTableContainerPaper} variant="outlined">
        <Table size="small" sx={{ minWidth: 1080 }}>
          <TableHead>
            <TableRow>
              <NoWrapTableCell>{t("promotion.rewardTime")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colPromoter")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.rewardInvitee")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.rewardProduct")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.rewardAmount")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colStatus")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colNote")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.colActions")}</NoWrapTableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {rewards.map((r) => (
              <TableRow
                key={r.id}
                hover
                onClick={() => setDetail(r)}
                sx={{ cursor: "pointer" }}
              >
                <NoWrapTableCell>{fmtTime(r.created_at)}</NoWrapTableCell>
                <NoWrapTableCell sx={{ maxWidth: 130, overflow: "hidden", textOverflow: "ellipsis" }} title={userName(r.promoter)}>{userName(r.promoter)}</NoWrapTableCell>
                <NoWrapTableCell sx={{ maxWidth: 130, overflow: "hidden", textOverflow: "ellipsis" }} title={userName(r.invitee)}>{userName(r.invitee)}</NoWrapTableCell>
                <NoWrapTableCell sx={{ maxWidth: 160, overflow: "hidden", textOverflow: "ellipsis" }} title={r.product_name || undefined}>{r.product_name || "-"}</NoWrapTableCell>
                <NoWrapTableCell align="right">
                  {r.type === "cash" ? money(r.cash_amount_minor ?? 0) : t("promotion.daysUnit", { count: r.days ?? 0 })}
                  {r.type === "days" && (r.value_remaining ?? 0) > 0 && (
                    <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
                      {t("promotion.rewardValueRemaining", { value: money(r.value_remaining ?? 0) })}
                    </Typography>
                  )}
                </NoWrapTableCell>
                <NoWrapTableCell>
                  <Chip
                    size="small"
                    color={rewardStatusColor(r.status)}
                    label={t(`promotion.rs_${r.status}`)}
                    title={[
                      r.confirmed_at
                        ? [t("promotion.confirmed"), r.confirm_source, new Date(r.confirmed_at).toLocaleString()].join(" · ")
                        : undefined,
                      !r.confirmed_at && r.confirm_expires ? new Date(r.confirm_expires).toLocaleString() : undefined,
                    ]
                      .filter(Boolean)
                      .join(" · ") || undefined}
                  />
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ maxWidth: 180, overflow: "hidden", textOverflow: "ellipsis" }} title={r.reversed_reason || r.note || undefined}>{r.reversed_reason || r.note || "-"}</NoWrapTableCell>
                <NoWrapTableCell align="right" onClick={(e) => e.stopPropagation()}>
                  {((r.type === "cash" && ["frozen", "available"].includes(r.status)) ||
                    (r.type === "days" && ["pending", "available"].includes(r.status))) && (
                    <SecondaryButton
                      size="small"
                      color="error"
                      onClick={() => {
                        setReversing(r);
                        setReason("");
                      }}
                    >
                      {t("promotion.reverse")}
                    </SecondaryButton>
                  )}
                </NoWrapTableCell>
              </TableRow>
            ))}
            {rewards.length === 0 && !loading && (
              <TableRow>
                <TableCell colSpan={8} align="center">
                  <Typography variant="body2" color="text.secondary">
                    {t("promotion.emptyRows")}
                  </Typography>
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
      <TablePagination
        page={page}
        rowsPerPage={pageSize}
        totalItems={total}
        onRowsPerPageChange={(v) => {
          setPageSize(v);
          setPage(1);
        }}
        onChange={(_, v) => setPage(v)}
      />

      <Dialog open={!!reversing} onClose={() => setReversing(undefined)} maxWidth="xs" fullWidth>
        <DialogTitle>{t("promotion.reverse")}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 0.5 }}>
            <Alert severity="warning">{t("promotion.reverseWarning")}</Alert>
            <DenseFilledTextField
              label={t("promotion.reverseReasonLabel")}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              fullWidth
              multiline
              minRows={2}
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setReversing(undefined)}>{t("promotion.cancel")}</Button>
          <LoadingButton variant="contained" color="error" loading={submitting} disabled={!reason} onClick={submit}>
            {t("promotion.confirmAction")}
          </LoadingButton>
        </DialogActions>
      </Dialog>

      {/* Undo-reversal confirmation */}
      <Dialog open={!!undoing} onClose={() => setUndoing(undefined)} maxWidth="xs" fullWidth>
        <DialogTitle>{t("promotion.undoReverse")}</DialogTitle>
        <DialogContent>
          <Alert severity="info">{t("promotion.undoReverseConfirm")}</Alert>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setUndoing(undefined)}>{t("promotion.cancel")}</Button>
          <LoadingButton variant="contained" loading={undoSubmitting} onClick={submitUndo}>
            {t("promotion.confirmAction")}
          </LoadingButton>
        </DialogActions>
      </Dialog>

      {/* Reward detail dialog */}
      <DetailDialog
        open={!!detail}
        onClose={() => setDetail(undefined)}
        title={t("promotion.detailTitle")}
        actions={
          detail && (
            <>
              <Button onClick={() => setDetail(undefined)}>{t("promotion.cancel")}</Button>
              {((detail.type === "cash" && ["frozen", "available"].includes(detail.status)) ||
                (detail.type === "days" && ["pending", "available"].includes(detail.status))) && (
                <LoadingButton
                  variant="contained"
                  color="error"
                  onClick={() => {
                    setDetail(undefined);
                    setReversing(detail);
                    setReason("");
                  }}
                >
                  {t("promotion.reverse")}
                </LoadingButton>
              )}
              {(detail.status === "reversed" || detail.status === "cancelled") && (
                <LoadingButton variant="contained" onClick={() => setUndoing(detail)}>
                  {t("promotion.undoReverse")}
                </LoadingButton>
              )}
            </>
          )
        }
      >
        {detail && (
          <>
            <DetailItem label="ID" value={detail.id} />
            <DetailItem label={t("promotion.colType")} value={detail.type === "cash" ? t("promotion.modeCash") : t("promotion.modeDays")} />
            <DetailItem
              label={t("promotion.colStatus")}
              value={
                <Chip size="small" color={rewardStatusColor(detail.status)} label={t(`promotion.rs_${detail.status}`)} />
              }
            />
            <DetailItem
              label={t("promotion.rewardAmount")}
              value={detail.type === "cash" ? money(detail.cash_amount_minor ?? 0) : t("promotion.daysUnit", { count: detail.days ?? 0 })}
            />
            {detail.type === "days" && (detail.value_minor ?? 0) > 0 && (
              <>
                <DetailItem label={t("promotion.detailValueTotal")} value={money(detail.value_minor ?? 0)} />
                <DetailItem label={t("promotion.detailValueRemaining")} value={money(detail.value_remaining ?? 0)} />
              </>
            )}
            <DetailItem label={t("promotion.colPromoter")} value={<UserLink user={detail.promoter} onOpen={setDetailUserID} />} />
            <DetailItem label={t("promotion.rewardInvitee")} value={<UserLink user={detail.invitee} onOpen={setDetailUserID} />} />
            <DetailItem label={t("promotion.rewardProduct")} value={detail.product_name} />
            <DetailItem
              label={t("promotion.colOrderId")}
              value={
                detail.order_id ? (
                  <Tooltip title={t("promotion.viewOrder")}>
                    <Link
                      component="button"
                      variant="body2"
                      underline="hover"
                      sx={{ color: "primary.main", textAlign: "left" }}
                      onClick={(e) => {
                        e.stopPropagation();
                        setDetailOrderID(detail.order_id!);
                      }}
                    >
                      #{detail.order_id}
                    </Link>
                  </Tooltip>
                ) : (
                  "-"
                )
              }
            />
            {detail.type === "cash" && detail.cash_percent !== undefined && (
              <DetailItem label={t("promotion.colCashPercent")} value={`${detail.cash_percent}%`} />
            )}
            <DetailItem label={t("promotion.rewardTime")} value={fmtTime(detail.created_at)} />
            <DetailItem label={t("promotion.confirmSource")} value={detail.confirmed_at ? (detail.confirm_source === "auto" ? t("promotion.confirmAuto") : t("promotion.confirmManual")) : undefined} />
            <DetailItem label={t("promotion.confirmed")} value={fmtTime(detail.confirmed_at)} />
            {!detail.confirmed_at && detail.confirm_expires && (
              <DetailItem label={t("promotion.confirmExpiresAt")} value={fmtTime(detail.confirm_expires)} />
            )}
            <DetailItem label={t("promotion.colSettledAt")} value={fmtTime(detail.settled_at)} />
            <DetailItem label={t("promotion.colReversedAt")} value={fmtTime(detail.reversed_at)} />
            <DetailItem label={t("promotion.colNote")} value={detail.note || undefined} />
            {detail.reversed_reason && <DetailItem label={t("promotion.reverseReasonLabel")} value={detail.reversed_reason} />}
          </>
        )}
      </DetailDialog>

      {/* Order / user dialogs opened from the reward detail. */}
      <PaymentDetailDialog
        open={detailOrderID !== undefined}
        onClose={() => setDetailOrderID(undefined)}
        paymentID={detailOrderID}
        onOpenUser={setDetailUserID}
      />
      <UserDialog
        open={detailUserID !== undefined}
        onClose={() => setDetailUserID(undefined)}
        userID={detailUserID}
      />
    </Stack>
  );
};

// ---------------------------------------------------------------------------
// Value-pool claims tab
// ---------------------------------------------------------------------------
const ClaimsTab = () => {
  const { t } = useTranslation("dashboard");
  const money = useFmtMinor();
  const dispatch = useAppDispatch();
  const [claims, setClaims] = useState<PromotionClaim[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [loading, setLoading] = useState(false);
  const [revoking, setRevoking] = useState<PromotionClaim>();
  const [submitting, setSubmitting] = useState(false);

  const load = useCallback(() => {
    setLoading(true);
    dispatch(adminListPromotionClaims(page, pageSize, ""))
      .then((res: AdminListClaimsResponse) => {
        setClaims(res?.claims ?? []);
        setTotal(res?.total ?? 0);
      })
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [dispatch, page, pageSize]);

  useEffect(() => {
    load();
  }, [load]);

  const submit = () => {
    if (!revoking) return;
    setSubmitting(true);
    dispatch(adminRevokePromotionClaim(revoking.id))
      .then(() => {
        setRevoking(undefined);
        load();
      })
      .catch(() => undefined)
      .finally(() => setSubmitting(false));
  };

  return (
    <Stack spacing={1}>
      <Alert severity="info" sx={{ mb: 1 }}>
        {t("promotion.claimsAdminHint")}
      </Alert>
      <TableContainer component={StyledTableContainerPaper} variant="outlined">
        <Table size="small" sx={{ minWidth: 900 }}>
          <TableHead>
            <TableRow>
              <NoWrapTableCell>{t("promotion.claimTime")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.claimRewardId")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.claimProduct")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.claimCost")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.claimConverted")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colStatus")}</NoWrapTableCell>
              <NoWrapTableCell>{t("promotion.colNote")}</NoWrapTableCell>
              <NoWrapTableCell align="right">{t("promotion.colActions")}</NoWrapTableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {claims.map((cl) => (
              <TableRow key={cl.id} hover>
                <NoWrapTableCell>{fmtTime(cl.created_at)}</NoWrapTableCell>
                <NoWrapTableCell>{cl.reward_id}</NoWrapTableCell>
                <NoWrapTableCell sx={{ maxWidth: 180, overflow: "hidden", textOverflow: "ellipsis" }} title={cl.product_name || cl.product_id}>
                  {cl.product_name || cl.product_id}
                  {cl.spec_days > 0 && (
                    <Typography variant="caption" color="text.secondary" sx={{ ml: 0.5 }}>
                      {`${cl.spec_days}d`}
                    </Typography>
                  )}
                </NoWrapTableCell>
                <NoWrapTableCell align="right">{money(cl.value_spent)}</NoWrapTableCell>
                <NoWrapTableCell align="right">{cl.converted_value > 0 ? money(cl.converted_value) : "-"}</NoWrapTableCell>
                <NoWrapTableCell>
                  <Chip size="small" color={cl.status === "active" ? "success" : "default"} label={t(`promotion.claim_${cl.status}`)} />
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ maxWidth: 160, overflow: "hidden", textOverflow: "ellipsis" }} title={cl.note || undefined}>
                  {cl.note || "-"}
                </NoWrapTableCell>
                <NoWrapTableCell align="right">
                  {cl.status === "active" && (
                    <SecondaryButton size="small" color="error" onClick={() => setRevoking(cl)}>
                      {t("promotion.claimRevoke")}
                    </SecondaryButton>
                  )}
                </NoWrapTableCell>
              </TableRow>
            ))}
            {claims.length === 0 && !loading && (
              <TableRow>
                <TableCell colSpan={8} align="center">
                  <Typography variant="body2" color="text.secondary">
                    {t("promotion.emptyRows")}
                  </Typography>
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
      <TablePagination
        page={page}
        rowsPerPage={pageSize}
        totalItems={total}
        onRowsPerPageChange={(v) => {
          setPageSize(v);
          setPage(1);
        }}
        onChange={(_, v) => setPage(v)}
      />

      <Dialog open={!!revoking} onClose={() => setRevoking(undefined)} maxWidth="xs" fullWidth>
        <DialogTitle>{t("promotion.claimRevoke")}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 0.5 }}>
            <Alert severity="warning">{t("promotion.claimRevokeWarning")}</Alert>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRevoking(undefined)}>{t("promotion.cancel")}</Button>
          <LoadingButton variant="contained" color="error" loading={submitting} onClick={submit}>
            {t("promotion.confirmAction")}
          </LoadingButton>
        </DialogActions>
      </Dialog>
    </Stack>
  );
};

// ---------------------------------------------------------------------------
// Promo texts tab
// ---------------------------------------------------------------------------
const PromoTextsTab = () => {
  const { t } = useTranslation("dashboard");
  const dispatch = useAppDispatch();
  const [texts, setTexts] = useState<PromoTextEntry[]>([]);
  const [raw, setRaw] = useState<string>("");
  const [loading, setLoading] = useState(true);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState<PromoTextEntry>();
  const [isNew, setIsNew] = useState(false);
  const [deleting, setDeleting] = useState<PromoTextEntry>();

  useEffect(() => {
    setLoading(true);
    dispatch(getSettings({ keys: [PROMO_TEXTS_KEY] }))
      .then((res) => {
        const value = res?.[PROMO_TEXTS_KEY] ?? "[]";
        setRaw(value);
        setTexts(parsePromoTexts(value));
        setDirty(false);
      })
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [dispatch]);

  const commit = (next: PromoTextEntry[]) => {
    const sorted = [...next].sort((a, b) => a.sort - b.sort);
    setTexts(sorted);
    setRaw(JSON.stringify(sorted));
    setDirty(true);
  };

  const save = () => {
    setSaving(true);
    dispatch(sendSetSetting({ settings: { [PROMO_TEXTS_KEY]: raw } }))
      .then(() => setDirty(false))
      .catch(() => undefined)
      .finally(() => setSaving(false));
  };

  const openNew = () => {
    const maxSort = texts.reduce((acc, cur) => Math.max(acc, cur.sort), -1);
    setEditing({ id: `text_${Date.now()}`, title: "", content: "", enabled: true, sort: maxSort + 1 });
    setIsNew(true);
  };

  const submitEdit = () => {
    if (!editing) return;
    const next = isNew ? [...texts, editing] : texts.map((e) => (e.id === editing.id ? editing : e));
    commit(next);
    setEditing(undefined);
  };

  const remove = (id: string) => {
    commit(texts.filter((e) => e.id !== id));
  };

  const toggle = (entry: PromoTextEntry) => {
    commit(texts.map((e) => (e.id === entry.id ? { ...e, enabled: !e.enabled } : e)));
  };

  return (
    <Stack spacing={2}>
      <Alert severity="info">{t("promotion.textsHint")}</Alert>
      <Stack direction="row" justifyContent="flex-end">
        <SecondaryButton startIcon={<Add />} onClick={openNew}>
          {t("promotion.textsAdd")}
        </SecondaryButton>
      </Stack>
      <Stack spacing={1.5}>
        {texts.map((entry) => (
          <Box key={entry.id} sx={{ p: 1.5, border: (theme) => `1px solid ${theme.palette.divider}`, borderRadius: 1 }}>
            <Stack direction="row" alignItems="center" spacing={1} useFlexGap sx={{ minWidth: 0, flexWrap: "wrap" }}>
              <Typography variant="subtitle2" fontWeight={600} noWrap sx={{ minWidth: 0 }}>
                {entry.title || entry.id}
              </Typography>
              <Chip size="small" color={entry.enabled ? "success" : "default"} label={entry.enabled ? t("promotion.textsEnabled") : t("promotion.textsDisabled")} />
              <Box sx={{ flexGrow: 1 }} />
              <SecondaryButton size="small" onClick={() => toggle(entry)}>
                {entry.enabled ? t("promotion.textsDisableAction") : t("promotion.textsEnableAction")}
              </SecondaryButton>
              <SecondaryButton
                size="small"
                startIcon={<Edit />}
                onClick={() => {
                  setEditing({ ...entry });
                  setIsNew(false);
                }}
              >
                {t("promotion.textsEdit")}
              </SecondaryButton>
              <SecondaryButton size="small" color="error" startIcon={<Delete />} onClick={() => setDeleting(entry)}>
                {t("promotion.textsDelete")}
              </SecondaryButton>
            </Stack>
            <Typography
              variant="body2"
              color="text.secondary"
              sx={{ mt: 1, whiteSpace: "pre-wrap", overflowWrap: "anywhere", wordBreak: "break-word", maxHeight: 120, overflow: "auto" }}
            >
              {entry.content}
            </Typography>
          </Box>
        ))}
        {texts.length === 0 && !loading && (
          <Typography variant="body2" color="text.secondary">
            {t("promotion.textsEmpty")}
          </Typography>
        )}
      </Stack>
      <Stack direction="row" justifyContent="flex-end" alignItems="center" spacing={1}>
        {dirty && (
          <Typography variant="caption" color="warning.main">
            {t("promotion.unsavedChanges")}
          </Typography>
        )}
        <LoadingButton variant="contained" onClick={save} loading={saving} disabled={!dirty}>
          {t("promotion.save")}
        </LoadingButton>
      </Stack>

      <Dialog open={!!editing} onClose={() => setEditing(undefined)} maxWidth="sm" fullWidth>
        <DialogTitle>{isNew ? t("promotion.textsAdd") : t("promotion.textsEdit")}</DialogTitle>
        <DialogContent sx={{ maxHeight: "70vh", overflowY: "auto" }}>
          <Stack spacing={2} sx={{ pt: 0.5 }}>
            <DenseFilledTextField
              label={t("promotion.textsTitleLabel")}
              value={editing?.title ?? ""}
              onChange={(e) => setEditing((prev) => (prev ? { ...prev, title: e.target.value } : prev))}
              fullWidth
            />
            <DenseFilledTextField
              label={t("promotion.textsContentLabel")}
              value={editing?.content ?? ""}
              onChange={(e) => setEditing((prev) => (prev ? { ...prev, content: e.target.value } : prev))}
              fullWidth
              multiline
              minRows={5}
              helperText={t("promotion.textsPlaceholderHint")}
            />
            <Stack direction={{ xs: "column", sm: "row" }} spacing={2} alignItems={{ xs: "stretch", sm: "center" }}>
              <DenseFilledTextField
                label={t("promotion.textsSortLabel")}
                type="number"
                value={editing?.sort ?? 0}
                onChange={(e) => setEditing((prev) => (prev ? { ...prev, sort: Number(e.target.value) } : prev))}
                sx={{ width: { xs: "100%", sm: 140 } }}
              />
              <FormControlLabel
                control={
                  <Switch
                    checked={editing?.enabled ?? true}
                    onChange={(e) => setEditing((prev) => (prev ? { ...prev, enabled: e.target.checked } : prev))}
                  />
                }
                label={t("promotion.textsEnabled")}
              />
            </Stack>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setEditing(undefined)}>{t("promotion.cancel")}</Button>
          <Button variant="contained" disabled={!editing?.title || !editing?.content} onClick={submitEdit}>
            {t("promotion.confirmAction")}
          </Button>
        </DialogActions>
      </Dialog>
      <Dialog open={!!deleting} onClose={() => setDeleting(undefined)} maxWidth="xs" fullWidth>
        <DialogTitle>{t("promotion.textsDeleteConfirmTitle")}</DialogTitle>
        <DialogContent>
          <Typography variant="body2">
            {t("promotion.textsDeleteConfirm", { title: deleting?.title || deleting?.id || "" })}
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setDeleting(undefined)}>{t("promotion.cancel")}</Button>
          <Button
            color="error"
            onClick={() => {
              if (deleting) remove(deleting.id);
              setDeleting(undefined);
            }}
          >
            {t("promotion.textsDelete")}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
};

export default PromotionSetting;
