import {
  Accordion,
  AccordionDetails,
  AccordionSummary,
  Box,
  Button,
  Dialog,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  Radio,
  RadioGroup,
  Stack,
  TextField,
  ToggleButton,
  ToggleButtonGroup,
  Typography,
  useMediaQuery,
  useTheme,
} from "@mui/material";
import { useCallback, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { enqueueSnackbar } from "notistack";
import { DirectLink } from "../../../../api/explorer.ts";
import { setFolderLinkPassword } from "../../../../api/shortlink.ts";
import { closeDirectLinkDialog } from "../../../../redux/globalStateSlice.ts";
import { useAppDispatch, useAppSelector } from "../../../../redux/hooks.ts";
import CrUri from "../../../../util/uri.ts";
import { NoLabelFilledTextField, StyledCheckbox } from "../../../Common/StyledComponents.tsx";
import DraggableDialog from "../../../Dialogs/DraggableDialog.tsx";
import AppsList from "../../../Icons/AppsList.tsx";
import SlideText from "../../../Icons/SlideText.tsx";
import DirectLinkItem from "./DirectLinkItem.tsx";
import ShortLinkDialog from "./ShortLinkDialog.tsx";

type ViewMode = "list" | "text";

const DirectLinks = () => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down("sm"));

  const [viewMode, setViewMode] = useState<ViewMode>("list");
  const [showFileName, setShowFileName] = useState(false);
  const [forceDownload, setForceDownload] = useState(false);
  const [copiedAll, setCopiedAll] = useState(false);
  const [shortLinkTarget, setShortLinkTarget] = useState<{ uri: string; name: string; folder?: boolean } | null>(null);
  // Optional password protection of a folder direct link.
  const [passwordTarget, setPasswordTarget] = useState<DirectLink | null>(null);
  const [passwordValue, setPasswordValue] = useState("");
  // Protection mode: 0 = full, 1 = listing only (child paths stay open).
  const [passwordMode, setPasswordMode] = useState(0);
  const [passwordBusy, setPasswordBusy] = useState(false);

  const open = useAppSelector((state) => state.globalState.directLinkDialogOpen);
  const targets = useAppSelector((state) => state.globalState.directLinkRes);
  // The module switch lives in the site config: when it is off the "create
  // short link" action disappears instead of failing on submit.
  const shortlinkEnabled = useAppSelector((state) => state.siteConfig.basic.config.shortlink_enabled);

  const relativePathPlaceholder = t("application:modals.relativePathPlaceholder");

  const getDisplayLink = useCallback(
    (link: string) => {
      if (forceDownload) {
        return link.replace("/f/", "/f/d/");
      }
      return link;
    },
    [forceDownload],
  );

  const getDisplayName = useCallback((fileUrl: string) => {
    const crUri = new CrUri(fileUrl);
    const elements = crUri.elements();
    return elements.pop() ?? "";
  }, []);

  const textContents = useMemo(() => {
    if (!targets) return "";
    return targets
      .map((target) => {
        const finalLink = getDisplayLink(target.link);
        if (!showFileName) return `${finalLink}`;
        return `[${getDisplayName(target.file_url)}] ${finalLink}`;
      })
      .join("\n");
  }, [targets, showFileName, getDisplayLink, getDisplayName, relativePathPlaceholder]);

  const onClose = useCallback(() => {
    dispatch(closeDirectLinkDialog());
  }, [dispatch]);

  // The password API addresses the link by the hash segment of its URL
  // (/f/{hash}/{name} -> {hash}).
  const handlePasswordSave = useCallback(
    async (clear: boolean) => {
      if (!passwordTarget) return;
      let linkID = "";
      try {
        linkID = new URL(passwordTarget.link).pathname.split("/")[2] ?? "";
      } catch {
        linkID = "";
      }
      if (!linkID) {
        enqueueSnackbar(t("application:modals.folderLinkPasswordFailed"), { variant: "error" });
        return;
      }
      const value = clear ? "" : passwordValue;
      if (!clear && (value.length < 4 || value.length > 72)) {
        enqueueSnackbar(t("application:modals.folderLinkPasswordInvalid"), { variant: "error" });
        return;
      }
      setPasswordBusy(true);
      try {
        const res = await dispatch(setFolderLinkPassword(linkID, value, clear ? undefined : passwordMode));
        if (res && res.protected !== undefined) {
          enqueueSnackbar(t(clear ? "application:modals.folderLinkPasswordCleared" : "application:modals.folderLinkPasswordSaved"), {
            variant: "success",
          });
          setPasswordTarget(null);
          setPasswordValue("");
          dispatch(closeDirectLinkDialog());
        } else {
          enqueueSnackbar(t("application:modals.folderLinkPasswordFailed"), { variant: "error" });
        }
      } catch (e) {
        enqueueSnackbar(e instanceof Error ? e.message : t("application:modals.folderLinkPasswordFailed"), {
          variant: "error",
        });
      } finally {
        setPasswordBusy(false);
      }
    },
    [dispatch, passwordTarget, passwordValue, t],
  );

  const handleViewModeChange = useCallback((_: React.MouseEvent, newMode: ViewMode | null) => {
    if (newMode !== null) {
      setViewMode(newMode);
    }
  }, []);

  return (
    <>
      <DraggableDialog
        title={t("application:modals.getSourceLinkTitle")}
        showActions
        hideOk
        secondaryAction={
          <Stack direction={isMobile ? "column" : "row"} spacing={1}>
            <FormControlLabel
              sx={{ ml: 0 }}
              slotProps={{
                typography: { variant: "body2", pl: 1, color: "text.secondary" },
              }}
              control={
                <StyledCheckbox
                  onChange={() => setShowFileName(!showFileName)}
                  disableRipple
                  checked={showFileName}
                  size="small"
                />
              }
              label={t("application:modals.showFileName")}
            />
            <FormControlLabel
              sx={{ ml: 0 }}
              slotProps={{
                typography: { variant: "body2", pl: 1, color: "text.secondary" },
              }}
              control={
                <StyledCheckbox
                  onChange={() => setForceDownload(!forceDownload)}
                  disableRipple
                  checked={forceDownload}
                  size="small"
                />
              }
              label={t("application:modals.forceDownload")}
            />
          </Stack>
        }
        dialogProps={{
          open: open ?? false,
          onClose: onClose,
          fullWidth: true,
          maxWidth: "sm",
        }}
      >
        <DialogContent sx={{ pt: 0, pb: 0 }}>
          {(targets?.length ?? 0) > 1 && (
            <ToggleButtonGroup value={viewMode} exclusive onChange={handleViewModeChange} sx={{ mb: 1 }} size="small">
              <ToggleButton value="list">
                <AppsList fontSize="small" sx={{ mr: 0.5 }} />
                <Typography variant="caption">{t("application:fileManager.listView")}</Typography>
              </ToggleButton>
              <ToggleButton value="text">
                <SlideText fontSize="small" sx={{ mr: 0.5 }} />
                <Typography variant="caption">{t("application:modals.textView")}</Typography>
              </ToggleButton>
            </ToggleButtonGroup>
          )}

          {viewMode === "list" ? (
            <DirectLinkList
              targets={targets}
              showFileName={showFileName}
              getDisplayLink={getDisplayLink}
              getDisplayName={getDisplayName}
              relativePathPlaceholder={relativePathPlaceholder}
              onShortLink={
                shortlinkEnabled
                  ? (target) =>
                      setShortLinkTarget({
                        uri: target.file_url,
                        name: getDisplayName(target.file_url),
                        folder: target.is_folder,
                      })
                  : undefined
              }
              onPassword={(target) => {
                setPasswordTarget(target);
                setPasswordValue("");
                // Echo the stored mode: opening an existing scoped protection
                // must preselect that option, not the default.
                setPasswordMode(
                  target.password_scope === 1 || target.password_scope === 2 ? target.password_scope : 0,
                );
              }}
            />
          ) : (
            <NoLabelFilledTextField
              autoFocus
              fullSize
              multiline
              value={textContents}
              variant="outlined"
              fullWidth
              slotProps={{
                htmlInput: { readOnly: true },
              }}
            />
          )}
          {targets?.some((target) => target.is_folder) && (
            <Accordion sx={{ mt: 1.5, mb: 1, boxShadow: "none", "&:before": { display: "none" } }}>
              <AccordionSummary sx={{ minHeight: 40, "& .MuiAccordionSummary-content": { my: 0 }, px: 0 }}>
                <Typography variant="body2">{t("application:modals.folderLinkTutorialTitle")}</Typography>
              </AccordionSummary>
              <AccordionDetails sx={{ pt: 0, px: 0 }}>
                <Typography variant="caption" sx={{ whiteSpace: "pre-line", display: "block" }}>
                  {t("application:modals.folderLinkTutorialBody")}
                </Typography>
              </AccordionDetails>
            </Accordion>
          )}
        </DialogContent>
      </DraggableDialog>
      <Dialog
        open={Boolean(passwordTarget)}
        onClose={() => setPasswordTarget(null)}
        fullWidth
        maxWidth="xs"
        slotProps={{
          paper: {
            // Cap the dialog so the 3 radio options + hint + buttons fit on
            // small screens; the content scrolls instead of overflowing the
            // viewport and hiding the save button.
            sx: { maxHeight: "90vh", display: "flex", flexDirection: "column" },
          },
        }}
      >
        <DialogTitle>{t("application:modals.folderLinkPasswordPrompt")}</DialogTitle>
        <DialogContent dividers sx={{ overflowY: "auto", flex: 1, minHeight: 0 }}>
          <Stack spacing={1.5}>
            <Typography variant="caption" color="text.secondary" sx={{ whiteSpace: "pre-line" }}>
              {t("application:modals.folderLinkPasswordHint")}
            </Typography>
            <TextField
              autoFocus
              type="password"
              size="small"
              fullWidth
              value={passwordValue}
              placeholder={t("application:modals.folderLinkPasswordPlaceholder")}
              onChange={(e) => setPasswordValue(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !passwordBusy) handlePasswordSave(false);
              }}
            />
            <RadioGroup
              value={passwordMode}
              onChange={(e) => setPasswordMode(Number(e.target.value))}
              sx={{ gap: 0.5 }}
            >
              <FormControlLabel
                value={0}
                control={<Radio size="small" />}
                label={
                  <Typography variant="body2">
                    {t("application:modals.folderLinkPasswordModeFull")}
                  </Typography>
                }
              />
              <FormControlLabel
                value={1}
                control={<Radio size="small" />}
                label={
                  <Stack>
                    <Typography variant="body2">
                      {t("application:modals.folderLinkPasswordModeListing")}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {t("application:modals.folderLinkPasswordModeListingDes")}
                    </Typography>
                  </Stack>
                }
              />
              <FormControlLabel
                value={2}
                control={<Radio size="small" />}
                label={
                  <Stack>
                    <Typography variant="body2">
                      {t("application:modals.folderLinkPasswordModeDownload")}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {t("application:modals.folderLinkPasswordModeDownloadDes")}
                    </Typography>
                  </Stack>
                }
              />
            </RadioGroup>
            <Stack direction="row" spacing={1} justifyContent="flex-end">
              {passwordTarget?.password_protected && (
                <Button size="small" disabled={passwordBusy} onClick={() => handlePasswordSave(true)}>
                  {t("application:modals.folderLinkPasswordClear")}
                </Button>
              )}
              <Button
                size="small"
                variant="contained"
                disabled={passwordBusy || passwordValue.length === 0}
                onClick={() => handlePasswordSave(false)}
              >
                {t("application:modals.folderLinkPasswordSave")}
              </Button>
            </Stack>
          </Stack>
        </DialogContent>
      </Dialog>
      <ShortLinkDialog
        open={Boolean(shortLinkTarget)}
        uri={shortLinkTarget?.uri}
        fileName={shortLinkTarget?.name}
        folder={shortLinkTarget?.folder}
        onClose={() => setShortLinkTarget(null)}
      />
    </>
  );
};

interface DirectLinkListProps {
  targets?: DirectLink[];
  showFileName: boolean;
  getDisplayLink: (link: string) => string;
  getDisplayName: (fileUrl: string) => string;
  relativePathPlaceholder: string;
  onShortLink?: (target: DirectLink) => void;
  onPassword?: (target: DirectLink) => void;
}

const DirectLinkList = ({
  targets,
  showFileName,
  getDisplayLink,
  getDisplayName,
  relativePathPlaceholder,
  onShortLink,
  onPassword,
}: DirectLinkListProps) => {
  return (
    <Box sx={{ maxHeight: 400, overflow: "auto" }}>
      <Stack spacing={0.5}>
        {targets?.map((target, index) => (
          <DirectLinkItem
            key={index}
            target={target}
            showDisplayName={showFileName}
            index={index}
            displayLink={getDisplayLink(target.link)}
            displayName={getDisplayName(target.file_url)}
            relativePathPlaceholder={relativePathPlaceholder}
            onShortLink={onShortLink ? () => onShortLink(target) : undefined}
            onPassword={onPassword ? () => onPassword(target) : undefined}
          />
        ))}
      </Stack>
    </Box>
  );
};

export default DirectLinks;
