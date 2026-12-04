import {
  Alert,
  Box,
  Button,
  Checkbox,
  Chip,
  Container,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  IconButton,
  InputLabel,
  LinearProgress,
  MenuItem,
  Paper,
  Select,
  Stack,
  Switch,
  Tab,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Tabs,
  Tooltip,
  Typography,
  useMediaQuery,
  useTheme,
} from "@mui/material";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  batchShortLinks,
  exportShortLinks,
  getShortLinkPolicy,
  getShortLinkStats,
  listShortLinkDomains,
  listShortLinks,
  purgeShortLinkVisits,
  setShortLinkEnabled,
  ShortLink,
  ShortLinkBatchAction,
  ShortLinkDomain,
  ShortLinkStats,
} from "../../../api/shortlink.ts";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { copyToClipboard } from "../../../util";
import { isShortLinkExpired, isShortLinkLimited } from "../../../util/shortlink.ts";
import ShortLinkBlockManager from "../../ShortLink/ShortLinkBlockManager";
import TablePagination from "../Common/TablePagination";
import { StyledTableContainerPaper } from "../../Common/StyledComponents";
import PageContainer from "../../Pages/PageContainer";
import TimeBadge from "../../Common/TimeBadge";
import Broom from "../../Icons/Broom";
import CopyOutlined from "../../Icons/CopyOutlined";
import FileIcon from "../../FileManager/Explorer/FileIcon";
import { FileType } from "../../../api/explorer.ts";
import ArrowClockwise from "../../Icons/ArrowClockwise";
import Delete from "../../Icons/Delete";
import Open from "../../Icons/Open";
import ShortLinkDetailDialog from "./ShortLinkDetailDialog";
import ShortLinkSettingsDialog from "./ShortLinkSettingsDialog";

interface AppliedFilters {
  keyword: string;
  status: string;
  since: string;
  until: string;
  visitRange: string;
}

const emptyFilters: AppliedFilters = { keyword: "", status: "", since: "", until: "", visitRange: "" };

const ShortLinkList = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const theme = useTheme();
  const isNarrow = useMediaQuery(theme.breakpoints.down("md"));

  const [items, setItems] = useState<ShortLink[]>([]);
  const [stats, setStats] = useState<ShortLinkStats | null>(null);
  const [collectVisits, setCollectVisits] = useState(true);
  const loadSeq = useRef(0);
  const statsSeq = useRef(0);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [loading, setLoading] = useState(false);
  const [selected, setSelected] = useState<number[]>([]);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const [filters, setFilters] = useState<AppliedFilters>(emptyFilters);
  const [applied, setApplied] = useState<AppliedFilters>(emptyFilters);
  const [orderBy, setOrderBy] = useState("hits");
  const [orderDirection, setOrderDirection] = useState<"asc" | "desc">("desc");

  const [detail, setDetail] = useState<ShortLink | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [deleteTargets, setDeleteTargets] = useState<number[]>([]);
  const [invalidConfirm, setInvalidConfirm] = useState(false);
  const [bulkAllConfirm, setBulkAllConfirm] = useState<"enable_all" | "disable_all" | null>(null);
  // Batch domain replacement: the picker loads the managed domains on demand.
  const [domainPickerOpen, setDomainPickerOpen] = useState(false);
  const [domainPickerValue, setDomainPickerValue] = useState(0);
  const [domains, setDomains] = useState<ShortLinkDomain[]>([]);
  // The "default domain" option spells out the origin it resolves to.
  const [baseDomain, setBaseDomain] = useState("");
  // The page hosts two tabs: the link list and the block management.
  const [pageTab, setPageTab] = useState(0);
  // One policy fetch backs both the default-domain label and the block tab.
  const [blockEnabled, setBlockEnabled] = useState(false);
  // Incremented while the block tab is active: the header refresh button then
  // re-fetches the rules and the log instead of the (hidden) link list.
  const [blockReloadKey, setBlockReloadKey] = useState(0);
  useEffect(() => {
    dispatch(getShortLinkPolicy())
      .then((res) => {
        setBlockEnabled(res?.block_admin === true);
        setBaseDomain(res?.base_domain ?? "");
      })
      .catch(() => undefined);
  }, [dispatch]);

  const buildParams = useCallback(() => {
    const toIso = (value: string, endOfMinute: boolean) => {
      if (!value) return undefined;
      const parsed = new Date(value);
      if (Number.isNaN(parsed.getTime())) return undefined;
      if (endOfMinute && value.length === 16) {
        return new Date(parsed.getTime() + 59_999).toISOString();
      }
      return parsed.toISOString();
    };

    return {
      keyword: applied.keyword.trim() || undefined,
      status: applied.status || undefined,
      since: toIso(applied.since, false),
      until: toIso(applied.until, true),
      order_by: orderBy,
      order_direction: orderDirection,
      visit_range: applied.visitRange || undefined,
    };
  }, [applied, orderBy, orderDirection]);

  const load = useCallback(() => {
    // Rapid changes to the filters or the window can leave an older request in
    // flight; only the newest answer may replace the table.
    const seq = ++loadSeq.current;
    setLoading(true);
    setError("");
    dispatch(listShortLinks({ ...buildParams(), page, page_size: pageSize }))
      .then((resp) => {
        if (seq !== loadSeq.current) return;
        const list = resp?.items ?? [];
        const count = resp?.total ?? 0;
        setItems(list);
        setTotal(count);
        setCollectVisits(resp?.collect_visits ?? true);
        // Keep the open dialog in sync: it was opened from a row that may have
        // just been renamed, re-targeted or toggled.
        setDetail((prev) => (prev ? (list.find((item) => item.id === prev.id) ?? prev) : prev));
        setSelected((prev) => prev.filter((id) => list.some((item) => item.id === id)));
        if (list.length === 0 && count > 0 && page > 1) {
          setPage(1);
        }
      })
      .catch((e) => {
        if (seq !== loadSeq.current) return;
        setError(e instanceof Error ? e.message : t("shortlink.loadFailed"));
      })
      .finally(() => {
        if (seq === loadSeq.current) setLoading(false);
      });
  }, [dispatch, page, pageSize, buildParams, t]);

  const loadStats = useCallback(() => {
    // Refreshes can overlap (manual refresh plus the one after a batch action);
    // only the newest summary may replace the cards.
    const seq = ++statsSeq.current;
    dispatch(getShortLinkStats())
      .then((res) => {
        if (seq === statsSeq.current) setStats(res ?? null);
      })
      .catch(() => undefined);
  }, [dispatch]);

  useEffect(load, [load]);
  useEffect(loadStats, [loadStats]);

  const refresh = () => {
    load();
    loadStats();
  };

  const applyFilters = () => {
    setPage(1);
    setApplied({ ...filters });
  };

  const resetFilters = () => {
    setPage(1);
    setFilters({ ...emptyFilters });
    setApplied({ ...emptyFilters });
  };

  const toggleSort = (field: string) => {
    if (orderBy === field) {
      setOrderDirection((prev) => (prev === "desc" ? "asc" : "desc"));
    } else {
      setOrderBy(field);
      setOrderDirection("desc");
    }
    setPage(1);
  };

  const runBatch = (
    ids: number[],
    action: ShortLinkBatchAction,
    doneMessage: string,
    options?: { domain_id?: number },
  ) => {
    // Reentry guard: the confirm buttons inside the delete / purge / bulk
    // dialogs are not disabled while a request runs, so a double click would
    // fire the same batch twice.
    if (busy) return;
    setBusy(true);
    setNotice("");
    setError("");
    dispatch(batchShortLinks(ids, action, options))
      .then((res) => {
        setNotice(t("shortlink.batchDoneWith", { message: doneMessage, count: res?.affected ?? 0 }));
        setSelected([]);
        refresh();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const requestDelete = (ids: number[]) => {
    if (ids.length > 0) {
      setDeleteTargets(ids);
    }
  };

  const confirmDelete = () => {
    const ids = deleteTargets;
    setDeleteTargets([]);
    runBatch(ids, "delete", t("shortlink.deleted"));
  };

  const toggleEnabled = (link: ShortLink) => {
    setBusy(true);
    dispatch(setShortLinkEnabled(link.id, !link.enabled))
      .then(() => {
        setItems((prev) => prev.map((item) => (item.id === link.id ? { ...item, enabled: !link.enabled } : item)));
        // A row can drop out of a status-filtered list, so refresh both halves.
        refresh();
      })
      .catch((e) => {
        setError(e instanceof Error ? e.message : t("shortlink.actionFailed"));
        // The switch already shows the new state; reload so a rejected change
        // does not stay visible as if it had succeeded.
        load();
      })
      .finally(() => setBusy(false));
  };

  const purgeVisits = () => {
    setBusy(true);
    dispatch(purgeShortLinkVisits())
      .then((res) => {
        setNotice(t("shortlink.purged", { count: res?.affected ?? 0 }));
        // The purge removes rows the window counters and the trend are built
        // from, so both halves must be reloaded to match the new state.
        refresh();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const exportList = (format: "json" | "csv") => {
    // The server caps one export at 10000 rows: a larger filtered set used to
    // produce a silently truncated file.
    if (total > 10000) {
      setError(t("shortlink.exportTooMany", { total, max: 10000 }));
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    dispatch(exportShortLinks(buildParams(), format))
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const allSelected = items.length > 0 && selected.length === items.length;
  const toggleSelectAll = () => {
    setSelected(allSelected ? [] : items.map((item) => item.id));
  };

  const trendMax = useMemo(() => Math.max(1, ...(stats?.trend ?? []).map((point) => point.count)), [stats?.trend]);
  const rangeLabel = t(
    applied.visitRange === "24h"
      ? "shortlink.range24h"
      : applied.visitRange === "31d"
        ? "shortlink.range31d"
        : "shortlink.range7d",
  );

  return (
    <PageContainer>
      <Container maxWidth="xl">
        <Stack direction="row" alignItems="center" justifyContent="space-between" spacing={2} sx={{ mb: 4 }}>
          <Box>
            <Typography variant="h4" fontWeight={600}>
              {t("shortlink.title")}
            </Typography>
            <Typography variant="body2" color="text.secondary">
              {t("shortlink.description")}
            </Typography>
          </Box>
          <Stack direction="row" spacing={1}>
            <Tooltip title={t("shortlink.refresh")}>
              <Button
                size="small"
                onClick={() => (pageTab === 1 ? setBlockReloadKey((k) => k + 1) : refresh())}
                startIcon={<ArrowClockwise fontSize="small" />}
              >
                {t("shortlink.refresh")}
              </Button>
            </Tooltip>
            <Button size="small" variant="outlined" onClick={() => setSettingsOpen(true)}>
              {t("shortlink.settings")}
            </Button>
          </Stack>
        </Stack>

        <Tabs value={pageTab} onChange={(_e, value) => setPageTab(value)} sx={{ mb: 3 }}>
          <Tab label={t("shortlink.pageTabLinks")} />
          {blockEnabled && <Tab label={t("shortlink.pageTabBlocks")} />}
        </Tabs>
        {pageTab === 1 && blockEnabled && (
          <ShortLinkBlockManager admin reloadKey={blockReloadKey} />
        )}
        {/* The dialogs at the end of this container must stay mounted on the
        block tab as well (they render through a portal, the box itself is
        just hidden): unmounting them broke the header "settings" button. */}
        <Box sx={{ display: pageTab === 0 ? "block" : "none" }}>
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

        <Box
          sx={{
            display: "grid",
            gridTemplateColumns: { xs: "repeat(2, 1fr)", md: "repeat(4, 1fr)" },
            gap: 2,
            mb: 2,
          }}
        >
          <Paper variant="outlined" sx={{ p: 2 }}>
            <Typography variant="caption" color="text.secondary">
              {t("shortlink.total")}
            </Typography>
            <Typography variant="h5">{stats?.total ?? 0}</Typography>
            <Typography variant="caption" color="text.secondary">
              {t("shortlink.enabledCount", { count: stats?.enabled ?? 0 })}
            </Typography>
          </Paper>
          <Paper variant="outlined" sx={{ p: 2 }}>
            <Typography variant="caption" color="text.secondary">
              {t("shortlink.disabledCount")}
            </Typography>
            <Typography variant="h5">{stats?.disabled ?? 0}</Typography>
            <Typography variant="caption" color="text.secondary">
              {t("shortlink.invalidCount", { count: stats?.invalidated ?? 0 })}
            </Typography>
          </Paper>
          <Paper variant="outlined" sx={{ p: 2 }}>
            <Typography variant="caption" color="text.secondary">
              {t("shortlink.totalHits")}
            </Typography>
            <Typography variant="h5">{stats?.total_hits ?? 0}</Typography>
            <Typography variant="caption" color="text.secondary">
              {stats && !stats.collect_visits ? "-" : t("shortlink.todayHits", { count: stats?.today_hits ?? 0 })}
            </Typography>
          </Paper>
          <Paper variant="outlined" sx={{ p: 2 }}>
            <Typography variant="caption" color="text.secondary">
              {t("shortlink.trend")}
            </Typography>
            {stats && !stats.collect_visits ? (
              // The long explanation does not fit into the 40px bar area, where
              // it used to overflow the card.
              <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
                {t("shortlink.statsUnavailable")}
              </Typography>
            ) : (
              <Stack direction="row" alignItems="flex-end" spacing={0.5} sx={{ height: 40, mt: 0.5 }}>
                {(stats?.trend ?? []).map((point) => (
                  <Tooltip key={point.date} title={t("shortlink.trendPoint", { date: point.date, count: point.count })}>
                    <Box
                      sx={{
                        width: 10,
                        height: `${Math.max(6, (point.count / trendMax) * 100)}%`,
                        bgcolor: point.count > 0 ? "primary.main" : "action.disabledBackground",
                        borderRadius: 0.5,
                      }}
                    />
                  </Tooltip>
                ))}
              </Stack>
            )}
          </Paper>
        </Box>

        {(stats?.top?.length ?? 0) > 0 && (
          <Paper variant="outlined" sx={{ p: 2, mb: 2 }}>
            <Typography variant="subtitle2" sx={{ mb: 1 }}>
              {t("shortlink.topLinks")}
            </Typography>
            <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
              {stats?.top.slice(0, 10).map((link) => (
                <Chip
                  key={link.id}
                  size="small"
                  label={`/${link.slug} · ${t("shortlink.visitsUnit", { count: link.hits })}`}
                  onClick={() => setDetail(link)}
                  clickable
                />
              ))}
            </Stack>
          </Paper>
        )}

        <Box sx={{ mb: 2 }}>
          <Stack
            direction={isNarrow ? "column" : "row"}
            spacing={1.5}
            alignItems={isNarrow ? "stretch" : "center"}
            flexWrap="wrap"
            useFlexGap
          >
            <TextField
              size="small"
              label={t("shortlink.filterKeyword")}
              value={filters.keyword}
              onChange={(e) => setFilters({ ...filters, keyword: e.target.value })}
              onKeyDown={(e) => e.key === "Enter" && applyFilters()}
              sx={{ flex: 1, minWidth: { xs: "100%", sm: 180 } }}
            />
            <FormControl size="small" sx={{ minWidth: { xs: "100%", sm: 140 } }}>
              <InputLabel>{t("shortlink.status")}</InputLabel>
              <Select
                label={t("shortlink.status")}
                value={filters.status}
                onChange={(e) => setFilters({ ...filters, status: String(e.target.value) })}
              >
                <MenuItem value="">{t("shortlink.statusAll")}</MenuItem>
                <MenuItem value="enabled">{t("shortlink.statusEnabled")}</MenuItem>
                <MenuItem value="disabled">{t("shortlink.statusDisabled")}</MenuItem>
                <MenuItem value="invalid">{t("shortlink.statusInvalid")}</MenuItem>
              </Select>
            </FormControl>
            <FormControl size="small" sx={{ minWidth: { xs: "100%", sm: 140 } }}>
              <InputLabel>{t("shortlink.visitRange")}</InputLabel>
              <Select
                label={t("shortlink.visitRange")}
                value={filters.visitRange}
                onChange={(e) => setFilters({ ...filters, visitRange: String(e.target.value) })}
              >
                <MenuItem value="">{t("shortlink.rangeAll")}</MenuItem>
                <MenuItem value="24h">{t("shortlink.range24h")}</MenuItem>
                <MenuItem value="7d">{t("shortlink.range7d")}</MenuItem>
                <MenuItem value="31d">{t("shortlink.range31d")}</MenuItem>
              </Select>
            </FormControl>
            <TextField
              size="small"
              type="datetime-local"
              label={t("shortlink.since")}
              value={filters.since}
              onChange={(e) => setFilters({ ...filters, since: e.target.value })}
              slotProps={{ inputLabel: { shrink: true } }}
              sx={{ minWidth: { xs: "100%", sm: 180 } }}
            />
            <TextField
              size="small"
              type="datetime-local"
              label={t("shortlink.until")}
              value={filters.until}
              onChange={(e) => setFilters({ ...filters, until: e.target.value })}
              slotProps={{ inputLabel: { shrink: true } }}
              sx={{ minWidth: { xs: "100%", sm: 180 } }}
            />
            <Stack direction="row" spacing={1} sx={{ width: { xs: "100%", sm: "auto" } }}>
              <Button variant="contained" size="small" onClick={applyFilters} disabled={loading}>
                {t("shortlink.apply")}
              </Button>
              <Button size="small" onClick={resetFilters}>
                {t("shortlink.reset")}
              </Button>
            </Stack>
          </Stack>
        </Box>

        <Box sx={{ mb: 2, mt: 2 }}>
          <Stack
            direction={isNarrow ? "column" : "row"}
            spacing={1}
            alignItems={isNarrow ? "stretch" : "center"}
            justifyContent="space-between"
          >
            <Typography variant="subtitle2">
              {selected.length > 0 ? t("shortlink.selected", { count: selected.length }) : t("shortlink.list")}
            </Typography>
            <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
              <Button
                size="small"
                disabled={selected.length === 0 || busy}
                onClick={() => runBatch(selected, "enable", t("shortlink.enabledDone"))}
              >
                {t("shortlink.enable")}
              </Button>
              <Button
                size="small"
                disabled={selected.length === 0 || busy}
                onClick={() => runBatch(selected, "disable", t("shortlink.disabledDone"))}
              >
                {t("shortlink.disable")}
              </Button>
              <Button
                size="small"
                color="warning"
                disabled={selected.length === 0 || busy}
                onClick={() => runBatch(selected, "blacklist", t("shortlink.blacklisted"))}
              >
                {t("shortlink.blacklist")}
              </Button>
              <Button
                size="small"
                color="error"
                disabled={selected.length === 0 || busy}
                onClick={() => requestDelete(selected)}
              >
                {t("shortlink.delete")}
              </Button>
              <Button
                size="small"
                disabled={busy}
                onClick={() => setBulkAllConfirm("enable_all")}
              >
                {t("shortlink.enableAll")}
              </Button>
              <Button
                size="small"
                disabled={busy}
                onClick={() => setBulkAllConfirm("disable_all")}
              >
                {t("shortlink.disableAll")}
              </Button>
              <Button
                size="small"
                disabled={selected.length === 0 || busy}
                onClick={() => {
                  setDomainPickerValue(0);
                  setDomainPickerOpen(true);
                  dispatch(listShortLinkDomains())
                    .then((res) => setDomains(res ?? []))
                    .catch(() => undefined);
                }}
              >
                {t("shortlink.batchSetDomain")}
              </Button>
              <Button size="small" color="warning" disabled={busy} onClick={() => setInvalidConfirm(true)}>
                {t("shortlink.purgeInvalid")}
              </Button>
              <Button size="small" disabled={busy} onClick={() => exportList("json")}>
                {t("shortlink.exportJsonList")}
              </Button>
              <Button size="small" disabled={busy} onClick={() => exportList("csv")}>
                {t("shortlink.exportCsv")}
              </Button>
              <Tooltip title={t("shortlink.purgeHint")}>
                <Button size="small" startIcon={<Broom fontSize="small" />} disabled={busy} onClick={purgeVisits}>
                  {t("shortlink.purge")}
                </Button>
              </Tooltip>
            </Stack>
          </Stack>
        </Box>

        {!collectVisits && applied.visitRange !== "" && (
          <Alert severity="warning" sx={{ mb: 2 }}>
            {t("shortlink.statsUnavailable")}
          </Alert>
        )}

        {loading && <LinearProgress sx={{ mb: 1 }} />}

        <TableContainer component={StyledTableContainerPaper} sx={{ mt: 2 }}>
          {/* minWidth alone was a no-op: without fixed layout the browser still
              sized columns to their widest cell, so one long file path widened
              the table and pushed the action column off-screen. */}
          <Table size="small" stickyHeader sx={{ width: "100%", minWidth: isNarrow ? 460 : 900, tableLayout: "fixed" }}>
            <TableHead>
              <TableRow>
                <TableCell padding="checkbox" sx={{ width: 44 }}>
                  <Checkbox
                    size="small"
                    checked={allSelected}
                    indeterminate={selected.length > 0 && !allSelected}
                    onChange={toggleSelectAll}
                  />
                </TableCell>
                {/* Widths are explicit because tableLayout:"fixed" splits the
                    available width evenly across columns that have none, which
                    would starve the link column and hand the same space to the
                    one-word status column.

                    Narrow percentages (38+16+12 = 66%) are kept low enough that
                    66% of the 460px minWidth plus the 148px of fixed columns
                    still fits: at 70% the total came to 470px and the browser
                    had to shrink every column to compensate. */}
                <TableCell sx={{ whiteSpace: "nowrap", width: isNarrow ? "38%" : "24%" }}>
                  {t("shortlink.colLink")}
                </TableCell>
                {!isNarrow && (
                  <TableCell sx={{ whiteSpace: "nowrap", width: "20%" }}>{t("shortlink.colFile")}</TableCell>
                )}
                {!isNarrow && (
                  <TableCell sx={{ whiteSpace: "nowrap", width: "10%" }}>{t("shortlink.colOwner")}</TableCell>
                )}
                <TableCell sx={{ whiteSpace: "nowrap", width: isNarrow ? "16%" : "9%" }}>
                  {t("shortlink.colStatus")}
                </TableCell>
                <TableCell
                  sx={{ cursor: applied.visitRange ? "default" : "pointer", whiteSpace: "nowrap", width: isNarrow ? "12%" : "7%" }}
                  onClick={applied.visitRange ? undefined : () => toggleSort("hits")}
                >
                  {!applied.visitRange || isNarrow
                    ? t("shortlink.colHits")
                    : t("shortlink.visitsWindow", { range: rangeLabel })}
                  {orderBy === "hits" && !applied.visitRange ? (orderDirection === "desc" ? " ↓" : " ↑") : ""}
                </TableCell>
                {!isNarrow && (
                  <TableCell sx={{ whiteSpace: "nowrap", width: "7%" }}>{t("shortlink.colLastAccess")}</TableCell>
                )}
                {!isNarrow && (
                  <TableCell
                    sx={{ cursor: "pointer", whiteSpace: "nowrap", width: "7%" }}
                    onClick={() => toggleSort("created_at")}
                  >
                    {t("shortlink.colCreated")}
                    {orderBy === "created_at" ? (orderDirection === "desc" ? " ↓" : " ↑") : ""}
                  </TableCell>
                )}
                {/* Two 36px icon buttons plus the 32px cell padding: anything
                    below 104px clips the delete button on the right edge. */}
                <TableCell align="right" sx={{ whiteSpace: "nowrap", width: 104 }}>
                  {t("shortlink.colActions")}
                </TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {items.map((link) => (
                <TableRow
                  key={link.id}
                  hover
                  selected={selected.includes(link.id)}
                  onClick={() => setDetail(link)}
                  sx={{ cursor: "pointer" }}
                >
                  <TableCell padding="checkbox" onClick={(e) => e.stopPropagation()}>
                    <Checkbox
                      size="small"
                      checked={selected.includes(link.id)}
                      onChange={() =>
                        setSelected((prev) =>
                          prev.includes(link.id) ? prev.filter((id) => id !== link.id) : [...prev, link.id],
                        )
                      }
                    />
                  </TableCell>
                  <TableCell onClick={(e) => e.stopPropagation()}>
                    <Stack direction="row" alignItems="center" spacing={0.5}>
                      <Box sx={{ minWidth: 0 }}>
                        <Typography
                          variant="body2"
                          sx={{ fontFamily: "monospace", maxWidth: 300 }}
                          noWrap
                        >
                          /{link.slug}
                        </Typography>
                        <Typography
                          variant="caption"
                          color="text.secondary"
                          noWrap
                          sx={{ display: "block", maxWidth: 300 }}
                        >
                          {link.url}
                        </Typography>
                        {isNarrow && (
                          <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
                            {link.file_name_live || link.file_name || "-"}
                            {link.remark ? ` · ${link.remark}` : ""}
                          </Typography>
                        )}
                      </Box>
                      <Tooltip title={t("shortlink.copy")}>
                        <span>
                          <Button size="small" sx={{ minWidth: 0, px: 0.5 }} onClick={() => copyToClipboard(link.url)}>
                            <CopyOutlined fontSize="small" />
                          </Button>
                        </span>
                      </Tooltip>
                    </Stack>
                  </TableCell>
                  {!isNarrow && (
                    <TableCell>
                      <Stack
                        direction="row"
                        alignItems="center"
                        spacing={0.75}
                        sx={{ minWidth: 0, maxWidth: 280 }}
                      >
                        {/* Target kind at a glance: folder links read like the
                        drive listing instead of a bare file name. The stack is
                        capped like the previous plain-text maxWidth so long
                        names cannot stretch the column. */}
                        <FileIcon
                          file={{
                            type: (link.file_type ?? 0) === 1 ? FileType.folder : FileType.file,
                            name: link.file_name_live || link.file_name || "",
                          }}
                          iconProps={{ fontSize: "small" }}
                          sx={{ flexShrink: 0 }}
                        />
                        <Typography variant="body2" noWrap sx={{ minWidth: 0 }}>
                          {link.file_name_live || link.file_name || "-"}
                        </Typography>
                      </Stack>
                      {link.remark && (
                        <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
                          {link.remark}
                        </Typography>
                      )}
                    </TableCell>
                  )}
                  {!isNarrow && (
                    <TableCell>
                      <Typography variant="body2" noWrap sx={{ maxWidth: 160 }}>
                        {link.owner_nick || link.owner_email || `#${link.owner_id}`}
                      </Typography>
                    </TableCell>
                  )}
                  <TableCell onClick={(e) => e.stopPropagation()}>
                    <Stack direction="row" alignItems="center" spacing={1}>
                      <Switch
                        size="small"
                        checked={link.enabled && !link.invalidated}
                        disabled={link.invalidated || busy}
                        onChange={() => toggleEnabled(link)}
                      />
                      <Typography
                        variant="caption"
                        color={
                          link.invalidated || isShortLinkExpired(link) || isShortLinkLimited(link)
                            ? link.invalidated
                              ? "error.main"
                              : "warning.main"
                            : "text.secondary"
                        }
                        sx={{ display: { xs: "none", sm: "block" }, whiteSpace: "nowrap" }}
                      >
                        {link.invalidated
                          ? t("shortlink.statusInvalid")
                          : isShortLinkExpired(link)
                            ? t("shortlink.statusExpired")
                            : isShortLinkLimited(link)
                              ? t("shortlink.statusLimitReached")
                              : link.enabled
                                ? t("shortlink.statusEnabled")
                                : t("shortlink.statusDisabled")}
                      </Typography>
                    </Stack>
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2">
                      {t("shortlink.visitsUnit", {
                        // The narrow layout shows the lifetime counter under the
                        // "total visits" header; the window value would disagree
                        // with the header.
                        count: applied.visitRange && !isNarrow ? (link.visits_window ?? 0) : link.hits,
                      })}
                    </Typography>
                  </TableCell>
                  {!isNarrow && (
                    <TableCell>
                      {link.last_access_at ? (
                        <TimeBadge datetime={link.last_access_at} variant="inherit" timeAgoThreshold={0} />
                      ) : (
                        "-"
                      )}
                    </TableCell>
                  )}
                  {!isNarrow && (
                    <TableCell>
                      <TimeBadge datetime={link.created_at} variant="inherit" timeAgoThreshold={0} />
                    </TableCell>
                  )}
                  <TableCell align="right" onClick={(e) => e.stopPropagation()}>
                    <Tooltip title={t("shortlink.detail")}>
                      <IconButton size="small" sx={{ p: 1 }} onClick={() => setDetail(link)}>
                        <Open fontSize="small" />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={t("shortlink.delete")}>
                      <span>
                        <IconButton
                          size="small"
                          color="error"
                          sx={{ p: 1 }}
                          onClick={() => requestDelete([link.id])}
                        >
                          <Delete fontSize="small" />
                        </IconButton>
                      </span>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))}
              {items.length === 0 && (
                <TableRow>
                  <TableCell colSpan={isNarrow ? 5 : 9} align="center" sx={{ py: 4 }}>
                    <Typography variant="body2" color="text.secondary">
                      {loading ? t("shortlink.loading") : t("shortlink.empty")}
                    </Typography>
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>

        {total > 0 && (
          <Box sx={{ mt: 1 }}>
            <TablePagination
              page={page}
              totalItems={total}
              rowsPerPage={pageSize}
              rowsPerPageOptions={[10, 20, 50, 100]}
              onRowsPerPageChange={(size) => {
                setPageSize(size);
                setPage(1);
              }}
              onChange={(_event, value) => setPage(value)}
            />
          </Box>
        )}

        {detail && (
          <ShortLinkDetailDialog
            link={detail}
            open={Boolean(detail)}
            visitRange={applied.visitRange}
            onClose={() => setDetail(null)}
            onChanged={() => {
              // load() refreshes the table and mirrors the refreshed row back
              // into the open dialog; a second list request here would race it.
              refresh();
            }}
          />
        )}

        <ShortLinkSettingsDialog open={settingsOpen} onClose={() => setSettingsOpen(false)} onSaved={refresh} />

        <Dialog open={deleteTargets.length > 0} onClose={() => setDeleteTargets([])} maxWidth="xs" fullWidth>
          <DialogTitle>{t("shortlink.deleteTitle")}</DialogTitle>
          <DialogContent>
            <Typography variant="body2">{t("shortlink.deleteConfirm", { count: deleteTargets.length })}</Typography>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setDeleteTargets([])}>{t("shortlink.cancel")}</Button>
            <Button color="error" variant="contained" onClick={confirmDelete}>
              {t("shortlink.delete")}
            </Button>
          </DialogActions>
        </Dialog>

        <Dialog open={invalidConfirm} onClose={() => setInvalidConfirm(false)} maxWidth="xs" fullWidth>
          <DialogTitle>{t("shortlink.purgeInvalidTitle")}</DialogTitle>
          <DialogContent>
            <Typography variant="body2">{t("shortlink.purgeInvalidConfirm")}</Typography>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setInvalidConfirm(false)}>{t("shortlink.cancel")}</Button>
            <Button
              color="error"
              variant="contained"
              onClick={() => {
                setInvalidConfirm(false);
                runBatch([], "delete_invalid", t("shortlink.purgedInvalid"));
              }}
            >
              {t("shortlink.purgeInvalid")}
            </Button>
          </DialogActions>
        </Dialog>

        <Dialog
          open={bulkAllConfirm !== null}
          onClose={() => setBulkAllConfirm(null)}
          maxWidth="xs"
          fullWidth
        >
          <DialogTitle>
            {bulkAllConfirm === "enable_all"
              ? t("shortlink.enableAllTitle")
              : t("shortlink.disableAllTitle")}
          </DialogTitle>
          <DialogContent>
            <Typography variant="body2">
              {bulkAllConfirm === "enable_all"
                ? t("shortlink.enableAllConfirm")
                : t("shortlink.disableAllConfirm")}
            </Typography>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setBulkAllConfirm(null)}>{t("shortlink.cancel")}</Button>
            <Button
              color={bulkAllConfirm === "disable_all" ? "error" : "primary"}
              variant="contained"
              onClick={() => {
                const action = bulkAllConfirm;
                setBulkAllConfirm(null);
                if (action === "enable_all") {
                  runBatch([], "enable_all", t("shortlink.enabledDone"));
                } else if (action === "disable_all") {
                  runBatch([], "disable_all", t("shortlink.disabledDone"));
                }
              }}
            >
              {bulkAllConfirm === "enable_all"
                ? t("shortlink.enableAll")
                : t("shortlink.disableAll")}
            </Button>
          </DialogActions>
        </Dialog>

        <Dialog open={domainPickerOpen} onClose={() => setDomainPickerOpen(false)} maxWidth="xs" fullWidth>
          <DialogTitle>{t("shortlink.batchSetDomain")}</DialogTitle>
          <DialogContent>
            <Typography variant="body2" sx={{ mb: 2 }}>
              {t("shortlink.batchSetDomainConfirm", { count: selected.length })}
            </Typography>
            <FormControl size="small" fullWidth>
              <InputLabel>{t("shortlink.pickDomain")}</InputLabel>
              <Select
                label={t("shortlink.pickDomain")}
                value={domainPickerValue}
                onChange={(e) => setDomainPickerValue(Number(e.target.value))}
              >
                <MenuItem value={0}>
                  {t("shortlink.defaultDomain")}
                  {baseDomain ? `（${baseDomain}）` : ""}
                </MenuItem>
                {domains.map((d) => (
                  <MenuItem key={d.id} value={d.id}>
                    {d.note ? `${d.note}（${d.url}）` : d.url}
                    {!d.enabled ? t("shortlink.domainDisabledSuffix") : ""}
                  </MenuItem>
                ))}
              </Select>
            </FormControl>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setDomainPickerOpen(false)}>{t("shortlink.cancel")}</Button>
            <Button
              variant="contained"
              disabled={busy}
              onClick={() => {
                const ids = selected;
                const domainId = domainPickerValue;
                setDomainPickerOpen(false);
                runBatch(ids, "set_domain", t("shortlink.domainSetDone"), { domain_id: domainId });
              }}
            >
              {t("shortlink.save")}
            </Button>
          </DialogActions>
        </Dialog>
        </Box>
      </Container>
    </PageContainer>
  );
};

export default ShortLinkList;
