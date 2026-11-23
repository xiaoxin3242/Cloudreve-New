import {
  Alert,
  Box,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  InputAdornment,
  InputLabel,
  MenuItem,
  Paper,
  Select,
  Stack,
  TextField,
  Typography,
} from "@mui/material";
import { QRCodeSVG } from "qrcode.react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  createFileShortLink,
  deleteFileShortLink,
  getShortLinkPolicy,
  listFileShortLinks,
  ShortLink,
  ShortLinkPolicy,
} from "../../../../api/shortlink.ts";
import { useAppDispatch } from "../../../../redux/hooks.ts";
import { copyToClipboard } from "../../../../util/index.ts";
import { buildSlugRegex, clampRemark, formatSymbols } from "../../../../util/shortlink.ts";
import { FileType } from "../../../../api/explorer.ts";
import FileIcon from "../../Explorer/FileIcon.tsx";
import { StyledCheckbox } from "../../../Common/StyledComponents.tsx";
import DraggableDialog from "../../../Dialogs/DraggableDialog.tsx";

interface ShortLinkDialogProps {
  open: boolean;
  uri?: string;
  fileName?: string;
  onClose: () => void;
}

// ShortLinkDialog lets the owner turn a direct link into a short link without
// leaving the direct link dialog. The keyword is optional: an empty value means
// "generate a random one".
const ShortLinkDialog = ({ open, uri, fileName, onClose }: ShortLinkDialogProps) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();

  const [slug, setSlug] = useState("");
  const [remark, setRemark] = useState("");
  // Optional share guard; empty means "no expiry" / "unlimited visits".
  const [expiresAt, setExpiresAt] = useState("");
  const [maxVisits, setMaxVisits] = useState("");
  const [policy, setPolicy] = useState<ShortLinkPolicy | null>(null);
  const [forceDownload, setForceDownload] = useState(false);
  // 0 = the default domain; the other options come from the admin-managed
  // list inside the policy, already sorted by the configured weight.
  const [domainId, setDomainId] = useState(0);
  const [items, setItems] = useState<ShortLink[]>([]);
  const [created, setCreated] = useState<ShortLink | null>(null);
  const [loading, setLoading] = useState(false);
  const [creating, setCreating] = useState(false);
  // In-flight guard for the delete confirm: a double click would fire the
  // request twice and the second run would fail on the missing link.
  const [deleting, setDeleting] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [pendingDelete, setPendingDelete] = useState<number | null>(null);
  // Reopening the dialog for another file can leave the previous list request in
  // flight; only the newest answer may fill the list.
  const loadSeq = useRef(0);

  // The punctuation allowed in a slug comes from the admin settings; the hint
  // and the client-side check mirror the server rules.
  const allowedSymbols = policy?.symbols ?? "-_.";
  const slugRegex = useMemo(() => buildSlugRegex(allowedSymbols), [allowedSymbols]);
  // Empty means "generate a random slug"; anything typed must pass the same
  // rule the server applies, so the dialog does not send a request that can
  // only come back as an error.
  const slugInvalid = Boolean(slug.trim()) && !slugRegex.test(slug.trim());
  // Length rules follow the selected domain: a dedicated domain may allow as
  // little as 1 character, the default domain carries its own config.
  const slugLimits = useMemo(() => {
    const policyDefaults = { min: policy?.min_length ?? 4, max: policy?.max_length ?? 32 };
    if (domainId > 0) {
      const domain = policy?.domains?.find((d) => d.id === domainId);
      if (domain) {
        return {
          min: domain.min_length && domain.min_length > 0 ? domain.min_length : policyDefaults.min,
          max: domain.max_length && domain.max_length > 0 ? domain.max_length : policyDefaults.max,
          random: domain.random_length && domain.random_length > 0 ? domain.random_length : 0,
        };
      }
    }
    const base = (policy as unknown as { default_domain?: { min_length: number; max_length: number; random_length: number } })
      ?.default_domain;
    return {
      min: base?.min_length && base.min_length > 0 ? base.min_length : policyDefaults.min,
      max: base?.max_length && base.max_length > 0 ? base.max_length : policyDefaults.max,
      random: base?.random_length && base.random_length > 0 ? base.random_length : 0,
    };
  }, [policy, domainId]);

  const slugHint = useMemo(() => {
    const { min, max, random } = slugLimits;
    const symbols = formatSymbols(allowedSymbols);
    const range = random > 0 ? ` ${t("application:modals.shortLinkRandomHint", { random })}` : "";
    return symbols
      ? t("application:modals.shortLinkSlugHintDynamic", { min, max, symbols }) + range
      : t("application:modals.shortLinkSlugHintPlain", { min, max }) + range;
  }, [allowedSymbols, policy, t, slugLimits]);

  // Live preview of the address the typed code will live under: it follows the
  // domain selector, so the user always sees the full URL they are about to
  // share instead of guessing what "default domain" resolves to.
  const previewBase = useMemo(() => {
    const domain = domainId > 0 ? policy?.domains?.find((d) => d.id === domainId)?.url : policy?.base_domain;
    return (domain ?? "") + "/" + (policy?.prefix ?? "") + "/";
  }, [policy, domainId]);

  const load = useCallback(() => {
    if (!uri) return;
    const seq = ++loadSeq.current;
    setLoading(true);
    dispatch(listFileShortLinks(uri))
      .then((res) => {
        if (seq === loadSeq.current) setItems(res ?? []);
      })
      .catch(() => undefined)
      .finally(() => {
        if (seq === loadSeq.current) setLoading(false);
      });
  }, [dispatch, uri]);

  useEffect(() => {
    if (open && uri) {
      setError("");
      setNotice("");
      setCreated(null);
      setSlug("");
      setRemark("");
      setExpiresAt("");
      setMaxVisits("");
      setDomainId(0);
      load();
      dispatch(getShortLinkPolicy())
        .then((res) => {
          setPolicy(res ?? null);
          // Start the switch at the site default: sending an explicit false would
          // silently override the configured default for every new link.
          setForceDownload(res?.force_download ?? false);
        })
        .catch(() => undefined);
    }
  }, [open, uri, load]);

  const create = () => {
    if (!uri) return;
    const typed = policy?.allow_custom === false ? "" : slug.trim();
    // Catch the obvious duplicate before the request: a code already used by
    // this file on the SELECTED domain would only come back as a server error.
    // Uniqueness is scoped per domain, so the same code may live on another one.
    if (
      typed &&
      items.some(
        (item) => item.slug.toLowerCase() === typed.toLowerCase() && (item.domain_id ?? 0) === domainId,
      )
    ) {
      setError(t("application:modals.shortLinkSlugTaken"));
      return;
    }
    setCreating(true);
    setError("");
    setNotice("");
    const expiryIso = expiresAt ? new Date(expiresAt).toISOString() : undefined;
    const visitCap = maxVisits !== "" && Number(maxVisits) > 0 ? Math.floor(Number(maxVisits)) : undefined;
    dispatch(
      createFileShortLink({
        uri,
        slug: typed || undefined,
        remark: remark.trim() || undefined,
        force_download: forceDownload,
        domain_id: domainId || undefined,
        expires_at: expiryIso,
        max_visits: visitCap,
      }),
    )
      .then((link) => {
        if (link) {
          setCreated(link);
          copyToClipboard(link.url);
          setNotice(t("application:modals.shortLinkCopied"));
          // Never keep the typed value: the next click would submit the code
          // that now belongs to the link just created.
          setSlug("");
          load();
        }
      })
      .catch((e) => {
        const message = e instanceof Error ? e.message : "";
        setError(
          message.includes("already in use")
            ? t("application:modals.shortLinkSlugTaken")
            : message || t("application:modals.shortLinkFailed"),
        );
      })
      .finally(() => setCreating(false));
  };

  const remove = (id: number) => {
    if (deleting) return;
    setPendingDelete(null);
    setDeleting(true);
    dispatch(deleteFileShortLink(id))
      .then(() => {
        setItems((prev) => prev.filter((item) => item.id !== id));
        if (created?.id === id) {
          setCreated(null);
        }
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("application:modals.shortLinkFailed")))
      .finally(() => setDeleting(false));
  };

  return (
    <>
      <DraggableDialog
        title={t("application:modals.shortLinkTitle")}
        dialogProps={{ open, onClose, maxWidth: "sm", fullWidth: true }}
        showActions
        showCancel
        cancelText={t("application:modals.shortLinkClose")}
        hideOk
      >
        <DialogContent>
          <Stack spacing={2}>
            {fileName && (
              // Same bound-file card as the admin detail dialog, minus the
              // edit affordance: the picker dialog is opened separately.
              <Paper variant="outlined" sx={{ borderRadius: 1 }}>
                <Stack direction="row" alignItems="center" spacing={1.5} sx={{ width: "100%", p: 1.5 }}>
                  <FileIcon
                    file={{ type: FileType.file, name: fileName }}
                    iconProps={{ fontSize: "medium" }}
                    sx={{ flexShrink: 0 }}
                  />
                  <Box sx={{ minWidth: 0 }}>
                    <Typography variant="body2" noWrap>
                      {fileName}
                    </Typography>
                    <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
                      {t("application:shortlink.boundFile")}
                    </Typography>
                  </Box>
                </Stack>
              </Paper>
            )}
            <Typography variant="body2" color="text.secondary">
              {t("application:modals.shortLinkHint")}
            </Typography>
            {policy?.enabled === false && <Alert severity="warning">{t("application:modals.shortLinkDisabled")}</Alert>}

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

            <Stack direction={{ xs: "column", sm: "row" }} spacing={1.5} alignItems={{ sm: "flex-start" }}>
              <TextField
                size="small"
                label={t("application:modals.shortLinkSlug")}
                value={slug}
                onChange={(e) => setSlug(e.target.value)}
                disabled={policy?.allow_custom === false}
                error={slugInvalid}
                helperText={policy?.allow_custom === false ? t("application:modals.shortLinkCustomDisabled") : slugHint}
                sx={{ flex: 1 }}
                InputProps={{
                  startAdornment: (
                    <InputAdornment position="start" sx={{ maxWidth: "55%" }}>
                      <Typography
                        variant="body2"
                        color="text.secondary"
                        noWrap
                        title={previewBase}
                        sx={{ fontFamily: "monospace" }}
                      >
                        {previewBase}
                      </Typography>
                    </InputAdornment>
                  ),
                }}
              />
              <Button
                variant="contained"
                onClick={create}
                disabled={creating || !uri || policy?.enabled === false || slugInvalid}
                sx={{ height: 40 }}
              >
                {t("application:modals.shortLinkGenerate")}
              </Button>
            </Stack>

            {/* Selector only when the user has domains to pick from; the hint
            always renders (module on): a user with no domains is exactly the
            audience of the "ask for a bespoke domain" pitch. */}
            {(policy?.domains?.length ?? 0) > 0 && (
              <FormControl size="small" fullWidth>
                <InputLabel>{t("application:modals.shortLinkPickDomain")}</InputLabel>
                <Select
                  label={t("application:modals.shortLinkPickDomain")}
                  value={domainId}
                  onChange={(e) => setDomainId(Number(e.target.value))}
                >
                  <MenuItem value={0}>
                    {t("application:modals.shortLinkDefaultDomain")}
                    {policy?.base_domain ? `（${policy.base_domain}）` : ""}
                  </MenuItem>
                  {policy!.domains.map((d) => (
                    <MenuItem key={d.id} value={d.id}>
                      {d.note ? `${d.note}（${d.url}）` : d.url}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            )}
            {policy?.enabled !== false && policy?.domain_hint && (
              <Typography
                variant="caption"
                color="text.secondary"
                component="div"
                sx={{ "& a": { color: "primary.main" } }}
                dangerouslySetInnerHTML={{ __html: policy.domain_hint }}
              />
            )}

            {/* Optional share guard: leave empty for a permanent, unlimited link. */}
            <Stack direction={{ xs: "column", sm: "row" }} spacing={1.5}>
              <TextField
                size="small"
                type="datetime-local"
                label={t("application:modals.shortLinkExpiry")}
                value={expiresAt}
                onChange={(e) => setExpiresAt(e.target.value)}
                slotProps={{ inputLabel: { shrink: true } }}
                helperText={t("application:modals.shortLinkExpiryHint")}
                sx={{ flex: 1 }}
              />
              <TextField
                size="small"
                type="number"
                label={t("application:modals.shortLinkMaxVisits")}
                value={maxVisits}
                onChange={(e) => setMaxVisits(e.target.value)}
                slotProps={{ htmlInput: { min: 0 } }}
                helperText={t("application:modals.shortLinkMaxVisitsHint")}
                sx={{ flex: 1 }}
              />
            </Stack>

            <TextField
              size="small"
              label={t("application:modals.shortLinkRemark")}
              value={remark}
              onChange={(e) => setRemark(clampRemark(e.target.value, policy?.remark_max ?? 15))}
              helperText={t("application:modals.shortLinkRemarkHint", { max: policy?.remark_max ?? 15 })}
              fullWidth
            />

            <FormControlLabel
              sx={{ ml: 0 }}
              control={
                <StyledCheckbox
                  size="small"
                  checked={forceDownload}
                  onChange={() => setForceDownload(!forceDownload)}
                  disableRipple
                />
              }
              label={
                <Typography variant="body2" color="text.secondary" pl={1}>
                  {t("application:modals.shortLinkForceDownload")}
                </Typography>
              }
            />

            {created && (
              <Box sx={{ p: 2, borderRadius: 1, border: "1px solid", borderColor: "divider" }}>
                <Typography variant="caption" color="text.secondary">
                  {t("application:modals.shortLinkResult")}
                </Typography>
                <Stack direction={{ xs: "column", sm: "row" }} spacing={2} alignItems="center" sx={{ mt: 1 }}>
                  <Box sx={{ p: 1, bgcolor: "background.paper" }}>
                    <QRCodeSVG value={created.url} size={132} />
                  </Box>
                  <Box sx={{ minWidth: 0, flex: 1 }}>
                    <Typography variant="body2" sx={{ fontFamily: "monospace", wordBreak: "break-all" }}>
                      {created.url}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {t("application:modals.shortLinkScan")}
                    </Typography>
                    <Stack direction="row" spacing={1} sx={{ mt: 1 }}>
                      <Button size="small" variant="outlined" onClick={() => copyToClipboard(created.url)}>
                        {t("application:fileManager.copy")}
                      </Button>
                    </Stack>
                  </Box>
                </Stack>
              </Box>
            )}

            <Box>
              <Typography variant="subtitle2" sx={{ mb: 1 }}>
                {items.length > 0 ? t("application:modals.shortLinkExisting") : t("application:modals.shortLinkEmpty")}
              </Typography>
              <Stack spacing={1}>
                {items.map((item) => (
                  <Stack
                    key={item.id}
                    direction="row"
                    alignItems="center"
                    spacing={1}
                    sx={{ p: 1, border: "1px solid", borderColor: "divider", borderRadius: 1 }}
                  >
                    <Box sx={{ minWidth: 0, flex: 1 }}>
                      <Typography variant="body2" sx={{ fontFamily: "monospace" }} noWrap>
                        {item.url}
                      </Typography>
                      {item.remark && (
                        <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
                          {item.remark}
                        </Typography>
                      )}
                      <Typography variant="caption" color="text.secondary">
                        {item.hits}
                        {item.force_download ? ` · ${t("application:modals.forceDownload")}` : ""}
                      </Typography>
                    </Box>
                    <Button size="small" onClick={() => copyToClipboard(item.url)}>
                      {t("application:fileManager.copy")}
                    </Button>
                    <Button size="small" color="error" onClick={() => setPendingDelete(item.id)}>
                      {t("application:modals.shortLinkDelete")}
                    </Button>
                  </Stack>
                ))}
                {items.length === 0 && loading && (
                  <Typography variant="body2" color="text.secondary">
                    {t("application:modals.shortLinkLoading")}
                  </Typography>
                )}
              </Stack>
            </Box>
          </Stack>
        </DialogContent>
      </DraggableDialog>
      <Dialog open={pendingDelete !== null} onClose={() => setPendingDelete(null)} maxWidth="xs" fullWidth>
        <DialogTitle>{t("application:modals.shortLinkDelete")}</DialogTitle>
        <DialogContent>
          <Typography variant="body2">{t("application:modals.shortLinkDeleteConfirm")}</Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setPendingDelete(null)}>{t("application:modals.shortLinkCancel")}</Button>
          <Button
            color="error"
            variant="contained"
            onClick={() => pendingDelete !== null && remove(pendingDelete)}
            disabled={deleting}
          >
            {t("application:modals.shortLinkDelete")}
          </Button>
        </DialogActions>
      </Dialog>
    </>
  );
};

export default ShortLinkDialog;
