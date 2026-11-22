import {
  Alert,
  Box,
  Button,
  ButtonBase,
  Container,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  IconButton,
  InputLabel,
  MenuItem,
  Paper,
  Select,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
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
  ShortLinkPolicy,
  updateFileShortLink,
} from "../../../api/shortlink.ts";
import { QRCodeSVG } from "qrcode.react";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { copyToClipboard, sizeToString } from "../../../util";
import { FileType } from "../../../api/explorer.ts";
import FileIcon from "../../FileManager/Explorer/FileIcon";
import { selectPath } from "../../../redux/thunks/dialog.ts";
import { buildSlugRegex, clampRemark, formatSymbols } from "../../../util/shortlink.ts";
import TablePagination from "../../Admin/Common/TablePagination";
import { StyledTableContainerPaper } from "../../Common/StyledComponents";
import PageContainer from "../PageContainer";
import ShortLinkStatsPanel from "../../ShortLink/ShortLinkStatsPanel";
import { ShortLinkUrlField } from "../../ShortLink/ShortLinkUrlField";
import TimeBadge from "../../Common/TimeBadge";
import { PathSelectorForm } from "../../Common/Form/PathSelectorForm.tsx";
import CopyOutlined from "../../Icons/CopyOutlined";
import DataHistogram from "../../Icons/DataHistogram";
import Delete from "../../Icons/Delete";
import Edit from "../../Icons/Edit";

interface EditState {
  link: ShortLink;
  slug: string;
  remark: string;
  enabled: boolean;
  forceDownload: boolean;
  targetPath: string;
  targetPicked: boolean;
}

const MyShortLink = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("application");
  const theme = useTheme();
  const isNarrow = useMediaQuery(theme.breakpoints.down("md"));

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
  const [editing, setEditing] = useState<EditState | null>(null);
  const [saving, setSaving] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<ShortLink | null>(null);
  const [busy, setBusy] = useState(false);
  const [policy, setPolicy] = useState<ShortLinkPolicy | null>(null);
  const [visitRange, setVisitRange] = useState("7d");
  const [statsTarget, setStatsTarget] = useState<ShortLink | null>(null);
  const [replaceTarget, setReplaceTarget] = useState<ShortLink | null>(null);
  const [collectVisits, setCollectVisits] = useState(true);
  const loadSeq = useRef(0);

  useEffect(() => {
    dispatch(getShortLinkPolicy())
      .then((res) => setPolicy(res ?? null))
      .catch(() => undefined);
  }, [dispatch]);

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

  const openEdit = (link: ShortLink) => {
    setEditing({
      link,
      slug: link.slug,
      remark: link.remark ?? "",
      enabled: link.invalidated ? true : link.enabled,
      forceDownload: link.force_download,
      targetPath: "",
      targetPicked: false,
    });
    setError("");
    setNotice("");
  };

  const startReplace = () => {
    const link = replaceTarget;
    if (!link) {
      return;
    }
    setReplaceTarget(null);
    setStatsTarget(null);
    openEdit(link);
    // Continue straight into the picker: the user already confirmed the intent,
    // and cancelling it simply leaves the edit dialog open.
    dispatch(selectPath("shortlinkTarget", "", true))
      .then((path) => {
        setEditing((prev) => (prev ? { ...prev, targetPath: path, targetPicked: true } : prev));
      })
      .catch(() => undefined);
  };

  const saveEdit = () => {
    if (!editing) return;
    setSaving(true);
    setError("");
    dispatch(
      updateFileShortLink(editing.link.id, {
        slug:
          policy?.allow_custom === false
            ? undefined
            : editing.slug.trim() !== editing.link.slug
              ? editing.slug.trim()
              : undefined,
        // A dead link is restored (and on by default) once a new target is picked; after
        // that the switch is an explicit choice and must be honoured, including "off".
        enabled: editing.link.invalidated
          ? editing.enabled
          : editing.enabled === editing.link.enabled
            ? undefined
            : editing.enabled,
        force_download: editing.forceDownload !== editing.link.force_download ? editing.forceDownload : undefined,
        remark: editing.remark.trim() !== (editing.link.remark ?? "") ? editing.remark.trim() : undefined,
        uri: editing.targetPicked ? editing.targetPath : undefined,
      }),
    )
      .then(() => {
        setNotice(t("shortlink.saved"));
        setEditing(null);
        load();
      })
      .catch((e) => {
        const message = e instanceof Error ? e.message : "";
        setError(message.includes("already in use") ? t("shortlink.slugTaken") : message || t("shortlink.actionFailed"));
      })
      .finally(() => setSaving(false));
  };

  const toggleEnabled = (link: ShortLink) => {
    setBusy(true);
    dispatch(updateFileShortLink(link.id, { enabled: !link.enabled }))
      .then(() => {
        setItems((prev) => prev.map((item) => (item.id === link.id ? { ...item, enabled: !link.enabled } : item)));
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setBusy(false));
  };

  const remove = () => {
    if (!deleteTarget) return;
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

  const allowedSymbols = policy?.symbols ?? "-_.";
  const slugRegex = useMemo(() => buildSlugRegex(allowedSymbols), [allowedSymbols]);
  const slugHint = useMemo(() => {
    const min = policy?.min_length ?? 4;
    const max = policy?.max_length ?? 32;
    const symbols = formatSymbols(allowedSymbols);
    return symbols ? t("shortlink.slugHintDynamic", { min, max, symbols }) : t("shortlink.slugHintPlain", { min, max });
  }, [allowedSymbols, policy, t]);
  const rangeLabel = t(
    visitRange === "24h" ? "shortlink.range24h" : visitRange === "31d" ? "shortlink.range31d" : "shortlink.range7d",
  );
  const slugEditable = policy?.allow_custom !== false;
  const slugValid = slugRegex.test(editing?.slug.trim() ?? "");
  // A slug that was valid when it was created must not block editing the other
  // fields (note, download mode, target) after the admin tightened the rules.
  // The server only validates the slug when it actually changes, so the check
  // has to look at the edited value, not at the stored one.
  const slugChanged = !!editing && editing.slug.trim() !== editing.link.slug;
  const slugBlocksSave = slugEditable && slugChanged && !slugValid;

  return (
    <PageContainer>
      <Container maxWidth="lg">
        <Typography variant="h4" fontWeight={600}>
          {t("shortlink.title")}
        </Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 4 }}>
          {t("shortlink.description")}
        </Typography>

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
            <FormControl size="small" sx={{ minWidth: 160 }}>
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
            <FormControl size="small" sx={{ minWidth: 160 }}>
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

        <TableContainer component={StyledTableContainerPaper} sx={{ mt: 2 }}>
          <Table size="small" stickyHeader sx={{ width: "100%", minWidth: isNarrow ? 520 : 900 }}>
            <TableHead>
              <TableRow>
                <TableCell sx={{ whiteSpace: "nowrap" }}>{t("shortlink.colLink")}</TableCell>
                {!isNarrow && <TableCell sx={{ whiteSpace: "nowrap" }}>{t("shortlink.colFile")}</TableCell>}
                <TableCell sx={{ whiteSpace: "nowrap" }}>{t("shortlink.colStatus")}</TableCell>
                <TableCell sx={{ whiteSpace: "nowrap" }}>
                  {t("shortlink.visitsWindow", { range: rangeLabel })}
                </TableCell>
                {!isNarrow && <TableCell sx={{ whiteSpace: "nowrap" }}>{t("shortlink.colCreated")}</TableCell>}
                <TableCell align="right" sx={{ whiteSpace: "nowrap" }}>
                  {t("shortlink.colActions")}
                </TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {items.map((link) => (
                <TableRow
                  key={link.id}
                  hover
                  onClick={() => setStatsTarget(link)}
                  sx={{ cursor: "pointer" }}
                >
                  <TableCell>
                    <Stack direction="row" alignItems="center" spacing={0.5}>
                      <Box sx={{ minWidth: 0 }}>
                        <Typography variant="body2" sx={{ fontFamily: "monospace" }} noWrap>
                          /{link.slug}
                        </Typography>
                        {isNarrow && (
                          <Typography
                            variant="caption"
                            color="primary.main"
                            noWrap
                            sx={{ display: "block", cursor: "pointer" }}
                            onClick={(e) => {
                              e.stopPropagation();
                              setReplaceTarget(link);
                            }}
                          >
                            {link.file_name_live || link.file_name || "-"}
                            {link.remark ? ` · ${link.remark}` : ""}
                          </Typography>
                        )}
                      </Box>
                      <Tooltip title={t("shortlink.copy")}>
                        <Button size="small" sx={{ minWidth: 0, px: 0.5 }} onClick={() => copyToClipboard(link.url)}>
                          <CopyOutlined fontSize="small" />
                        </Button>
                      </Tooltip>
                    </Stack>
                  </TableCell>
                  {!isNarrow && (
                    <TableCell
                      onClick={(e) => {
                        e.stopPropagation();
                        setReplaceTarget(link);
                      }}
                      sx={{ cursor: "pointer" }}
                    >
                      <Typography variant="body2" color="primary.main" noWrap sx={{ maxWidth: 260 }}>
                        {link.file_name_live || link.file_name || "-"}
                      </Typography>
                      {link.remark && (
                        <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
                          {link.remark}
                        </Typography>
                      )}
                    </TableCell>
                  )}
                  <TableCell>
                    <Stack direction="row" alignItems="center" spacing={0.5}>
                      <Switch
                        size="small"
                        checked={link.enabled && !link.invalidated}
                        disabled={link.invalidated || busy}
                        onChange={() => toggleEnabled(link)}
                      />
                      <Typography variant="caption" color={link.invalidated ? "error.main" : "text.secondary"}>
                        {link.invalidated
                          ? t("shortlink.statusInvalid")
                          : link.enabled
                            ? t("shortlink.statusEnabled")
                            : t("shortlink.statusDisabled")}
                      </Typography>
                    </Stack>
                  </TableCell>
                  <TableCell>
                    <Stack direction="row" spacing={0.75} alignItems="baseline">
                      <Typography variant="body2">
                        {t("shortlink.visitsUnit", { count: link.visits_window ?? 0 })}
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        {t("shortlink.visitsUnit", { count: link.hits })}
                      </Typography>
                    </Stack>
                  </TableCell>
                  {!isNarrow && (
                    <TableCell>
                      <TimeBadge datetime={link.created_at} variant="inherit" timeAgoThreshold={0} />
                    </TableCell>
                  )}
                  <TableCell align="right">
                    <Tooltip title={t("shortlink.viewStats")}>
                      <IconButton size="small" sx={{ p: 1 }} onClick={() => setStatsTarget(link)}>
                        <DataHistogram fontSize="small" />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={t("shortlink.edit")}>
                      <IconButton size="small" sx={{ p: 1 }} onClick={() => openEdit(link)}>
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

        <Dialog open={Boolean(editing)} onClose={() => setEditing(null)} maxWidth="sm" fullWidth>
          <DialogTitle>{t("shortlink.editTitle", { slug: editing?.link.slug ?? "" })}</DialogTitle>
          <DialogContent>
            <Stack spacing={2} sx={{ pt: 1 }}>
              {editing?.link.invalidated && <Alert severity="warning">{t("shortlink.invalidHint")}</Alert>}
              <ShortLinkUrlField
                url={editing?.link.url ?? ""}
                slug={editing?.slug ?? ""}
                onChange={(value) => editing && setEditing({ ...editing, slug: value })}
                label={t("shortlink.slug")}
                disabled={policy?.allow_custom === false}
                error={slugEditable && !slugValid}
                helperText={
                  policy?.allow_custom === false
                    ? t("shortlink.customDisabled")
                    : slugValid
                      ? slugHint
                      : t("shortlink.slugInvalid")
                }
              />
              <TextField
                size="small"
                label={t("shortlink.remark")}
                value={editing?.remark ?? ""}
                onChange={(e) =>
                  editing && setEditing({ ...editing, remark: clampRemark(e.target.value, policy?.remark_max ?? 15) })
                }
                helperText={t("shortlink.remarkHint", { max: policy?.remark_max ?? 15 })}
              />
              <FormControlLabel
                control={
                  <Switch
                    checked={editing?.enabled ?? false}
                    disabled={editing?.link.invalidated}
                    onChange={(e) => editing && setEditing({ ...editing, enabled: e.target.checked })}
                  />
                }
                label={t("shortlink.enabledLabel")}
              />
              <FormControlLabel
                control={
                  <Switch
                    checked={editing?.forceDownload ?? false}
                    onChange={(e) => editing && setEditing({ ...editing, forceDownload: e.target.checked })}
                  />
                }
                label={t("shortlink.forceDownload")}
              />

              <Box>
                <Typography variant="subtitle2" sx={{ mb: 1 }}>
                  {t("shortlink.replaceTarget")}
                </Typography>
                <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 1 }}>
                  {t("shortlink.replaceTargetHint")}
                </Typography>
                <PathSelectorForm
                  variant="shortlinkTarget"
                  allowFile
                  path={editing?.targetPath ?? ""}
                  label={t("shortlink.pickFile")}
                  placeholderIcon={
                    <FileIcon
                      file={{ type: FileType.file, name: "" }}
                      iconProps={{ fontSize: "small" }}
                      sx={{ ml: 0.5, flexShrink: 0 }}
                    />
                  }
                  textFieldProps={{ placeholder: t("shortlink.pickFile") }}
                  onChange={(path) => editing && setEditing({ ...editing, targetPath: path, targetPicked: true })}
                />
              </Box>
            </Stack>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setEditing(null)}>{t("shortlink.cancel")}</Button>
            <Button variant="contained" disabled={saving || slugBlocksSave} onClick={saveEdit}>
              {t("shortlink.save")}
            </Button>
          </DialogActions>
        </Dialog>

        <Dialog open={Boolean(statsTarget)} onClose={() => setStatsTarget(null)} maxWidth="md" fullWidth>
          <DialogTitle>
            {t("shortlink.statistics")} · /{statsTarget?.slug ?? ""}
          </DialogTitle>
          <DialogContent>
            {statsTarget && (
              <Stack spacing={2}>
                <Stack direction="row" alignItems="center" spacing={1}>
                  <Typography
                    variant="body2"
                    sx={{ fontFamily: "monospace", wordBreak: "break-all", minWidth: 0, flex: 1 }}
                  >
                    {statsTarget.url}
                  </Typography>
                  <Button
                    size="small"
                    startIcon={<CopyOutlined fontSize="small" />}
                    onClick={() => copyToClipboard(statsTarget.url)}
                    sx={{ flexShrink: 0 }}
                  >
                    {t("shortlink.copy")}
                  </Button>
                </Stack>
                <Paper variant="outlined">
                  <ButtonBase
                    sx={{ width: "100%", textAlign: "left", p: 1.5, borderRadius: 1 }}
                    onClick={() => setReplaceTarget(statsTarget)}
                  >
                    <Stack direction="row" alignItems="center" spacing={1.5} sx={{ width: "100%" }}>
                      <FileIcon
                        file={{
                          type: FileType.file,
                          name: statsTarget.file_name_live || statsTarget.file_name || "",
                        }}
                        iconProps={{ fontSize: "medium" }}
                        sx={{ flexShrink: 0 }}
                      />
                      <Box sx={{ minWidth: 0, flex: 1 }}>
                        <Typography variant="body2" noWrap>
                          {statsTarget.file_name_live || statsTarget.file_name || "-"}
                        </Typography>
                        <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
                          {t("shortlink.boundFile")}
                          {statsTarget.file_size ? ` · ${sizeToString(statsTarget.file_size)}` : ""}
                        </Typography>
                      </Box>
                      <Edit fontSize="small" sx={{ flexShrink: 0, color: "text.secondary" }} />
                    </Stack>
                  </ButtonBase>
                </Paper>
                <Box sx={{ display: "flex", justifyContent: "center", py: 1 }}>
                  <Box
                    sx={{
                      p: 1,
                      bgcolor: "background.paper",
                      border: "1px solid",
                      borderColor: "divider",
                      borderRadius: 1,
                    }}
                  >
                    <QRCodeSVG value={statsTarget.url} size={120} />
                  </Box>
                </Box>
                <ShortLinkStatsPanel linkId={statsTarget.id} ns="application" initialRange={visitRange} />
              </Stack>
            )}
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setStatsTarget(null)}>{t("shortlink.cancel")}</Button>
          </DialogActions>
        </Dialog>

        <Dialog open={Boolean(replaceTarget)} onClose={() => setReplaceTarget(null)} maxWidth="xs" fullWidth>
          <DialogTitle>{t("shortlink.replaceFileTitle")}</DialogTitle>
          <DialogContent>
            <Typography variant="body2">{t("shortlink.replaceFileConfirm")}</Typography>
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setReplaceTarget(null)}>{t("shortlink.cancel")}</Button>
            <Button variant="contained" onClick={startReplace}>
              {t("shortlink.replaceFile")}
            </Button>
          </DialogActions>
        </Dialog>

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
      </Container>
    </PageContainer>
  );
};

export default MyShortLink;
