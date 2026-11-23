import { DialogContent, Stack, Typography, useMediaQuery, useTheme } from "@mui/material";
import { useCallback, useEffect } from "react";
import { useTranslation } from "react-i18next";
import { closePathSelectionDialog, setPathSelectionAllowFile } from "../../../redux/globalStateSlice.ts";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { pathSelectionDialogPromisePool } from "../../../redux/thunks/dialog.ts";
import CrUri, { Filesystem } from "../../../util/uri.ts";
import DraggableDialog from "../../Dialogs/DraggableDialog.tsx";
import FileBadge from "../FileBadge.tsx";
import FolderPicker, { useFolderSelector } from "../FolderPicker.tsx";

/**
 * Dedicated target picker for short links.
 *
 * The generic PathSelection dialog is folder-only: files are disabled there so
 * that copy/move/saveTo flows keep treating every entry as a destination. Short
 * links point at a concrete file, so this dialog is a separate, file-oriented
 * rewrite on top of the same FolderPicker browsing surface:
 *   - files are selectable with a single click while it is open;
 *   - the confirm button stays disabled until an entry is explicitly picked
 *     (browsing into a folder is not a selection);
 *   - the "allow file selection" flag is scoped to this dialog and reset on
 *     close, so no other picker inherits it.
 */
const ShortLinkTargetPicker = () => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down("sm"));
  // The tree stacks above the file list below the md breakpoint, where the
  // classic two-column picker layout collapses into one column - that stacked
  // layout is exactly the duplicated-navigation experience to avoid. Hide the
  // tree for phones AND tablets; desktops (>= md) keep both panes.
  const isNarrow = useMediaQuery(theme.breakpoints.down("md"));

  const open = useAppSelector((state) => state.globalState.pathSelectDialogOpen);
  const variant = useAppSelector((state) => state.globalState.pathSelectDialogVariant);
  const promiseId = useAppSelector((state) => state.globalState.pathSelectPromiseId);
  const initialPath = useAppSelector((state) => state.globalState.pathSelectInitialPath);

  const dialogOpen = (open ?? false) && variant === "shortlinkTarget";

  const [selectedFile, selectedPath] = useFolderSelector();

  // Scope the "files are selectable" flag to this dialog: flip it on while the
  // dialog is open and restore it on close, so copy/move pickers opened later
  // never inherit file selection.
  useEffect(() => {
    if (!dialogOpen) {
      return;
    }
    dispatch(setPathSelectionAllowFile(true));
    return () => {
      dispatch(setPathSelectionAllowFile(false));
    };
  }, [dialogOpen, dispatch]);

  const onClose = useCallback(() => {
    dispatch(closePathSelectionDialog());
    if (promiseId) {
      pathSelectionDialogPromisePool[promiseId]?.reject("cancel");
    }
  }, [dispatch, promiseId]);

  const onAccept = useCallback(() => {
    const dst = selectedPath;
    dispatch(closePathSelectionDialog());
    if (promiseId && dst) {
      pathSelectionDialogPromisePool[promiseId]?.resolve(dst);
    }
  }, [dispatch, selectedPath, promiseId]);

  // A destination is required: the current browsing folder is not a valid
  // choice until the user explicitly selects it.
  const disabled =
    !selectedFile ||
    (() => {
      try {
        const crUri = new CrUri(selectedPath ?? "");
        return crUri.fs() == Filesystem.shared_with_me || crUri.fs() == Filesystem.trash;
      } catch {
        return true;
      }
    })();

  return (
    <DraggableDialog
      title={t("application:setting.shortlinkTarget")}
      showActions
      showCancel
      disabled={disabled}
      secondaryAction={
        selectedFile && selectedPath ? (
          <FileBadge
            file={selectedFile}
            variant={"outlined"}
            sx={{ mx: 1, maxWidth: isMobile ? "150px" : "initial" }}
          />
        ) : undefined
      }
      onAccept={onAccept}
      dialogProps={{
        open: dialogOpen,
        onClose: onClose,
        fullWidth: true,
        maxWidth: "lg",
        disableRestoreFocus: true,
        PaperProps: {
          sx: {
            height: "100%",
          },
        },
      }}
    >
      <DialogContent sx={{ display: "flex", pb: 0, flexDirection: "column" }}>
        <Stack sx={{ mb: 1 }}>
          <Typography variant="caption" color="text.secondary">
            {t("application:setting.shortlinkTargetHint")}
          </Typography>
        </Stack>
        {/* The short link target is always a concrete file, so the file list
        has to render on phones as well - the default skips it there. On
        phones the folder tree is additionally hidden: the file list (with
        its breadcrumb) already covers browsing, so one navigation surface is
        enough. Desktop keeps both, mirroring the classic pickers. */}
        <FolderPicker initialPath={initialPath} skipRender={false} hideTree={isNarrow} />
      </DialogContent>
    </DraggableDialog>
  );
};

export default ShortLinkTargetPicker;
