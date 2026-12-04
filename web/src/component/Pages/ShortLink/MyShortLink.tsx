import {
  Alert,
  Box,
  Button,
  Container,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  IconButton,
  InputLabel,
  LinearProgress,
  MenuItem,
  Select,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tab,
  Tabs,
  TextField,
  Tooltip,
  Typography,
  useMediaQuery,
  useTheme,
} from "@mui/material";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  deleteFileShortLink,
  getShortLinkPolicy,
  listMyShortLinks,
  ShortLink,
  updateFileShortLink,
} from "../../../api/shortlink.ts";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { copyToClipboard } from "../../../util";
import { isShortLinkExpired, isShortLinkLimited } from "../../../util/shortlink.ts";
import { selectPath } from "../../../redux/thunks/dialog.ts";
import TablePagination from "../../Admin/Common/TablePagination";
import { StyledTableContainerPaper } from "../../Common/StyledComponents";
import PageContainer from "../PageContainer";
import ShortLinkStatsPanel from "../../ShortLink/ShortLinkStatsPanel";
import ShortLinkBlockManager from "../../ShortLink/ShortLinkBlockManager";
import ShortLinkDetailDialog from "../../Admin/ShortLink/ShortLinkDetailDialog";
import TimeBadge from "../../Common/TimeBadge";
import CopyOutlined from "../../Icons/CopyOutlined";
import DataHistogram from "../../Icons/DataHistogram";
import Delete from "../../Icons/Delete";
import Edit from "../../Icons/Edit";
import FileIcon from "../../FileManager/Explorer/FileIcon";
import { FileType } from "../../../api/explorer.ts";

const MyShortLink = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("application");
  const theme = useTheme();
  const isNarrow = useMediaQuery(theme.breakpoints.down("md"));
  const shortlinkEnabled = useAppSelector((state) => state.siteConfig.basic.config.shortlink_enabled);

  const [items, setItems] = useState<ShortLink[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [keyword, setKeyword] = useState("");
  const [status, setStatus] = useState("");
  const [applied, setApplied] = useState({ keyword: "", status: "" });
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [deleteTarget, setDeleteTarget] = useState<ShortLink | null>(null);
  const [busy, setBusy] = useState(false);
  // The page hosts two tabs: the link list and the block management.
  const [pageTab, setPageTab] = useState(0);
  // The block tab only exists while the admin enables user blocking.
  const [blockEnabled, setBlockEnabled] = useState(false);
  useEffect(() => {
    dispatch(getShortLinkPolicy())
      .then((res) => setBlockEnabled(res?.block_user === true))
      .catch(() => undefined);
  }, [dispatch]);
  const [visitRange, setVisitRange] = useState("7d");
  const [statsTarget, setStatsTarget] = useState<ShortLink | null>(null);
  const [statsTab, setStatsTab] = useState(0);
  const [collectVisits, setCollectVisits] = useState(true);
  const loadSeq = useRef(0);

  const load = useCallback(() => {
    // Changing the window fires a new request while the previous one may still
    // be in flight; only the newest answer may update the table.
    const seq = ++loadSeq.current;
    setLoading(true);
    setError("");
    dispatch(
      listMyShortLinks({
        page,
        page_size: pageSize,
        keyword: applied.keyword.trim() || undefined,
        status: applied.status || undefined,
        visit_range: visitRange,
      }),
    )
      .then((res) => {
        if (seq !== loadSeq.current) return;
        const list = res?.items ?? [];
        const count = res?.total ?? 0;
        setItems(list);
        // Keep the open detail dialog in sync: the row it was opened from may
        // have just been renamed or re-targeted.
        setStatsTarget((prev) => (prev ? list.find((item) => item.id === prev.id) ?? prev : prev));
        setTotal(count);
        setCollectVisits(res?.collect_visits ?? true);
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
  }, [dispatch, page, pageSize, applied, visitRange, t]);

  useEffect(load, [load]);

  const toggleEnabled = (link: ShortLink) => {
    setBusy(true);
    dispatch(updateFileShortLink(link.id, { enabled: !link.enabled }))
      .then(() => {
        setItems((prev) => prev.map((item) => (item.id === link.id ? { ...item, enabled: !link.enabled } : item)));
      })
      .catch((e) => {
        setError(e instanceof Error ? e.message : t("shortlink.actionFailed"));
        // The switch already shows the new state; reload the row so a rejected
        // change does not stay visible as if it had succeeded.
        load();
      })
      .finally(() => setBusy(false));
  };

  const remove = () => {
    if (!deleteTarget || busy) return;
    const target = deleteTarget;
    setDeleteTarget(null);
    setBusy(true);
    dispatch(deleteFileShortLink(target.id))
      .then(() => {
        setNotice(t("shortlink.deleted"));
        load();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const rangeLabel = t(
    visitRange === "24h" ? "shortlink.range24h" : visitRange === "31d" ? "shortlink.range31d" : "shortlink.range7d",
  );

  return (
    <PageContainer>
      <Container maxWidth="lg">
        <Typography variant="h4" fontWeight={600}>
          {t("shortlink.title")}
        </Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 4 }}>
          {t("shortlink.description")}
        </Typography>

        {/* Direct URL visits still land here; the module switch hides the page
        content instead of leaving a working-looking but failing page. */}
        {shortlinkEnabled === false ? (
          <Alert severity="warning">{t("shortlink.moduleDisabled")}</Alert>
        ) : (
          <>
            <Tabs value={pageTab} onChange={(_e, value) => setPageTab(value)} sx={{ mb: 2 }}>
              <Tab label={t("shortlink.pageTabLinks")} />
              {blockEnabled && <Tab label={t("shortlink.pageTabBlocks")} />}
            </Tabs>
            {pageTab === 1 && blockEnabled && <ShortLinkBlockManager admin={false} />}
            {pageTab === 0 && (
              <>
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
              label={t("shortlink.searchPlaceholder")}
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  setPage(1);
                  setApplied({ ...applied, keyword });
                }
              }}
              sx={{ flex: 1 }}
            />
            <FormControl size="small" sx={{ minWidth: { xs: "100%", sm: 160 } }}>
              <InputLabel>{t("shortlink.status")}</InputLabel>
              <Select
                label={t("shortlink.status")}
                value={status}
                onChange={(e) => {
                  const value = String(e.target.value);
                  setStatus(value);
                  setPage(1);
                  setApplied({ ...applied, status: value });
                }}
              >
                <MenuItem value="">{t("shortlink.statusAll")}</MenuItem>
                <MenuItem value="enabled">{t("shortlink.statusEnabled")}</MenuItem>
                <MenuItem value="disabled">{t("shortlink.statusDisabled")}</MenuItem>
                <MenuItem value="invalid">{t("shortlink.statusInvalid")}</MenuItem>
              </Select>
            </FormControl>
            <FormControl size="small" sx={{ minWidth: { xs: "100%", sm: 160 } }}>
              <InputLabel>{t("shortlink.visitRange")}</InputLabel>
              <Select
                label={t("shortlink.visitRange")}
                value={visitRange}
                onChange={(e) => {
                  setVisitRange(String(e.target.value));
                  setPage(1);
                }}
              >
                <MenuItem value="24h">{t("shortlink.range24h")}</MenuItem>
                <MenuItem value="7d">{t("shortlink.range7d")}</MenuItem>
                <MenuItem value="31d">{t("shortlink.range31d")}</MenuItem>
              </Select>
            </FormControl>
            <Button
              variant="contained"
              size="small"
              onClick={() => {
                setPage(1);
                setApplied({ keyword, status });
              }}
              sx={{ width: { xs: "100%", sm: "auto" } }}
            >
              {t("shortlink.apply")}
            </Button>
          </Stack>
        </Box>

        {!collectVisits && (
          <Alert severity="warning" sx={{ mb: 2 }}>
            {t("shortlink.statsUnavailable")}
          </Alert>
        )}

        {loading && <LinearProgress sx={{ mb: 1 }} />}

        <TableContainer component={StyledTableContainerPaper} sx={{ mt: 2 }}>
          {/* minWidth alone was a no-op: without fixed layout the browser still
              sized columns to their widest cell, so one long file path widened
              the table and pushed the action column off-screen. Explicit widths
              are required alongside it — fixed layout otherwise splits the
              available width evenly and starves the link column.

              The action column is a fixed pixel width rather than a percentage:
              it holds a count of icon buttons (3 wide, 2 narrow) that does not
              scale with the table, so a percentage clipped the delete button as
              soon as the table was near its minWidth. */}
          <Table size="small" stickyHeader sx={{ width: "100%", minWidth: isNarrow ? 400 : 900, tableLayout: "fixed" }}>
            <TableHead>
              <TableRow>
                <TableCell sx={{ whiteSpace: "nowrap", width: isNarrow ? "34%" : "24%" }}>
                  {t("shortlink.colLink")}
                </TableCell>
                {!isNarrow && (
                  <TableCell sx={{ whiteSpace: "nowrap", width: "24%" }}>{t("shortlink.colFile")}</TableCell>
                )}
                <TableCell sx={{ whiteSpace: "nowrap", width: isNarrow ? "18%" : "9%" }}>
                  {t("shortlink.colStatus")}
                </TableCell>
                <TableCell sx={{ whiteSpace: "nowrap", width: isNarrow ? "18%" : "11%" }}>
                  {isNarrow ? t("shortlink.colHits") : t("shortlink.visitsWindow", { range: rangeLabel })}
                </TableCell>
                {!isNarrow && (
                  <TableCell sx={{ whiteSpace: "nowrap", width: "13%" }}>{t("shortlink.colCreated")}</TableCell>
                )}
                <TableCell align="right" sx={{ whiteSpace: "nowrap", width: isNarrow ? 112 : 152 }}>
                  {t("shortlink.colActions")}
                </TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {items.map((link) => (
                <TableRow
                  key={link.id}
                  hover
                  onClick={() => {
                    setStatsTarget(link);
                    setStatsTab(0);
                  }}
                  sx={{ cursor: "pointer" }}
                >
                  <TableCell>
                    <Stack direction="row" alignItems="center" spacing={0.5}>
                      <Box sx={{ minWidth: 0 }}>
                        <Typography
                          variant="body2"
                          sx={{ fontFamily: "monospace", maxWidth: 300 }}
                          noWrap
                        >
                          /{link.slug}
                        </Typography>
                        {/* Same shape as the admin list: the full address under
                        the short code, so copying the deep URL is obvious. */}
                        <Typography
                          variant="caption"
                          color="text.secondary"
                          noWrap
                          sx={{ display: "block", maxWidth: 300 }}
                        >
                          {link.url}
                        </Typography>
                        {isNarrow && (
                          <Typography
                            variant="caption"
                            color="primary.main"
                            noWrap
                            sx={{ display: "block", cursor: "pointer" }}
                            onClick={(e) => {
                              e.stopPropagation();
                              setStatsTarget(link);
                              setStatsTab(2);
                            }}
                          >
                            {link.file_name_live || link.file_name || "-"}
                            {link.remark ? ` · ${link.remark}` : ""}
                          </Typography>
                        )}
                      </Box>
                      <Tooltip title={t("shortlink.copy")}>
                        <Button
                          size="small"
                          sx={{ minWidth: 0, px: 0.5 }}
                          onClick={(e) => {
                            e.stopPropagation();
                            copyToClipboard(link.url);
                          }}
                        >
                          <CopyOutlined fontSize="small" />
                        </Button>
                      </Tooltip>
                    </Stack>
                  </TableCell>
                  {!isNarrow && (
                    <TableCell
                      onClick={(e) => {
                        e.stopPropagation();
                        setStatsTarget(link);
                        setStatsTab(2);
                      }}
                      sx={{ cursor: "pointer" }}
                    >
                      <Stack
                        direction="row"
                        alignItems="center"
                        spacing={0.75}
                        sx={{ minWidth: 0, maxWidth: 280 }}
                      >
                        {/* Target kind at a glance, mirroring the admin list:
                        folder links render the folder icon. Capped width keeps
                        long names from stretching the column. */}
                        <FileIcon
                          file={{
                            type: (link.file_type ?? 0) === 1 ? FileType.folder : FileType.file,
                            name: link.file_name_live || link.file_name || "",
                          }}
                          iconProps={{ fontSize: "small" }}
                          sx={{ flexShrink: 0 }}
                        />
                        <Typography variant="body2" color="primary.main" noWrap sx={{ minWidth: 0 }}>
                          {link.file_name_live || link.file_name || "-"}
                        </Typography>
                      </Stack>
                      {link.remark && (
                        <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
                          {link.remark}
                        </Typography>
                      )}
                      {/* The file owner can differ from the creator (an admin
                      may create a link for someone else's file): spell it out
                      so such rows are recognizable at a glance. */}
                      {link.owner_id !== link.created_by && (
                        <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
                          {t("shortlink.fileOwnedBy", {
                            owner: link.owner_nick || `#${link.owner_id}`,
                          })}
                        </Typography>
                      )}
                    </TableCell>
                  )}
                  <TableCell onClick={(e) => e.stopPropagation()}>
                    <Stack direction="row" alignItems="center" spacing={0.5}>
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
                        sx={{ whiteSpace: "nowrap", display: { xs: "none", sm: "block" } }}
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
                    {isNarrow ? (
                      <Typography variant="body2">{t("shortlink.visitsUnit", { count: link.hits })}</Typography>
                    ) : (
                      <Stack direction="row" spacing={0.75} alignItems="baseline">
                        <Typography variant="body2">
                          {t("shortlink.visitsUnit", { count: link.visits_window ?? 0 })}
                        </Typography>
                        <Typography variant="caption" color="text.secondary">
                          {t("shortlink.totalVisitsShort", { count: link.hits })}
                        </Typography>
                      </Stack>
                    )}
                  </TableCell>
                  {!isNarrow && (
                    <TableCell>
                      <TimeBadge datetime={link.created_at} variant="inherit" timeAgoThreshold={0} />
                    </TableCell>
                  )}
                  <TableCell align="right" onClick={(e) => e.stopPropagation()}>
                    {!isNarrow && (
                      <Tooltip title={t("shortlink.viewStats")}>
                        <IconButton
                          size="small"
                          sx={{ p: 1 }}
                          onClick={() => {
                            setStatsTarget(link);
                            setStatsTab(3);
                          }}
                        >
                          <DataHistogram fontSize="small" />
                        </IconButton>
                      </Tooltip>
                    )}
                    <Tooltip title={t("shortlink.edit")}>
                      <IconButton
                        size="small"
                        sx={{ p: 1 }}
                        onClick={() => {
                          setStatsTarget(link);
                          setStatsTab(2);
                        }}
                      >
                        <Edit fontSize="small" />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={t("shortlink.delete")}>
                      <IconButton
                        size="small"
                        color="error"
                        sx={{ p: 1 }}
                        onClick={() => setDeleteTarget(link)}
                      >
                        <Delete fontSize="small" />
                      </IconButton>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))}
              {items.length === 0 && (
                <TableRow>
                  <TableCell colSpan={isNarrow ? 4 : 6} align="center" sx={{ py: 4 }}>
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
              rowsPerPageOptions={[10, 20, 50]}
              onRowsPerPageChange={(size) => {
                setPageSize(size);
                setPage(1);
              }}
              onChange={(_event, value) => setPage(value)}
            />
          </Box>
        )}

        {statsTarget && (
          <ShortLinkDetailDialog
            link={statsTarget}
            open={Boolean(statsTarget)}
            admin={false}
            initialTab={statsTab}
            visitRange={visitRange}
            onClose={() => setStatsTarget(null)}
            onChanged={load}
          />
        )}

        <Dialog open={Boolean(deleteTarget)} onClose={() => setDeleteTarget(null)} maxWidth="xs" fullWidth>
          <DialogTitle>{t("shortlink.deleteTitle")}</DialogTitle>
          <DialogContent>
            <Typography variant="body2">{t("shortlink.deleteConfirm", { slug: deleteTarget?.slug ?? "" })}</Typography>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setDeleteTarget(null)}>{t("shortlink.cancel")}</Button>
            <Button color="error" variant="contained" onClick={remove}>
              {t("shortlink.delete")}
            </Button>
          </DialogActions>
        </Dialog>
              </>
            )}
          </>
        )}
      </Container>
    </PageContainer>
  );
};

export default MyShortLink;
