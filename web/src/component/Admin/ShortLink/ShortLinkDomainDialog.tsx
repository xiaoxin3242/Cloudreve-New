import {
  Alert,
  Autocomplete,
  Box,
  Button,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  LinearProgress,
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
import { Add, Delete } from "@mui/icons-material";
import { useCallback, useEffect, useState, type ComponentProps } from "react";
import { useTranslation } from "react-i18next";
import {
  deleteShortLinkDomains,
  getShortLinkSettings,
  listShortLinkDomains,
  saveShortLinkDomain,
  saveShortLinkSettings,
  searchShortLinkDomainUsers,
  ShortLinkDomain,
} from "../../../api/shortlink.ts";
import { useAppDispatch } from "../../../redux/hooks.ts";
import DraggableDialog from "../../Dialogs/DraggableDialog";

interface ShortLinkDomainDialogProps {
  open: boolean;
  onClose: () => void;
}

interface PickerUser {
  id: number;
  nick: string;
  email: string;
}

interface DraftDomain {
  id: number;
  url: string;
  note: string;
  enabled: boolean;
  weight: number;
  fallback_url: string;
  /** Per-domain slug rules; 0 = follow the module defaults. */
  min_length: number;
  max_length: number;
  random_length: number;
}

const emptyDraft: DraftDomain = {
  id: 0,
  url: "",
  note: "",
  enabled: true,
  weight: 0,
  fallback_url: "",
  min_length: 0,
  max_length: 0,
  random_length: 0,
};

const userLabel = (user: PickerUser): string => {
  if (user.nick && user.email) return `${user.nick} (${user.email})`;
  if (user.nick) return user.nick;
  if (user.email) return user.email;
  return `ID ${user.id}`;
};

/**
 * Admin management for the short link domains. Every entry is a bare origin;
 * the public prefix stays a global setting. A deleted domain unbinds its links
 * back to the default domain, which the confirm text has to spell out.
 */
const ShortLinkDomainDialog = ({ open, onClose }: ShortLinkDomainDialogProps) => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");

  const [domains, setDomains] = useState<ShortLinkDomain[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [draft, setDraft] = useState<DraftDomain>(emptyDraft);
  const [editing, setEditing] = useState(false);
  // In-flight guards: a double click on "save" would fire the request twice and
  // the second run would fail with "domain already exists"; the same applies to
  // the delete confirm.
  const [saving, setSaving] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<ShortLinkDomain | null>(null);
  // Users allowed on the domain being created/edited; the chips come from the
  // search picker below and render nick/email from the enriched domain list.
  const [selectedUsers, setSelectedUsers] = useState<PickerUser[]>([]);
  const [searchInput, setSearchInput] = useState("");
  const [searchOptions, setSearchOptions] = useState<PickerUser[]>([]);
  const [searching, setSearching] = useState(false);
  // The admin-editable HTML shown near every user-facing domain selector.
  const [domainHint, setDomainHint] = useState("");
  const [hintSaving, setHintSaving] = useState(false);

  const load = useCallback(() => {
    setLoading(true);
    dispatch(listShortLinkDomains())
      .then((res) => setDomains(res ?? []))
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.loadFailed")))
      .finally(() => setLoading(false));
    dispatch(getShortLinkSettings())
      .then((res) => setDomainHint(res?.domain_hint ?? ""))
      .catch(() => undefined);
  }, [dispatch, t]);

  useEffect(() => {
    if (open) {
      setSelectedUsers([]);
      setSearchInput("");
      setSearchOptions([]);
      load();
    }
  }, [open, load]);

  // The user search endpoint matches nick/email of active users (min. 2
  // characters); the picker dedupes against the current selection anyway.
  useEffect(() => {
    const keyword = searchInput.trim();
    if (keyword.length < 2) {
      setSearchOptions([]);
      return;
    }
    let cancelled = false;
    const timer = setTimeout(() => {
      setSearching(true);
      dispatch(searchShortLinkDomainUsers(keyword))
        .then((users) => {
          if (cancelled) return;
          setSearchOptions((users ?? []).map((user) => ({ id: user.id, nick: user.nick ?? "", email: user.email ?? "" })));
        })
        .catch(() => undefined)
        .finally(() => {
          if (!cancelled) setSearching(false);
        });
    }, 300);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [dispatch, searchInput]);

  const saveHint = () => {
    setHintSaving(true);
    setError("");
    // An empty value is read back as the built-in default pitch.
    dispatch(saveShortLinkSettings({ domain_hint: domainHint }))
      .then((res) => setDomainHint(res?.domain_hint ?? domainHint))
      .then(() => setNotice(t("shortlink.saved")))
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setHintSaving(false));
  };

  const save = () => {
    if (!draft.url.trim() || saving) return;
    setError("");
    setSaving(true);
    dispatch(
      saveShortLinkDomain({
        id: draft.id || undefined,
        url: draft.url.trim(),
        note: draft.note.trim() || undefined,
        enabled: draft.enabled,
        weight: Number.isFinite(draft.weight) ? draft.weight : 0,
        fallback_url: draft.fallback_url.trim() || undefined,
        allowed_users: selectedUsers.map((user) => user.id),
        min_length: draft.min_length > 0 ? draft.min_length : undefined,
        max_length: draft.max_length > 0 ? draft.max_length : undefined,
        random_length: draft.random_length > 0 ? draft.random_length : undefined,
      }),
    )
      .then(() => {
        setEditing(false);
        setDraft(emptyDraft);
        setNotice(t("shortlink.saved"));
        load();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setSaving(false));
  };

  const toggleEnabled = (domain: ShortLinkDomain, enabled: boolean) => {
    setError("");
    dispatch(
      saveShortLinkDomain({
        id: domain.id,
        url: domain.url,
        note: domain.note,
        enabled,
        weight: domain.weight,
        fallback_url: domain.fallback_url,
        // The switch only flips the flag: without this the saved allowed-user
        // list would be wiped by the request.
        allowed_users: domain.allowed_users ?? [],
        // Same for the per-domain slug rules: they must survive the toggle.
        min_length: domain.min_length > 0 ? domain.min_length : undefined,
        max_length: domain.max_length > 0 ? domain.max_length : undefined,
        random_length: domain.random_length > 0 ? domain.random_length : undefined,
      }),
    )
      .then(() => load())
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")));
  };

  const remove = () => {
    if (!deleteTarget || removing) return;
    setError("");
    setRemoving(true);
    dispatch(deleteShortLinkDomains([deleteTarget.id]))
      .then(() => {
        setDeleteTarget(null);
        setNotice(t("shortlink.domainDeleted"));
        load();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("shortlink.actionFailed")))
      .finally(() => setRemoving(false));
  };

  return (
    <DraggableDialog
      title={t("shortlink.domainsTitle")}
      dialogProps={{ open, onClose, maxWidth: "md", fullWidth: true }}
      showActions
      hideOk
      showCancel
      cancelText={t("common:close")}
    >
      <DialogContent>
        {loading && <LinearProgress sx={{ mb: 1 }} />}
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

        <Stack spacing={1} sx={{ mb: 2 }}>
          <Typography variant="caption" color="text.secondary">
            {t("shortlink.domainsHint")}
          </Typography>
          <Stack
            direction={{ xs: "column", sm: "row" }}
            spacing={1}
            alignItems={{ sm: "flex-start" }}
            sx={{ p: 1.5, borderRadius: 1, border: "1px solid", borderColor: "divider" }}
          >
            <TextField
              size="small"
              multiline
              minRows={2}
              label={t("shortlink.domainHintTitle")}
              value={domainHint}
              onChange={(e) => setDomainHint(e.target.value)}
              helperText={t("shortlink.domainHintHint")}
              fullWidth
            />
            <Button
              variant="outlined"
              size="small"
              sx={{ height: 40, flexShrink: 0, width: { xs: "100%", sm: "auto" } }}
              disabled={hintSaving}
              onClick={saveHint}
            >
              {t("shortlink.save")}
            </Button>
          </Stack>
        </Stack>

        <Stack direction="row" justifyContent="flex-end" sx={{ mb: 1 }}>
          <Button
            startIcon={<Add />}
            size="small"
            variant="contained"
            onClick={() => {
              setDraft(emptyDraft);
              setSelectedUsers([]);
              setSearchInput("");
              setSearchOptions([]);
              setEditing(true);
            }}
          >
            {t("shortlink.addDomain")}
          </Button>
        </Stack>

        <TableContainer sx={{ maxHeight: 380 }}>
          <Table size="small" stickyHeader sx={{ minWidth: 760 }}>
            <TableHead>
              <TableRow>
                <TableCell>{t("shortlink.domainUrl")}</TableCell>
                <TableCell width={110}>{t("shortlink.domainNote")}</TableCell>
                <TableCell width={90}>{t("shortlink.domainWeight")}</TableCell>
                <TableCell width={180}>{t("shortlink.domainFallback")}</TableCell>
                <TableCell width={110}>{t("shortlink.domainAllowedUsers")}</TableCell>
                <TableCell width={90}>{t("shortlink.colStatus")}</TableCell>
                <TableCell align="right" width={130}>
                  {t("shortlink.colActions")}
                </TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {domains.map((domain) => (
                <TableRow key={domain.id} hover>
                  <TableCell sx={{ fontFamily: "monospace" }}>
                    <Typography variant="inherit" noWrap title={domain.url}>
                      {domain.url}
                    </Typography>
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2" noWrap title={domain.note || ""}>
                      {domain.note || "-"}
                    </Typography>
                  </TableCell>
                  <TableCell>{domain.weight}</TableCell>
                  <TableCell>
                    <Typography variant="body2" noWrap title={domain.fallback_url || ""}>
                      {domain.fallback_url || "-"}
                    </Typography>
                  </TableCell>
                  <TableCell>
                    {/* Single line: long user lists must never stretch the row. */}
                    {(domain.allowed_user_details?.length ?? 0) > 0 ? (
                      <Typography
                        variant="body2"
                        noWrap
                        sx={{ maxWidth: 110 }}
                        title={domain.allowed_user_details!.map(userLabel).join(", ")}
                      >
                        {domain.allowed_user_details!.map(userLabel).join(", ")}
                      </Typography>
                    ) : (domain.allowed_users?.length ?? 0) > 0 ? (
                      <Typography
                        variant="body2"
                        noWrap
                        title={domain.allowed_users!.map((id) => `#${id}`).join(", ")}
                      >
                        {domain.allowed_users!.map((id) => `#${id}`).join(", ")}
                      </Typography>
                    ) : (
                      <Typography variant="body2" noWrap>
                        {t("shortlink.domainAllowedUsersAll")}
                      </Typography>
                    )}
                  </TableCell>
                  <TableCell>
                    <Switch
                      size="small"
                      checked={domain.enabled}
                      onChange={(e) => toggleEnabled(domain, e.target.checked)}
                    />
                  </TableCell>
                  <TableCell align="right">
                    <Button
                      size="small"
                      onClick={() => {
                        setDraft({
                          id: domain.id,
                          url: domain.url,
                          note: domain.note ?? "",
                          enabled: domain.enabled,
                          weight: domain.weight,
                          fallback_url: domain.fallback_url ?? "",
                          min_length: domain.min_length > 0 ? domain.min_length : 0,
                          max_length: domain.max_length > 0 ? domain.max_length : 0,
                          random_length: domain.random_length > 0 ? domain.random_length : 0,
                        });
                        setSelectedUsers(
                          (domain.allowed_user_details ?? []).map((user) => ({
                            id: user.id,
                            nick: user.nick ?? "",
                            email: user.email ?? "",
                          })),
                        );
                        setSearchInput("");
                        setSearchOptions([]);
                        setEditing(true);
                      }}
                    >
                      {t("shortlink.edit")}
                    </Button>
                    <Button size="small" color="error" onClick={() => setDeleteTarget(domain)}>
                      <Delete fontSize="small" />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
              {domains.length === 0 && !loading && (
                <TableRow>
                  <TableCell colSpan={7} align="center" sx={{ py: 3 }}>
                    <Typography variant="body2" color="text.secondary">
                      {t("shortlink.domainsEmpty")}
                    </Typography>
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
      </DialogContent>

      <Dialog open={editing} onClose={() => setEditing(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{draft.id ? t("shortlink.editDomain") : t("shortlink.addDomain")}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 1 }}>
            <TextField
              size="small"
              label={t("shortlink.domainUrl")}
              placeholder="https://www.123.com"
              value={draft.url}
              onChange={(e) => setDraft({ ...draft, url: e.target.value })}
              helperText={t("shortlink.domainUrlHint")}
              autoFocus
            />
            <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
              <TextField
                size="small"
                label={t("shortlink.domainNote")}
                value={draft.note}
                onChange={(e) => setDraft({ ...draft, note: e.target.value })}
                helperText={t("shortlink.domainNoteHint")}
                sx={{ flex: 1 }}
              />
              <TextField
                size="small"
                type="number"
                label={t("shortlink.domainWeight")}
                value={draft.weight}
                onChange={(e) => setDraft({ ...draft, weight: Number(e.target.value) })}
                helperText={t("shortlink.domainWeightHint")}
                sx={{ width: { sm: 160 } }}
              />
            </Stack>
            <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
              <TextField
                size="small"
                type="number"
                label={t("shortlink.domainMinLength")}
                value={draft.min_length || ""}
                onChange={(e) => setDraft({ ...draft, min_length: Number(e.target.value) })}
                helperText={t("shortlink.domainMinLengthHint")}
                slotProps={{ htmlInput: { min: 0, max: 32 } }}
                sx={{ flex: 1 }}
              />
              <TextField
                size="small"
                type="number"
                label={t("shortlink.domainMaxLength")}
                value={draft.max_length || ""}
                onChange={(e) => setDraft({ ...draft, max_length: Number(e.target.value) })}
                helperText={t("shortlink.domainMaxLengthHint")}
                slotProps={{ htmlInput: { min: 0, max: 32 } }}
                sx={{ flex: 1 }}
              />
              <TextField
                size="small"
                type="number"
                label={t("shortlink.domainRandomLength")}
                value={draft.random_length || ""}
                onChange={(e) => setDraft({ ...draft, random_length: Number(e.target.value) })}
                helperText={t("shortlink.domainRandomLengthHint")}
                slotProps={{ htmlInput: { min: 0, max: 32 } }}
                sx={{ flex: 1 }}
              />
            </Stack>
            <TextField
              size="small"
              label={t("shortlink.domainFallback")}
              placeholder="https://www.example.com/landing"
              value={draft.fallback_url}
              onChange={(e) => setDraft({ ...draft, fallback_url: e.target.value })}
              helperText={t("shortlink.domainFallbackHint")}
            />
            <Autocomplete
              multiple
              size="small"
              options={searchOptions}
              value={selectedUsers}
              loading={searching}
              openOnFocus
              filterSelectedOptions
              // Search runs server-side: keep the typed keyword out of the
              // local filter or empty results would collapse the dropdown.
              filterOptions={(options) => options}
              getOptionLabel={(user) => userLabel(user)}
              isOptionEqualToValue={(option, value) => option.id === value.id}
              onInputChange={(_e, value) => setSearchInput(value)}
              onChange={(_e, value) =>
                setSelectedUsers(value.map((user) => ({ id: user.id, nick: user.nick ?? "", email: user.email ?? "" })))
              }
              renderOption={(props, user) => {
                const { key, ...rest } = props as ComponentProps<"li"> & { key: string };
                return (
                  <li key={key ?? user.id} {...rest}>
                    <Stack direction="row" spacing={1} alignItems="center">
                      <Box component="span">{user.nick || `ID ${user.id}`}</Box>
                      <Box component="span" sx={{ color: "text.secondary" }}>
                        {user.email}
                      </Box>
                    </Stack>
                  </li>
                );
              }}
              renderInput={(params) => (
                <TextField
                  {...params}
                  size="small"
                  label={t("shortlink.domainAllowedUsers")}
                  placeholder={t("shortlink.domainAllowedUsersSearch")}
                  helperText={t("shortlink.domainAllowedUsersHint")}
                  InputProps={{
                    ...params.InputProps,
                    endAdornment: (
                      <>
                        {searching ? <CircularProgress size={16} /> : null}
                        {params.InputProps.endAdornment}
                      </>
                    ),
                  }}
                />
              )}
            />
            <Stack direction="row" alignItems="center" justifyContent="space-between">
              <Typography variant="body2">{t("shortlink.domainEnabled")}</Typography>
              <Switch
                checked={draft.enabled}
                onChange={(e) => setDraft({ ...draft, enabled: e.target.checked })}
              />
            </Stack>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setEditing(false)}>{t("shortlink.cancel")}</Button>
          <Button variant="contained" onClick={save} disabled={!draft.url.trim() || saving}>
            {t("shortlink.save")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={Boolean(deleteTarget)} onClose={() => setDeleteTarget(null)} maxWidth="xs" fullWidth>
        <DialogTitle>{t("shortlink.deleteDomain")}</DialogTitle>
        <DialogContent>
          <Typography variant="body2">
            {t("shortlink.deleteDomainConfirm", { url: deleteTarget?.url ?? "" })}
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setDeleteTarget(null)}>{t("shortlink.cancel")}</Button>
          <Button color="error" variant="contained" onClick={remove} disabled={removing}>
            {t("shortlink.delete")}
          </Button>
        </DialogActions>
      </Dialog>
    </DraggableDialog>
  );
};

export default ShortLinkDomainDialog;
