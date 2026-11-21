import { Alert, Box, Button, DialogContent, FormControlLabel, Stack, TextField, Typography } from "@mui/material";
import { QRCodeSVG } from "qrcode.react";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { createFileShortLink, deleteFileShortLink, listFileShortLinks, ShortLink } from "../../../../api/shortlink.ts";
import { useAppDispatch } from "../../../../redux/hooks.ts";
import { copyToClipboard } from "../../../../util/index.ts";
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
  const [forceDownload, setForceDownload] = useState(false);
  const [items, setItems] = useState<ShortLink[]>([]);
  const [created, setCreated] = useState<ShortLink | null>(null);
  const [loading, setLoading] = useState(false);
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(() => {
    if (!uri) return;
    setLoading(true);
    dispatch(listFileShortLinks(uri))
      .then((res) => setItems(res ?? []))
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [dispatch, uri]);

  useEffect(() => {
    if (open && uri) {
      setError("");
      setNotice("");
      setCreated(null);
      setSlug("");
      load();
    }
  }, [open, uri, load]);

  const create = () => {
    if (!uri) return;
    setCreating(true);
    setError("");
    setNotice("");
    dispatch(
      createFileShortLink({
        uri,
        slug: slug.trim() || undefined,
        force_download: forceDownload,
      }),
    )
      .then((link) => {
        if (link) {
          setCreated(link);
          copyToClipboard(link.url);
          setNotice(t("application:modals.shortLinkCopied"));
          load();
        }
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("application:modals.shortLinkFailed")))
      .finally(() => setCreating(false));
  };

  const remove = (id: number) => {
    dispatch(deleteFileShortLink(id))
      .then(() => {
        setItems((prev) => prev.filter((item) => item.id !== id));
        if (created?.id === id) {
          setCreated(null);
        }
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("application:modals.shortLinkFailed")));
  };

  return (
    <DraggableDialog
      title={t("application:modals.shortLinkTitle")}
      dialogProps={{ open, onClose, maxWidth: "sm", fullWidth: true }}
      showActions
      hideOk
      secondaryAction={<Button onClick={onClose}>{t("application:modals.shortLinkClose")}</Button>}
    >
      <DialogContent>
        <Stack spacing={2}>
          {fileName && (
            <Typography variant="body2" color="text.secondary" noWrap>
              {fileName}
            </Typography>
          )}
          <Typography variant="body2" color="text.secondary">
            {t("application:modals.shortLinkHint")}
          </Typography>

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

          <Stack direction={{ xs: "column", sm: "row" }} spacing={1.5} alignItems={{ sm: "center" }}>
            <TextField
              size="small"
              label={t("application:modals.shortLinkSlug")}
              value={slug}
              onChange={(e) => setSlug(e.target.value)}
              error={Boolean(slug) && !/^[A-Za-z0-9]{4,32}$/.test(slug.trim())}
              helperText={
                Boolean(slug) && !/^[A-Za-z0-9]{4,32}$/.test(slug.trim())
                  ? t("application:modals.shortLinkSlugHint")
                  : " "
              }
              sx={{ flex: 1 }}
            />
            <Button variant="contained" onClick={create} disabled={creating || !uri}>
              {t("application:modals.shortLinkGenerate")}
            </Button>
          </Stack>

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
                    <Typography variant="caption" color="text.secondary">
                      {item.hits} · {item.force_download ? t("application:modals.forceDownload") : ""}
                    </Typography>
                  </Box>
                  <Button size="small" onClick={() => copyToClipboard(item.url)}>
                    {t("application:fileManager.copy")}
                  </Button>
                  <Button size="small" color="error" onClick={() => remove(item.id)}>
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
  );
};

export default ShortLinkDialog;
