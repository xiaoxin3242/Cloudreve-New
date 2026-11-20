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
  MenuItem,
  Stack,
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
  useMediaQuery,
  useTheme,
} from "@mui/material";
import { ContentCopy, DeleteOutline } from "@mui/icons-material";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { copyToClipboard } from "../../../util/index.ts";
import PageContainer from "../../Pages/PageContainer.tsx";
import PageHeader from "../../Pages/PageHeader.tsx";
import {
  clearDiagnosticErrors,
  deleteDiagnosticErrors,
  DiagnosticErrorLog,
  getDiagnosticError,
  listDiagnosticErrors,
} from "../../../api/diagnostics.ts";

const dayOptions = [0, 1, 3, 7, 30];

const pad = (value: number) => value.toString().padStart(2, "0");

// The browser locale of an operator is not necessarily the locale of the site,
// and the ISO string is long enough to steal width from the message column.
const formatTime = (iso: string) => {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(
    date.getHours(),
  )}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
};

type Level = "error" | "warning" | "panic";

const levelColor = (level: string): "error" | "warning" => (level === "warning" ? "warning" : "error");

const levelLabelKey = (
  level: string,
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

  const [items, setItems] = useState<DiagnosticErrorLog[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(0);
  const [pageSize, setPageSize] = useState(50);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const [filters, setFilters] = useState({ code: "", level: "", keyword: "", days: 0 });
  const [applied, setApplied] = useState({ code: "", level: "", keyword: "", days: 0 });

  const [detail, setDetail] = useState<DiagnosticErrorLog | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [clearOpen, setClearOpen] = useState(false);
  const [clearDays, setClearDays] = useState(30);
  const [clearing, setClearing] = useState(false);

  const load = () => {
    setLoading(true);
    setError("");
    dispatch(
      listDiagnosticErrors({
        page: page + 1,
        page_size: pageSize,
        code: applied.code ? Number(applied.code) : undefined,
        level: applied.level || undefined,
        keyword: applied.keyword || undefined,
        days: applied.days > 0 ? applied.days : undefined,
      }),
    )
      .then((resp) => {
        setItems(resp?.items ?? []);
        setTotal(resp?.total ?? 0);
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
    setFilters({ code: "", level: "", keyword: "", days: 0 });
    setApplied({ code: "", level: "", keyword: "", days: 0 });
  };

  const openDetail = (item: DiagnosticErrorLog) => {
    // Show the list row immediately: it already carries the detail, so the dialog
    // stays useful even if the single-record endpoint fails (which is exactly the
    // situation this page is meant to debug).
    setDetail(item);
    setDetailLoading(true);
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
    void copyToClipboard(payload).catch(() => undefined);
  };

  const columnCount = isNarrow ? 5 : 7;
  const level = (detail?.level ?? "error") as Level;

  return (
    <PageContainer>
      <Container maxWidth="xl">
        <PageHeader
          title={t("diagnostics.title")}
          loading={loading}
          onRefresh={load}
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

        <Stack spacing={2}>
          <Alert severity="info" variant="outlined" sx={{ py: 0.25 }}>
            {t("diagnostics.hint")}
          </Alert>

          <Stack direction="row" spacing={1.5} useFlexGap flexWrap="wrap" alignItems="center">
            <TextField
              size="small"
              label={t("diagnostics.code")}
              value={filters.code}
              onChange={(e) => setFilters((prev) => ({ ...prev, code: e.target.value }))}
              sx={{ width: 128 }}
            />
            <TextField
              select
              size="small"
              label={t("diagnostics.level")}
              value={filters.level}
              onChange={(e) => setFilters((prev) => ({ ...prev, level: e.target.value }))}
              sx={{ width: 132 }}
            >
              <MenuItem value="">{t("diagnostics.allLevels")}</MenuItem>
              <MenuItem value="error">{t("diagnostics.levelError")}</MenuItem>
              <MenuItem value="warning">{t("diagnostics.levelWarning")}</MenuItem>
              <MenuItem value="panic">{t("diagnostics.levelPanic")}</MenuItem>
            </TextField>
            <TextField
              size="small"
              label={t("diagnostics.keyword")}
              value={filters.keyword}
              onChange={(e) => setFilters((prev) => ({ ...prev, keyword: e.target.value }))}
              sx={{ width: { xs: "100%", sm: 240 } }}
            />
            <TextField
              select
              size="small"
              label={t("diagnostics.days")}
              value={String(filters.days)}
              onChange={(e) => setFilters((prev) => ({ ...prev, days: Number(e.target.value) }))}
              sx={{ width: 152 }}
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
          </Stack>

          {error && (
            <Alert severity="error" onClose={() => setError("")}>
              {error}
            </Alert>
          )}

          <Box sx={{ border: 1, borderColor: "divider", borderRadius: 2, overflow: "hidden" }}>
            <TableContainer>
              <Table size="small">
                <TableHead>
                  <TableRow sx={{ "& th": { bgcolor: "action.hover", fontWeight: 600, py: 1.25 } }}>
                    <TableCell sx={{ width: 172, whiteSpace: "nowrap" }}>{t("diagnostics.time")}</TableCell>
                    <TableCell sx={{ width: 96 }}>{t("diagnostics.level")}</TableCell>
                    <TableCell sx={{ width: 104 }}>{t("diagnostics.code")}</TableCell>
                    <TableCell>{t("diagnostics.message")}</TableCell>
                    {!isNarrow && <TableCell sx={{ width: 280 }}>{t("diagnostics.path")}</TableCell>}
                    {!isNarrow && (
                      <TableCell sx={{ width: 88 }} align="right">
                        {t("diagnostics.user")}
                      </TableCell>
                    )}
                    <TableCell sx={{ width: 64 }} align="right">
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
                        <TableCell sx={{ whiteSpace: "nowrap" }}>
                          <Typography variant="body2" fontFamily="monospace" color="text.secondary">
                            {formatTime(item.created_at)}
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
                        <TableCell>
                          <Typography variant="body2" fontFamily="monospace">
                            {item.code}
                          </Typography>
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
            <Box sx={{ display: "flex", justifyContent: "flex-end" }}>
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
                sx={{ ".MuiTablePagination-toolbar": { minHeight: 48, pl: 2 } }}
              />
            </Box>
          </Box>
        </Stack>
      </Container>

      <Dialog open={!!detail || detailLoading} onClose={closeDetail} fullWidth maxWidth="md">
        <DialogTitle sx={{ display: "flex", alignItems: "center", gap: 1, pr: 2 }}>
          <Box component="span" sx={{ flexGrow: 1 }}>
            {t("diagnostics.detailTitle")}
          </Box>
          {detail && (
            <>
              <Chip
                size="small"
                color={levelColor(level)}
                variant={level === "panic" ? "filled" : "outlined"}
                label={t(levelLabelKey(level))}
              />
              <Chip size="small" variant="outlined" label={detail.code} />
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
                    {formatTime(detail.created_at)}
                  </Typography>
                </Stack>
                <Stack spacing={0.25}>
                  <Typography variant="caption" color="text.secondary">
                    {t("diagnostics.user")}
                  </Typography>
                  <Typography variant="body2">{detail.user_id || "-"}</Typography>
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
          <Button startIcon={<ContentCopy />} onClick={copyDetail} disabled={!detail}>
            {t("diagnostics.copy")}
          </Button>
          <Button variant="contained" disableElevation onClick={closeDetail}>
            {t("diagnostics.close")}
          </Button>
        </DialogActions>
      </Dialog>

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
