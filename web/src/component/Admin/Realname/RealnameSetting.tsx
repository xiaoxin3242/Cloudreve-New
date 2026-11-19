import { Add, Delete } from "@mui/icons-material";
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
  Divider,
  FormControlLabel,
  IconButton,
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
  Typography,
} from "@mui/material";
import { useEffect, useMemo, useState } from "react";
import {
  batchRealname,
  deleteRealnameTemplate,
  getAdminRealnameSettings,
  listRealnameTemplates,
  listRealnameVerifications,
  RealnameTemplate,
  RealnameVerification,
  saveAdminRealnameSettings,
  saveRealnameTemplate,
} from "../../../api/realname.ts";
import { useTranslation } from "react-i18next";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { formatPrice } from "../../../util/index.ts";
import PageContainer from "../../Pages/PageContainer.tsx";
import PageHeader from "../../Pages/PageHeader.tsx";
import ResponsiveTabs from "../../Common/ResponsiveTabs.tsx";
import { StyledTableContainerPaper } from "../../Common/StyledComponents.tsx";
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
  ["realname_notify_email", "realname.notifyEmail"],
  ["realname_notify_login", "realname.notifyLogin"],
  ["realname_new_user_prompt", "realname.newUserPrompt"],
] as const;

const textFields = [
  ["realname_ojwyun_endpoint", "realname.endpoint"],
  ["realname_notice", "realname.notice"],
  ["realname_expiry_notify_days", "realname.expiryDays"],
  ["realname_legacy_file_grace_days", "realname.graceDays"],
  ["realname_default_free_count", "realname.defaultFree"],
  ["realname_submit_interval_seconds", "realname.submitInterval"],
  ["realname_max_inflight", "realname.maxInflight"],
  ["realname_new_user_prompt_text", "realname.newUserText"],
] as const;

const SettingTab = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const [values, setValues] = useState<Record<string, string>>({});
  const [initialValues, setInitialValues] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState("");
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
  };

  const save = () => {
    setSaving(true);
    setMessage("");
    dispatch(saveAdminRealnameSettings(values))
      .then(() => {
        setInitialValues(values);
        setMessage(t("realname.saved"));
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
        <Alert severity={message === t("realname.saved") ? "success" : "error"} onClose={() => setMessage("")}>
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
          multiline={key === "realname_notice" || key === "realname_new_user_prompt_text"}
          minRows={key === "realname_notice" || key === "realname_new_user_prompt_text" ? 3 : undefined}
          helperText={
            key === "realname_notice" || key === "realname_new_user_prompt_text"
              ? t("realname.htmlSupported")
              : undefined
          }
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

const emptyTemplate = (): Partial<RealnameTemplate> => ({
  name: "",
  description: "",
  provider: "ojwyun",
  methods: ["h5_authority"],
  price: 0,
  price_unit: "credit",
  free_count: 0,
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
                control={
                  <Checkbox
                    checked={(form.methods ?? []).includes(key)}
                    onChange={() => toggleMethod(key)}
                  />
                }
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
              <Switch
                checked={form.enabled !== false}
                onChange={(e) => update({ enabled: e.target.checked })}
              />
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
        <Button variant="contained" onClick={save} disabled={saving || !form.name}>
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
  const [providerNames, setProviderNames] = useState<string[]>([]);

  const load = () => {
    dispatch(listRealnameTemplates())
      .then((resp) => setTemplates(resp ?? []))
      .catch(() => undefined);
  };

  useEffect(load, [dispatch]);

  useEffect(() => {
    dispatch(getAdminRealnameSettings())
      .then((resp) => {
        const names = (resp?.providers ?? []).map((p) => p.provider).filter((name) => !!name);
        if (names.length) {
          setProviderNames(names);
        }
      })
      .catch(() => undefined);
  }, [dispatch]);

  const remove = (id: number) => {
    // Deleting a template leaves any bound group unable to verify, so require
    // an explicit confirmation instead of acting on a single stray click.
    if (!window.confirm(t("realname.deleteConfirm"))) {
      return;
    }
    dispatch(deleteRealnameTemplate(id)).then(load).catch(() => undefined);
  };

  return (
    <Stack spacing={2}>
      <Box>
        <Button
          startIcon={<Add />}
          variant="contained"
          onClick={() => {
            setEditing(emptyTemplate());
            setOpen(true);
          }}
        >
          {t("realname.newTemplate")}
        </Button>
      </Box>
      <TableContainer component={StyledTableContainerPaper}>
        <Table size="small" stickyHeader>
          <TableHead>
            <TableRow>
              <TableCell>{t("realname.colName")}</TableCell>
              <TableCell>{t("realname.colProvider")}</TableCell>
              <TableCell>{t("realname.colMethods")}</TableCell>
              <TableCell align="right">{t("realname.colPrice")}</TableCell>
              <TableCell align="right">{t("realname.colFree")}</TableCell>
              <TableCell align="right">{t("realname.colValidity")}</TableCell>
              <TableCell>{t("realname.colStatus")}</TableCell>
              <TableCell align="right">{t("realname.colActions")}</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {templates.map((tpl) => (
              <TableRow key={tpl.id}>
                <TableCell>{tpl.name}</TableCell>
                <TableCell>{tpl.provider}</TableCell>
                <TableCell>{tpl.methods.map((m) => (methodNames[m] ? t(methodNames[m]) : m)).join(" / ")}</TableCell>
                <TableCell align="right">
                  {tpl.price === 0
                    ? t("realname.free")
                    : tpl.price_unit === "payment"
                      ? formatPrice(
                          paymentSetting?.currency_mark ?? "¥",
                          tpl.price,
                          paymentSetting?.currency_unit ?? 100,
                        )
                      : `${tpl.price} ${priceUnits[tpl.price_unit] ? t(priceUnits[tpl.price_unit]) : tpl.price_unit}`}
                </TableCell>
                <TableCell align="right">{tpl.free_count}</TableCell>
                <TableCell align="right">
                  {tpl.valid_months === 0
                    ? t("realname.permanent")
                    : t("realname.months", { count: tpl.valid_months })}
                </TableCell>
                <TableCell>
                  <Chip size="small" label={tpl.enabled ? t("realname.enabledTag") : t("realname.disabledTag")} color={tpl.enabled ? "success" : "default"} />
                </TableCell>
                <TableCell align="right">
                  <Button
                    size="small"
                    onClick={() => {
                      setEditing(tpl);
                      setOpen(true);
                    }}
                  >
                    {t("realname.edit")}
                  </Button>
                  <IconButton size="small" onClick={() => remove(tpl.id)}>
                    <Delete fontSize="small" />
                  </IconButton>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>
      <TemplateDialog
        open={open}
        value={editing ?? emptyTemplate()}
        providers={providerNames}
        onClose={() => setOpen(false)}
        onSaved={load}
      />
    </Stack>
  );
};

const RecordTab = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const [items, setItems] = useState<
    (RealnameVerification & {
      template_name?: string;
      user_name?: string;
      user_email?: string;
      user_id?: number;
    })[]
  >([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [filters, setFilters] = useState({ status: "", templateID: "", user: "", keyword: "" });
  const [applied, setApplied] = useState(filters);
  const [templates, setTemplates] = useState<RealnameTemplate[]>([]);
  const [selected, setSelected] = useState<number[]>([]);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [pageSize, setPageSize] = useState(20);

  const load = () => {
    dispatch(
      listRealnameVerifications({
        page,
        page_size: pageSize,
        status: applied.status || undefined,
        template_id: applied.templateID ? Number(applied.templateID) : undefined,
        user_id: applied.user || undefined,
        keyword: applied.keyword || undefined,
      }),
    )
      .then((resp) => {
        setItems(resp?.items ?? []);
        setTotal(resp?.total ?? 0);
        setSelected([]);
      })
      .catch(() => undefined);
  };

  useEffect(load, [dispatch, page, pageSize, applied]);

  useEffect(() => {
    dispatch(listRealnameTemplates())
      .then((resp) => setTemplates(resp ?? []))
      .catch(() => undefined);
  }, [dispatch]);

  const act = (action: "verified" | "rejected" | "revoked" | "reset") => {
    if (!selected.length) return;
    setBusy(true);
    setError("");
    dispatch(batchRealname({ ids: selected, action, reason }))
      .then(load)
      .catch((e) => setError(e instanceof Error ? e.message : t("realname.saveFailed")))
      .finally(() => setBusy(false));
  };

  return (
    <Stack spacing={2}>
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

      <TableContainer component={StyledTableContainerPaper}>
        {/* minWidth + fixed 布局：窄屏下横向滚动，长邮箱/模板名不再撑高行高或溢出重叠 */}
        <Table size="small" stickyHeader sx={{ minWidth: 1080, tableLayout: "fixed" }}>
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
              <TableCell width={110}>{t("realname.colMethods")}</TableCell>
              <TableCell width={160}>{t("realname.colRealname")}</TableCell>
              <TableCell width={180}>{t("realname.colVerifiedAt")}</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {items.map((item) => (
              <TableRow key={item.id} hover>
                <TableCell padding="checkbox">
                  <Checkbox
                    checked={selected.includes(item.id!)}
                    onChange={(e) =>
                      setSelected((prev) =>
                        e.target.checked ? [...prev, item.id!] : prev.filter((id) => id !== item.id),
                      )
                    }
                  />
                </TableCell>
                <TableCell>
                  <Typography variant="inherit" noWrap title={item.user_name || item.user_email || item.user_id}>
                    {item.user_name || item.user_email || item.user_id}
                  </Typography>
                </TableCell>
                <TableCell>
                  <Typography variant="inherit" noWrap title={item.template_name || item.template_id}>
                    {item.template_name || item.template_id}
                  </Typography>
                </TableCell>
                <TableCell>
                  <Chip size="small" label={statusNames[item.status ?? ""] ? t(statusNames[item.status ?? ""]) : item.status} />
                </TableCell>
                <TableCell>
                  <Typography variant="inherit" noWrap>
                    {methodNames[item.method ?? ""] ? t(methodNames[item.method ?? ""]) : item.method}
                  </Typography>
                </TableCell>
                <TableCell>
                  <Typography variant="inherit" noWrap>
                    {item.real_name_mask} {item.id_card_mask}
                  </Typography>
                </TableCell>
                <TableCell>
                  <Typography variant="inherit" noWrap>
                    {item.verified_at ? new Date(item.verified_at).toLocaleString() : "-"}
                  </Typography>
                </TableCell>
              </TableRow>
            ))}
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