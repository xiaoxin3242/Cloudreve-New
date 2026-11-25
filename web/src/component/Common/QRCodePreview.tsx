import { Box, CircularProgress, Dialog, DialogContent, Typography } from "@mui/material";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";

export interface QRCodePreviewProps {
  /** QR code record id, used as cache key. */
  id: number;
  /** Loader resolving a short-lived image URL for the given id. */
  loader: (id: number) => Promise<{ url: string; expires: number } | undefined>;
  /** Rendered thumbnail edge length in px. */
  size?: number;
  /** Optional extra text shown under the thumbnail (owner list). */
  caption?: string;
}

/**
 * Renders a refund QR code as a real image thumbnail; clicking it opens a
 * larger preview dialog. The signed URL is short-lived, so it is re-fetched
 * whenever the component mounts or the id changes.
 */
const QRCodePreview = ({ id, loader, size = 96, caption }: QRCodePreviewProps) => {
  const { t } = useTranslation();
  const [url, setUrl] = useState<string>();
  const [failed, setFailed] = useState(false);
  const [open, setOpen] = useState(false);

  useEffect(() => {
    let alive = true;
    setUrl(undefined);
    setFailed(false);
    loader(id)
      .then((res) => {
        if (!alive) return;
        if (res?.url) {
          setUrl(res.url);
        } else {
          setFailed(true);
        }
      })
      .catch(() => alive && setFailed(true));
    return () => {
      alive = false;
    };
  }, [id, loader]);

  const close = useCallback(() => setOpen(false), []);

  if (failed) {
    return (
      <Box sx={{ display: "flex", alignItems: "center", justifyContent: "center", width: size, height: size }}>
        <Typography variant="caption" color="text.secondary" textAlign="center">
          {t("application:refund.qrcodePreviewFailed")}
        </Typography>
      </Box>
    );
  }

  return (
    <>
      <Box
        onClick={() => url && setOpen(true)}
        sx={{
          width: size,
          height: size,
          borderRadius: 1,
          overflow: "hidden",
          bgcolor: "action.hover",
          display: "flex",
          alignItems: "center",
          justifyContent: "center",
          cursor: url ? "zoom-in" : "default",
          flexShrink: 0,
        }}
      >
        {url ? (
          <Box
            component="img"
            src={url}
            alt={caption || "QR code"}
            sx={{ width: "100%", height: "100%", objectFit: "contain" }}
          />
        ) : (
          <CircularProgress size={20} />
        )}
      </Box>
      {url ? (
        <Dialog open={open} onClose={close} maxWidth="md" fullWidth>
          <DialogContent sx={{ display: "flex", justifyContent: "center", p: 2 }}>
            <Box
              component="img"
              src={url}
              alt={caption || "QR code"}
              sx={{ maxWidth: "100%", maxHeight: "75vh", objectFit: "contain" }}
            />
          </DialogContent>
        </Dialog>
      ) : null}
    </>
  );
};

export default QRCodePreview;