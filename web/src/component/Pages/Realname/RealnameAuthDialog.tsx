import { Alert, Box, Button, DialogContent, Stack, Typography, useMediaQuery, useTheme } from "@mui/material";
import { QRCodeSVG } from "qrcode.react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { getRealnameStatus, RealnameVerification } from "../../../api/realname.ts";
import { useAppDispatch } from "../../../redux/hooks.ts";
import DraggableDialog from "../../Dialogs/DraggableDialog.tsx";

export interface RealnameAuthDialogProps {
  open: boolean;
  /** Provider page (H5 authority source) the buyer has to open or scan. */
  url?: string;
  onClose: () => void;
  onCompleted?: (verification: RealnameVerification) => void;
  /** Validity of the current session; the poll budget follows it. */
  ttlSeconds?: number;
}

const pollInterval = 3000;

// RealnameAuthDialog keeps the user on the site: the provider page is offered
// as a QR code for phones and as an explicit "open in new window" action, while
// the status endpoint is polled in the background. Closing the dialog is safe —
// the provider still notifies the server, and the page refreshes on next visit.
const RealnameAuthDialog = ({ open, url, onClose, onCompleted, ttlSeconds }: RealnameAuthDialogProps) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const theme = useTheme();
  // On a phone the user cannot scan their own screen; show the button only.
  const isMobile = useMediaQuery(theme.breakpoints.down("sm"));
  const [error, setError] = useState("");
  const [waiting, setWaiting] = useState(false);
  const timer = useRef<ReturnType<typeof setInterval>>();
  const attempts = useRef(0);
  // Keep polling for the configured lifetime of the session (plus a small
  // margin), so the dialog does not report a timeout while the page countdown
  // is still running.
  const maxAttempts = Math.max(20, Math.ceil((ttlSeconds || 1800) / (pollInterval / 1000)) + 5);
  // The parent recreates these callbacks on every render; keeping them in refs
  // avoids restarting the poll (and resetting the attempt budget) each time.
  const completedRef = useRef(onCompleted);
  const closeRef = useRef(onClose);
  useEffect(() => {
    completedRef.current = onCompleted;
    closeRef.current = onClose;
  });

  // A newly issued QR code restarts the session, so its poll budget must reset
  // even though the dialog stays open.
  useEffect(() => {
    attempts.current = 0;
  }, [url]);

  useEffect(() => {
    if (!open) {
      if (timer.current) {
        clearInterval(timer.current);
      }
      timer.current = undefined;
      attempts.current = 0;
      setError("");
      setWaiting(false);
      return;
    }

    attempts.current = 0;
    // A new URL means a new provider session. Restart the poll and clear the
    // previous timeout/error, otherwise a dialog that timed out would sit there
    // with a fresh QR code and never check it.
    setError("");
    setWaiting(true);
    const poll = async () => {
      attempts.current += 1;
      if (attempts.current > maxAttempts) {
        if (timer.current) {
          clearInterval(timer.current);
        }
        timer.current = undefined;
        setWaiting(false);
        setError(t("realname.timeout"));
        return;
      }
      try {
        const verification = await dispatch(getRealnameStatus());
        if (!verification) {
          return;
        }
        if (verification.status === "verified") {
          if (timer.current) {
            clearInterval(timer.current);
          }
          timer.current = undefined;
          setWaiting(false);
          completedRef.current?.(verification);
          closeRef.current();
          return;
        }
        if (
          verification.status === "rejected" ||
          verification.status === "expired" ||
          verification.status === "revoked"
        ) {
          if (timer.current) {
            clearInterval(timer.current);
          }
          timer.current = undefined;
          setWaiting(false);
          setError(verification.fail_reason || t("realname.statusRejected"));
        }
      } catch {
        // A transient provider/network failure should not stop the poll.
      }
    };

    poll();
    timer.current = setInterval(poll, pollInterval);
    return () => {
      if (timer.current) {
        clearInterval(timer.current);
      }
      timer.current = undefined;
    };
  }, [dispatch, open, t, ttlSeconds, url]);

  const target = url && /^https?:\/\//i.test(url) ? url : "";

  return (
    <DraggableDialog title={t("realname.authTitle")} dialogProps={{ open, onClose, maxWidth: "xs", fullWidth: true }}>
      <DialogContent>
        <Stack spacing={2} alignItems="center">
          <Typography variant="body2" color="text.secondary" textAlign="center">
            {isMobile ? t("realname.tapToVerify") : t("realname.scanHint")}
          </Typography>
          {target && !isMobile && <QRCodeSVG value={target} size={196} />}
          {target && (
            <Button
              variant="outlined"
              fullWidth
              onClick={() => {
                if (isMobile) {
                  window.location.href = target;
                  return;
                }
                window.open(target, "_blank", "noopener,noreferrer");
              }}
            >
              {t("realname.openAuthPage")}
            </Button>
          )}
          {error && (
            <Alert severity="error" sx={{ width: "100%" }}>
              {error}
            </Alert>
          )}
          <Box sx={{ textAlign: "center" }}>
            <Typography variant="caption" color="text.secondary">
              {waiting ? t("realname.waiting") : t("realname.dialogIdle")}
            </Typography>
          </Box>
        </Stack>
      </DialogContent>
    </DraggableDialog>
  );
};

export default RealnameAuthDialog;
