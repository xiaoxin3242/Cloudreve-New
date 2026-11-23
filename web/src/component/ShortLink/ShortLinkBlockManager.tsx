import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  FormLabel,
  IconButton,
  LinearProgress,
  MenuItem,
  Paper,
  Radio,
  RadioGroup,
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
} from "@mui/material";
import { Add, Delete, ShieldOutlined as ShieldBan } from "@mui/icons-material";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  clearAdminBlockHits,
  clearFileBlockHits,
  deleteAdminBlockRules,
  deleteFileBlockRules,
  exportAdminBlockHits,
  getAdminBlockMode,
  getFileBlockMode,
  listAdminBlockHits,
  listAdminBlockRules,
  listFileBlockHits,
  listFileBlockRules,
  saveAdminBlockMode,
  saveAdminBlockRule,
  saveFileBlockMode,
  saveFileBlockRule,
  ShortLinkBlockCondition,
  ShortLinkBlockHit,
  ShortLinkBlockRule,
  ShortLinkBlockRuleInput,
} from "../../api/shortlink.ts";
import { useAppDispatch } from "../../redux/hooks.ts";
import TimeBadge from "../Common/TimeBadge";

/**
 * Shared block-rule manager behind the "block management" tab of the short
 * link pages. admin=false shows the caller's own rules and the log entries of
 * their links; admin=true shows the global admin rules and every blocked
 * attempt plus the JSON export. A changed reloadKey re-fetches everything,
 * which the page header's refresh button uses while this tab is active.
 */
const ShortLinkBlockManager = ({ admin, reloadKey = 0 }: { admin: boolean; reloadKey?: number }) => {
  const dispatch = useAppDispatch();
  // The namespace depends on the caller scope; a thin wrapper keeps the
  // dynamic-namespace calls out of the typed useTranslation signature.
  const { t: baseT } = useTranslation();
  const t = useCallback(
    (key: string, opts?: Record<string, unknown>) =>
      baseT(`${admin ? "dashboard" : "application"}:shortlink.${key}`, opts),
    [admin, baseT],
  );

  const [rules, setRules] = useState<ShortLinkBlockRule[]>([]);
  const [hits, setHits] = useState<ShortLinkBlockHit[]>([]);
  const [hitTotal, setHitTotal] = useState(0);
  const [hitPage, setHitPage] = useState(1);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [editing, setEditing] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<ShortLinkBlockRule | null>(null);
  const [clearOpen, setClearOpen] = useState(false);
  // Read-only detail dialogs opened by tapping a row: one for a rule, one for
  // a blocked attempt. Purely presentational, shared by both scopes.
  const [ruleDetail, setRuleDetail] = useState<ShortLinkBlockRule | null>(null);
  const [hitDetail, setHitDetail] = useState<ShortLinkBlockHit | null>(null);
  // Scope-wide "only allow whitelisted visitors" switch of this page's scope.
  const [denyAll, setDenyAll] = useState(false);

  const loadRules = useCallback(() => {
    dispatch(admin ? listAdminBlockRules() : listFileBlockRules())
      .then((res) => setRules(res ?? []))
      .catch((e) => setError(e instanceof Error ? e.message : t("loadFailed")));
  }, [admin, dispatch, t]);

  // Hits and the mode follow the pagination; the rules only reload on change.
  const loadHits = useCallback(() => {
    setLoading(true);
    const hitsReq = admin ? listAdminBlockHits(hitPage) : listFileBlockHits(hitPage);
    const modeReq = admin ? getAdminBlockMode() : getFileBlockMode();
    dispatch(hitsReq)
      .then((res) => {
        setHits(res?.items ?? []);
        setHitTotal(res?.total ?? 0);
      })
      .catch(() => undefined)
      .finally(() => undefined);
    dispatch(modeReq)
      .then((res) => setDenyAll(res?.deny_all ?? false))
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [admin, dispatch, hitPage]);

  useEffect(() => {
    loadRules();
  }, [loadRules]);
  useEffect(() => {
    loadHits();
  }, [loadHits, reloadKey]);

  const save = (input: ShortLinkBlockRuleInput) => {
    setBusy(true);
    setError("");
    dispatch(admin ? saveAdminBlockRule(input) : saveFileBlockRule(input))
      .then(() => {
        setNotice(t("saved"));
        setEditing(false);
        loadRules();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("actionFailed")))
      .finally(() => setBusy(false));
  };

  const remove = () => {
    if (!deleteTarget || busy) return;
    setBusy(true);
    setError("");
    dispatch(admin ? deleteAdminBlockRules([deleteTarget.id]) : deleteFileBlockRules([deleteTarget.id]))
      .then(() => {
        setDeleteTarget(null);
        setNotice(t("blockRuleDeleted"));
        loadRules();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("actionFailed")))
      .finally(() => setBusy(false));
  };

  const clearHits = () => {
    if (busy) return;
    setBusy(true);
    setError("");
    dispatch(admin ? clearAdminBlockHits() : clearFileBlockHits())
      .then((res) => {
        setClearOpen(false);
        setNotice(t("blockHitsCleared", { count: res?.affected ?? 0 }));
        loadHits();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("actionFailed")))
      .finally(() => setBusy(false));
  };

  const exportHits = () => {
    setBusy(true);
    dispatch(exportAdminBlockHits())
      .catch((e) => setError(e instanceof Error ? e.message : t("actionFailed")))
      .finally(() => setBusy(false));
  };

  const toggleDenyAll = (value: boolean) => {
    setBusy(true);
    setError("");
    dispatch(admin ? saveAdminBlockMode(value) : saveFileBlockMode(value))
      .then(() => {
        setDenyAll(value);
        setNotice(t("blockModeSaved"));
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("actionFailed")))
      .finally(() => setBusy(false));
  };

  const fieldLabel = (field: string) => t(`blockField_${field}`);
  const matchLabel = (match: string) => t(`blockMatch_${match}`);
  const logicLabel = (logic: string) => t(logic === "all" ? "blockLogicAll" : "blockLogicAny");

  const ruleSummaryOf = (rule: ShortLinkBlockRule | null): string =>
    rule?.conditions.map((c) => `${c.field}:${c.value}`).join(rule?.logic === "all" ? " AND " : " OR ") ?? "";

  return (
    <Stack spacing={2}>
      {error && (
        <Alert severity="error" onClose={() => setError("")}>
          {error}
        </Alert>
      )}
      {notice && (
        <Alert severity="success" onClose={() => setNotice("")}>
          {notice}
        </Alert>
      )}

      {/* Scope-wide access mode, styled like the hotlink panel: black list
      blocks matching visitors, white list mode blocks everyone who does not
      match a white rule. */}
      <Paper variant="outlined" sx={{ p: 1.5 }}>
        <Stack direction={{ xs: "column", sm: "row" }} alignItems={{ sm: "center" }} justifyContent="space-between" spacing={1}>
          <Stack direction="row" alignItems="center" spacing={1}>
            <ShieldBan fontSize="small" color={denyAll ? "warning" : "disabled"} />
            <Box>
              <Typography variant="body2">{t("blockModeTitle")}</Typography>
              <Typography variant="caption" color="text.secondary">
                {denyAll ? t("blockModeDenyHint") : t("blockModeBlackHint")}
              </Typography>
            </Box>
          </Stack>
          <FormControlLabel
            control={<Switch checked={denyAll} onChange={(e) => toggleDenyAll(e.target.checked)} disabled={busy} />}
            label={t("blockModeSwitch")}
          />
        </Stack>
      </Paper>

      <Stack direction="row" alignItems="center" justifyContent="space-between" flexWrap="wrap" useFlexGap>
        <Typography variant="subtitle2">{t("blockRulesTitle")}</Typography>
        <Button size="small" startIcon={<Add fontSize="small" />} variant="contained" onClick={() => setEditing(true)}>
          {t("blockRuleAdd")}
        </Button>
      </Stack>

      <Paper variant="outlined">
        <TableContainer sx={{ maxHeight: 300 }}>
          <Table size="small" stickyHeader sx={{ minWidth: 560 }}>
            <TableHead>
              <TableRow>
                <TableCell>{t("blockRuleKind")}</TableCell>
                <TableCell>{t("blockRuleName")}</TableCell>
                <TableCell width={90}>{t("blockRuleLogic")}</TableCell>
                <TableCell>{t("blockRuleConditions")}</TableCell>
                <TableCell width={120}>{t("colCreated")}</TableCell>
                <TableCell align="right" width={90}>
                  {t("colActions")}
                </TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {rules.map((rule) => (
                <TableRow
                  key={rule.id}
                  hover
                  sx={{ cursor: "pointer" }}
                  onClick={() => setRuleDetail(rule)}
                >
                  <TableCell sx={{ maxWidth: 180 }}>
                    <Typography variant="body2" noWrap title={rule.name}>
                      {rule.name || t("blockRuleUnnamed")}
                    </Typography>
                  </TableCell>
                  <TableCell>
                    <Chip
                      size="small"
                      color={rule.kind === "white" ? "success" : "error"}
                      variant="outlined"
                      label={rule.kind === "white" ? t("blockKindWhite") : t("blockKindBlack")}
                    />
                  </TableCell>
                  <TableCell>
                    <Chip size="small" label={logicLabel(rule.logic)} variant="outlined" />
                  </TableCell>
                  <TableCell sx={{ maxWidth: 320 }}>
                    {/* Single line: a long condition list must never stretch the row;
                    the full list is available in the row's detail dialog. */}
                    <Stack
                      direction="row"
                      spacing={0.5}
                      sx={{ flexWrap: "nowrap", overflow: "hidden" }}
                    >
                      {rule.conditions.map((c, i) => (
                        <Chip
                          key={i}
                          size="small"
                          label={`${fieldLabel(c.field)} ${matchLabel(c.match)} ${c.value}`}
                          sx={{ maxWidth: 300, flexShrink: 0 }}
                        />
                      ))}
                    </Stack>
                  </TableCell>
                  <TableCell>
                    <TimeBadge datetime={rule.created_at} variant="inherit" timeAgoThreshold={0} />
                  </TableCell>
                  <TableCell align="right">
                    <Tooltip title={t("delete")}>
                      <IconButton
                        size="small"
                        color="error"
                        onClick={(e) => {
                          e.stopPropagation();
                          setDeleteTarget(rule);
                        }}
                      >
                        <Delete fontSize="small" />
                      </IconButton>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))}
              {rules.length === 0 && (
                <TableRow>
                  <TableCell colSpan={6} align="center" sx={{ py: 3 }}>
                    <Typography variant="body2" color="text.secondary">
                      {t("blockRulesEmpty")}
                    </Typography>
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
      </Paper>

      <Stack direction="row" alignItems="center" justifyContent="space-between" flexWrap="wrap" useFlexGap>
        <Typography variant="subtitle2">{t("blockHitsTitle")}</Typography>
        <Stack direction="row" spacing={1}>
          {admin && (
            <Button size="small" variant="outlined" disabled={busy} onClick={exportHits}>
              {t("blockHitsExport")}
            </Button>
          )}
          <Button size="small" color="error" variant="outlined" disabled={busy} onClick={() => setClearOpen(true)}>
            {t("blockHitsClear")}
          </Button>
        </Stack>
      </Stack>

      {loading && <LinearProgress sx={{ mb: 1 }} />}

      <Paper variant="outlined">
        <TableContainer sx={{ maxHeight: 340 }}>
          <Table size="small" stickyHeader sx={{ minWidth: 620 }}>
            <TableHead>
              <TableRow>
                <TableCell>{t("blockHitTime")}</TableCell>
                <TableCell width={110}>{t("colLink")}</TableCell>
                <TableCell width={130}>{t("visitIp")}</TableCell>
                <TableCell>{t("visitUserAgent")}</TableCell>
                <TableCell width={140}>{t("visitReferer")}</TableCell>
                <TableCell>{t("blockHitRule")}</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {hits.map((hit) => (
                <TableRow key={hit.id} hover sx={{ cursor: "pointer" }} onClick={() => setHitDetail(hit)}>
                  <TableCell sx={{ whiteSpace: "nowrap" }}>
                    <TimeBadge datetime={hit.created_at} variant="inherit" timeAgoThreshold={0} />
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2" noWrap sx={{ maxWidth: 110, fontFamily: "monospace" }}>
                      /{hit.slug}
                    </Typography>
                  </TableCell>
                  <TableCell>
                    <Typography
                      variant="caption"
                      noWrap
                      sx={{ display: "block", maxWidth: 130, fontFamily: "monospace" }}
                    >
                      {hit.ip || "-"}
                    </Typography>
                  </TableCell>
                  <TableCell sx={{ maxWidth: 220 }}>
                    <Typography variant="caption" noWrap sx={{ display: "block" }} title={hit.user_agent}>
                      {hit.user_agent || "-"}
                    </Typography>
                  </TableCell>
                  <TableCell sx={{ maxWidth: 140 }}>
                    <Typography variant="caption" noWrap sx={{ display: "block" }} title={hit.referer}>
                      {hit.referer || "-"}
                    </Typography>
                  </TableCell>
                  <TableCell sx={{ maxWidth: 200 }}>
                    <Typography variant="caption" noWrap sx={{ display: "block" }} title={hit.rule_summary}>
                      {hit.rule_summary || "-"}
                    </Typography>
                  </TableCell>
                </TableRow>
              ))}
              {hits.length === 0 && (
                <TableRow>
                  <TableCell colSpan={6} align="center" sx={{ py: 3 }}>
                    <Typography variant="body2" color="text.secondary">
                      {t("blockHitsEmpty")}
                    </Typography>
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
      </Paper>

      <Stack
        direction={{ xs: "column", sm: "row" }}
        justifyContent="space-between"
        alignItems={{ xs: "stretch", sm: "center" }}
        spacing={1}
      >
        <Typography variant="caption" color="text.secondary">
          {t("blockHitsTotal", { count: hitTotal })}
        </Typography>
        <Stack direction="row" spacing={1} alignItems="center">
          <Button size="small" disabled={hitPage <= 1 || loading} onClick={() => setHitPage(hitPage - 1)}>
            {t("prevPage")}
          </Button>
          <Typography variant="caption" color="text.secondary">
            {hitPage} / {Math.max(1, Math.ceil(hitTotal / 20))}
          </Typography>
          <Button size="small" disabled={hitPage * 20 >= hitTotal || loading} onClick={() => setHitPage(hitPage + 1)}>
            {t("nextPage")}
          </Button>
        </Stack>
      </Stack>

      <BlockRuleEditor open={editing} busy={busy} onClose={() => setEditing(false)} onSave={save} />

      {/* Read-only detail of one rule, opened by tapping its row. Every value
      is rendered full-length and selectable: the table cells truncate. */}
      <Dialog open={Boolean(ruleDetail)} onClose={() => setRuleDetail(null)} maxWidth="sm" fullWidth>
        <DialogTitle>{ruleDetail?.name || t("blockRuleUnnamed")}</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5}>
            <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
              <Chip
                size="small"
                color={ruleDetail?.kind === "white" ? "success" : "error"}
                variant="outlined"
                label={ruleDetail?.kind === "white" ? t("blockKindWhite") : t("blockKindBlack")}
              />
              <Chip size="small" label={logicLabel(ruleDetail?.logic ?? "any")} variant="outlined" />
            </Stack>
            <Typography variant="subtitle2">{t("blockRuleConditions")}</Typography>
            <Stack spacing={0.5}>
              {ruleDetail?.conditions.map((c, i) => (
                <Typography
                  key={i}
                  variant="body2"
                  sx={{ wordBreak: "break-all", userSelect: "text", fontFamily: "monospace" }}
                >
                  {`${fieldLabel(c.field)} ${matchLabel(c.match)} ${c.value}`}
                </Typography>
              ))}
            </Stack>
            <Typography variant="body2" color="text.secondary">
              {t("colCreated")}:{" "}
              <TimeBadge datetime={ruleDetail?.created_at ?? ""} variant="inherit" timeAgoThreshold={0} />
            </Typography>
            {admin && (
              <Typography variant="body2" color="text.secondary">
                {t("colOwner")}: #{ruleDetail?.owner_id ?? 0}
              </Typography>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRuleDetail(null)}>{t("cancel")}</Button>
        </DialogActions>
      </Dialog>

      {/* Read-only detail of one blocked attempt, opened by tapping its row. */}
      <Dialog open={Boolean(hitDetail)} onClose={() => setHitDetail(null)} maxWidth="sm" fullWidth>
        <DialogTitle>{t("blockHitsTitle")}</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5}>
            <Typography variant="body2">
              {t("blockHitTime")}:{" "}
              <TimeBadge datetime={hitDetail?.created_at ?? ""} variant="inherit" timeAgoThreshold={0} />
            </Typography>
            <Typography variant="body2">
              {t("colLink")}: <Box component="span" sx={{ fontFamily: "monospace" }}>/{hitDetail?.slug}</Box>
            </Typography>
            <Typography variant="body2" sx={{ wordBreak: "break-all", userSelect: "text" }}>
              {t("visitIp")}: {hitDetail?.ip || "-"}
            </Typography>
            <Box>
              <Typography variant="body2">{t("visitUserAgent")}:</Typography>
              <Typography
                variant="body2"
                sx={{ wordBreak: "break-all", userSelect: "text", color: "text.secondary" }}
              >
                {hitDetail?.user_agent || "-"}
              </Typography>
            </Box>
            <Box>
              <Typography variant="body2">{t("visitReferer")}:</Typography>
              <Typography
                variant="body2"
                sx={{ wordBreak: "break-all", userSelect: "text", color: "text.secondary" }}
              >
                {hitDetail?.referer || "-"}
              </Typography>
            </Box>
            <Box>
              <Typography variant="body2">{t("blockHitRule")}:</Typography>
              <Typography
                variant="body2"
                sx={{ wordBreak: "break-all", userSelect: "text", color: "text.secondary" }}
              >
                {hitDetail?.rule_summary || "-"}
              </Typography>
            </Box>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setHitDetail(null)}>{t("cancel")}</Button>
        </DialogActions>
      </Dialog>

      <Dialog open={Boolean(deleteTarget)} onClose={() => setDeleteTarget(null)} maxWidth="xs" fullWidth>
        <DialogTitle>{t("blockRuleDelete")}</DialogTitle>
        <DialogContent>
          <Typography variant="body2">
            {t("blockRuleDeleteConfirm", { name: deleteTarget?.name || ruleSummaryOf(deleteTarget) })}
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setDeleteTarget(null)}>{t("cancel")}</Button>
          <Button color="error" variant="contained" onClick={remove} disabled={busy}>
            {t("delete")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={clearOpen} onClose={() => setClearOpen(false)} maxWidth="xs" fullWidth>
        <DialogTitle>{t("blockHitsClearTitle")}</DialogTitle>
        <DialogContent>
          <Typography variant="body2">{t("blockHitsClearConfirm")}</Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setClearOpen(false)}>{t("cancel")}</Button>
          <Button color="error" variant="contained" onClick={clearHits} disabled={busy}>
            {t("blockHitsClear")}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
};

/**
 * Create/edit dialog of one rule: a name, the AND/OR logic and up to five
 * field/match/value conditions.
 */
const BlockRuleEditor = ({
  open,
  busy,
  onClose,
  onSave,
}: {
  open: boolean;
  busy: boolean;
  onClose: () => void;
  onSave: (input: ShortLinkBlockRuleInput) => void;
}) => {
  const { t: baseT } = useTranslation();
  const t = useCallback((key: string, opts?: Record<string, unknown>) => baseT(`application:shortlink.${key}`, opts), [baseT]);
  const emptyCondition: ShortLinkBlockCondition = { field: "ip", match: "exact", value: "" };
  const [kind, setKind] = useState<"black" | "white">("black");
  const [name, setName] = useState("");
  const [logic, setLogic] = useState<"all" | "any">("any");
  const [conditions, setConditions] = useState<ShortLinkBlockCondition[]>([{ ...emptyCondition }]);

  useEffect(() => {
    if (open) {
      setKind("black");
      setName("");
      setLogic("any");
      setConditions([{ ...emptyCondition }]);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const valid = conditions.every((c) => c.value.trim() !== "");

  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>
        <Stack direction="row" alignItems="center" spacing={1}>
          <ShieldBan fontSize="small" />
          {t("blockRuleAdd")}
        </Stack>
      </DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          <FormControl>
            <FormLabel sx={{ fontSize: 13 }}>{t("blockRuleKindPrompt")}</FormLabel>
            <RadioGroup
              row
              value={kind}
              onChange={(e) => setKind(e.target.value as "black" | "white")}
            >
              <FormControlLabel value="black" control={<Radio size="small" />} label={t("blockKindBlack")} />
              <FormControlLabel value="white" control={<Radio size="small" />} label={t("blockKindWhite")} />
            </RadioGroup>
          </FormControl>
          <Typography variant="caption" color={kind === "white" ? "warning.main" : "text.secondary"}>
            {kind === "white" ? t("blockKindWhiteHint") : t("blockKindBlackHint")}
          </Typography>
          <TextField
            size="small"
            label={t("blockRuleName")}
            value={name}
            onChange={(e) => setName(e.target.value)}
            fullWidth
          />
          <Stack direction={{ xs: "column", sm: "row" }} spacing={2} alignItems={{ sm: "center" }}>
            <Typography variant="body2" sx={{ flexShrink: 0 }}>
              {t("blockRuleLogicPrompt")}
            </Typography>
            <Select
              size="small"
              value={logic}
              onChange={(e) => setLogic(e.target.value as "all" | "any")}
              sx={{ width: { sm: 220 } }}
              fullWidth
            >
              <MenuItem value="any">{t("blockLogicAny")}</MenuItem>
              <MenuItem value="all">{t("blockLogicAll")}</MenuItem>
            </Select>
          </Stack>
          {conditions.map((c, i) => (
            <Stack key={i} direction={{ xs: "column", sm: "row" }} spacing={1}>
              <Select
                size="small"
                value={c.field}
                onChange={(e) =>
                  setConditions(
                    conditions.map((x, j) =>
                      j === i ? { ...x, field: e.target.value as ShortLinkBlockCondition["field"] } : x,
                    ),
                  )
                }
                sx={{ width: { sm: 130 } }}
              >
                <MenuItem value="ip">{t("blockField_ip")}</MenuItem>
                <MenuItem value="ua">{t("blockField_ua")}</MenuItem>
                <MenuItem value="referer">{t("blockField_referer")}</MenuItem>
              </Select>
              <Select
                size="small"
                value={c.match}
                onChange={(e) =>
                  setConditions(
                    conditions.map((x, j) =>
                      j === i ? { ...x, match: e.target.value as ShortLinkBlockCondition["match"] } : x,
                    ),
                  )
                }
                sx={{ width: { sm: 130 } }}
              >
                <MenuItem value="exact">{t("blockMatch_exact")}</MenuItem>
                <MenuItem value="contains">{t("blockMatch_contains")}</MenuItem>
                <MenuItem value="prefix">{t("blockMatch_prefix")}</MenuItem>
              </Select>
              <TextField
                size="small"
                value={c.value}
                onChange={(e) => setConditions(conditions.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)))}
                sx={{ flex: 1 }}
                error={c.value.trim() === ""}
              />
              {conditions.length > 1 && (
                <IconButton size="small" onClick={() => setConditions(conditions.filter((_, j) => j !== i))}>
                  <Delete fontSize="small" />
                </IconButton>
              )}
            </Stack>
          ))}
          {conditions.length < 5 && (
            <Box>
              <Button
                size="small"
                startIcon={<Add fontSize="small" />}
                onClick={() => setConditions([...conditions, { ...emptyCondition }])}
              >
                {t("blockConditionAdd")}
              </Button>
            </Box>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t("cancel")}</Button>
        <Button variant="contained" disabled={busy || !valid} onClick={() => onSave({ kind, name, logic, conditions })}>
          {t("save")}
        </Button>
      </DialogActions>
    </Dialog>
  );
};

export default ShortLinkBlockManager;

