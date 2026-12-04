import {
  Alert,
  Box,
  Button,
  Checkbox,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  IconButton,
  Link,
  MenuItem,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TablePagination,
  TableRow,
  TextField,
  Tooltip,
  Typography,
} from "@mui/material";
import { DeleteOutline, LinkOff, OpenInNew, PlayCircleOutline, Refresh, SettingsEthernet } from "@mui/icons-material";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useAppDispatch } from "../../../redux/hooks.ts";
import {
  clearRedirectRules,
  deleteRedirectRules,
  listNotFoundPaths,
  NotFoundPath,
  setRedirectRulesEnabled,
} from "../../../api/diagnostics.ts";
import RedirectDialog from "./RedirectDialog.tsx";
import { formatDiagnosticTime } from "./format.ts";

const dayOptions = [0, 1, 3, 7, 30];

/**
 * 404 paths aggregated by hit count. The list is the entry point for repairing
 * links: select one or more paths and point them at a new URL, which turns the
 * previous 404 into a 302 without touching the files themselves.
 */
const NotFoundStats = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");

  const [items, setItems] = useState<NotFoundPath[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(0);
  const [pageSize, setPageSize] = useState(50);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const [keyword, setKeyword] = useState("");
  const [days, setDays] = useState(0);
  const [appliedKeyword, setAppliedKeyword] = useState("");
  const [appliedDays, setAppliedDays] = useState(0);

  const [selected, setSelected] = useState<string[]>([]);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [dialogSources, setDialogSources] = useState<string[]>([]);
  const [dialogTarget, setDialogTarget] = useState("");
  const [statusBusy, setStatusBusy] = useState(false);
  // Pending destructive action behind the confirm dialog: either the whole
  // rule table ("all") or a specific id set from the selection.
  const [pendingDelete, setPendingDelete] = useState<{ kind: "all" } | { kind: "ids"; ids: number[] } | null>(null);
  const [deleteBusy, setDeleteBusy] = useState(false);

  const load = () => {
    setLoading(true);
    setError("");
    dispatch(
      listNotFoundPaths({
        page: page + 1,
        page_size: pageSize,
        keyword: appliedKeyword || undefined,
        days: appliedDays > 0 ? appliedDays : undefined,
      }),
    )
      .then((resp) => {
        const list = resp?.items ?? [];
        const count = resp?.total ?? 0;
        setItems(list);
        setTotal(count);
        // Same as the log table: never leave the operator on an empty page while
        // rows still exist behind it.
        if (list.length === 0 && count > 0 && page > 0) {
          setPage(0);
        }
        // Selection is page scoped: drop paths that are not in the current result so
        // a batch action never touches rows the operator cannot see.
        const paths = new Set(list.map((item) => item.path));
        setSelected((prev) => (prev.length === 0 ? prev : prev.filter((path) => paths.has(path))));
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("diagnostics.loadFailed")))
      .finally(() => setLoading(false));
  };

  useEffect(load, [dispatch, page, pageSize, appliedKeyword, appliedDays]);

  const applyFilters = () => {
    setPage(0);
    setAppliedKeyword(keyword.trim());
    setAppliedDays(days);
    setSelected([]);
  };

  const resetFilters = () => {
    setPage(0);
    setKeyword("");
    setDays(0);
    setAppliedKeyword("");
    setAppliedDays(0);
    setSelected([]);
  };

  const currentPaths = items.map((item) => item.path);
  const allSelected = currentPaths.length > 0 && currentPaths.every((path) => selected.includes(path));

  const toggleAll = () => {
    if (allSelected) {
      setSelected((prev) => prev.filter((path) => !currentPaths.includes(path)));
      return;
    }
    setSelected((prev) => Array.from(new Set([...prev, ...currentPaths])));
  };

  const toggleOne = (path: string) => {
    setSelected((prev) => (prev.includes(path) ? prev.filter((item) => item !== path) : [...prev, path]));
  };

  const openDialog = (sources: string[], target = "") => {
    setDialogSources(sources);
    setDialogTarget(target);
    setDialogOpen(true);
  };

  const removeRule = (id?: number) => {
    if (!id) {
      return;
    }
    // Single-row delete goes through the same confirm dialog as the batch
    // actions: dropping a live 302 silently would surprise operators who
    // clicked the wrong row.
    setPendingDelete({ kind: "ids", ids: [id] });
  };

  const runPendingDelete = () => {
    if (!pendingDelete) {
      return;
    }
    setDeleteBusy(true);
    setError("");
    const request =
      pendingDelete.kind === "all"
        ? dispatch(clearRedirectRules())
        : dispatch(deleteRedirectRules(pendingDelete.ids));
    request
      .then((resp) => {
        setNotice(t("diagnostics.redirectDeleted", { count: resp?.deleted ?? 0 }));
        setPendingDelete(null);
        setSelected([]);
        load();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("diagnostics.redirectDeleteFailed")))
      .finally(() => setDeleteBusy(false));
  };

  // Only selected rows that already own a rule can be switched; the rest have
  // nothing to enable yet.
  const selectedRuleIds = items
    .filter((item) => selected.includes(item.path) && item.rule_id)
    .map((item) => item.rule_id as number);

  // An empty id list targets every rule, which backs the "enable all" action.
  const setEnabled = (ids: number[], enabled: boolean) => {
    setStatusBusy(true);
    setError("");
    dispatch(setRedirectRulesEnabled(ids, enabled))
      .then((resp) => {
        setNotice(t("diagnostics.statusUpdated", { count: resp?.updated ?? 0 }));
        // Reload so the table reflects the new switch state; without it the
        // toggled rows keep rendering the previous value.
        load();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("diagnostics.statusFailed")))
      .finally(() => setStatusBusy(false));
  };

  return (
    <Stack spacing={2}>
      <Alert severity="info" variant="outlined" sx={{ py: 0.25 }}>
        {t("diagnostics.notFoundHint")}
      </Alert>

      <Stack direction="row" spacing={1.5} useFlexGap flexWrap="wrap" alignItems="center">
        <TextField
          size="small"
          label={t("diagnostics.notFoundKeyword")}
          value={keyword}
          onChange={(e) => setKeyword(e.target.value)}
          onKeyDown={(e) => {
            // Enter also confirms an IME candidate; filtering then would surprise
            // anyone typing a Chinese keyword.
            if (e.key === "Enter" && !e.nativeEvent.isComposing) {
              applyFilters();
            }
          }}
          sx={{ width: { xs: "100%", sm: 320 } }}
        />
        <TextField
          select
          size="small"
          label={t("diagnostics.days")}
          value={String(days)}
          onChange={(e) => setDays(Number(e.target.value))}
          sx={{ width: { xs: "100%", sm: 152 } }}
        >
          {dayOptions.map((d) => (
            <MenuItem key={d} value={String(d)}>
              {d === 0 ? t("diagnostics.allDays") : t("diagnostics.lastDays", { days: d })}
            </MenuItem>
          ))}
        </TextField>
        <Button variant="contained" disableElevation onClick={applyFilters}>
          {t("diagnostics.apply")}
        </Button>
        <Button onClick={resetFilters}>{t("diagnostics.reset")}</Button>
        {/* On a phone the spacer pushes the bulk actions off-screen; flexWrap
            already separates the rows, so it is only useful on wider screens. */}
        <Box sx={{ flexGrow: 1, display: { xs: "none", md: "block" } }} />
        <Button
          variant="text"
          startIcon={<PlayCircleOutline />}
          disabled={statusBusy}
          onClick={() => setEnabled([], true)}
        >
          {t("diagnostics.enableAll")}
        </Button>
        <Button
          variant="text"
          color="error"
          startIcon={<LinkOff />}
          disabled={statusBusy || deleteBusy}
          onClick={() => setPendingDelete({ kind: "all" })}
        >
          {t("diagnostics.clearAllRedirects")}
        </Button>
        <Tooltip title={t("diagnostics.refresh")}>
          <span>
            <IconButton onClick={load} disabled={loading}>
              <Refresh />
            </IconButton>
          </span>
        </Tooltip>
      </Stack>

      {selected.length > 0 && (
        <Stack
          direction="row"
          spacing={1}
          alignItems="center"
          useFlexGap
          flexWrap="wrap"
          sx={{ px: 1.5, py: 1, borderRadius: 1, bgcolor: "action.hover" }}
        >
          <Typography variant="body2">{t("diagnostics.selectedCount", { count: selected.length })}</Typography>
          <Box sx={{ flexGrow: 1 }} />
          <Button size="small" variant="outlined" startIcon={<SettingsEthernet />} onClick={() => openDialog(selected)}>
            {t("diagnostics.batchRedirect")}
          </Button>
          <Button
            size="small"
            onClick={() => setEnabled(selectedRuleIds, true)}
            disabled={selectedRuleIds.length === 0 || statusBusy}
          >
            {t("diagnostics.batchEnable")}
          </Button>
          <Button
            size="small"
            color="inherit"
            onClick={() => setEnabled(selectedRuleIds, false)}
            disabled={selectedRuleIds.length === 0 || statusBusy}
          >
            {t("diagnostics.batchDisable")}
          </Button>
          <Button
            size="small"
            color="error"
            startIcon={<LinkOff />}
            onClick={() => setPendingDelete({ kind: "ids", ids: selectedRuleIds })}
            disabled={selectedRuleIds.length === 0 || deleteBusy}
          >
            {t("diagnostics.batchDeleteRules")}
          </Button>
        </Stack>
      )}

      {notice && (
        <Alert severity="success" onClose={() => setNotice("")}>
          {notice}
        </Alert>
      )}
      {error && (
        <Alert severity="error" onClose={() => setError("")}>
          {error}
        </Alert>
      )}

      <Box sx={{ border: 1, borderColor: "divider", borderRadius: 2, overflow: "hidden" }}>
        <TableContainer>
          {/* The fixed column widths add up to 652px. With minWidth 720 that left
              only 68px for the path column — the one column users actually read —
              while the redirect-target column kept 220px. 960 gives the path a
              usable 308px and lets the container scroll on narrower screens. */}
          <Table size="small" sx={{ tableLayout: "fixed", minWidth: 960 }}>
            <TableHead>
              <TableRow sx={{ "& th": { bgcolor: "action.hover", fontWeight: 600, py: 1.25 } }}>
                <TableCell padding="checkbox" sx={{ width: 44 }}>
                  <Checkbox
                    size="small"
                    indeterminate={selected.length > 0 && !allSelected}
                    checked={allSelected}
                    onChange={toggleAll}
                    disabled={items.length === 0}
                  />
                </TableCell>
                <TableCell>{t("diagnostics.path")}</TableCell>
                <TableCell sx={{ width: 76 }} align="right">
                  {t("diagnostics.hitCount")}
                </TableCell>
                <TableCell sx={{ width: 148 }}>{t("diagnostics.lastSeen")}</TableCell>
                <TableCell sx={{ width: 220 }}>{t("diagnostics.redirectTarget")}</TableCell>
                <TableCell sx={{ width: 68 }} align="center">
                  {t("diagnostics.status")}
                </TableCell>
                <TableCell sx={{ width: 96 }} align="right">
                  {t("diagnostics.actions")}
                </TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {loading ? (
                <TableRow>
                  <TableCell colSpan={7} align="center" sx={{ py: 8 }}>
                    <CircularProgress size={24} />
                  </TableCell>
                </TableRow>
              ) : items.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={7} align="center" sx={{ py: 8 }}>
                    <Typography variant="body2" color="text.secondary">
                      {t("diagnostics.notFoundEmpty")}
                    </Typography>
                  </TableCell>
                </TableRow>
              ) : (
                items.map((item) => (
                  <TableRow key={item.path} hover sx={{ "&:last-child td": { borderBottom: 0 } }}>
                    <TableCell padding="checkbox">
                      <Checkbox
                        size="small"
                        checked={selected.includes(item.path)}
                        onChange={() => toggleOne(item.path)}
                      />
                    </TableCell>
                    <TableCell sx={{ maxWidth: 0 }}>
                      <Typography variant="body2" fontFamily="monospace" noWrap title={item.path}>
                        {item.path}
                      </Typography>
                    </TableCell>
                    <TableCell align="right">
                      <Chip size="small" variant="outlined" color="warning" label={item.count} />
                    </TableCell>
                    <TableCell sx={{ whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" }}>
                      <Typography variant="body2" fontFamily="monospace" color="text.secondary" noWrap>
                        {formatDiagnosticTime(item.last_seen)}
                      </Typography>
                    </TableCell>
                    <TableCell sx={{ maxWidth: 0 }}>
                      {item.target_url ? (
                        <Stack direction="row" spacing={0.75} alignItems="center" sx={{ minWidth: 0 }}>
                          <Tooltip title={item.target_url}>
                            <Link
                              href={item.target_url}
                              target="_blank"
                              rel="noopener noreferrer"
                              variant="body2"
                              fontFamily="monospace"
                              sx={{ display: "inline-flex", alignItems: "center", gap: 0.5, minWidth: 0, flex: 1 }}
                            >
                              <Typography variant="body2" fontFamily="monospace" noWrap component="span" sx={{ minWidth: 0 }}>
                                {item.target_url}
                              </Typography>
                              <OpenInNew sx={{ fontSize: 14, flexShrink: 0 }} />
                            </Link>
                          </Tooltip>
                          {!item.rule_enabled && (
                            <Chip size="small" label={t("diagnostics.redirectDisabled")} sx={{ flexShrink: 0 }} />
                          )}
                        </Stack>
                      ) : (
                        <Typography variant="body2" color="text.disabled">
                          {t("diagnostics.noRedirect")}
                        </Typography>
                      )}
                    </TableCell>
                    <TableCell align="center">
                      <Tooltip
                        title={
                          item.rule_id
                            ? item.rule_enabled
                              ? t("diagnostics.redirectEnabled")
                              : t("diagnostics.redirectDisabled")
                            : t("diagnostics.noRedirect")
                        }
                      >
                        <span>
                          <Switch
                            size="small"
                            checked={!!item.rule_enabled}
                            disabled={!item.rule_id || statusBusy}
                            onChange={(e) => {
                              if (item.rule_id) {
                                setEnabled([item.rule_id], e.target.checked);
                              }
                            }}
                          />
                        </span>
                      </Tooltip>
                    </TableCell>
                    <TableCell align="right">
                      <Tooltip title={t("diagnostics.setRedirect")}>
                        <IconButton size="small" onClick={() => openDialog([item.path], item.target_url ?? "")}>
                          <SettingsEthernet fontSize="small" />
                        </IconButton>
                      </Tooltip>
                      {item.rule_id ? (
                        <Tooltip title={t("diagnostics.removeRedirect")}>
                          <IconButton size="small" color="error" onClick={() => removeRule(item.rule_id)}>
                            <LinkOff fontSize="small" />
                          </IconButton>
                        </Tooltip>
                      ) : (
                        <Tooltip title={t("diagnostics.removeRedirect")}>
                          <span>
                            <IconButton size="small" disabled>
                              <DeleteOutline fontSize="small" />
                            </IconButton>
                          </span>
                        </Tooltip>
                      )}
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </TableContainer>
        <Divider />
        <Box sx={{ display: "flex", justifyContent: "flex-end", overflowX: "auto" }}>
          <TablePagination
            component="div"
            count={total}
            page={page}
            rowsPerPage={pageSize}
            rowsPerPageOptions={[20, 50, 100]}
            onPageChange={(_, value) => setPage(value)}
            onRowsPerPageChange={(e) => {
              setPage(0);
              setPageSize(Number(e.target.value));
            }}
            labelRowsPerPage={t("diagnostics.rowsPerPage")}
            labelDisplayedRows={({ from, to, count }) => t("diagnostics.displayedRows", { from, to, count })}
            // Same narrow-screen treatment as the log table: hide the page-size
            // selector rather than clipping the pager off the viewport.
            sx={{
              ".MuiTablePagination-toolbar": { minHeight: 48, pl: { xs: 1, sm: 2 }, flexWrap: "wrap" },
              ".MuiTablePagination-selectLabel, .MuiTablePagination-input": { display: { xs: "none", sm: "block" } },
              ".MuiTablePagination-spacer": { display: { xs: "none", sm: "block" } },
            }}
          />
        </Box>
      </Box>

      <RedirectDialog
        open={dialogOpen}
        sources={dialogSources}
        initialTarget={dialogTarget}
        onClose={() => setDialogOpen(false)}
        onSaved={(saved) => {
          // Saving keeps the existing enabled/disabled state, so a rule that was
          // switched off stays off. Say so explicitly: otherwise the operator
          // reads "saved" and assumes the 404 is already redirected.
          const hasDisabled = dialogSources.some((path) => {
            const item = items.find((entry) => entry.path === path);
            return !!item?.rule_id && !item.rule_enabled;
          });
          setNotice(
            hasDisabled
              ? t("diagnostics.redirectSavedDisabled", { count: saved })
              : t("diagnostics.redirectSaved", { count: saved }),
          );
          setSelected([]);
          load();
        }}
      />

      {/* Deleting redirect rules turns live 302s back into 404s, so both the
      one-click clear-all and the batch/row delete land here for a confirm. */}
      <Dialog open={pendingDelete !== null} onClose={() => (deleteBusy ? undefined : setPendingDelete(null))} maxWidth="xs" fullWidth>
        <DialogTitle>{t("diagnostics.deleteRulesTitle")}</DialogTitle>
        <DialogContent>
          <Typography variant="body2">
            {pendingDelete?.kind === "all"
              ? t("diagnostics.clearAllRedirectsConfirm")
              : t("diagnostics.deleteRulesConfirm", { count: pendingDelete?.kind === "ids" ? pendingDelete.ids.length : 0 })}
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button disabled={deleteBusy} onClick={() => setPendingDelete(null)}>
            {t("diagnostics.close")}
          </Button>
          <Button color="error" variant="contained" disabled={deleteBusy} onClick={runPendingDelete}>
            {deleteBusy ? <CircularProgress size={18} /> : t("diagnostics.confirmDeleteRules")}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
};

export default NotFoundStats;
