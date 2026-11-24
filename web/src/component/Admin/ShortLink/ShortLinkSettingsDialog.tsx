import {
  Alert,
  Box,
  Button,
  Checkbox,
  Dialog,
  DialogActions,
  DialogContent,
  FormControl,
  FormControlLabel,
  FormGroup,
  InputLabel,
  MenuItem,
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
  Tabs,
  TextField,
  Typography,
} from "@mui/material";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  deleteShortLinkKeywords,
  getShortLinkSettings,
  listShortLinkKeywords,
  saveShortLinkKeyword,
  saveShortLinkSettings,
  ShortLinkKeyword,
  ShortLinkSettings,
} from "../../../api/shortlink.ts";
import { useAppDispatch } from "../../../redux/hooks.ts";
import DraggableDialog from "../../Dialogs/DraggableDialog";
import ShortLinkDomainDialog from "./ShortLinkDomainDialog.tsx";

interface ShortLinkSettingsDialogProps {
  open: boolean;
  onClose: () => void;
  onSaved: () => void;
}

const ShortLinkSettingsDialog = ({ open, onClose, onSaved }: ShortLinkSettingsDialogProps) => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");

  const [tab, setTab] = useState(0);
  const [settings, setSettings] = useState<ShortLinkSettings | null>(null);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [originalPrefix, setOriginalPrefix] = useState("");

  const [keywords, setKeywords] = useState<ShortLinkKeyword[]>([]);
  const [newKeyword, setNewKeyword] = useState("");
  const [newType, setNewType] = useState<"black" | "white">("black");
  const [newNote, setNewNote] = useState("");
  const [pendingDelete, setPendingDelete] = useState<string | null>(null);
  // In-flight guard: a double click on "add" would fire the request twice and
  // the second run would fail on the unique keyword index.
  const [keywordBusy, setKeywordBusy] = useState(false);
  const [domainsOpen, setDomainsOpen] = useState(false);

  const loadSettings = useCallback(() => {
    setLoading(true);
    setError("");
    dispatch(getShortLinkSettings())
      .then((res) => {
        setSettings(res ?? null);
        setOriginalPrefix(res?.prefix ?? "");
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.loadFailed")))
      .finally(() => setLoading(false));
  }, [dispatch, t]);

  const loadKeywords = useCallback(() => {
    dispatch(listShortLinkKeywords())
      .then((res) => setKeywords(res ?? []))
      .catch(() => undefined);
  }, [dispatch]);

  const load = useCallback(() => {
    loadSettings();
    loadKeywords();
  }, [loadSettings, loadKeywords]);

  useEffect(() => {
    if (open) {
      load();
    }
  }, [open, load]);

  const patchSettings = (patch: Partial<ShortLinkSettings>) => {
    if (!settings) return;
    setSettings({ ...settings, ...patch });
  };

  const save = () => {
    if (!settings) return;
    setSaving(true);
    setError("");
    setNotice("");
    dispatch(
      saveShortLinkSettings({
        enabled: settings.enabled,
        prefix: settings.prefix,
        allow_custom: settings.allow_custom,
        length: settings.length,
        domain: settings.domain,
        force_download_default: settings.force_download_default,
        collect_visits: settings.collect_visits,
        retention_days: settings.retention_days,
        rate_limit: settings.rate_limit,
        ip_rate_limit: settings.ip_rate_limit,
        reserved_words: settings.reserved_words,
        symbols: settings.symbols ?? "",
        mask_ip: settings.mask_ip,
        visit_search: settings.visit_search,
        block_admin: settings.block_admin,
        block_user: settings.block_user,
        hotlink_user: settings.hotlink_user,
        hotlink_admin: settings.hotlink_admin,
        folder_link_password: settings.folder_link_password,
        folder_link_readme: settings.folder_link_readme,
        default_min_length: settings.default_min_length,
        default_max_length: settings.default_max_length,
        default_weight: settings.default_weight,
      }),
    )
      .then((res) => {
        if (res) {
          setSettings(res);
          // The warning compares the draft with the saved prefix: keeping the old
          // value would leave "the prefix changed" visible after saving it.
          setOriginalPrefix(res.prefix);
        }
        setNotice(t("shortlink.saved"));
        onSaved();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setSaving(false));
  };

  const addKeyword = () => {
    const keyword = newKeyword.trim();
    if (!keyword || keywordBusy) return;
    setError("");
    setKeywordBusy(true);
    dispatch(saveShortLinkKeyword({ keyword, type: newType, note: newNote.trim() || undefined }))
      .then(() => {
        setNewKeyword("");
        setNewNote("");
        setNotice(t("shortlink.saved"));
        // Only reload the keyword list: a reload of the settings would discard
        // the edits that are still unsaved on the other tab.
        loadKeywords();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setKeywordBusy(false));
  };

  const removeKeyword = (keyword: string) => {
    if (keywordBusy) return;
    setError("");
    setKeywordBusy(true);
    dispatch(deleteShortLinkKeywords([keyword]))
      .then(() => {
        setPendingDelete(null);
        loadKeywords();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setKeywordBusy(false));
  };

  return (
    <DraggableDialog
      title={t("shortlink.settings")}
      dialogProps={{ open, onClose, maxWidth: "md", fullWidth: true }}
      showActions
      hideOk={tab !== 0}
      okText={t("shortlink.save")}
      onAccept={save}
      loading={saving}
      disabled={!settings || loading}
      showCancel
      cancelText={tab === 0 ? t("shortlink.cancel") : t("common:close")}
      secondaryAction={undefined}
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

        <Tabs value={tab} onChange={(_e, value) => setTab(value)} sx={{ mb: 2 }}>
          <Tab label={t("shortlink.tabSettings")} />
          <Tab label={t("shortlink.tabKeywords")} />
        </Tabs>

        {tab === 0 && settings && (
          <Stack spacing={2}>
            {!settings.ready && <Alert severity="error">{t("shortlink.notReady")}</Alert>}
            <FormControlLabel
              control={
                <Switch checked={settings.enabled} onChange={(e) => patchSettings({ enabled: e.target.checked })} />
              }
              label={t("shortlink.enableModule")}
            />
            <Typography variant="caption" color="text.secondary">
              {t("shortlink.enableModuleHint")}
            </Typography>

            <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
              <TextField
                size="small"
                label={t("shortlink.prefix")}
                value={settings.prefix}
                onChange={(e) => patchSettings({ prefix: e.target.value })}
                helperText={t("shortlink.prefixHint")}
                sx={{ flex: 1 }}
              />
              <TextField
                size="small"
                type="number"
                label={t("shortlink.slugLength")}
                value={settings.length}
                onChange={(e) => patchSettings({ length: Number(e.target.value) })}
                slotProps={{ htmlInput: { min: 4, max: 16 } }}
                sx={{ width: { sm: 160 } }}
              />
            </Stack>

            {/* The default domain carries its own slug rules: custom slugs may
            be as short as 1 character and the picker weight orders it against
            the managed domains. */}
            <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
              <TextField
                size="small"
                type="number"
                label={t("shortlink.defaultMinLength")}
                value={settings.default_min_length}
                onChange={(e) => patchSettings({ default_min_length: Number(e.target.value) })}
                helperText={t("shortlink.defaultMinLengthHint")}
                slotProps={{ htmlInput: { min: 1, max: 32 } }}
                sx={{ flex: 1 }}
              />
              <TextField
                size="small"
                type="number"
                label={t("shortlink.defaultMaxLength")}
                value={settings.default_max_length}
                onChange={(e) => patchSettings({ default_max_length: Number(e.target.value) })}
                helperText={t("shortlink.defaultMaxLengthHint")}
                slotProps={{ htmlInput: { min: 1, max: 32 } }}
                sx={{ flex: 1 }}
              />
              <TextField
                size="small"
                type="number"
                label={t("shortlink.defaultWeight")}
                value={settings.default_weight}
                onChange={(e) => patchSettings({ default_weight: Number(e.target.value) })}
                helperText={t("shortlink.defaultWeightHint")}
                slotProps={{ htmlInput: { min: 0 } }}
                sx={{ flex: 1 }}
              />
            </Stack>

            {settings.prefix !== originalPrefix && <Alert severity="warning">{t("shortlink.prefixWarn")}</Alert>}

            <Stack direction="row" spacing={1} alignItems="flex-start">
              <TextField
                size="small"
                label={t("shortlink.domain")}
                value={settings.domain}
                onChange={(e) => patchSettings({ domain: e.target.value })}
                helperText={t("shortlink.domainHint")}
                sx={{ flex: 1 }}
              />
              <Button
                variant="outlined"
                size="small"
                sx={{ height: 40, mt: 0.5, flexShrink: 0 }}
                onClick={() => setDomainsOpen(true)}
              >
                {t("shortlink.domainsTitle")}
              </Button>
            </Stack>
            <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
              {t("shortlink.domainsEntryHint")}
            </Typography>

            <Stack direction={{ xs: "column", sm: "row" }} spacing={2} flexWrap="wrap" useFlexGap>
              <FormControlLabel
                control={
                  <Switch
                    checked={settings.allow_custom}
                    onChange={(e) => patchSettings({ allow_custom: e.target.checked })}
                  />
                }
                label={t("shortlink.allowCustom")}
              />
              <FormControlLabel
                control={
                  <Switch
                    checked={settings.force_download_default}
                    onChange={(e) => patchSettings({ force_download_default: e.target.checked })}
                  />
                }
                label={t("shortlink.forceDownloadDefault")}
              />
              <FormControlLabel
                control={
                  <Switch
                    checked={settings.collect_visits}
                    onChange={(e) => patchSettings({ collect_visits: e.target.checked })}
                  />
                }
                label={t("shortlink.collectVisits")}
              />
            </Stack>

            <Box>
              <Stack direction={{ xs: "column", sm: "row" }} spacing={2} flexWrap="wrap" useFlexGap>
                <FormControlLabel
                  control={<Switch checked={settings.mask_ip} onChange={(e) => patchSettings({ mask_ip: e.target.checked })} />}
                  label={t("shortlink.maskIp")}
                />
                <FormControlLabel
                  control={
                    <Switch checked={settings.visit_search} onChange={(e) => patchSettings({ visit_search: e.target.checked })} />
                  }
                  label={t("shortlink.visitSearchSetting")}
                />
                <FormControlLabel
                  control={
                    <Switch checked={settings.block_admin} onChange={(e) => patchSettings({ block_admin: e.target.checked })} />
                  }
                  label={t("shortlink.blockAdminSetting")}
                />
                <FormControlLabel
                  control={
                    <Switch checked={settings.block_user} onChange={(e) => patchSettings({ block_user: e.target.checked })} />
                  }
                  label={t("shortlink.blockUserSetting")}
                />
                <FormControlLabel
                  control={
                    <Switch checked={settings.hotlink_user} onChange={(e) => patchSettings({ hotlink_user: e.target.checked })} />
                  }
                  label={t("shortlink.hotlinkUserSetting")}
                />
                <FormControlLabel
                  control={
                    <Switch checked={settings.hotlink_admin} onChange={(e) => patchSettings({ hotlink_admin: e.target.checked })} />
                  }
                  label={t("shortlink.hotlinkAdminSetting")}
                />
                <FormControlLabel
                  control={
                    <Switch
                      checked={settings.folder_link_password}
                      onChange={(e) => patchSettings({ folder_link_password: e.target.checked })}
                    />
                  }
                  label={t("shortlink.folderLinkPasswordSetting")}
                />
                <FormControlLabel
                  control={
                    <Switch
                      checked={settings.folder_link_readme}
                      onChange={(e) => patchSettings({ folder_link_readme: e.target.checked })}
                    />
                  }
                  label={t("shortlink.folderLinkReadmeSetting")}
                />
              </Stack>
              <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
                {t("shortlink.privacySwitchesHint")}
              </Typography>
            </Box>

            <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
              <TextField
                size="small"
                type="number"
                label={t("shortlink.retentionDays")}
                value={settings.retention_days}
                onChange={(e) => patchSettings({ retention_days: Number(e.target.value) })}
                slotProps={{ htmlInput: { min: 31, max: 365 } }}
                sx={{ flex: 1 }}
              />
              <TextField
                size="small"
                type="number"
                label={t("shortlink.rateLimit")}
                value={settings.rate_limit}
                onChange={(e) => patchSettings({ rate_limit: Number(e.target.value) })}
                slotProps={{ htmlInput: { min: 0, max: 1000 } }}
                sx={{ flex: 1 }}
              />
              <TextField
                size="small"
                type="number"
                label={t("shortlink.ipRateLimit")}
                value={settings.ip_rate_limit}
                onChange={(e) => patchSettings({ ip_rate_limit: Number(e.target.value) })}
                slotProps={{ htmlInput: { min: 0, max: 100000 } }}
                sx={{ flex: 1 }}
              />
            </Stack>

            <TextField
              size="small"
              multiline
              minRows={2}
              label={t("shortlink.reservedWords")}
              value={settings.reserved_words}
              onChange={(e) => patchSettings({ reserved_words: e.target.value })}
              helperText={t("shortlink.reservedWordsHint")}
            />

            <Box>
              <Typography variant="subtitle2" sx={{ mb: 0.5 }}>
                {t("shortlink.symbols")}
              </Typography>
              <FormGroup row>
                {["-", "_", ".", "~"].map((symbol) => (
                  <FormControlLabel
                    key={symbol}
                    control={
                      <Checkbox
                        size="small"
                        checked={(settings.symbols ?? "").includes(symbol)}
                        onChange={(e) => {
                          const next = new Set((settings.symbols ?? "").split(""));
                          if (e.target.checked) {
                            next.add(symbol);
                          } else {
                            next.delete(symbol);
                          }
                          patchSettings({
                            symbols: ["-", "_", ".", "~"].filter((s) => next.has(s)).join(""),
                          });
                        }}
                      />
                    }
                    label={<Typography variant="body2">{symbol}</Typography>}
                  />
                ))}
              </FormGroup>
              <Typography variant="caption" color="text.secondary">
                {t("shortlink.symbolsHint")}
              </Typography>
            </Box>
          </Stack>
        )}

        {tab === 1 && (
          <Box>
            <Stack direction={{ xs: "column", sm: "row" }} spacing={1} sx={{ mb: 2 }}>
              <TextField
                size="small"
                label={t("shortlink.keyword")}
                value={newKeyword}
                onChange={(e) => setNewKeyword(e.target.value)}
                sx={{ flex: 1 }}
              />
              <FormControl size="small" sx={{ minWidth: { xs: "100%", sm: 140 } }}>
                <InputLabel>{t("shortlink.keywordType")}</InputLabel>
                <Select
                  label={t("shortlink.keywordType")}
                  value={newType}
                  onChange={(e) => setNewType(e.target.value as "black" | "white")}
                >
                  <MenuItem value="black">{t("shortlink.keywordBlack")}</MenuItem>
                  <MenuItem value="white">{t("shortlink.keywordWhite")}</MenuItem>
                </Select>
              </FormControl>
              <TextField
                size="small"
                label={t("shortlink.keywordNote")}
                value={newNote}
                onChange={(e) => setNewNote(e.target.value)}
                sx={{ flex: 1 }}
              />
              <Button variant="contained" size="small" onClick={addKeyword} disabled={!newKeyword.trim() || keywordBusy}>
                {t("shortlink.add")}
              </Button>
            </Stack>

            <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 1 }}>
              {t("shortlink.keywordHint")}
            </Typography>

            <TableContainer>
              <Table size="small">
                <TableHead>
                  <TableRow>
                    <TableCell>{t("shortlink.keyword")}</TableCell>
                    <TableCell>{t("shortlink.keywordType")}</TableCell>
                    <TableCell>{t("shortlink.keywordNote")}</TableCell>
                    <TableCell align="right">{t("shortlink.colActions")}</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {keywords.map((item) => (
                    <TableRow key={item.keyword} hover>
                      <TableCell sx={{ fontFamily: "monospace" }}>
                        <Typography variant="inherit" noWrap title={item.keyword}>
                          {item.keyword}
                        </Typography>
                      </TableCell>
                      <TableCell sx={{ whiteSpace: "nowrap" }}>
                        {item.type === "white" ? t("shortlink.keywordWhite") : t("shortlink.keywordBlack")}
                      </TableCell>
                      <TableCell sx={{ maxWidth: 220 }}>
                        <Typography variant="body2" noWrap title={item.note || ""}>
                          {item.note || "-"}
                        </Typography>
                      </TableCell>
                      <TableCell align="right">
                        <Button size="small" color="error" onClick={() => setPendingDelete(item.keyword)}>
                          {t("shortlink.delete")}
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))}
                  {keywords.length === 0 && (
                    <TableRow>
                      <TableCell colSpan={4} align="center" sx={{ py: 3 }}>
                        <Typography variant="body2" color="text.secondary">
                          {t("shortlink.emptyKeywords")}
                        </Typography>
                      </TableCell>
                    </TableRow>
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </Box>
        )}
      </DialogContent>

      <Dialog open={Boolean(pendingDelete)} onClose={() => setPendingDelete(null)} maxWidth="xs" fullWidth>
        <DialogContent sx={{ pt: 3 }}>
          <Typography variant="body2">{t("shortlink.deleteKeywordConfirm", { keyword: pendingDelete })}</Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setPendingDelete(null)}>{t("shortlink.cancel")}</Button>
          <Button color="error" variant="contained" onClick={() => pendingDelete && removeKeyword(pendingDelete)} disabled={keywordBusy}>
            {t("shortlink.delete")}
          </Button>
        </DialogActions>
      </Dialog>

      <ShortLinkDomainDialog open={domainsOpen} onClose={() => setDomainsOpen(false)} />
    </DraggableDialog>
  );
};

export default ShortLinkSettingsDialog;
