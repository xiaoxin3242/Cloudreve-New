import { Box, DialogContent, DialogProps, Typography } from "@mui/material";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router-dom";
import { getRealnameConfig, RealnameConfig, RealnameVerification } from "../../api/realname.ts";
import { useAppDispatch, useAppSelector } from "../../redux/hooks.ts";
import { ConfigLoadState } from "../../redux/siteConfigSlice.ts";
import SessionManager from "../../session";
import DraggableDialog from "../Dialogs/DraggableDialog.tsx";

// Persisted per verification record so the reminder is shown once per state
// change (new user prompt, expiry) rather than on every page load.
// The user id is part of the key for the "no record yet" case: without it the
// second account that signed in on the same tab never saw the prompt.
const noticeKey = (v?: RealnameVerification | null, uid?: string | number): string =>
  v?.id ? `realname_notice_${v.id}_${v.status}` : `realname_notice_new_user_${uid ?? 0}`;

const RealnameNotice = () => {
  const { t } = useTranslation("application");
  const dispatch = useAppDispatch();
  const navigate = useNavigate();
  const enabled = useAppSelector((state) => state.siteConfig.basic.config.realname_enabled);
  const basicLoaded = useAppSelector((state) => state.siteConfig.basic.loaded);
  // Logging in refreshes `basic` in place, so `enabled`/`loaded` do not change.
  // Without the user id in the dependency list a new user never saw the notice
  // until a full page reload.
  const uid = useAppSelector((state) => state.siteConfig.basic.config.user?.id);

  const [open, setOpen] = useState(false);
  const [config, setConfig] = useState<RealnameConfig | null>(null);
  const [readKey, setReadKey] = useState("");

  useEffect(() => {
    if (!enabled || basicLoaded === ConfigLoadState.NotLoaded) {
      return;
    }
    if (SessionManager.currentLoginOrNull() == null) {
      return;
    }

    dispatch(getRealnameConfig())
      .then((resp) => {
        if (!resp?.enabled || !resp.template) {
          return;
        }

        const verification = resp.verification;
        const key = noticeKey(verification, uid);
        if (SessionManager.get(key)) {
          return;
        }

        if (!verification && resp.new_user_prompt) {
          setConfig(resp);
          setReadKey(key);
          setOpen(true);
          return;
        }

        if (verification?.status === "expired" && resp.notify_login) {
          setConfig(resp);
          setReadKey(key);
          setOpen(true);
          return;
        }

        // A verification that is about to expire also warrants a login reminder:
        // the user still has time to re-verify before losing access.
        if (verification?.expiring_soon && resp.notify_login) {
          setConfig(resp);
          setReadKey(key);
          setOpen(true);
        }
      })
      .catch(() => undefined);
  }, [enabled, basicLoaded, dispatch, uid]);

  const dismiss = (goVerify: boolean) => {
    if (readKey) {
      SessionManager.set(readKey, 1);
    }
    setOpen(false);
    if (goVerify) {
      navigate("/realname");
    }
  };

  const handleClose: DialogProps["onClose"] = () => dismiss(false);
  const expired = config?.verification?.status === "expired";
  const expiringSoon = config?.verification?.status === "verified" && config?.verification?.expiring_soon;
  const noticeBody = expired
    ? t("realname.expiryLoginExpired")
    : expiringSoon
      ? t("realname.expiryLoginSoon")
      : null;

  return (
    <DraggableDialog
      title={expired || expiringSoon ? t("realname.title") : t("realname.newUserTitle")}
      showActions
      okText={t("realname.start")}
      showCancel
      cancelText={t("common:cancel")}
      onAccept={() => dismiss(true)}
      dialogProps={{
        open,
        fullWidth: true,
        maxWidth: "sm",
        onClose: handleClose,
      }}
    >
      <DialogContent>
        <Box sx={{ overflowWrap: "break-word" }}>
          {noticeBody ? (
            <Typography variant="body2">{noticeBody}</Typography>
          ) : config?.new_user_prompt_text ? (
            <Box
              sx={{ "& a": { color: "primary.main" } }}
              dangerouslySetInnerHTML={{ __html: config.new_user_prompt_text }}
            />
          ) : (
            <Typography variant="body2">{t("realname.hint")}</Typography>
          )}
        </Box>
      </DialogContent>
    </DraggableDialog>
  );
};

export default RealnameNotice;
