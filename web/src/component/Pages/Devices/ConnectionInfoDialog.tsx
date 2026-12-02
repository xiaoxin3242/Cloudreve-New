import { useTranslation } from "react-i18next";
import { useEffect, useState } from "react";
import { DialogContent, DialogProps, FilledInput, IconButton, InputAdornment, InputLabel, Stack,
  Typography,
} from "@mui/material";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { getDavGatewayNodes } from "../../../api/api.ts";
import DraggableDialog from "../../Dialogs/DraggableDialog.tsx";
import { DavAccount } from "../../../api/setting.ts";
import FormControl from "@mui/material/FormControl";
import CopyOutlined from "../../Icons/CopyOutlined.tsx";
import { copyToClipboard } from "../../../util";
import SessionManager from "../../../session";

export interface ConnectionInfoDialogProps extends DialogProps {
  account?: DavAccount;
}

const InfoTextField = ({ label, value }: { label: string; value: string }) => {
  return (
    <FormControl variant="filled" fullWidth>
      <InputLabel>{label}</InputLabel>
      <FilledInput
        sx={{
          // The text is a read-only credential (server URL, password): keep it
          // on one line and let it scroll instead of wrapping, which would
          // inflate the field and push the copy button out of reach on narrow
          // screens.
          "& input": {
            textOverflow: "ellipsis",
          },
        }}
        value={value}
        fullWidth
        endAdornment={
          <InputAdornment position="end">
            <IconButton edge="end" onClick={() => copyToClipboard(value)}>
              <CopyOutlined />
            </IconButton>
          </InputAdornment>
        }
        inputProps={{
          readOnly: true,
        }}
      />
    </FormControl>
  );
};

const ConnectionInfoDialog = ({ onClose, account, ...rest }: ConnectionInfoDialogProps) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const ftpPort = useAppSelector((state) => state.siteConfig.basic.config.ftp_port ?? 2121);
  const ftpUrl = "ftp://" + window.location.hostname + ":" + ftpPort;

  // The WebDAV endpoint depends on where this user's traffic actually lands.
  // With a gateway node pool configured, the mount address is the preferred
  // node's own /dav/ endpoint, not the site the dashboard happens to be served
  // from — pointing users at window.location.origin would send them to the
  // master (or to whatever host the admin panel uses), which is precisely the
  // confusion this dialog is meant to remove.
  const [gatewayUrl, setGatewayUrl] = useState<string | undefined>();
  const isWebdav = account?.protocol !== "ftp";

  useEffect(() => {
    if (!isWebdav) {
      setGatewayUrl(undefined);
      return;
    }

    let cancelled = false;
    dispatch(getDavGatewayNodes())
      .then((res) => {
        if (cancelled || !res?.enabled) {
          return;
        }
        // Prefer the node this account is pinned to; fall back to any node the
        // probe reports reachable. An offline node would produce an address
        // that cannot be mounted, which is worse than showing the site URL.
        const preferred = res.nodes.find((n) => n.preferred && n.available);
        const fallback = res.nodes.find((n) => n.available);
        setGatewayUrl((preferred ?? fallback)?.server_url);
      })
      .catch(() => undefined);

    return () => {
      cancelled = true;
    };
  }, [dispatch, isWebdav]);

  const webdavUrl = gatewayUrl ?? window.location.origin + "/dav";

  return (
    <DraggableDialog
      title={t("application:setting.connectionInfo")}
      showActions
      onAccept={() => onClose && onClose({}, "escapeKeyDown")}
      dialogProps={{
        onClose: onClose,
        fullWidth: true,
        maxWidth: "xs",
        disableRestoreFocus: true,
        ...rest,
      }}
    >
      <DialogContent sx={{ pt: 1 }}>
        <Stack spacing={2} direction={"column"}>
          {account?.protocol === "ftp" ? (
            <InfoTextField label={t("application:setting.ftpServer")} value={ftpUrl} />
          ) : (
            <InfoTextField label={t("application:setting.webdavServer")} value={webdavUrl} />
          )}
          <InfoTextField
            label={t("application:setting.userName")}
            value={SessionManager.currentLoginOrNull()?.user.email ?? ""}
          />
          <InfoTextField label={t("application:login.password")} value={account?.password ?? ""} />
          {account?.protocol === "ftp" && (
            <Typography
              variant={"caption"}
              color={"text.secondary"}
              // The hint embeds the server URL and the login email verbatim.
              // Long hosts or long addresses have no spaces to break on, so
              // without this they overflow the dialog instead of wrapping.
              sx={{ wordBreak: "break-word", overflowWrap: "anywhere" }}
            >
              {t("application:setting.ftpHint", {
                url: ftpUrl,
                name: SessionManager.currentLoginOrNull()?.user.email ?? "",
              })}
            </Typography>
          )}
        </Stack>
      </DialogContent>
    </DraggableDialog>
  );
};
export default ConnectionInfoDialog;
