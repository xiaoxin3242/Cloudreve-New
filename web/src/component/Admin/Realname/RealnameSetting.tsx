import { Add, ContentCopy, Delete } from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Checkbox,
  Chip,
  CircularProgress,
  Container,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControlLabel,
  IconButton,
  LinearProgress,
  MenuItem,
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
import type { ReactNode } from "react";
import { useEffect, useMemo, useState } from "react";
import {
  AdminRealnameVerificationDetail,
  AdminRealnameVerificationItem,
  AdminUserRealnameDetail,
  batchRealname,
  deleteRealnameTemplate,
  getAdminRealnameSettings,
  getAdminRealnameVerification,
  getAdminUserRealname,
  listRealnameTemplates,
  listRealnameVerifications,
  RealnameOperationLog,
  RealnameTemplate,
  saveAdminRealnameSettings,
  saveRealnameTemplate,
} from "../../../api/realname.ts";
import { useTranslation } from "react-i18next";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { loadSiteConfig } from "../../../redux/thunks/site";
import { copyToClipboard, formatPrice } from "../../../util/index.ts";
import PageContainer from "../../Pages/PageContainer.tsx";
import PageHeader from "../../Pages/PageHeader.tsx";
import ResponsiveTabs from "../../Common/ResponsiveTabs.tsx";
import { NoWrapTableCell, NoWrapTypography, StyledTableContainerPaper } from "../../Common/StyledComponents.tsx";
import TablePagination from "../Common/TablePagination.tsx";
import { SavingFloat } from "../Settings/SettingWrapper.tsx";

const methodNames: Record<string, string> = {
  face: "realname.methodFace",
  video: "realname.methodVideo",
  face_video: "realname.methodFaceVideo",
  h5_authority: "realname.methodH5Authority",
};

const statusNames: Record<string, string> = {
  pending: "realname.statusPending",
  pending_payment: "realname.statusPendingPayment",
  processing: "realname.statusProcessing",
  verified: "realname.statusVerified",
  rejected: "realname.statusRejected",
  expired: "realname.statusExpired",
  revoked: "realname.statusRevoked",
};

const priceUnits: Record<string, string> = {
  credit: "realname.priceCredit",
  balance: "realname.priceBalance",
  payment: "realname.pricePayment",
};

const booleanFields = [
  ["realname_enabled", "realname.enabled"],
  ["realname_entry_visible", "realname.entryVisible"],
  ["realname_expiry_notify_email", "realname.notifyEmail"],
  ["realname_expiry_notify_login", "realname.notifyLogin"],
  ["realname_new_user_prompt", "realname.newUserPrompt"],
] as const;

const textFields = [
  ["realname_ojwyun_endpoint", "realname.endpoint"],
  ["realname_notice", "realname.notice"],
  ["realname_notify_email", "realname.notifyEmail"],
  ["realname_notify_login", "realname.notifyLogin"],
  ["realname_expiry_notify_days", "realname.expiryDays"],
  ["realname_legacy_file_grace_days", "realname.graceDays"],
  ["realname_default_free_count", "realname.defaultFree"],
  ["realname_submit_interval_seconds", "realname.submitInterval"],
  ["realname_max_inflight", "realname.maxInflight"],
  ["realname_log_retention_days", "realname.logRetentionDays"],
  ["realname_new_user_prompt_text", "realname.newUserText"],
  ["realname_session_ttl_minutes", "realname.sessionTtl"],
  ["realname_in_progress_html", "realname.inProgressHtml"],
] as const;

const SettingTab = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const [values, setValues] = useState<Record<string, string>>({});
  const [initialValues, setInitialValues] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState("");
  // The alert kind is stored explicitly: comparing the message with the
  // translated `saved` text misclassified it after a language switch.
  const [saved, setSaved] = useState(false);
  const [loadError, setLoadError] = useState(false);

  const load = () => {
    setLoading(true);
    setLoadError(false);
    dispatch(getAdminRealnameSettings())
      .then((resp) => {
        const loaded = resp?.values ?? {};
        setValues(loaded);
        setInitialValues(loaded);
      })
      .catch(() => setLoadError(true))
      .finally(() => setLoading(false));
  };

  useEffect(load, [dispatch]);

  const setValue = (key: string, value: string) => {
    setValues((prev) => ({ ...prev, [key]: value }));
  };

  const dirty = JSON.stringify(values) !== JSON.stringify(initialValues);

  const revert = () => {
    setValues(initialValues);
    setMessage("");
    setSaved(false);
  };

  const save = () => {
    setSaving(true);
    setMessage("");
    setSaved(false);
    dispatch(saveAdminRealnameSettings(values))
      .then(() => {
        setSaved(true);
        setMessage(t("realname.saved"));
        // Re-read the server copy: the backend normalizes some values (numbers,
        // trimmed policies), and showing the local draft would hide a rejected
        // or rewritten value behind a "saved" banner.
        return dispatch(getAdminRealnameSettings())
          .then((resp) => {
            const loaded = resp?.values ?? {};
            setValues(loaded);
            setInitialValues(loaded);
          })
          .catch(() => {
            setInitialValues(values);
          });
      })
      .catch((e) => setMessage(e instanceof Error ? e.message : t("realname.saveFailed")))
      .finally(() => setSaving(false));
  };

  if (loading) {
    return <Typography sx={{ p: 2 }}>{t("realname.loading")}</Typography>;
  }

  if (loadError) {
    // Never render the form with an empty value map: saving it would wipe every
    // stored setting and lock all users out of verification.
    return (
      <Stack spacing={2} sx={{ maxWidth: 760 }}>
        <Alert severity="error">{t("realname.loadFailed")}</Alert>
        <Box>
          <Button variant="contained" onClick={load}>
            {t("realname.retry")}
          </Button>
        </Box>
      </Stack>
    );
  }

  return (
    <Stack spacing={2.5} sx={{ maxWidth: 760 }}>
      {message && (
        <Alert severity={saved ? "success" : "error"} onClose={() => setMessage("")}>
          {message}
        </Alert>
      )}

      <Typography variant="subtitle1" fontWeight={600}>
        {t("realname.basic")}
      </Typography>
      {booleanFields.map(([key, label]) => (
        <FormControlLabel
          key={key}
          control={
            <Switch
              checked={values[key] === "1" || values[key] === "true"}
              onChange={(e) => setValue(key, e.target.checked ? "1" : "0")}
            />
          }
          label={t(label)}
        />
      ))}

      <Divider />
      <Typography variant="subtitle1" fontWeight={600}>
        {t("realname.provider")}
      </Typography>
      <TextField
        select
        size="small"
        label={t("realname.defaultProvider")}
        value={values["realname_provider"] ?? "ojwyun"}
        onChange={(e) => setValue("realname_provider", e.target.value)}
      >
        <MenuItem value="ojwyun">ojwyun</MenuItem>
      </TextField>
      {textFields.map(([key, label]) => (
        <TextField
          key={key}
          size="small"
          label={t(label)}
          value={values[key] ?? ""}
          onChange={(e) => setValue(key, e.target.value)}
          multiline={
            key === "realname_notice" || key === "realname_new_user_prompt_text" || key === "realname_in_progress_html"
          }
          minRows={
            key === "realname_notice" || key === "realname_new_user_prompt_text" || key === "realname_in_progress_html"
              ? 3
              : undefined
          }
          helperText={
            key === "realname_in_progress_html"
              ? t("realname.inProgressHtmlHint")
              : key === "realname_notice" || key === "realname_new_user_prompt_text"
                ? t("realname.htmlSupported")
                : undefined
          }
          placeholder={key === "realname_in_progress_html" ? t("application:realname.inProgressFallback") : undefined}
        />
      ))}
      <TextField
        size="small"
        label={t("realname.key")}
        value={values["realname_ojwyun_key"] ?? ""}
        onChange={(e) => setValue("realname_ojwyun_key", e.target.value)}
        helperText={t("realname.keyHint")}
      />
      <TextField
        size="small"
        label={t("realname.keycode")}
        value={values["realname_ojwyun_keycode"] ?? ""}
        onChange={(e) => setValue("realname_ojwyun_keycode", e.target.value)}
        helperText={t("realname.keycodeHint")}
      />
      <TextField
        label={t("realname.providersConfig")}
        size="small"
        multiline
        minRows={3}
        value={values["realname_providers"] ?? ""}
        onChange={(e) => setValue("realname_providers", e.target.value)}
        helperText={t("realname.providersConfigHint")}
      />

      <Divider />
      <Typography variant="subtitle1" fontWeight={600}>
        {t("realname.billing")}
      </Typography>
      <TextField
        select
        size="small"
        label={t("realname.defaultPriceUnit")}
        value={values["realname_default_price_unit"] ?? "credit"}
        onChange={(e) => setValue("realname_default_price_unit", e.target.value)}
      >
        {Object.entries(priceUnits).map(([k, v]) => (
          <MenuItem key={k} value={k}>
            {t(v)}
          </MenuItem>
        ))}
      </TextField>
      <TextField
        select
        size="small"
        label={t("realname.legacyPolicy")}
        value={values["realname_legacy_file_policy"] ?? "allow"}
        onChange={(e) => setValue("realname_legacy_file_policy", e.target.value)}
        helperText={t("realname.legacyHint")}
      >
        <MenuItem value="allow">{t("realname.legacyAllow")}</MenuItem>
        <MenuItem value="deny">{t("realname.legacyDeny")}</MenuItem>
        <MenuItem value="grace">{t("realname.legacyGrace")}</MenuItem>
      </TextField>

      <SavingFloat in={dirty} submitting={saving} revert={revert} submit={save} />
    </Stack>
  );
};

// New templates inherit the site-wide defaults configured on the settings tab
// ("default price unit" / "default free count"); passing them in keeps those two
// settings meaningful instead of being stored and never read.
const emptyTemplate = (defaults?: {
  priceUnit?: string;
  freeCount?: number;
  provider?: string;
}): Partial<RealnameTemplate> => ({
  name: "",
  description: "",
  provider: defaults?.provider ?? "ojwyun",
  methods: ["h5_authority"],
  price: 0,
  price_unit: defaults?.priceUnit ?? "credit",
  free_count: defaults?.freeCount ?? 0,
  valid_months: 0,
  h5_type: 1,
  notice: "",
  sort: 0,
  preview_required: false,
  enabled: true,
});

const TemplateDialog = ({
  open,
  value,
  providers,
  onClose,
  onSaved,
}: {
  open: boolean;
  value: Partial<RealnameTemplate>;
  providers: string[];
  onClose: () => void;
  onSaved: () => void;
}) => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const [form, setForm] = useState<Partial<RealnameTemplate>>(value);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => setForm(value), [value]);

  const update = (patch: Partial<RealnameTemplate>) => setForm((prev) => ({ ...prev, ...patch }));

  const toggleMethod = (method: string) => {
    const current = form.methods ?? [];
    update({
      methods: current.includes(method) ? current.filter((m) => m !== method) : [...current, method],
    });
  };

  const save = () => {
    setSaving(true);
    setError("");
    dispatch(saveRealnameTemplate(form))
      .then(() => {
        onSaved();
        onClose();
      })
      .catch((e) => {
        // Keep the dialog open and show the reason: a rejected save (empty
        // name, no method selected) must not look like a success.
        setError(e instanceof Error ? e.message : t("realname.saveFailed"));
      })
      .finally(() => setSaving(false));
  };

  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{form.id ? t("realname.editTemplate") : t("realname.createTemplate")}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {error && (
            <Typography variant="body2" color="error">
              {error}
            </Typography>
          )}
          <TextField
            label={t("realname.name")}
            size="small"
            value={form.name ?? ""}
            onChange={(e) => update({ name: e.target.value })}
          />
          <TextField
            label={t("realname.description")}
            size="small"
            multiline
            minRows={2}
            value={form.description ?? ""}
            onChange={(e) => update({ description: e.target.value })}
          />
          <TextField
            select
            label={t("realname.providerLabel")}
            size="small"
            value={form.provider ?? "ojwyun"}
            onChange={(e) => update({ provider: e.target.value })}
          >
            {(providers.length ? providers : ["ojwyun"]).map((name) => (
              <MenuItem key={name} value={name}>
                {name}
              </MenuItem>
            ))}
          </TextField>
          <Box>
            <Typography variant="body2" sx={{ mb: 1 }}>
              {t("realname.methods")}
            </Typography>
            {Object.entries(methodNames).map(([key, label]) => (
              <FormControlLabel
                key={key}
                control={<Checkbox checked={(form.methods ?? []).includes(key)} onChange={() => toggleMethod(key)} />}
                label={t(label)}
              />
            ))}
          </Box>
          {(form.methods ?? []).includes("h5_authority") && (
            <TextField
              select
              label={t("realname.h5Type")}
              size="small"
              value={form.h5_type ?? 1}
              onChange={(e) => update({ h5_type: Number(e.target.value) })}
              helperText={t("realname.h5TypeHint")}
            >
              <MenuItem value={1}>{t("realname.h5Type1")}</MenuItem>
              <MenuItem value={2}>{t("realname.h5Type2")}</MenuItem>
              <MenuItem value={3}>{t("realname.h5Type3")}</MenuItem>
            </TextField>
          )}
          <Stack direction="row" spacing={2}>
            <TextField
              label={t("realname.price")}
              size="small"
              type="number"
              value={form.price ?? 0}
              onChange={(e) => update({ price: Number(e.target.value) })}
              helperText={t("realname.priceHint")}
            />
            <TextField
              select
              label={t("realname.priceUnitLabel")}
              size="small"
              value={form.price_unit ?? "credit"}
              onChange={(e) => update({ price_unit: e.target.value })}
            >
              {Object.entries(priceUnits).map(([k, v]) => (
                <MenuItem key={k} value={k}>
                  {t(v)}
                </MenuItem>
              ))}
            </TextField>
            <TextField
              label={t("realname.freeCount")}
              size="small"
              type="number"
              value={form.free_count ?? 0}
              onChange={(e) => update({ free_count: Number(e.target.value) })}
            />
          </Stack>
          <Stack direction="row" spacing={2}>
            <TextField
              label={t("realname.validMonths")}
              size="small"
              type="number"
              value={form.valid_months ?? 0}
              onChange={(e) => update({ valid_months: Number(e.target.value) })}
              helperText={t("realname.validHint")}
            />
            <TextField
              label={t("realname.sort")}
              size="small"
              type="number"
              value={form.sort ?? 0}
              onChange={(e) => update({ sort: Number(e.target.value) })}
            />
          </Stack>
          <TextField
            label={t("realname.templateNotice")}
            size="small"
            multiline
            minRows={2}
            value={form.notice ?? ""}
            onChange={(e) => update({ notice: e.target.value })}
            helperText={t("realname.htmlSupported")}
          />
          <FormControlLabel
            control={
              <Switch checked={form.enabled !== false} onChange={(e) => update({ enabled: e.target.checked })} />
            }
            label={t("realname.enable")}
          />
          <FormControlLabel
            control={
              <Switch
                checked={form.preview_required === true}
                onChange={(e) => update({ preview_required: e.target.checked })}
              />
            }
            label={t("realname.previewRequired")}
          />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t("realname.cancel")}</Button>
        <Button variant="contained" onClick={save} disabled={saving || !form.name || !(form.methods?.length)}>
          {t("realname.save")}
        </Button>
      </DialogActions>
    </Dialog>
  );
};

const TemplateTab = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const paymentSetting = useAppSelector((state) => state.siteConfig.vas?.config?.payment);
  const [templates, setTemplates] = useState<RealnameTemplate[]>([]);
  const [editing, setEditing] = useState<Partial<RealnameTemplate>>();
  const [open, setOpen] = useState(false);
  // Deleting a template leaves bound groups unable to verify, so it is confirmed
  // in a dialog instead of window.confirm (which is a raw browser popup on phones).
  const [deleteTarget, setDeleteTarget] = useState<RealnameTemplate | null>(null);
  const [providerNames, setProviderNames] = useState<string[]>([]);
  const [templateLoading, setTemplateLoading] = useState(false);
  const [templateError, setTemplateError] = useState("");
  const [templateDefaults, setTemplateDefaults] = useState<{ priceUnit: string; freeCount: number; provider: string }>({
    priceUnit: "credit",
    freeCount: 0,
    provider: "ojwyun",
  });

  const load = () => {
    setTemplateLoading(true);
    setTemplateError("");
    dispatch(listRealnameTemplates())
      .then((resp) => setTemplates(resp ?? []))
      .catch((e) => setTemplateError(e instanceof Error ? e.message : t("realname.loadFailed")))
      .finally(() => setTemplateLoading(false));
  };

  useEffect(() => {
    // Template prices are rendered with the site currency, which lives in the VAS
    // section; the admin shell never loads it.
    dispatch(loadSiteConfig("vas"));
    load();
  }, [dispatch]);

  useEffect(() => {
    dispatch(getAdminRealnameSettings())
      .then((resp) => {
        const names = (resp?.providers ?? []).map((p) => p.provider).filter((name) => !!name);
        if (names.length) {
          setProviderNames(names);
        }
        const unit = resp?.values?.["realname_default_price_unit"];
        const free = Number(resp?.values?.["realname_default_free_count"] ?? 0);
        // Preselect the admin-configured default provider for new templates; an
        // unregistered value falls back to the first available provider.
        const configured = resp?.values?.["realname_provider"];
        const provider = configured && names.includes(configured) ? configured : (names[0] ?? "ojwyun");
        setTemplateDefaults({
          priceUnit: unit === "balance" || unit === "payment" ? unit : "credit",
          freeCount: Number.isFinite(free) && free > 0 ? Math.trunc(free) : 0,
          provider,
        });
      })
      .catch(() => undefined);
  }, [dispatch]);

  const confirmRemove = () => {
    if (!deleteTarget) {
      return;
    }
    const id = deleteTarget.id;
    setDeleteTarget(null);
    dispatch(deleteRealnameTemplate(id))
      .then(load)
      .catch((e) => setTemplateError(e instanceof Error ? e.message : t("realname.deleteFailed")));
  };

  return (
    <Stack spacing={2}>
      <Box>
        <Button
          startIcon={<Add />}
          variant="contained"
          onClick={() => {
            setEditing(emptyTemplate(templateDefaults));
            setOpen(true);
          }}
        >
          {t("realname.newTemplate")}
        </Button>
      </Box>
      {templateLoading && <LinearProgress />}
      {templateError && (
        <Alert severity="error" onClose={() => setTemplateError("")}>
          {templateError}
        </Alert>
      )}
      <TableContainer component={StyledTableContainerPaper}>
        {/* minWidth must be >= the sum of the declared column widths (830px),
            otherwise fixed layout still hands the table a narrower box than its
            columns need and the browser shrinks every column proportionally -
            which is what wrapped the method list and the validity text onto a
            second line and stretched the row. At 830 the container scrolls
            horizontally on a narrow screen instead of squeezing the cells. */}
        <Table size="small" stickyHeader sx={{ minWidth: 830, tableLayout: "fixed" }}>
          <TableHead>
            <TableRow>
              <TableCell width={160}>{t("realname.colName")}</TableCell>
              <TableCell width={90}>{t("realname.colProvider")}</TableCell>
              <TableCell width={140}>{t("realname.colMethods")}</TableCell>
              <TableCell align="right" width={90}>{t("realname.colPrice")}</TableCell>
              <TableCell align="right" width={70}>{t("realname.colFree")}</TableCell>
              <TableCell align="right" width={90}>{t("realname.colValidity")}</TableCell>
              <TableCell width={80}>{t("realname.colStatus")}</TableCell>
              <TableCell align="right" width={110}>{t("realname.colActions")}</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {templates.map((tpl) => (
              <TableRow key={tpl.id}>
                {/* NoWrapTableCell + NoWrapTypography (the project's standard
                    pair) keep a long template name or a long "face / idcard /
                    bankcard" method list on one line and clip it with an
                    ellipsis. Plain TableCell let the text wrap, which is what
                    made a single row twice as tall as its neighbours. */}
                <NoWrapTableCell>
                  <NoWrapTypography variant="inherit">{tpl.name}</NoWrapTypography>
                </NoWrapTableCell>
                <NoWrapTableCell>
                  <NoWrapTypography variant="inherit">{tpl.provider}</NoWrapTypography>
                </NoWrapTableCell>
                <NoWrapTableCell>
                  <NoWrapTypography variant="inherit">
                    {tpl.methods.map((m) => (methodNames[m] ? t(methodNames[m]) : m)).join(" / ")}
                  </NoWrapTypography>
                </NoWrapTableCell>
                <NoWrapTableCell align="right">
                  <NoWrapTypography variant="inherit">
                    {tpl.price === 0
                      ? t("realname.free")
                      : tpl.price_unit === "payment"
                        ? formatPrice(
                            paymentSetting?.currency_mark ?? "¥",
                            tpl.price,
                            paymentSetting?.currency_unit ?? 100,
                          )
                        : `${tpl.price} ${priceUnits[tpl.price_unit] ? t(priceUnits[tpl.price_unit]) : tpl.price_unit}`}
                  </NoWrapTypography>
                </NoWrapTableCell>
                <NoWrapTableCell align="right">
                  <NoWrapTypography variant="inherit">{tpl.free_count}</NoWrapTypography>
                </NoWrapTableCell>
                <NoWrapTableCell align="right">
                  <NoWrapTypography variant="inherit">
                    {tpl.valid_months === 0 ? t("realname.permanent") : t("realname.months", { count: tpl.valid_months })}
                  </NoWrapTypography>
                </NoWrapTableCell>
                <NoWrapTableCell>
                  <Chip
                    size="small"
                    label={tpl.enabled ? t("realname.enabledTag") : t("realname.disabledTag")}
                    color={tpl.enabled ? "success" : "default"}
                    sx={{ maxWidth: "100%", "& .MuiChip-label": { overflow: "hidden", textOverflow: "ellipsis" } }}
                  />
                </NoWrapTableCell>
                <NoWrapTableCell align="right">
                  <Button
                    size="small"
                    onClick={() => {
                      setEditing(tpl);
                      setOpen(true);
                    }}
                  >
                    {t("realname.edit")}
                  </Button>
                  <IconButton size="small" onClick={() => setDeleteTarget(tpl)}>
                    <Delete fontSize="small" />
                  </IconButton>
                </NoWrapTableCell>
              </TableRow>
            ))}
            {templates.length === 0 && !templateLoading && (
              <TableRow>
                <TableCell colSpan={7} align="center" sx={{ py: 4 }}>
                  <Typography variant="body2" color="text.secondary">
                    {t("realname.templateEmpty")}
                  </Typography>
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>
      <Dialog open={!!deleteTarget} onClose={() => setDeleteTarget(null)} maxWidth="xs" fullWidth>
        <DialogTitle>{t("realname.deleteTemplateTitle")}</DialogTitle>
        <DialogContent>
          <Typography variant="body2">{t("realname.deleteConfirm")}</Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setDeleteTarget(null)}>{t("realname.cancel")}</Button>
          <Button color="error" variant="contained" onClick={confirmRemove}>
            {t("realname.delete")}
          </Button>
        </DialogActions>
      </Dialog>
      <TemplateDialog
        open={open}
        value={editing ?? emptyTemplate(templateDefaults)}
        providers={providerNames}
        onClose={() => setOpen(false)}
        onSaved={load}
      />
    </Stack>
  );
};

const logActionNames: Record<string, string> = {
  submit: "realname.logSubmit",
  verified: "realname.logVerified",
  rejected: "realname.logRejected",
  callback_error: "realname.logCallbackError",
  provider_error: "realname.logProviderError",
  cancel: "realname.logCancel",
  paid: "realname.logPaid",
  admin_view: "realname.logAdminView",
  admin_verified: "realname.logAdminVerified",
  admin_rejected: "realname.logAdminRejected",
  admin_revoked: "realname.logAdminRevoked",
  admin_reset: "realname.logAdminReset",
  group_upgraded: "realname.logGroupUpgraded",
  group_reverted: "realname.logGroupReverted",
};

const InfoRow = ({ label, value }: { label: string; value?: ReactNode }) => (
  <Stack direction="row" spacing={1} alignItems="flex-start">
    <Typography variant="body2" color="text.secondary" sx={{ minWidth: 88, flexShrink: 0 }}>
      {label}
    </Typography>
    <Box sx={{ typography: "body2", wordBreak: "break-all", minWidth: 0 }}>{value ?? "-"}</Box>
  </Stack>
);

const LogTimeline = ({ logs, showRecord }: { logs?: RealnameOperationLog[]; showRecord?: boolean }) => {
  const { t } = useTranslation("dashboard");
  if (!logs || logs.length === 0) {
    return (
      <Typography variant="body2" color="text.secondary">
        {t("realname.noLogs")}
      </Typography>
    );
  }
  return (
    <>
      {logs.map((log) => (
        <Stack key={log.id} spacing={0.5} sx={{ pl: 1.5, borderLeft: "2px solid", borderColor: "divider" }}>
          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap">
            <Chip
              size="small"
              variant="outlined"
              label={logActionNames[log.action] ? t(logActionNames[log.action]) : log.action}
            />
            {showRecord && !!log.verification_id && (
              <Typography variant="caption" color="text.secondary">
                #{log.verification_id}
              </Typography>
            )}
            <Typography variant="caption" color="text.secondary">
              {new Date(log.created_at).toLocaleString()}
            </Typography>
            {!!log.operator_id && (
              <Typography variant="caption" color="text.secondary">
                admin #{log.operator_id}
              </Typography>
            )}
          </Stack>
          {log.detail && (
            <Typography variant="body2" sx={{ whiteSpace: "pre-wrap", wordBreak: "break-word", fontSize: 12 }}>
              {log.detail}
            </Typography>
          )}
        </Stack>
      ))}
    </>
  );
};

const VerificationDetailDialog = ({ id, onClose }: { id: number; onClose: () => void }) => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const [detail, setDetail] = useState<AdminRealnameVerificationDetail>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState("");

  useEffect(() => {
    setLoading(true);
    setError("");
    setDetail(undefined);
    dispatch(getAdminRealnameVerification(id))
      .then((resp) => setDetail(resp))
      .catch((e) => setError(e instanceof Error ? e.message : t("realname.loadFailed")))
      .finally(() => setLoading(false));
    // `t` is deliberately omitted: i18next keeps it stable per language, and
    // adding it here would refetch the record on every language switch.
  }, [dispatch, id]);

  const copy = (field: string, value?: string) => {
    if (!value) {
      return;
    }
    if (!navigator.clipboard) {
      // Plain-HTTP pages (self-hosted LAN without TLS) have no Clipboard API. Defer
      // to the shared helper, which tells the user to copy the value manually
      // instead of leaving the button silently broken.
      copyToClipboard(value);
      return;
    }
    navigator.clipboard
      .writeText(value)
      .then(() => {
        setCopied(field);
        setTimeout(() => setCopied(""), 2000);
      })
      .catch((err) => console.warn("Failed to copy real-name detail", err));
  };

  const copyButton = (field: string, value?: string) =>
    value ? (
      <Stack direction="row" spacing={0.5} alignItems="center">
        <IconButton size="small" onClick={() => copy(field, value)} title={t("realname.copy")}>
          <ContentCopy fontSize="inherit" />
        </IconButton>
        {copied === field && (
          <Typography variant="caption" color="success.main">
            {t("realname.copied")}
          </Typography>
        )}
      </Stack>
    ) : null;

  return (
    <Dialog open fullWidth maxWidth="md" onClose={onClose}>
      <DialogTitle>{t("realname.detailTitle")}</DialogTitle>
      <DialogContent dividers>
        {loading && (
          <Stack alignItems="center" sx={{ py: 4 }}>
            <CircularProgress size={28} />
          </Stack>
        )}
        {!loading && error && (
          <Typography variant="body2" color="error">
            {error}
          </Typography>
        )}
        {!loading && !error && detail && (
          <Stack spacing={2}>
            <Stack spacing={1}>
              <Typography variant="subtitle2">{t("realname.detailBasic")}</Typography>
              <InfoRow label={t("realname.detailId")} value={detail.id} />
              <InfoRow label={t("realname.colUser")} value={detail.user_name || detail.user_email || detail.user_id} />
              <InfoRow label={t("realname.colTemplate")} value={detail.template_name || detail.template_id} />
              <InfoRow
                label={t("realname.colStatus")}
                value={
                  <Chip
                    size="small"
                    label={statusNames[detail.status ?? ""] ? t(statusNames[detail.status ?? ""]) : detail.status}
                  />
                }
              />
              <InfoRow
                label={t("realname.colMethods")}
                value={methodNames[detail.method ?? ""] ? t(methodNames[detail.method ?? ""]) : detail.method}
              />
              <InfoRow label={t("realname.detailProvider")} value={detail.provider} />
              <InfoRow
                label={t("realname.detailCreatedAt")}
                value={detail.created_at ? new Date(detail.created_at).toLocaleString() : "-"}
              />
              <InfoRow
                label={t("realname.colVerifiedAt")}
                value={detail.verified_at ? new Date(detail.verified_at).toLocaleString() : "-"}
              />
              <InfoRow
                label={t("realname.detailExpiresAt")}
                value={detail.expires_at ? new Date(detail.expires_at).toLocaleString() : "-"}
              />
            </Stack>

            <Divider />

            <Stack spacing={1}>
              <Typography variant="subtitle2">{t("realname.detailPersonal")}</Typography>
              <InfoRow
                label={t("realname.realNameFull")}
                value={
                  <Stack direction="row" spacing={0.5} alignItems="center">
                    <Typography variant="body2">{detail.real_name || detail.real_name_mask || "-"}</Typography>
                    {copyButton("name", detail.real_name)}
                  </Stack>
                }
              />
              <InfoRow
                label={t("realname.idCardFull")}
                value={
                  <Stack direction="row" spacing={0.5} alignItems="center">
                    <Typography variant="body2">{detail.id_card || detail.id_card_mask || "-"}</Typography>
                    {copyButton("idcard", detail.id_card)}
                  </Stack>
                }
              />
              {detail.decrypt_error && (
                <Alert severity="warning" variant="outlined">
                  {t("realname.decryptFailed")}
                </Alert>
              )}
              <Typography variant="caption" color="text.secondary">
                {t("realname.auditNotice")}
              </Typography>
            </Stack>

            {detail.fail_reason && (
              <>
                <Divider />
                <Stack spacing={1}>
                  <Typography variant="subtitle2" color="error">
                    {t("realname.detailFailReason")}
                  </Typography>
                  <Typography variant="body2" sx={{ whiteSpace: "pre-wrap", wordBreak: "break-word" }}>
                    {detail.fail_reason}
                  </Typography>
                </Stack>
              </>
            )}

            <Divider />

            <Stack spacing={1}>
              <Typography variant="subtitle2">{t("realname.logsTitle")}</Typography>
              <LogTimeline logs={detail.logs} />
            </Stack>
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t("realname.close")}</Button>
      </DialogActions>
    </Dialog>
  );
};

export const UserRealnameDialog = ({ userId, onClose }: { userId: number; onClose: () => void }) => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const [detail, setDetail] = useState<AdminUserRealnameDetail>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  useEffect(() => {
    setLoading(true);
    setError("");
    setDetail(undefined);
    dispatch(getAdminUserRealname(userId))
      .then((resp) => setDetail(resp))
      .catch((e) => setError(e instanceof Error ? e.message : t("realname.loadFailed")))
      .finally(() => setLoading(false));
    // `t` is deliberately omitted: it stays stable per language.
  }, [dispatch, userId]);

  const active = detail?.records?.find((r) => r.valid);

  return (
    <Dialog open fullWidth maxWidth="md" onClose={onClose}>
      <DialogTitle>{t("realname.userDetailTitle")}</DialogTitle>
      <DialogContent dividers>
        {loading && (
          <Stack alignItems="center" sx={{ py: 4 }}>
            <CircularProgress size={28} />
          </Stack>
        )}
        {!loading && error && (
          <Typography variant="body2" color="error">
            {error}
          </Typography>
        )}
        {!loading && !error && detail && (
          <Stack spacing={2}>
            <Stack spacing={1}>
              <Typography variant="subtitle2">{t("realname.detailBasic")}</Typography>
              <InfoRow label={t("realname.colUser")} value={detail.user_name || detail.user_email || detail.user_id} />
              <InfoRow label={t("realname.detailId")} value={detail.user_id} />
            </Stack>

            <Divider />

            <Stack spacing={1}>
              <Typography variant="subtitle2">{t("realname.activeTitle")}</Typography>
              {active ? (
                <>
                  <InfoRow
                    label={t("realname.realNameFull")}
                    value={active.real_name || active.real_name_mask || "-"}
                  />
                  <InfoRow label={t("realname.idCardFull")} value={active.id_card || active.id_card_mask || "-"} />
                  <InfoRow
                    label={t("realname.colVerifiedAt")}
                    value={active.verified_at ? new Date(active.verified_at).toLocaleString() : "-"}
                  />
                  <InfoRow
                    label={t("realname.detailExpiresAt")}
                    value={active.expires_at ? new Date(active.expires_at).toLocaleString() : t("realname.permanent")}
                  />
                </>
              ) : (
                <Typography variant="body2" color="text.secondary">
                  {t("realname.noActive")}
                </Typography>
              )}
            </Stack>

            <Divider />

            <Stack spacing={1}>
              <Typography variant="subtitle2">
                {t("realname.recordsTitle")}（{detail.records?.length ?? 0}）
              </Typography>
              {detail.records?.map((r) => (
                <Stack
                  key={r.id}
                  spacing={0.5}
                  sx={{ p: 1, border: "1px solid", borderColor: "divider", borderRadius: 1 }}
                >
                  <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap">
                    <Typography variant="caption" color="text.secondary">
                      #{r.id}
                    </Typography>
                    <Chip
                      size="small"
                      label={statusNames[r.status ?? ""] ? t(statusNames[r.status ?? ""]) : r.status}
                    />
                    {r.valid && <Chip size="small" color="success" label={t("realname.validBadge")} />}
                    <Typography variant="caption" color="text.secondary">
                      {new Date(r.created_at).toLocaleString()}
                    </Typography>
                  </Stack>
                  <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap">
                    <Typography variant="body2" noWrap title={r.template_name || String(r.template_id)}>
                      {r.template_name || `#${r.template_id}`}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {methodNames[r.method ?? ""] ? t(methodNames[r.method ?? ""]) : r.method}
                    </Typography>
                  </Stack>
                  <Typography variant="body2" color="text.secondary">
                    {r.real_name_mask} {r.id_card_mask}
                  </Typography>
                  {r.fail_reason && (
                    <Typography variant="body2" color="error" sx={{ whiteSpace: "pre-wrap", wordBreak: "break-word" }}>
                      {r.fail_reason}
                    </Typography>
                  )}
                </Stack>
              ))}
            </Stack>

            <Divider />

            <Stack spacing={1}>
              <Typography variant="subtitle2">{t("realname.logsTitle")}</Typography>
              <LogTimeline logs={detail.logs} showRecord />
            </Stack>
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t("realname.close")}</Button>
      </DialogActions>
    </Dialog>
  );
};

const RecordTab = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const [items, setItems] = useState<AdminRealnameVerificationItem[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [filters, setFilters] = useState({ status: "", templateID: "", user: "", keyword: "" });
  const [applied, setApplied] = useState(filters);
  const [templates, setTemplates] = useState<RealnameTemplate[]>([]);
  const [selected, setSelected] = useState<number[]>([]);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [recordLoading, setRecordLoading] = useState(false);
  const [pageSize, setPageSize] = useState(20);
  const [detailId, setDetailId] = useState<number>();
  // Grouped (one row per user) is the default view; the flat list stays
  // available for auditing single attempts.
  const [grouped, setGrouped] = useState(true);
  const [userDetailId, setUserDetailId] = useState<number>();

  const load = () => {
    setRecordLoading(true);
    dispatch(
      listRealnameVerifications({
        page,
        page_size: pageSize,
        status: applied.status || undefined,
        template_id: applied.templateID ? Number(applied.templateID) : undefined,
        user_id: applied.user || undefined,
        keyword: applied.keyword || undefined,
        group_by_user: grouped,
      }),
    )
      .then((resp) => {
        setItems(resp?.items ?? []);
        setTotal(resp?.total ?? 0);
        setSelected([]);
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("realname.loadFailed")))
      .finally(() => setRecordLoading(false));
  };

  useEffect(load, [dispatch, page, pageSize, applied, grouped]);

  useEffect(() => {
    dispatch(listRealnameTemplates())
      .then((resp) => setTemplates(resp ?? []))
      .catch(() => undefined);
  }, [dispatch]);

  const act = (action: "verified" | "rejected" | "revoked" | "reset") => {
    if (!selected.length) return;
    const selectedItems = items.filter((i) => selected.includes(i.id!));
    const userIDs = selectedItems.map((i) => i.user_id).filter((v): v is number => !!v);
    // 聚合视图选中的是「人」：按用户提交，后端会展开为需要变更的记录
    // （撤销/重置会覆盖该用户全部有效记录，避免旧记录继续生效）。
    const payload =
      grouped && userIDs.length === selectedItems.length
        ? { user_ids: userIDs, action, reason }
        : { ids: selected, action, reason };
    setBusy(true);
    setError("");
    dispatch(batchRealname(payload))
      .then(load)
      .catch((e) => setError(e instanceof Error ? e.message : t("realname.saveFailed")))
      .finally(() => setBusy(false));
  };

  return (
    <Stack spacing={2}>
      <FormControlLabel
        control={
          <Switch
            checked={grouped}
            onChange={(e) => {
              setGrouped(e.target.checked);
              setPage(1);
            }}
          />
        }
        label={t("realname.groupByUser")}
      />
      {error && (
        <Typography variant="body2" color="error">
          {error}
        </Typography>
      )}
      <Stack direction="row" spacing={2} alignItems="center" flexWrap="wrap">
        <TextField
          select
          size="small"
          label={t("realname.statusFilter")}
          value={filters.status}
          onChange={(e) => setFilters((prev) => ({ ...prev, status: e.target.value }))}
          sx={{ minWidth: 140 }}
        >
          <MenuItem value="">{t("realname.all")}</MenuItem>
          {Object.entries(statusNames).map(([k, v]) => (
            <MenuItem key={k} value={k}>
              {t(v)}
            </MenuItem>
          ))}
        </TextField>
        <TextField
          select
          size="small"
          label={t("realname.colTemplate")}
          value={filters.templateID}
          onChange={(e) => setFilters((prev) => ({ ...prev, templateID: e.target.value }))}
          sx={{ minWidth: 160 }}
        >
          <MenuItem value="">{t("realname.all")}</MenuItem>
          {templates.map((tpl) => (
            <MenuItem key={tpl.id} value={String(tpl.id)}>
              {tpl.name}
            </MenuItem>
          ))}
        </TextField>
        <TextField
          size="small"
          label={t("realname.filterUser")}
          value={filters.user}
          onChange={(e) => setFilters((prev) => ({ ...prev, user: e.target.value }))}
          sx={{ minWidth: 170 }}
        />
        <TextField
          size="small"
          label={t("realname.filterKeyword")}
          value={filters.keyword}
          onChange={(e) => setFilters((prev) => ({ ...prev, keyword: e.target.value }))}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              setPage(1);
              setApplied({ ...filters });
            }
          }}
          sx={{ minWidth: 200 }}
        />
        <Button
          variant="contained"
          onClick={() => {
            setPage(1);
            setApplied({ ...filters });
          }}
        >
          {t("realname.applyFilter")}
        </Button>
        <Button
          onClick={() => {
            const cleared = { status: "", templateID: "", user: "", keyword: "" };
            setFilters(cleared);
            setApplied(cleared);
            setPage(1);
          }}
        >
          {t("realname.resetFilter")}
        </Button>
      </Stack>

      <Stack direction="row" spacing={2} alignItems="center" flexWrap="wrap">
        <TextField
          size="small"
          label={t("realname.reason")}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
          sx={{ minWidth: 220 }}
        />
        <Button variant="outlined" disabled={busy || !selected.length} onClick={() => act("verified")}>
          {t("realname.markVerified")}
        </Button>
        <Button color="error" variant="outlined" disabled={busy || !selected.length} onClick={() => act("rejected")}>
          {t("realname.markRejected")}
        </Button>
        <Button variant="outlined" disabled={busy || !selected.length} onClick={() => act("revoked")}>
          {t("realname.revoke")}
        </Button>
        <Button variant="outlined" disabled={busy || !selected.length} onClick={() => act("reset")}>
          {t("realname.reset")}
        </Button>
      </Stack>

      {recordLoading && <LinearProgress />}
      {error && (
        <Alert severity="error" onClose={() => setError("")}>
          {error}
        </Alert>
      )}

      <TableContainer component={StyledTableContainerPaper}>
        {/* 1168 = 48 + 200 + 220 + 110 + 140 + 110 + 160 + 180, the sum of the
            declared column widths. A smaller minWidth let fixed layout crush the
            columns below their declared size on narrow screens, so the masked
            name/id-card pair and the timestamp wrapped and the rows grew taller. */}
        <Table size="small" stickyHeader sx={{ minWidth: 1168, tableLayout: "fixed" }}>
          <TableHead>
            <TableRow>
              <TableCell padding="checkbox" width={48}>
                <Checkbox
                  checked={items.length > 0 && selected.length === items.length}
                  indeterminate={selected.length > 0 && selected.length < items.length}
                  onChange={(e) => setSelected(e.target.checked ? items.map((i) => i.id!) : [])}
                />
              </TableCell>
              <TableCell width={200}>{t("realname.colUser")}</TableCell>
              <TableCell width={220}>{t("realname.colTemplate")}</TableCell>
              <TableCell width={110}>{t("realname.colStatus")}</TableCell>
              <TableCell width={140}>{t("realname.colPaid")}</TableCell>
              <TableCell width={110}>{t("realname.colMethods")}</TableCell>
              <TableCell width={160}>{t("realname.colRealname")}</TableCell>
              <TableCell width={180}>{t("realname.colVerifiedAt")}</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {items.map((item) => (
              <TableRow
                key={item.id}
                hover
                sx={{ cursor: "pointer" }}
                onClick={() => {
                  if (grouped && item.user_id) {
                    setUserDetailId(item.user_id);
                  } else {
                    setDetailId(item.id!);
                  }
                }}
              >
                <TableCell padding="checkbox" onClick={(e) => e.stopPropagation()}>
                  <Checkbox
                    checked={selected.includes(item.id!)}
                    onChange={(e) =>
                      setSelected((prev) =>
                        e.target.checked ? [...prev, item.id!] : prev.filter((id) => id !== item.id),
                      )
                    }
                  />
                </TableCell>
                <NoWrapTableCell>
                  <NoWrapTypography
                    variant="inherit"
                    title={item.user_name || item.user_email || (item.user_id ? String(item.user_id) : "")}
                  >
                    {item.user_name || item.user_email || item.user_id}
                  </NoWrapTypography>
                </NoWrapTableCell>
                <NoWrapTableCell>
                  <NoWrapTypography
                    variant="inherit"
                    title={item.template_name || (item.template_id ? String(item.template_id) : "")}
                  >
                    {item.template_name || `#${item.template_id}`}
                  </NoWrapTypography>
                </NoWrapTableCell>
                <NoWrapTableCell>
                  {/* flexWrap:"wrap" let the "valid" badge drop onto a second line
                      inside the cell, which raised the row height; the chips are
                      small enough to stay side by side, and the cell clips them
                      with an ellipsis instead of growing. */}
                  <Stack direction="row" spacing={0.5} alignItems="center" sx={{ minWidth: 0 }}>
                    <Chip
                      size="small"
                      label={statusNames[item.status ?? ""] ? t(statusNames[item.status ?? ""]) : item.status}
                      sx={{ maxWidth: "100%", "& .MuiChip-label": { overflow: "hidden", textOverflow: "ellipsis" } }}
                    />
                    {/* 聚合视图里最新一次尝试可能失败，但用户仍持有有效实名 */}
                    {grouped && item.has_valid_verification && item.status !== "verified" && (
                      <Chip
                        size="small"
                        variant="outlined"
                        color="success"
                        label={t("realname.validBadge")}
                        sx={{ flexShrink: 0 }}
                      />
                    )}
                  </Stack>
                </NoWrapTableCell>
                <NoWrapTableCell>
                  {item.renewal ? (
                    <Tooltip
                      title={t("realname.renewalHint", {
                        fee: item.paid_fee ?? 0,
                        order: item.paid_order_id ?? 0,
                      })}
                    >
                      <Chip size="small" color="info" label={t("realname.renewalState")} />
                    </Tooltip>
                  ) : item.paid ? (
                    <Chip size="small" label={t("realname.paidState")} />
                  ) : item.status === "pending_payment" ? (
                    <NoWrapTypography variant="body2" color="text.secondary">
                      {t("realname.pendingPaymentState")}
                    </NoWrapTypography>
                  ) : (
                    <NoWrapTypography variant="body2" color="text.secondary">
                      {t("realname.freeState")}
                    </NoWrapTypography>
                  )}
                </NoWrapTableCell>
                <NoWrapTableCell>
                  <NoWrapTypography variant="inherit">
                    {methodNames[item.method ?? ""] ? t(methodNames[item.method ?? ""]) : item.method}
                  </NoWrapTypography>
                </NoWrapTableCell>
                <NoWrapTableCell>
                  <NoWrapTypography variant="inherit">
                    {item.real_name_mask} {item.id_card_mask}
                  </NoWrapTypography>
                </NoWrapTableCell>
                <NoWrapTableCell>
                  <NoWrapTypography variant="inherit">
                    {item.verified_at ? new Date(item.verified_at).toLocaleString() : "-"}
                  </NoWrapTypography>
                </NoWrapTableCell>
              </TableRow>
            ))}
            {items.length === 0 && !recordLoading && (
              <TableRow>
                <TableCell colSpan={8} align="center" sx={{ py: 4 }}>
                  <Typography variant="body2" color="text.secondary">
                    {t("realname.recordEmpty")}
                  </Typography>
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>

      <TablePagination
        page={page}
        totalItems={total}
        rowsPerPage={pageSize}
        rowsPerPageOptions={[10, 20, 50, 100]}
        onRowsPerPageChange={(value) => {
          setPage(1);
          setPageSize(value);
        }}
        onChange={(_, value) => setPage(value)}
      />

      {detailId !== undefined && <VerificationDetailDialog id={detailId} onClose={() => setDetailId(undefined)} />}
      {userDetailId !== undefined && (
        <UserRealnameDialog userId={userDetailId} onClose={() => setUserDetailId(undefined)} />
      )}
    </Stack>
  );
};

const RealnameSetting = () => {
  const { t } = useTranslation("dashboard");
  const [tab, setTab] = useState(0);
  const tabs = useMemo(
    () => [
      { label: t("realname.tabSettings"), value: 0 },
      { label: t("realname.tabTemplates"), value: 1 },
      { label: t("realname.tabRecords"), value: 2 },
    ],
    [t],
  );

  return (
    <PageContainer>
      <Container maxWidth="xl">
        <PageHeader title={t("realname.title")} />
        <ResponsiveTabs value={tab} onChange={(_, value) => setTab(value)} tabs={tabs} />
        <Box sx={{ mt: 3 }}>
          {tab === 0 && <SettingTab />}
          {tab === 1 && <TemplateTab />}
          {tab === 2 && <RecordTab />}
        </Box>
      </Container>
    </PageContainer>
  );
};

export default RealnameSetting;
