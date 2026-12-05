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
  IconButton,
  Link,
  MenuItem,
  Stack,
  Tab,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TablePagination,
  TableRow,
  Tabs,
  TextField,
  Tooltip,
  Typography,
  useMediaQuery,
  useTheme,
} from "@mui/material";
import { ContentCopy, DeleteOutline, Download, SettingsEthernet } from "@mui/icons-material";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link as RouterLink } from "react-router-dom";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { copyToClipboard } from "../../../util/index.ts";
import PageContainer from "../../Pages/PageContainer.tsx";
import PageHeader from "../../Pages/PageHeader.tsx";
import {
  clearDiagnosticErrors,
  deleteDiagnosticErrors,
  DiagnosticErrorLog,
  exportDiagnosticErrors,
  getDiagnosticError,
  listDiagnosticErrors,
} from "../../../api/diagnostics.ts";
import NotFoundStats from "./NotFoundStats.tsx";
import RedirectDialog from "./RedirectDialog.tsx";
import { formatDiagnosticTime } from "./format.ts";

const dayOptions = [0, 1, 3, 7, 30];

const emptyFilters = {
  code: "",
  level: "",
  source: "",
  keyword: "",
  from: "",
  to: "",
  userId: "",
  username: "",
  email: "",
};

type Filters = typeof emptyFilters;

type Level = "error" | "warning" | "panic";

const levelColor = (level?: string): "error" | "warning" => (level === "warning" ? "warning" : "error");

// Filter field sizing. On phones each field takes a full row (a 116px box next
// to a 205px date picker overflowed a 360px viewport); from sm up they sit
// inline at their natural width. Shared so the nine fields cannot drift apart.
const fieldSx = { width: { xs: "100%", sm: 116 } };
const dateFieldSx = { width: { xs: "100%", sm: 205 } };
const wideFieldSx = { width: { xs: "100%", sm: 200 } };

// protocolLabel names the guest protocol a failure came from. WebDAV/FTP
// entries use the HTTP status as their code, which is meaningless without
// knowing which protocol produced it (a 404 from a broken mount is not the same
// as an unknown web route). Non-protocol sources return "" and render nothing.
const protocolLabel = (source?: string): string => {
  switch (source) {
    case "webdav":
      return "WebDAV";
    case "ftp":
      return "FTP";
    case "extract":
      return "Extract";
    default:
      return "";
  }
};

const levelLabelKey = (
  level?: string,
): "diagnostics.levelWarning" | "diagnostics.levelPanic" | "diagnostics.levelError" => {
  switch (level) {
    case "warning":
      return "diagnostics.levelWarning";
    case "panic":
      return "diagnostics.levelPanic";
    default:
      return "diagnostics.levelError";
  }
};

const ErrorLogs = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const theme = useTheme();
  const isNarrow = useMediaQuery(theme.breakpoints.down("md"));

  const [tab, setTab] = useState(0);

  const [items, setItems] = useState<DiagnosticErrorLog[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(0);
  const [pageSize, setPageSize] = useState(50);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const [filters, setFilters] = useState<Filters>(emptyFilters);
  const [applied, setApplied] = useState<Filters>(emptyFilters);

  const [detail, setDetail] = useState<DiagnosticErrorLog | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [redirectOpen, setRedirectOpen] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [clearOpen, setClearOpen] = useState(false);
  const [clearDays, setClearDays] = useState(30);
  const [clearing, setClearing] = useState(false);

  // The list and the export must send the exact same filter, otherwise the file
  // the operator downloads is not the view they were looking at.
  const buildParams = () => {
    // datetime-local has minute precision, so "to 12:30" means the end of that
    // minute; without the extra 59.999s every record logged at 12:30 would be
    // filtered out.
    const fromDate = applied.from ? new Date(applied.from) : undefined;
    const toDate = applied.to ? new Date(applied.to) : undefined;
    const from = fromDate && !Number.isNaN(fromDate.getTime()) ? fromDate.toISOString() : undefined;
    const to =
      toDate && !Number.isNaN(toDate.getTime())
        ? new Date(applied.to.length === 16 ? toDate.getTime() + 59_999 : toDate.getTime()).toISOString()
        : undefined;

    // Non-numeric input used to become NaN, which the backend silently ignored:
    // the list and the exported file then contained everything while the operator
    // believed the filter was applied.
    const toPositiveInt = (value: string) => {
      const parsed = Number.parseInt(value, 10);
      return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
    };

    return {
      code: toPositiveInt(applied.code),
      level: applied.level || undefined,
      source: applied.source || undefined,
      keyword: applied.keyword.trim() || undefined,
      user_id: toPositiveInt(applied.userId),
      username: applied.username.trim() || undefined,
      email: applied.email.trim() || undefined,
      from,
      to,
    };
  };

  const load = () => {
    setLoading(true);
    setError("");
    dispatch(
      listDiagnosticErrors({
        ...buildParams(),
        page: page + 1,
        page_size: pageSize,
      }),
    )
      .then((resp) => {
        const list = resp?.items ?? [];
        const count = resp?.total ?? 0;
        setItems(list);
        setTotal(count);
        // Deleting the last rows of the last page leaves the operator on an
        // empty page; snap back so the table is never blank while data exists.
        if (list.length === 0 && count > 0 && page > 0) {
          setPage(0);
        }
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("diagnostics.loadFailed")))
      .finally(() => setLoading(false));
  };

  useEffect(load, [dispatch, page, pageSize, applied]);

  const applyFilters = () => {
    setPage(0);
    setApplied({ ...filters });
  };

  const resetFilters = () => {
    setPage(0);
    setFilters({ ...emptyFilters });
    setApplied({ ...emptyFilters });
  };

  const doExport = () => {
    setExporting(true);
    setError("");
    dispatch(exportDiagnosticErrors(buildParams()))
      .then((payload) => {
        if (!payload || !payload.items || payload.items.length === 0) {
          setNotice(t("diagnostics.exportEmpty"));
          return;
        }

        const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json;charset=utf-8" });
        const url = URL.createObjectURL(blob);
        const link = document.createElement("a");
        link.href = url;
        link.download = `error-logs-${new Date().toISOString().replace(/[:.]/g, "-")}.json`;
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
        // Revoking synchronously can cancel the download on some browsers.
        window.setTimeout(() => URL.revokeObjectURL(url), 1000);

        setNotice(
          payload.truncated
            ? t("diagnostics.exportedTruncated", { count: payload.items.length, total: payload.total })
            : t("diagnostics.exported", { count: payload.items.length }),
        );
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("diagnostics.exportFailed")))
      .finally(() => setExporting(false));
  };

  const openDetail = (item: DiagnosticErrorLog) => {
    // Show the list row immediately: it already carries the detail, so the dialog
    // stays useful even if the single-record endpoint fails (which is exactly the
    // situation this page is meant to debug).
    setDetail(item);
    setDetailLoading(true);
    setRedirectOpen(false);
    dispatch(getDiagnosticError(item.id))
      .then((resp) => {
        if (resp) {
          setDetail(resp);
        }
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("diagnostics.loadFailed")))
      .finally(() => setDetailLoading(false));
  };

  const closeDetail = () => {
    setDetail(null);
    setDetailLoading(false);
  };

  const removeOne = (id: number) => {
    dispatch(deleteDiagnosticErrors([id]))
      .then(load)
      .catch((e) => setError(e instanceof Error ? e.message : t("diagnostics.clearFailed")));
  };

  const runClear = () => {
    setClearing(true);
    dispatch(clearDiagnosticErrors(clearDays))
      .then(() => {
        setClearOpen(false);
        setPage(0);
        load();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("diagnostics.clearFailed")))
      .finally(() => setClearing(false));
  };

  const copyDetail = () => {
    if (!detail) {
      return;
    }
    const payload = [
      `${detail.created_at} [${detail.code}] ${detail.message}`,
      `${detail.method ?? ""} ${detail.path ?? ""}`,
      `user=${detail.user_id ?? 0} ip=${detail.ip ?? ""} correlation=${detail.correlation_id ?? ""}`,
      detail.detail ?? "",
      detail.stack ? `\n--- stack ---\n${detail.stack}` : "",
    ].join("\n");
    copyToClipboard(payload);
  };

  const columnCount = isNarrow ? 5 : 7;
  const level = (detail?.level ?? "error") as Level;
  // "Set redirect" only makes sense for a missing web route. A WebDAV/FTP
  // path is a user's file tree, not something a URL rewrite can fix, so the
  // protocol sources are excluded even though they also log 404.
  const canRedirect =
    !!detail && detail.code === 404 && !!detail.path && !protocolLabel(detail.source);

  return (
    <PageContainer>
      <Container maxWidth="xl">
        <PageHeader
          title={t("diagnostics.title")}
          loading={tab === 0 ? loading : false}
          onRefresh={tab === 0 ? load : undefined}
          secondaryAction={
            <Button
              color="error"
              variant="outlined"
              size="small"
              startIcon={<DeleteOutline />}
              onClick={() => setClearOpen(true)}
            >
              {t("diagnostics.clear")}
            </Button>
          }
        />

        <Tabs
          value={tab}
          onChange={(_, value) => setTab(value)}
          sx={{ mb: 2, borderBottom: 1, borderColor: "divider" }}
        >
          <Tab label={t("diagnostics.tabLogs")} />
          <Tab label={t("diagnostics.tabNotFound")} />
        </Tabs>

        {tab === 0 ? (
          <Stack spacing={2}>
            <Alert severity="info" variant="outlined" sx={{ py: 0.25 }}>
              {t("diagnostics.hint")}
            </Alert>

            {/* Every field is full-width on phones and sized on larger screens.
                Fixed pixel widths overflowed the viewport on a 360px device and
                pushed the action buttons out of reach. */}
            <Stack direction="row" spacing={1.5} useFlexGap flexWrap="wrap" alignItems="center">
              <TextField
                size="small"
                type="number"
                label={t("diagnostics.code")}
                value={filters.code}
                onChange={(e) => setFilters((prev) => ({ ...prev, code: e.target.value }))}
                slotProps={{ htmlInput: { min: 1, step: 1 } }}
                sx={fieldSx}
              />
              <TextField
                select
                size="small"
                label={t("diagnostics.level")}
                value={filters.level}
                onChange={(e) => setFilters((prev) => ({ ...prev, level: e.target.value }))}
                sx={fieldSx}
              >
                <MenuItem value="">{t("diagnostics.allLevels")}</MenuItem>
                <MenuItem value="error">{t("diagnostics.levelError")}</MenuItem>
                <MenuItem value="warning">{t("diagnostics.levelWarning")}</MenuItem>
                <MenuItem value="panic">{t("diagnostics.levelPanic")}</MenuItem>
              </TextField>
              <TextField
                select
                size="small"
                label={t("diagnostics.source")}
                value={filters.source}
                onChange={(e) => setFilters((prev) => ({ ...prev, source: e.target.value }))}
                sx={fieldSx}
              >
                <MenuItem value="">{t("diagnostics.allSources")}</MenuItem>
                <MenuItem value="webdav">{t("diagnostics.sourceWebdav")}</MenuItem>
                <MenuItem value="ftp">{t("diagnostics.sourceFtp")}</MenuItem>
                <MenuItem value="http">{t("diagnostics.sourceHttp")}</MenuItem>
                <MenuItem value="logger">{t("diagnostics.sourceLogger")}</MenuItem>
                <MenuItem value="panic">{t("diagnostics.sourcePanic")}</MenuItem>
                <MenuItem value="extract">{t("diagnostics.sourceExtract")}</MenuItem>
              </TextField>
              <TextField
                size="small"
                type="datetime-local"
                label={t("diagnostics.from")}
                InputLabelProps={{ shrink: true }}
                value={filters.from}
                onChange={(e) => setFilters((prev) => ({ ...prev, from: e.target.value }))}
                sx={dateFieldSx}
              />
              <TextField
                size="small"
                type="datetime-local"
                label={t("diagnostics.to")}
                InputLabelProps={{ shrink: true }}
                value={filters.to}
                onChange={(e) => setFilters((prev) => ({ ...prev, to: e.target.value }))}
                sx={dateFieldSx}
              />
              <TextField
                size="small"
                type="number"
                label={t("diagnostics.userId")}
                value={filters.userId}
                onChange={(e) => setFilters((prev) => ({ ...prev, userId: e.target.value }))}
                slotProps={{ htmlInput: { min: 1, step: 1 } }}
                sx={fieldSx}
              />
              <TextField
                size="small"
                label={t("diagnostics.username")}
                value={filters.username}
                onChange={(e) => setFilters((prev) => ({ ...prev, username: e.target.value }))}
                sx={wideFieldSx}
              />
              <TextField
                size="small"
                label={t("diagnostics.email")}
                value={filters.email}
                onChange={(e) => setFilters((prev) => ({ ...prev, email: e.target.value }))}
                sx={wideFieldSx}
              />
              <TextField
                size="small"
                label={t("diagnostics.keyword")}
                value={filters.keyword}
                onChange={(e) => setFilters((prev) => ({ ...prev, keyword: e.target.value }))}
                sx={wideFieldSx}
              />
              <Button variant="contained" disableElevation onClick={applyFilters}>
                {t("diagnostics.apply")}
              </Button>
              <Button onClick={resetFilters}>{t("diagnostics.reset")}</Button>
              <Button
                variant="outlined"
                startIcon={<Download />}
                onClick={doExport}
                disabled={exporting || total === 0}
              >
                {t("diagnostics.exportJson")}
              </Button>
            </Stack>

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
                {/* tableLayout: fixed is what keeps long paths and stack traces
                    from widening the columns. Without it the browser sizes each
                    column to its widest cell, so one 4 KB error message pushes
                    the table past the viewport and the row heights grow with it.
                    minWidth gives narrow screens a horizontal scroll instead of
                    squeezing the message column to a few characters. */}
                <Table size="small" sx={{ tableLayout: "fixed", minWidth: isNarrow ? 480 : 760 }}>
                  <TableHead>
                    <TableRow sx={{ "& th": { bgcolor: "action.hover", fontWeight: 600, py: 1.25 } }}>
                      <TableCell sx={{ width: { xs: 96, sm: 150 }, whiteSpace: "nowrap" }}>
                        {t("diagnostics.time")}
                      </TableCell>
                      <TableCell sx={{ width: { xs: 68, sm: 88 } }}>{t("diagnostics.level")}</TableCell>
                      <TableCell sx={{ width: { xs: 64, sm: 88 } }}>{t("diagnostics.code")}</TableCell>
                      <TableCell>{t("diagnostics.message")}</TableCell>
                      {!isNarrow && <TableCell sx={{ width: 220 }}>{t("diagnostics.path")}</TableCell>}
                      {!isNarrow && (
                        <TableCell sx={{ width: 72 }} align="right">
                          {t("diagnostics.user")}
                        </TableCell>
                      )}
                      <TableCell sx={{ width: 52 }} align="right">
                        {t("diagnostics.actions")}
                      </TableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {loading ? (
                      <TableRow>
                        <TableCell colSpan={columnCount} align="center" sx={{ py: 8 }}>
                          <CircularProgress size={24} />
                        </TableCell>
                      </TableRow>
                    ) : items.length === 0 ? (
                      <TableRow>
                        <TableCell colSpan={columnCount} align="center" sx={{ py: 8 }}>
                          <Typography variant="body2" color="text.secondary">
                            {t("diagnostics.empty")}
                          </Typography>
                        </TableCell>
                      </TableRow>
                    ) : (
                      items.map((item) => (
                        <TableRow
                          key={item.id}
                          hover
                          sx={{ cursor: "pointer", "&:last-child td": { borderBottom: 0 } }}
                          onClick={() => openDetail(item)}
                        >
                          <TableCell sx={{ whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" }}>
                            <Typography variant="body2" fontFamily="monospace" color="text.secondary" noWrap>
                              {formatDiagnosticTime(item.created_at)}
                            </Typography>
                          </TableCell>
                          <TableCell>
                            <Chip
                              size="small"
                              color={levelColor(item.level)}
                              variant={item.level === "panic" ? "filled" : "outlined"}
                              label={t(levelLabelKey(item.level))}
                            />
                          </TableCell>
                          <TableCell sx={{ overflow: "hidden" }}>
                            <Typography variant="body2" fontFamily="monospace" noWrap>
                              {item.code}
                            </Typography>
                            {protocolLabel(item.source) && (
                              <Typography variant="caption" color="text.secondary" display="block" noWrap>
                                {protocolLabel(item.source)}
                              </Typography>
                            )}
                          </TableCell>
                          <TableCell sx={{ maxWidth: 0 }}>
                            <Typography variant="body2" noWrap title={item.message}>
                              {item.message || "-"}
                            </Typography>
                          </TableCell>
                          {!isNarrow && (
                            <TableCell sx={{ maxWidth: 0 }}>
                              <Typography
                                variant="body2"
                                noWrap
                                fontFamily="monospace"
                                color="text.secondary"
                                title={`${item.method ?? ""} ${item.path ?? ""}`}
                              >
                                {`${item.method ?? ""} ${item.path ?? ""}`.trim() || "-"}
                              </Typography>
                            </TableCell>
                          )}
                          {!isNarrow && (
                            <TableCell align="right">
                              <Typography variant="body2" color="text.secondary">
                                {item.user_id || "-"}
                              </Typography>
                            </TableCell>
                          )}
                          <TableCell align="right" onClick={(e) => e.stopPropagation()}>
                            <Tooltip title={t("diagnostics.delete")}>
                              <IconButton size="small" onClick={() => removeOne(item.id)}>
                                <DeleteOutline fontSize="small" />
                              </IconButton>
                            </Tooltip>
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
                  // On a phone the toolbar's four blocks do not fit: drop the
                  // "rows per page" selector (the page size stays at its default)
                  // and keep the pager reachable instead of clipping it.
                  sx={{
                    ".MuiTablePagination-toolbar": { minHeight: 48, pl: { xs: 1, sm: 2 }, flexWrap: "wrap" },
                    ".MuiTablePagination-selectLabel, .MuiTablePagination-input": {
                      display: { xs: "none", sm: "block" },
                    },
                    ".MuiTablePagination-spacer": { display: { xs: "none", sm: "block" } },
                  }}
                />
              </Box>
            </Box>
          </Stack>
        ) : (
          <NotFoundStats />
        )}
      </Container>

      <Dialog open={!!detail || detailLoading} onClose={closeDetail} fullWidth maxWidth="md">
        <DialogTitle sx={{ display: "flex", alignItems: "center", gap: 1, pr: 2, flexWrap: "wrap" }}>
          <Box component="span" sx={{ flexGrow: 1, minWidth: 0 }}>
            {t("diagnostics.detailTitle")}
          </Box>
          {detail && (
            <>
              <Chip
                size="small"
                color={levelColor(level)}
                variant={level === "panic" ? "filled" : "outlined"}
                label={t(levelLabelKey(level))}
                sx={{ flexShrink: 0 }}
              />
              <Chip size="small" variant="outlined" label={detail.code} sx={{ flexShrink: 0 }} />
            </>
          )}
        </DialogTitle>
        <DialogContent dividers>
          {detailLoading && !detail ? (
            <Box sx={{ py: 8, textAlign: "center" }}>
              <CircularProgress size={24} />
            </Box>
          ) : detail ? (
            <Stack spacing={2}>
              <Typography variant="subtitle1" fontWeight={600} sx={{ wordBreak: "break-word" }}>
                {detail.message || "-"}
              </Typography>

              <Box
                sx={{
                  display: "grid",
                  gap: 1,
                  gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))" },
                }}
              >
                <Stack spacing={0.25}>
                  <Typography variant="caption" color="text.secondary">
                    {t("diagnostics.time")}
                  </Typography>
                  <Typography variant="body2" fontFamily="monospace">
                    {formatDiagnosticTime(detail.created_at)}
                  </Typography>
                </Stack>
                <Stack spacing={0.25}>
                  <Typography variant="caption" color="text.secondary">
                    {t("diagnostics.user")}
                  </Typography>
                  {detail.user_id ? (
                    detail.user_email ? (
                      // Jump straight to the matching account: the user list reads
                      // the email query parameter and starts filtered by it.
                      <Link
                        component={RouterLink}
                        to={`/admin/user?email=${encodeURIComponent(detail.user_email)}`}
                        variant="body2"
                        underline="hover"
                        sx={{ width: "fit-content" }}
                      >
                        {detail.user_id}
                      </Link>
                    ) : (
                      <Typography variant="body2">{detail.user_id}</Typography>
                    )
                  ) : (
                    <Typography variant="body2">-</Typography>
                  )}
                  {(detail.user_nick || detail.user_email) && (
                    <Typography variant="caption" color="text.secondary" sx={{ wordBreak: "break-all" }}>
                      {[detail.user_nick, detail.user_email].filter(Boolean).join(" · ")}
                    </Typography>
                  )}
                </Stack>
                <Stack spacing={0.25} sx={{ gridColumn: { sm: "span 2" } }}>
                  <Typography variant="caption" color="text.secondary">
                    {t("diagnostics.path")}
                  </Typography>
                  <Typography variant="body2" fontFamily="monospace" sx={{ wordBreak: "break-all" }}>
                    {`${detail.method ?? ""} ${detail.path ?? ""}`.trim() || "-"}
                  </Typography>
                </Stack>
                <Stack spacing={0.25}>
                  <Typography variant="caption" color="text.secondary">
                    IP
                  </Typography>
                  <Typography variant="body2" fontFamily="monospace">
                    {detail.ip || "-"}
                  </Typography>
                </Stack>
                <Stack spacing={0.25}>
                  <Typography variant="caption" color="text.secondary">
                    correlation
                  </Typography>
                  <Typography variant="body2" fontFamily="monospace" noWrap title={detail.correlation_id}>
                    {detail.correlation_id || "-"}
                  </Typography>
                </Stack>
                {detail.query && (
                  <Stack spacing={0.25} sx={{ gridColumn: { sm: "span 2" } }}>
                    <Typography variant="caption" color="text.secondary">
                      {t("diagnostics.query")}
                    </Typography>
                    <Typography variant="body2" fontFamily="monospace" sx={{ wordBreak: "break-all" }}>
                      {detail.query}
                    </Typography>
                  </Stack>
                )}
                {detail.user_agent && (
                  <Stack spacing={0.25} sx={{ gridColumn: { sm: "span 2" } }}>
                    <Typography variant="caption" color="text.secondary">
                      User-Agent
                    </Typography>
                    <Typography variant="body2" color="text.secondary" sx={{ wordBreak: "break-all" }}>
                      {detail.user_agent}
                    </Typography>
                  </Stack>
                )}
              </Box>

              <Divider />

              <Box
                component="pre"
                sx={{
                  m: 0,
                  p: 2,
                  bgcolor: "action.hover",
                  borderRadius: 1,
                  fontFamily: "monospace",
                  fontSize: 12.5,
                  lineHeight: 1.6,
                  whiteSpace: "pre-wrap",
                  wordBreak: "break-word",
                  maxHeight: 400,
                  overflow: "auto",
                }}
              >
                {detail.detail || detail.stack || t("diagnostics.noDetail")}
              </Box>
            </Stack>
          ) : null}
        </DialogContent>
        <DialogActions>
          {canRedirect && (
            <Button startIcon={<SettingsEthernet />} onClick={() => setRedirectOpen(true)}>
              {t("diagnostics.setRedirect")}
            </Button>
          )}
          <Button startIcon={<ContentCopy />} onClick={copyDetail} disabled={!detail}>
            {t("diagnostics.copy")}
          </Button>
          <Button variant="contained" disableElevation onClick={closeDetail}>
            {t("diagnostics.close")}
          </Button>
        </DialogActions>
      </Dialog>

      <RedirectDialog
        open={redirectOpen}
        sources={detail?.path ? [detail.path] : []}
        onClose={() => setRedirectOpen(false)}
        onSaved={(saved) => {
          setNotice(t("diagnostics.redirectSaved", { count: saved }));
          setRedirectOpen(false);
        }}
      />

      <Dialog open={clearOpen} onClose={() => setClearOpen(false)}>
        <DialogTitle>{t("diagnostics.clear")}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 1 }}>
            <Typography variant="body2">{t("diagnostics.clearHint")}</Typography>
            <TextField
              select
              size="small"
              label={t("diagnostics.days")}
              value={String(clearDays)}
              onChange={(e) => setClearDays(Number(e.target.value))}
            >
              {dayOptions.map((d) => (
                <MenuItem key={d} value={String(d)}>
                  {d === 0 ? t("diagnostics.clearAll") : t("diagnostics.clearBefore", { days: d })}
                </MenuItem>
              ))}
            </TextField>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setClearOpen(false)}>{t("diagnostics.close")}</Button>
          <Button color="error" variant="contained" disabled={clearing} onClick={runClear}>
            {t("diagnostics.confirmClear")}
          </Button>
        </DialogActions>
      </Dialog>
    </PageContainer>
  );
};

export default ErrorLogs;
