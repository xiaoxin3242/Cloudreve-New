import {
  Alert,
  Box,
  Button,
  ButtonBase,
  Checkbox,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  InputLabel,
  Link,
  LinearProgress,
  MenuItem,
  Paper,
  Radio,
  RadioGroup,
  Select,
  Stack,
  Switch,
  Tab,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableContainer,
  TableRow,
  Tabs,
  TextField,
  Typography,
  useMediaQuery,
} from "@mui/material";
import { QRCodeSVG } from "qrcode.react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link as RouterLink } from "react-router-dom";
import {
  batchShortLinks,
  clearShortLinkVisits,
  exportShortLinkVisits,
  getShortLinkPolicy,
  listShortLinkDomains,
  listShortLinkVisits,
  listFileShortLinkVisits,
  saveAdminBlockRule,
  saveFileBlockRule,
  setShortLinkEnabled,
  ShortLink,
  ShortLinkBlockCondition,
  ShortLinkDomain,
  ShortLinkPolicy,
  ShortLinkVisit,
  updateShortLink,
  updateFileShortLink,
} from "../../../api/shortlink.ts";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { copyToClipboard, sizeToString } from "../../../util";
import { buildDomainPickerOptions } from "../../../util/shortlink.ts";
import { selectPath } from "../../../redux/thunks/dialog.ts";
import {
  buildSlugRegex,
  clampRemark,
  formatSymbols,
  isShortLinkExpired,
  isShortLinkLimited,
  toLocalInputValue,
} from "../../../util/shortlink.ts";
import TimeBadge from "../../Common/TimeBadge";
import ShortLinkStatsPanel from "../../ShortLink/ShortLinkStatsPanel";
import { ShortLinkUrlField } from "../../ShortLink/ShortLinkUrlField";
import { FileType } from "../../../api/explorer.ts";
import FileIcon from "../../FileManager/Explorer/FileIcon";
import DraggableDialog from "../../Dialogs/DraggableDialog";
import Edit from "../../Icons/Edit";

interface ShortLinkDetailDialogProps {
  link: ShortLink;
  open: boolean;
  onClose: () => void;
  onChanged: () => void;
  /** Window selected in the list, used as the default for the statistics tab. */
  visitRange?: string;
  /** Shows the admin actions (blacklist, export, clear) and uses admin APIs. */
  admin?: boolean;
  initialTab?: number;
}

const ShortLinkDetailDialog = ({
  link,
  open,
  onClose,
  onChanged,
  visitRange,
  admin,
  initialTab,
}: ShortLinkDetailDialogProps) => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const isAdmin = admin !== false;
  const isMobile = useMediaQuery("(max-width:600px)");
  const updateLink = isAdmin ? updateShortLink : updateFileShortLink;

  const [tab, setTab] = useState(initialTab ?? 0);
  const [slug, setSlug] = useState(link.slug);
  const [remark, setRemark] = useState(link.remark ?? "");
  const [policy, setPolicy] = useState<ShortLinkPolicy | null>(null);
  const [editing, setEditing] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  // Optimistic mirrors of the two toggles: flipping them must be instant, the
  // round trip only confirms the change on the server.
  const [forceDownloadValue, setForceDownloadValue] = useState(link.force_download);
  const [enabledValue, setEnabledValue] = useState(link.enabled && !link.invalidated);

  const [visits, setVisits] = useState<ShortLinkVisit[]>([]);
  const [visitTotal, setVisitTotal] = useState(0);
  const [visitPage, setVisitPage] = useState(1);
  const [visitPageSize] = useState(20);
  const [visitSince, setVisitSince] = useState("");
  const [visitUntil, setVisitUntil] = useState("");
  const [visitLoading, setVisitLoading] = useState(false);
  const [clearOpen, setClearOpen] = useState(false);
  // Tap-to-inspect dialog of one visit row plus its quick block actions.
  const [visitDetail, setVisitDetail] = useState<ShortLinkVisit | null>(null);
  // Visit trail search; the input is debounced into visitKeyword.
  const [visitSearchInput, setVisitSearchInput] = useState("");
  const [visitKeyword, setVisitKeyword] = useState("");
  // Editable share guard of the settings tab; "" = no expiry / unlimited.
  const [expiresAt, setExpiresAt] = useState("");
  const [maxVisits, setMaxVisits] = useState("");
  // Per-link hotlink guard; "" = off, domains one host per line.
  const [hotlinkMode, setHotlinkMode] = useState<"" | "white" | "black">("");
  const [hotlinkDomains, setHotlinkDomains] = useState("");
  const [hotlinkAllowEmpty, setHotlinkAllowEmpty] = useState(true);
  // Changing the dates quickly fires overlapping requests; only the newest one
  // may replace the rows, otherwise an older answer wins.
  const visitSeq = useRef(0);

  useEffect(() => {
    setSlug(link.slug);
    setRemark(link.remark ?? "");
    setExpiresAt(link.expires_at ? toLocalInputValue(link.expires_at) : "");
    setMaxVisits(link.max_visits && link.max_visits > 0 ? String(link.max_visits) : "");
    setHotlinkMode((link.hotlink_mode as "" | "white" | "black") ?? "");
    setHotlinkDomains((link.hotlink_domains ?? []).join("\n"));
    setHotlinkAllowEmpty(link.hotlink_allow_empty !== false);
    setForceDownloadValue(link.force_download);
    setEnabledValue(link.enabled && !link.invalidated);
    setError("");
    setNotice("");
  }, [
    link.id,
    link.slug,
    link.remark,
    link.force_download,
    link.enabled,
    link.invalidated,
    link.expires_at,
    link.max_visits,
    link.hotlink_mode,
    link.hotlink_domains,
    link.hotlink_allow_empty,
  ]);

  // Switching to another link also switches its visit history: keep the paging
  // and the filters of the previous link from leaking into the new one. The
  // rows are cleared as well, otherwise the previous link's visits stay on
  // screen until the fresh answer arrives.
  useEffect(() => {
    setVisitPage(1);
    setVisitSince("");
    setVisitUntil("");
    setVisitSearchInput("");
    setVisitKeyword("");
    setVisits([]);
    setVisitTotal(0);
    setTab(initialTab ?? 0);
    // Switching links must also drop the pending target-kind chooser, so the
    // next link never inherits a chooser meant for the previous one.
    setPickOpen(false);
  }, [link.id, initialTab]);

  // Debounce the search input: the response races are guarded by the seq.
  useEffect(() => {
    const timer = setTimeout(() => setVisitKeyword(visitSearchInput.trim()), 300);
    return () => clearTimeout(timer);
  }, [visitSearchInput]);

  useEffect(() => {
    if (!open) return;
    dispatch(getShortLinkPolicy())
      .then((res) => setPolicy(res ?? null))
      .catch(() => undefined);
  }, [dispatch, open]);

  // Admins pick from every managed domain; users only from the enabled ones,
  // which already arrive weight-ordered inside the policy payload.
  const [domains, setDomains] = useState<ShortLinkDomain[]>([]);
  useEffect(() => {
    if (!open) return;
    if (isAdmin) {
      dispatch(listShortLinkDomains())
        .then((res) => setDomains(res ?? []))
        .catch(() => undefined);
    } else if (policy) {
      // The picker shows the default domain as well, ordered by weight like
      // the create dialog (dedicated domains first for granted users).
      setDomains(
        buildDomainPickerOptions(policy).map((option) => ({
          id: option.id,
          url: option.url,
          note: option.note,
          enabled: true,
          weight: option.weight,
          min_length: option.min_length,
          max_length: option.max_length,
          random_length: option.random_length,
          created_at: "",
          updated_at: "",
        })),
      );
    }
  }, [dispatch, open, isAdmin, policy]);

  const allowedSymbols = policy?.symbols ?? "-_.";
  const slugHint = useMemo(() => {
    // The length rules follow the domain the link is bound to (a dedicated
    // domain may allow slugs far shorter than the module default).
    const bound = domains.find((d) => d.id === (link.domain_id ?? 0));
    const min = bound && bound.min_length > 0 ? bound.min_length : policy?.min_length ?? 4;
    const max = bound && bound.max_length > 0 ? bound.max_length : policy?.max_length ?? 32;
    const symbols = formatSymbols(allowedSymbols);
    return symbols ? t("shortlink.slugHintDynamic", { min, max, symbols }) : t("shortlink.slugHintPlain", { min, max });
  }, [allowedSymbols, policy, t, domains, link.domain_id]);
  const slugRegex = useMemo(
    () => {
      const bound = domains.find((d) => d.id === (link.domain_id ?? 0));
      const min = bound && bound.min_length > 0 ? bound.min_length : policy?.min_length ?? 4;
      const max = bound && bound.max_length > 0 ? bound.max_length : policy?.max_length ?? 32;
      return buildSlugRegex(allowedSymbols, min, max);
    },
    [allowedSymbols, policy, domains, link.domain_id],
  );

  const toIso = (value: string, endOfMinute: boolean) => {
    if (!value) return undefined;
    const parsed = new Date(value);
    if (Number.isNaN(parsed.getTime())) return undefined;
    return endOfMinute && value.length === 16
      ? new Date(parsed.getTime() + 59_999).toISOString()
      : parsed.toISOString();
  };

  const loadVisits = useCallback(() => {
    if (!link.id) return;

    const seq = ++visitSeq.current;
    setVisitLoading(true);
    dispatch(
      (isAdmin ? listShortLinkVisits : listFileShortLinkVisits)(link.id, {
        page: visitPage,
        page_size: visitPageSize,
        since: toIso(visitSince, false),
        until: toIso(visitUntil, true),
        keyword: visitKeyword || undefined,
      }),
    )
      .then((res) => {
        if (seq !== visitSeq.current) return;
        setVisits(res?.items ?? []);
        setVisitTotal(res?.total ?? 0);
      })
      .catch((e) => {
        if (seq !== visitSeq.current) return;
        setError(e instanceof Error ? e.message : t("shortlink.loadFailed"));
      })
      .finally(() => {
        if (seq === visitSeq.current) setVisitLoading(false);
      });
  }, [dispatch, link.id, visitPage, visitPageSize, visitSince, visitUntil, visitKeyword, t]);

  useEffect(() => {
    if (tab === 1) {
      loadVisits();
    }
  }, [tab, loadVisits]);

  const saveSlug = () => {
    setBusy(true);
    setError("");
    dispatch(updateLink(link.id, { slug: slug.trim() }))
      .then(() => {
        setNotice(t("shortlink.saved"));
        setEditing(false);
        onChanged();
      })
      .catch((e) => {
        const message = e instanceof Error ? e.message : "";
        setError(message.includes("already in use") ? t("shortlink.slugTaken") : message || t("shortlink.actionFailed"));
      })
      .finally(() => setBusy(false));
  };

  const saveRemark = () => {
    setBusy(true);
    setError("");
    dispatch(updateLink(link.id, { remark }))
      .then(() => {
        setNotice(t("shortlink.saved"));
        onChanged();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const saveDomain = (domainId: number) => {
    setBusy(true);
    setError("");
    dispatch(updateLink(link.id, { domain_id: domainId }))
      .then(() => {
        setNotice(t("shortlink.saved"));
        onChanged();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const saveLimits = () => {
    setBusy(true);
    setError("");
    // The server treats an empty stamp as "clear the expiry" and a non-positive
    // cap as "unlimited", so the two fields always travel together.
    dispatch(
      updateLink(link.id, {
        expires_at: expiresAt ? new Date(expiresAt).toISOString() : "",
        max_visits: maxVisits !== "" && Number(maxVisits) > 0 ? Math.floor(Number(maxVisits)) : 0,
      }),
    )
      .then(() => {
        setNotice(t("shortlink.saved"));
        onChanged();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const limitsDirty =
    expiresAt !== (link.expires_at ? toLocalInputValue(link.expires_at) : "") ||
    maxVisits !== (link.max_visits && link.max_visits > 0 ? String(link.max_visits) : "");

  // Quick block straight from a visit row: one exact condition per field,
  // scoped by the switch that governs the caller (admin global / own links).
  const canBlock = isAdmin ? policy?.block_admin === true : policy?.block_user === true;
  const quickBlock = (field: ShortLinkBlockCondition["field"], value: string) => {
    if (!value) return;
    dispatch(
      (isAdmin ? saveAdminBlockRule : saveFileBlockRule)({
        kind: "black",
        logic: "any",
        conditions: [{ field, match: "exact", value }],
      }),
    )
      .then(() => setNotice(t("shortlink.blockRuleSaved")))
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")));
  };

  // Per-link hotlink guard; visible behind the admin/user switches.
  const canHotlink = isAdmin ? policy?.hotlink_admin === true : policy?.hotlink_user === true;
  // IP quick-block only works when the trail shows full IPs: with masking on,
  // the user sees "1.2.3.*" and storing that as an exact rule would never
  // match a real visitor. Admins always see full IPs.
  const canBlockIP = canBlock && (isAdmin || policy?.mask_ip !== true);
  const hotlinkDirty =
    hotlinkMode !== ((link.hotlink_mode as string) ?? "") ||
    hotlinkDomains !== (link.hotlink_domains ?? []).join("\n") ||
    hotlinkAllowEmpty !== (link.hotlink_allow_empty !== false);
  const saveHotlink = () => {
    setBusy(true);
    setError("");
    dispatch(
      updateLink(link.id, {
        hotlink_mode: hotlinkMode,
        hotlink_domains: hotlinkDomains,
        hotlink_allow_empty: hotlinkAllowEmpty,
      }),
    )
      .then(() => {
        setNotice(t("shortlink.saved"));
        onChanged();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const toggleForceDownload = (value: boolean) => {
    setForceDownloadValue(value);
    setBusy(true);
    dispatch(updateLink(link.id, { force_download: value }))
      .then(() => onChanged())
      .catch((e) => {
        setForceDownloadValue(!value);
        setError(e instanceof Error ? e.message : t("shortlink.actionFailed"));
      })
      .finally(() => setBusy(false));
  };

  const toggleEnabled = (value: boolean) => {
    setEnabledValue(value);
    setBusy(true);
    const onError = (e: unknown) => {
      setEnabledValue(!value);
      setError(e instanceof Error ? e.message : t("shortlink.actionFailed"));
    };
    if (isAdmin) {
      dispatch(setShortLinkEnabled(link.id, value))
        .then(() => onChanged())
        .catch(onError)
        .finally(() => setBusy(false));
    } else {
      dispatch(updateLink(link.id, { enabled: value }))
        .then(() => onChanged())
        .catch(onError)
        .finally(() => setBusy(false));
    }
  };

  const replaceTarget = (path: string) => {
    if (!path) {
      return;
    }
    setBusy(true);
    dispatch(updateLink(link.id, { uri: path }))
      .then(() => {
        setNotice(t("shortlink.saved"));
        onChanged();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  // Replacing the target asks what kind of thing to bind first: folder links
  // and file links go through different pickers (folder = browse-and-confirm
  // directory picker, file = dedicated single-file picker). The bound target
  // kind decides which option is highlighted.
  const [pickOpen, setPickOpen] = useState(false);
  const isFolderTarget = (link.file_type ?? 0) === 1;

  // The card in the settings tab opens the target-kind chooser; the picked
  // file or folder is applied immediately, mirroring the overview card's
  // tap-to-edit behaviour.
  const pickTarget = () => {
    setPickOpen(true);
  };

  const pickTargetFile = () => {
    setPickOpen(false);
    dispatch(selectPath("shortlinkTarget", "", true))
      .then((path) => {
        if (path) {
          replaceTarget(path);
        }
      })
      .catch(() => undefined);
  };

  const pickTargetFolder = () => {
    setPickOpen(false);
    // The folder picker resolves the directory the user browsed into.
    dispatch(selectPath("shortlinkTargetFolder", "", false))
      .then((path) => {
        if (path) {
          replaceTarget(path);
        }
      })
      .catch(() => undefined);
  };

  // The bound-target card (overview + settings tabs): folder links render the
  // folder icon and a "bound folder" caption, file links keep the file icon
  // and the size suffix.
  const boundTargetCard = () => (
    <Paper variant="outlined">
      <ButtonBase
        sx={{ width: "100%", textAlign: "left", p: 1.5, borderRadius: 1 }}
        disabled={busy}
        onClick={pickTarget}
      >
        <Stack direction="row" alignItems="center" spacing={1.5} sx={{ width: "100%" }}>
          <FileIcon
            file={{ type: isFolderTarget ? FileType.folder : FileType.file, name: link.file_name_live || link.file_name || "" }}
            iconProps={{ fontSize: "medium" }}
            sx={{ flexShrink: 0 }}
          />
          <Box sx={{ minWidth: 0, flex: 1 }}>
            <Typography variant="body2" noWrap>
              {link.file_name_live || link.file_name || "-"}
            </Typography>
            <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
              {isFolderTarget ? t("shortlink.boundFolder") : t("shortlink.boundFile")}
              {!isFolderTarget && link.file_size ? ` · ${sizeToString(link.file_size)}` : ""}
            </Typography>
          </Box>
          <Edit fontSize="small" sx={{ color: "text.secondary", flexShrink: 0 }} />
        </Stack>
      </ButtonBase>
    </Paper>
  );

  const blacklist = () => {
    setBusy(true);
    dispatch(batchShortLinks([link.id], "blacklist"))
      .then(() => {
        setNotice(t("shortlink.blacklisted"));
        onChanged();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const exportVisits = () => {
    // Same 10000 row cap as the server export: stop before downloading a file
    // that would only contain the first page of visits.
    if (visitTotal > 10000) {
      setError(t("shortlink.exportTooMany", { total: visitTotal, max: 10000 }));
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    dispatch(
      exportShortLinkVisits(link.id, {
        since: toIso(visitSince, false),
        until: toIso(visitUntil, true),
        // The export honours the same filters as the list above.
        keyword: visitKeyword || undefined,
      }),
    )
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const clearVisits = () => {
    setClearOpen(false);
    setBusy(true);
    dispatch(clearShortLinkVisits(link.id))
      .then((res) => {
        setNotice(t("shortlink.clearedVisits", { count: res?.affected ?? 0 }));
        loadVisits();
        // The list window counters and the summary cards are built from the same
        // rows, so the parent must reload them too.
        onChanged();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  return (
    <DraggableDialog
      title={t("shortlink.detailTitle", { slug: link.slug })}
      dialogProps={{ open, onClose, maxWidth: "md", fullWidth: true }}
    >
      <DialogContent>
        {error && (
          <Alert severity="error" sx={{ mb: 2 }} onClose={() => setError("")}>
            {error}
          </Alert>
        )}
        {notice && (
          <Alert severity="success" sx={{ mb: 2 }} onClose={() => setNotice("")}>
            {notice}
          </Alert>
        )}

        <Tabs
          value={tab}
          onChange={(_e, value) => setTab(value)}
          variant="fullWidth"
          sx={{ mb: 2, "& .MuiTab-root": { minWidth: 0, px: { xs: 1, sm: 2 } } }}
        >
          <Tab label={t("shortlink.tabOverview")} />
          <Tab label={t("shortlink.tabVisits")} />
          <Tab label={t("shortlink.tabSettings")} />
          <Tab label={t("shortlink.tabStats")} />
        </Tabs>

        {tab === 0 && (
          <Stack direction={{ xs: "column", sm: "row" }} spacing={3}>
            <Box sx={{ flex: 1, minWidth: 0 }}>
              <Typography variant="caption" color="text.secondary">
                {t("shortlink.colLink")}
              </Typography>
              <Stack direction="row" alignItems="center" spacing={1} flexWrap="wrap" useFlexGap>
                <Typography variant="body1" sx={{ fontFamily: "monospace", wordBreak: "break-all" }}>
                  {link.url}
                </Typography>
                <Button size="small" sx={{ flexShrink: 0 }} onClick={() => copyToClipboard(link.url)}>
                  {t("shortlink.copy")}
                </Button>
                {/* The overview used to look identical for a working and a dead
                    link; the state is now visible without opening the settings tab. */}
                <Chip
                  size="small"
                  sx={{ flexShrink: 0 }}
                  color={
                    link.invalidated || isShortLinkExpired(link) || isShortLinkLimited(link)
                      ? link.invalidated
                        ? "error"
                        : "warning"
                      : enabledValue
                        ? "success"
                        : "default"
                  }
                  label={
                    link.invalidated
                      ? t("shortlink.statusInvalid")
                      : isShortLinkExpired(link)
                        ? t("shortlink.statusExpired")
                        : isShortLinkLimited(link)
                          ? t("shortlink.statusLimitReached")
                          : enabledValue
                            ? t("shortlink.statusEnabled")
                            : t("shortlink.statusDisabled")
                  }
                />
              </Stack>

              <Typography variant="caption" color="text.secondary" sx={{ mt: 2, display: "block" }}>
                {t("shortlink.targetLink")}
              </Typography>
              <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
                {link.direct_link_url || "-"}
              </Typography>

              <Stack spacing={0.75} sx={{ mt: 2 }}>
                {boundTargetCard()}
                {isAdmin && (
                  <Typography variant="body2">
                    <strong>{t("shortlink.colOwner")}:</strong>{" "}
                    {link.owner_nick || link.owner_email ? (
                      // Same affordance as the error log detail: tapping the
                      // owner opens the user list pre-filtered on that account.
                      <Link
                        component={RouterLink}
                        to={
                          link.owner_nick
                            ? `/admin/user?nick=${encodeURIComponent(link.owner_nick)}`
                            : `/admin/user?email=${encodeURIComponent(link.owner_email ?? "")}`
                        }
                        underline="hover"
                      >
                        {link.owner_nick || link.owner_email}
                      </Link>
                    ) : (
                      `#${link.owner_id}`
                    )}
                  </Typography>
                )}
                <Typography variant="body2">
                  <strong>{t("shortlink.colHits")}:</strong> {t("shortlink.visitsUnit", { count: link.hits })}
                </Typography>
                <Typography variant="body2">
                  <strong>{t("shortlink.colCreated")}:</strong>{" "}
                  <TimeBadge datetime={link.created_at} variant="inherit" timeAgoThreshold={0} />
                </Typography>
                <Typography variant="body2">
                  <strong>{t("shortlink.colLastAccess")}:</strong>{" "}
                  {link.last_access_at ? (
                    <TimeBadge datetime={link.last_access_at} variant="inherit" timeAgoThreshold={0} />
                  ) : (
                    "-"
                  )}
                </Typography>
                {link.last_ip && (
                  <Typography variant="body2">
                    <strong>{t("shortlink.lastIp")}:</strong> {link.last_ip}
                  </Typography>
                )}
                <Typography variant="body2">
                  <strong>{t("shortlink.remark")}:</strong> {link.remark || "-"}
                </Typography>
                {link.last_referer && (
                  <Typography variant="body2">
                    <strong>{t("shortlink.lastReferer")}:</strong> {link.last_referer}
                  </Typography>
                )}
                {link.expires_at && (
                  <Typography variant="body2">
                    <strong>{t("shortlink.expiry")}:</strong>{" "}
                    <TimeBadge datetime={link.expires_at} variant="inherit" timeAgoThreshold={0} />
                  </Typography>
                )}
                {!!link.max_visits && link.max_visits > 0 && (
                  <Typography variant="body2">
                    <strong>{t("shortlink.maxVisits")}:</strong> {t("shortlink.visitsUnit", { count: link.max_visits })}
                  </Typography>
                )}
                {!!link.hotlink_mode && (
                  <Typography variant="body2">
                    <strong>{t("shortlink.hotlinkTitle")}:</strong>{" "}
                    {link.hotlink_mode === "white"
                      ? t("shortlink.hotlinkModeWhite")
                      : t("shortlink.hotlinkModeBlack")}
                  </Typography>
                )}
              </Stack>
            </Box>
            <Stack spacing={1} alignItems="center" justifyContent="center">
              <Box
                sx={{
                  p: 1.5,
                  bgcolor: "background.paper",
                  borderRadius: 1,
                  border: "1px solid",
                  borderColor: "divider",
                }}
              >
                <QRCodeSVG value={link.url} size={isMobile ? 120 : 160} />
              </Box>
              <Typography variant="caption" color="text.secondary">
                {t("shortlink.scanHint")}
              </Typography>
            </Stack>
          </Stack>
        )}

        {tab === 1 && (
          <Box>
            <Stack direction={{ xs: "column", sm: "row" }} spacing={1} alignItems={{ sm: "center" }} sx={{ mb: 1.5 }}>
              <TextField
                size="small"
                type="datetime-local"
                label={t("shortlink.since")}
                value={visitSince}
                onChange={(e) => {
                  setVisitSince(e.target.value);
                  setVisitPage(1);
                }}
                slotProps={{ inputLabel: { shrink: true } }}
              />
              <TextField
                size="small"
                type="datetime-local"
                label={t("shortlink.until")}
                value={visitUntil}
                onChange={(e) => {
                  setVisitUntil(e.target.value);
                  setVisitPage(1);
                }}
                slotProps={{ inputLabel: { shrink: true } }}
              />
              {(visitSince || visitUntil) && (
                <Button
                  size="small"
                  onClick={() => {
                    setVisitSince("");
                    setVisitUntil("");
                    setVisitPage(1);
                  }}
                >
                  {t("shortlink.clearFilters")}
                </Button>
              )}
              {policy?.visit_search && (
                <TextField
                  size="small"
                  label={t("shortlink.visitSearch")}
                  value={visitSearchInput}
                  onChange={(e) => setVisitSearchInput(e.target.value)}
                  sx={{ minWidth: { xs: "100%", sm: 200 } }}
                />
              )}
              {isAdmin && (
                <>
                  <Button size="small" variant="outlined" onClick={exportVisits}>
                    {t("shortlink.exportJson")}
                  </Button>
                  <Button size="small" color="error" onClick={() => setClearOpen(true)}>
                    {t("shortlink.clearVisits")}
                  </Button>
                </>
              )}
            </Stack>

            {visitLoading && <LinearProgress sx={{ mb: 1 }} />}
            <TableContainer sx={{ maxHeight: 360 }}>
              <Table size="small" stickyHeader sx={{ minWidth: 560 }}>
                <TableHead>
                  <TableRow>
                    <TableCell>{t("shortlink.visitTime")}</TableCell>
                    <TableCell>{t("shortlink.visitIp")}</TableCell>
                    <TableCell>{t("shortlink.visitReferer")}</TableCell>
                    <TableCell>{t("shortlink.visitUserAgent")}</TableCell>
                  </TableRow>
                </TableHead>
              <TableBody>
                {visits.map((visit) => (
                  <TableRow
                    key={visit.id}
                    hover
                    onClick={() => setVisitDetail(visit)}
                    sx={{ cursor: "pointer" }}
                  >
                    <TableCell sx={{ whiteSpace: "nowrap" }}>
                      <TimeBadge datetime={visit.created_at} variant="inherit" timeAgoThreshold={0} />
                    </TableCell>
                    <TableCell sx={{ fontFamily: "monospace", maxWidth: 160 }}>
                      <Typography variant="caption" noWrap sx={{ display: "block" }}>
                        {visit.ip || "-"}
                      </Typography>
                    </TableCell>
                    <TableCell sx={{ maxWidth: 180 }}>
                      <Typography variant="caption" noWrap sx={{ display: "block" }}>
                        {visit.referer || "-"}
                      </Typography>
                    </TableCell>
                    <TableCell sx={{ maxWidth: 260 }}>
                      <Typography variant="caption" noWrap sx={{ display: "block" }}>
                        {visit.user_agent || "-"}
                      </Typography>
                    </TableCell>
                  </TableRow>
                ))}
                {visits.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={4} align="center" sx={{ py: 3 }}>
                      <Typography variant="body2" color="text.secondary">
                        {visitLoading ? t("shortlink.loading") : t("shortlink.noVisits")}
                      </Typography>
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
              </Table>
            </TableContainer>

            <Stack
              direction={{ xs: "column", sm: "row" }}
              justifyContent="space-between"
              alignItems={{ xs: "stretch", sm: "center" }}
              spacing={1}
              sx={{ mt: 1 }}
            >
              <Typography variant="caption" color="text.secondary">
                {t("shortlink.visitTotal", { count: visitTotal })}
              </Typography>
              <Stack direction="row" spacing={1} alignItems="center">
                <Typography variant="caption" color="text.secondary">
                  {visitPage} / {Math.max(1, Math.ceil(visitTotal / visitPageSize))}
                </Typography>
                <Button
                  size="small"
                  disabled={visitPage <= 1 || visitLoading}
                  onClick={() => setVisitPage(visitPage - 1)}
                >
                  {t("shortlink.prevPage")}
                </Button>
                <Button
                  size="small"
                  disabled={visitPage * visitPageSize >= visitTotal || visitLoading}
                  onClick={() => setVisitPage(visitPage + 1)}
                >
                  {t("shortlink.nextPage")}
                </Button>
              </Stack>
            </Stack>
          </Box>
        )}

        {tab === 2 && (
          <Stack spacing={2}>
            <Box>
              <Typography variant="subtitle2" sx={{ mb: 0.5 }}>
                {t("shortlink.replaceTarget")}
              </Typography>
              <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 1 }}>
                {t("shortlink.replaceTargetHint")}
              </Typography>
              {/* Same card shape as the bound target in the overview tab: tap
              to open the target-kind chooser, the new file or folder lands
              after it resolves. Placed first: replacing the bound target is
              the most common edit. */}
              {boundTargetCard()}
            </Box>

            <Stack direction={{ xs: "column", sm: "row" }} spacing={1.5} alignItems={{ sm: "flex-start" }}>
              <Box sx={{ flex: 1, minWidth: 0 }}>
                <ShortLinkUrlField
                  url={link.url}
                  slug={slug}
                  originalSlug={link.slug}
                  onChange={(value) => {
                    setSlug(value);
                    setEditing(true);
                  }}
                  label={t("shortlink.editUrl")}
                  disabled={!isAdmin && policy?.allow_custom === false}
                  error={editing && !slugRegex.test(slug.trim())}
                  helperText={editing && !slugRegex.test(slug.trim()) ? t("shortlink.slugInvalid") : slugHint}
                />
              </Box>
              <Button
                size="small"
                variant="contained"
                sx={{ height: 40 }}
                disabled={!editing || busy || (!isAdmin && policy?.allow_custom === false) || (slug.trim() !== link.slug && !slugRegex.test(slug.trim()))}
                onClick={saveSlug}
              >
                {t("shortlink.save")}
              </Button>
            </Stack>

            {/* The binding decides which domain serves the link; placed right
            under the URL editor since the two belong together. */}
            <Box>
              <Typography variant="subtitle2" sx={{ mb: 0.5 }}>
                {t("shortlink.pickDomain")}
              </Typography>
              <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 1 }}>
                {t("shortlink.pickDomainHint")}
              </Typography>
              <FormControl size="small" fullWidth>
                <InputLabel>{t("shortlink.pickDomain")}</InputLabel>
                <Select
                  label={t("shortlink.pickDomain")}
                  value={link.domain_id ?? 0}
                  disabled={busy}
                  onChange={(e) => saveDomain(Number(e.target.value))}
                >
                  <MenuItem value={0}>
                    {t("shortlink.defaultDomain")}
                    {policy?.base_domain ? `（${policy.base_domain}）` : ""}
                  </MenuItem>
                  {domains.map((d) => (
                    <MenuItem key={d.id} value={d.id}>
                      {d.note ? `${d.note}（${d.url}）` : d.url}
                      {isAdmin && !d.enabled ? t("shortlink.domainDisabledSuffix") : ""}
                    </MenuItem>
                  ))}
                  {/* A link may stay bound to a domain its owner can no longer
                  pick (a bespoke domain taken away): show the binding instead
                  of a raw number, and let them switch away if they want. */}
                  {link.domain_id > 0 && !domains.some((d) => d.id === link.domain_id) && (
                    <MenuItem value={link.domain_id}>
                      {t("shortlink.currentDomainBinding", { id: link.domain_id })}
                    </MenuItem>
                  )}
                </Select>
              </FormControl>
              {/* Admin-authored pitch for bespoke domains; user side only, and
              the content is restricted to admins like the site notice. */}
              {!isAdmin && policy?.domain_hint && (
                <Typography
                  variant="caption"
                  color="text.secondary"
                  component="div"
                  sx={{ mt: 0.5, "& a": { color: "primary.main" } }}
                  dangerouslySetInnerHTML={{ __html: policy.domain_hint }}
                />
              )}
            </Box>

            <Stack direction={{ xs: "column", sm: "row" }} spacing={1.5} alignItems={{ sm: "flex-start" }}>
              <TextField
                size="small"
                label={t("shortlink.remark")}
                value={remark}
                onChange={(e) => setRemark(clampRemark(e.target.value, policy?.remark_max ?? 15))}
                helperText={t("shortlink.remarkHint", { max: policy?.remark_max ?? 15 })}
                sx={{ flex: 1 }}
              />
              <Button
                size="small"
                variant="contained"
                sx={{ height: 40 }}
                disabled={busy || remark.trim() === (link.remark ?? "")}
                onClick={saveRemark}
              >
                {t("shortlink.save")}
              </Button>
            </Stack>

            <Stack direction="row" spacing={2} flexWrap="wrap" useFlexGap alignItems="center">
              <FormControlLabel
                sx={{ mr: 0 }}
                control={
                  <Checkbox
                    checked={forceDownloadValue}
                    onChange={(e) => toggleForceDownload(e.target.checked)}
                    disabled={busy}
                  />
                }
                label={t("shortlink.forceDownload")}
              />
              <FormControlLabel
                sx={{ mr: 0 }}
                control={
                  <Switch
                    checked={enabledValue}
                    onChange={(e) => toggleEnabled(e.target.checked)}
                    disabled={busy || link.invalidated}
                  />
                }
                label={t("shortlink.enabledLabel")}
              />
              {isAdmin && (
                <Button size="small" color="warning" variant="outlined" disabled={busy} onClick={blacklist}>
                  {t("shortlink.blacklist")}
                </Button>
              )}
            </Stack>

            {/* Optional share guard: empty expiry = permanent, empty cap = unlimited. */}
            <Stack direction={{ xs: "column", sm: "row" }} spacing={1.5} alignItems={{ sm: "flex-start" }}>
              <TextField
                size="small"
                type="datetime-local"
                label={t("shortlink.expiry")}
                value={expiresAt}
                onChange={(e) => setExpiresAt(e.target.value)}
                slotProps={{ inputLabel: { shrink: true } }}
                helperText={t("shortlink.expiryHint")}
                sx={{ flex: 1 }}
              />
              <TextField
                size="small"
                type="number"
                label={t("shortlink.maxVisits")}
                value={maxVisits}
                onChange={(e) => setMaxVisits(e.target.value)}
                slotProps={{ htmlInput: { min: 0 } }}
                helperText={t("shortlink.maxVisitsHint")}
                sx={{ flex: 1 }}
              />
              <Button
                size="small"
                variant="contained"
                sx={{ height: 40 }}
                disabled={busy || !limitsDirty}
                onClick={saveLimits}
              >
                {t("shortlink.save")}
              </Button>
            </Stack>

            {/* Per-link hotlink guard, same shape as the reference panel. */}
            {canHotlink && (
              <Box>
                <Typography variant="subtitle2" sx={{ mb: 0.5 }}>
                  {t("shortlink.hotlinkTitle")}
                </Typography>
                <RadioGroup
                  row
                  value={hotlinkMode}
                  onChange={(e) => setHotlinkMode(e.target.value as "" | "white" | "black")}
                >
                  <FormControlLabel value="" control={<Radio size="small" />} label={t("shortlink.hotlinkModeOff")} />
                  <FormControlLabel
                    value="white"
                    control={<Radio size="small" />}
                    label={
                      <Stack direction="row" spacing={0.5} alignItems="center">
                        <span>{t("shortlink.hotlinkModeWhite")}</span>
                        <Typography variant="caption" color="warning.main">
                          {t("shortlink.hotlinkWhiteWarn")}
                        </Typography>
                      </Stack>
                    }
                  />
                  <FormControlLabel
                    value="black"
                    control={<Radio size="small" />}
                    label={t("shortlink.hotlinkModeBlack")}
                  />
                </RadioGroup>
                {hotlinkMode !== "" && (
                  <>
                    <TextField
                      size="small"
                      multiline
                      minRows={3}
                      maxRows={8}
                      label={t("shortlink.hotlinkDomains")}
                      value={hotlinkDomains}
                      onChange={(e) => setHotlinkDomains(e.target.value)}
                      helperText={t("shortlink.hotlinkDomainsHint")}
                      fullWidth
                      slotProps={{ input: { sx: { maxHeight: 160, overflowY: "auto" } } }}
                    />
                    <FormControlLabel
                      sx={{ mt: 1 }}
                      control={
                        <Switch
                          checked={hotlinkAllowEmpty}
                          onChange={(e) => setHotlinkAllowEmpty(e.target.checked)}
                          disabled={busy}
                        />
                      }
                      label={t("shortlink.hotlinkAllowEmpty")}
                    />
                  </>
                )}
                <Button
                  size="small"
                  variant="contained"
                  disabled={busy || !hotlinkDirty}
                  onClick={saveHotlink}
                  sx={{ mt: 1, display: "block" }}
                >
                  {t("shortlink.save")}
                </Button>
              </Box>
            )}

            {link.invalidated && <Alert severity="warning">{t("shortlink.invalidHint")}</Alert>}

          </Stack>
        )}

        {tab === 3 && (
          <Box>
            <ShortLinkStatsPanel
              linkId={link.id}
              admin={isAdmin}
              ns={isAdmin ? "dashboard" : "application"}
              initialRange={visitRange || "7d"}
            />
          </Box>
        )}
      </DialogContent>

      {/* Target-kind chooser: folder links and file links use different
      pickers, so the kind has to be decided before browsing starts. The
      currently bound kind is highlighted. */}
      <Dialog open={pickOpen} onClose={() => setPickOpen(false)} maxWidth="xs" fullWidth>
        <DialogTitle>{t("shortlink.pickTargetType")}</DialogTitle>
        <DialogContent>
          <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 1.5 }}>
            {t("shortlink.pickTargetTypeHint")}
          </Typography>
          <Stack spacing={1}>
            <ButtonBase
              sx={{
                p: 1.5,
                borderRadius: 1,
                textAlign: "left",
                border: "1px solid",
                borderColor: isFolderTarget ? "primary.main" : "divider",
              }}
              onClick={pickTargetFolder}
            >
              <Stack direction="row" alignItems="center" spacing={1.5} sx={{ width: "100%" }}>
                <FileIcon
                  file={{ type: FileType.folder, name: "" }}
                  iconProps={{ fontSize: "medium" }}
                  sx={{ flexShrink: 0 }}
                />
                <Box sx={{ minWidth: 0, flex: 1 }}>
                  <Typography variant="body2">{t("shortlink.pickTargetFolder")}</Typography>
                  <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
                    {t("shortlink.pickTargetFolderHint")}
                  </Typography>
                </Box>
                {isFolderTarget && <Chip size="small" label={t("shortlink.currentTarget")} sx={{ flexShrink: 0 }} />}
              </Stack>
            </ButtonBase>
            <ButtonBase
              sx={{
                p: 1.5,
                borderRadius: 1,
                textAlign: "left",
                border: "1px solid",
                borderColor: !isFolderTarget ? "primary.main" : "divider",
              }}
              onClick={pickTargetFile}
            >
              <Stack direction="row" alignItems="center" spacing={1.5} sx={{ width: "100%" }}>
                <FileIcon
                  file={{ type: FileType.file, name: "" }}
                  iconProps={{ fontSize: "medium" }}
                  sx={{ flexShrink: 0 }}
                />
                <Box sx={{ minWidth: 0, flex: 1 }}>
                  <Typography variant="body2">{t("shortlink.pickTargetFile")}</Typography>
                  <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
                    {t("shortlink.pickTargetFileHint")}
                  </Typography>
                </Box>
                {!isFolderTarget && <Chip size="small" label={t("shortlink.currentTarget")} sx={{ flexShrink: 0 }} />}
              </Stack>
            </ButtonBase>
          </Stack>
        </DialogContent>
      </Dialog>

      {isAdmin && (
        <Dialog open={clearOpen} onClose={() => setClearOpen(false)} maxWidth="xs" fullWidth>
          <DialogTitle>{t("shortlink.clearVisitsTitle")}</DialogTitle>
          <DialogContent>
            <Typography variant="body2">{t("shortlink.clearVisitsConfirm")}</Typography>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setClearOpen(false)}>{t("shortlink.cancel")}</Button>
            <Button color="error" variant="contained" onClick={clearVisits}>
              {t("shortlink.clearVisits")}
            </Button>
          </DialogActions>
        </Dialog>
      )}

      {/* Full detail of one visit row with its quick block actions. */}
      <Dialog open={Boolean(visitDetail)} onClose={() => setVisitDetail(null)} maxWidth="sm" fullWidth>
        <DialogTitle>{t("shortlink.visitDetailTitle")}</DialogTitle>
        <DialogContent>
          <Stack spacing={1} sx={{ pt: 1 }}>
            <Typography variant="body2">
              <strong>{t("shortlink.visitTime")}:</strong>{" "}
              <TimeBadge datetime={visitDetail?.created_at ?? ""} variant="inherit" timeAgoThreshold={0} />
            </Typography>
            <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
              <strong>{t("shortlink.visitIp")}:</strong> {visitDetail?.ip || "-"}
            </Typography>
            <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
              <strong>{t("shortlink.visitUserAgent")}:</strong> {visitDetail?.user_agent || "-"}
            </Typography>
            <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
              <strong>{t("shortlink.visitReferer")}:</strong> {visitDetail?.referer || "-"}
            </Typography>
            {canBlock && (
              <Stack direction="row" flexWrap="wrap" useFlexGap spacing={1} sx={{ pt: 1 }}>
                {canBlockIP && (
                  <Button
                    size="small"
                    variant="outlined"
                    color="warning"
                    disabled={busy || !visitDetail?.ip}
                    onClick={() => quickBlock("ip", visitDetail?.ip ?? "")}
                  >
                    {t("shortlink.blockThisIp")}
                  </Button>
                )}
                <Button
                  size="small"
                  variant="outlined"
                  color="warning"
                  disabled={busy || !visitDetail?.user_agent}
                  onClick={() => quickBlock("ua", visitDetail?.user_agent ?? "")}
                >
                  {t("shortlink.blockThisUa")}
                </Button>
                <Button
                  size="small"
                  variant="outlined"
                  color="warning"
                  disabled={busy || !visitDetail?.referer}
                  onClick={() => quickBlock("referer", visitDetail?.referer ?? "")}
                >
                  {t("shortlink.blockThisReferer")}
                </Button>
              </Stack>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setVisitDetail(null)}>{t("shortlink.cancel")}</Button>
        </DialogActions>
      </Dialog>
    </DraggableDialog>
  );
};

export default ShortLinkDetailDialog;
