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
} from "@mui/material";
import { ContentCopy, DeleteOutline, Refresh } from "@mui/icons-material";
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

const ErrorLogs = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");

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

  return (
    <PageContainer>
      <Container maxWidth="xl">
        <PageHeader title={t("diagnostics.title")} />
        <Stack spacing={2}>
          <Alert severity="info">{t("diagnostics.hint")}</Alert>

          <Stack direction="row" spacing={2} alignItems="center" flexWrap="wrap">
            <TextField
              size="small"
              label={t("diagnostics.code")}
              value={filters.code}
              onChange={(e) => setFilters((prev) => ({ ...prev, code: e.target.value }))}
              sx={{ width: 140 }}
            />
            <TextField
              select
              size="small"
              label={t("diagnostics.level")}
              value={filters.level}
              onChange={(e) => setFilters((prev) => ({ ...prev, level: e.target.value }))}
              sx={{ width: 150 }}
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
              sx={{ minWidth: 240 }}
            />
            <TextField
              select
              size="small"
              label={t("diagnostics.days")}
              value={String(filters.days)}
              onChange={(e) => setFilters((prev) => ({ ...prev, days: Number(e.target.value) }))}
              sx={{ width: 160 }}
            >
              {dayOptions.map((d) => (
                <MenuItem key={d} value={String(d)}>
                  {d === 0 ? t("diagnostics.allDays") : t("diagnostics.lastDays", { days: d })}
                </MenuItem>
              ))}
            </TextField>
            <Button variant="contained" onClick={applyFilters}>
              {t("diagnostics.apply")}
            </Button>
            <Button onClick={resetFilters}>{t("diagnostics.reset")}</Button>
            <Box sx={{ flexGrow: 1 }} />
            <Tooltip title={t("diagnostics.refresh")}>
              <IconButton onClick={load}>
                <Refresh />
              </IconButton>
            </Tooltip>
            <Button color="error" variant="outlined" onClick={() => setClearOpen(true)}>
              {t("diagnostics.clear")}
            </Button>
          </Stack>

          {error && <Alert severity="error">{error}</Alert>}

          <TableContainer sx={{ border: 1, borderColor: "divider", borderRadius: 2 }}>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell width={170}>{t("diagnostics.time")}</TableCell>
                  <TableCell width={90}>{t("diagnostics.level")}</TableCell>
                  <TableCell width={110}>{t("diagnostics.code")}</TableCell>
                  <TableCell>{t("diagnostics.message")}</TableCell>
                  <TableCell width={260}>{t("diagnostics.path")}</TableCell>
                  <TableCell width={90}>{t("diagnostics.user")}</TableCell>
                  <TableCell width={90} align="right">
                    {t("diagnostics.actions")}
                  </TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {loading ? (
                  <TableRow>
                    <TableCell colSpan={7} align="center" sx={{ py: 6 }}>
                      <CircularProgress size={24} />
                    </TableCell>
                  </TableRow>
                ) : items.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={7} align="center" sx={{ py: 6 }}>
                      <Typography variant="body2" color="text.secondary">
                        {t("diagnostics.empty")}
                      </Typography>
                    </TableCell>
                  </TableRow>
                ) : (
                  items.map((item) => (
                    <TableRow key={item.id} hover sx={{ cursor: "pointer" }} onClick={() => openDetail(item)}>
                      <TableCell>
                        <Typography variant="inherit" noWrap>
                          {new Date(item.created_at).toLocaleString()}
                        </Typography>
                      </TableCell>
                      <TableCell>
                        <Chip
                          size="small"
                          color={item.level === "warning" ? "warning" : "error"}
                          label={t(
                            item.level === "warning"
                              ? "diagnostics.levelWarning"
                              : item.level === "panic"
                                ? "diagnostics.levelPanic"
                                : "diagnostics.levelError",
                          )}
                        />
                      </TableCell>
                      <TableCell>
                        <Chip size="small" variant="outlined" label={item.code} />
                      </TableCell>
                      <TableCell>
                        <Typography variant="inherit" noWrap title={item.message}>
                          {item.message || "-"}
                        </Typography>
                      </TableCell>
                      <TableCell>
                        <Typography variant="inherit" noWrap title={`${item.method ?? ""} ${item.path ?? ""}`}>
                          {`${item.method ?? ""} ${item.path ?? ""}`.trim() || "-"}
                        </Typography>
                      </TableCell>
                      <TableCell>{item.user_id || "-"}</TableCell>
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
          />
        </Stack>
      </Container>

      <Dialog open={!!detail || detailLoading} onClose={() => setDetail(null)} fullWidth maxWidth="md">
        <DialogTitle>{t("diagnostics.detailTitle")}</DialogTitle>
        <DialogContent dividers>
          {detailLoading ? (
            <Box sx={{ py: 6, textAlign: "center" }}>
              <CircularProgress size={24} />
            </Box>
          ) : detail ? (
            <Stack spacing={1.5}>
              <Stack direction="row" spacing={1} alignItems="center">
                <Chip size="small" color="error" label={detail.code} />
                <Typography variant="body1">{detail.message}</Typography>
              </Stack>
              <Divider />
              <Typography variant="body2" color="text.secondary">
                {`${detail.created_at} · ${detail.method ?? ""} ${detail.path ?? ""} · user ${
                  detail.user_id ?? 0
                } · ${detail.ip ?? "-"}`}
              </Typography>
              {detail.correlation_id && (
                <Typography variant="body2" color="text.secondary">
                  {`correlation: ${detail.correlation_id}`}
                </Typography>
              )}
              {detail.user_agent && (
                <Typography variant="body2" color="text.secondary" sx={{ wordBreak: "break-all" }}>
                  {detail.user_agent}
                </Typography>
              )}
              {detail.query && (
                <Typography variant="body2" color="text.secondary" sx={{ wordBreak: "break-all" }}>
                  {`${t("diagnostics.query")}: ${detail.query}`}
                </Typography>
              )}
              <Box
                component="pre"
                sx={{
                  m: 0,
                  p: 2,
                  bgcolor: "action.hover",
                  borderRadius: 1,
                  fontSize: 12,
                  whiteSpace: "pre-wrap",
                  wordBreak: "break-word",
                  maxHeight: 360,
                  overflow: "auto",
                }}
              >
                {detail.detail || detail.stack || t("diagnostics.noDetail")}
              </Box>
            </Stack>
          ) : null}
        </DialogContent>
        <DialogActions>
          <Button onClick={copyDetail}>{t("diagnostics.copy")}</Button>
          <Button onClick={() => setDetail(null)}>{t("diagnostics.close")}</Button>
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
