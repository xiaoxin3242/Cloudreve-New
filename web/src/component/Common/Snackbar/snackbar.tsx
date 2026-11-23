import { Box, Button, IconButton, LinearProgress, Typography } from "@mui/material";
import CloseIcon from "@mui/icons-material/Close";
import { closeSnackbar, SnackbarKey } from "notistack";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router-dom";
import { FileResponse } from "../../../api/explorer.ts";
import { Response } from "../../../api/request.ts";
import {
  BatchDownloadProgress,
  setBatchDownloadLogDialog,
  setShareReadmeOpen,
} from "../../../redux/globalStateSlice.ts";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { showAggregatedErrorDialog } from "../../../redux/thunks/dialog.ts";
import { cancelSignals } from "../../../redux/thunks/download.ts";
import { navigateToPath } from "../../../redux/thunks/filemanager.ts";
import { FileManagerIndex } from "../../FileManager/FileManager.tsx";
import Dismiss from "../../Icons/Dismiss.tsx";
import { sizeToString } from "../../../util/index.ts";

export const DefaultCloseAction = (snackbarId: SnackbarKey | undefined) => {
  const { t } = useTranslation();
  return (
    <>
      <Button onClick={() => closeSnackbar(snackbarId)} color="inherit" size="small">
        {t("dismiss", { ns: "common" })}
      </Button>
    </>
  );
};

export const ErrorListDetailAction = (error: Response<any>) => (snackbarId: SnackbarKey | undefined) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();

  const Close = DefaultCloseAction(snackbarId);

  const showDetails = useCallback(() => {
    dispatch(showAggregatedErrorDialog(error));
    closeSnackbar(snackbarId);
  }, [dispatch, error, snackbarId]);

  return (
    <>
      <Button onClick={showDetails} color="inherit" size="small">
        {t("common:errorDetails")}
      </Button>
      {Close}
    </>
  );
};

// RealnameRequiredAction turns an "unverified" rejection into a one-click way
// to reach the verification page.
export const RealnameRequiredAction = (snackbarId: SnackbarKey | undefined) => {
  const { t } = useTranslation();
  const navigate = useNavigate();

  const Close = DefaultCloseAction(snackbarId);

  return (
    <>
      <Button
        onClick={() => {
          closeSnackbar(snackbarId);
          navigate("/realname");
        }}
        color="inherit"
        size="small"
      >
        {t("realnameGoVerify", { ns: "common" })}
      </Button>
      {Close}
    </>
  );
};

export const OpenReadMeAction = (file: FileResponse) => (snackbarId: SnackbarKey | undefined) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const navigate = useNavigate();

  const Close = DefaultCloseAction(snackbarId);

  const openReadMe = useCallback(() => {
    dispatch(setShareReadmeOpen({ open: true, target: file }));
    closeSnackbar(snackbarId);
  }, [dispatch, file, snackbarId]);

  return (
    <>
      <Button onClick={openReadMe} color="inherit" size="small">
        {t("application:modals.view")}
      </Button>
      {Close}
    </>
  );
};

export const ViewDstAction = (dst: string) => (snackbarId: SnackbarKey | undefined) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();

  const Close = DefaultCloseAction(snackbarId);

  const viewDst = useCallback(() => {
    dispatch(navigateToPath(FileManagerIndex.main, dst));
    closeSnackbar(snackbarId);
  }, [dispatch, snackbarId]);

  return (
    <>
      <Button onClick={viewDst} color="inherit" size="small">
        {t("application:modals.view")}
      </Button>
      {Close}
    </>
  );
};

const BatchDownloadToolbar = ({ downloadId }: { downloadId: string }) => {
  const { t } = useTranslation("application");
  const dispatch = useAppDispatch();

  const onCancel = () => {
    try {
      cancelSignals[downloadId]?.abort();
    } catch {
      // AbortError is expected when cancelling an active download
    }
  };

  const onViewDetails = () => {
    dispatch(setBatchDownloadLogDialog({ open: true, id: downloadId }));
  };

  return (
    <>
      <Button onClick={onViewDetails} color="inherit" size="small">
        {t("fileManager.details")}
      </Button>
      <IconButton
        size="small"
        onClick={onCancel}
        color="inherit"
        sx={{ opacity: 0.7 }}
        aria-label={t("cancel", { ns: "common" })}
      >
        <Dismiss fontSize="small" />
      </IconButton>
    </>
  );
};

const BatchDownloadProgressContent = ({ downloadId }: { downloadId: string }) => {
  const { t } = useTranslation("application");
  const progressRef = useRef<BatchDownloadProgress | undefined>(undefined);
  const [, forceUpdate] = useState(0);

  // Store latest progress in ref without causing re-renders
  const progress = useAppSelector((state) => state.globalState.batchDownloadProgress?.[downloadId]);
  progressRef.current = progress;

  // Only re-render on a 500ms interval to avoid update storms
  useEffect(() => {
    const interval = setInterval(() => {
      forceUpdate((n) => n + 1);
    }, 500);
    return () => clearInterval(interval);
  }, []);

  const p = progressRef.current;
  if (!p) return null;

  const pct = p.totalExpectedBytes > 0 ? Math.min(100, Math.round((p.totalBytes / p.totalExpectedBytes) * 100)) : 0;

  return (
    <Box sx={{ width: "100%", mt: 1 }}>
      {p.currentFile && (
        <Typography
          variant="caption"
          sx={{
            opacity: 0.7,
            display: "block",
            overflow: "hidden",
            textOverflow: "ellipsis",
            whiteSpace: "nowrap",
            maxWidth: "100%",
            mb: 0.5,
          }}
        >
          {p.currentFile}
        </Typography>
      )}
      <LinearProgress variant="determinate" value={pct} sx={{ borderRadius: 1 }} />
      <Typography variant="caption" sx={{ opacity: 0.5, display: "block", mt: 0.5 }}>
        {t("fileManager.downloadProgress", {
          completed: p.filesCompleted,
          total: p.totalFiles,
          percent: pct,
        })}
        {p.speed > 0 && ` · ${sizeToString(p.speed)}/s`}
        {` · ${sizeToString(p.totalBytes)}`}
      </Typography>
    </Box>
  );
};

export const BatchDownloadProgressAction = (downloadId: string) => (_snackbarId: SnackbarKey | undefined) => {
  return <BatchDownloadToolbar downloadId={downloadId} />;
};

export const BatchDownloadSecondaryAction = (downloadId: string) => (_snackbarId: SnackbarKey | undefined) => {
  return <BatchDownloadProgressContent downloadId={downloadId} />;
};

const BatchDownloadCompleteContent = ({
  downloadId,
  snackbarId,
}: {
  downloadId: string;
  snackbarId: SnackbarKey | undefined;
}) => {
  const { t } = useTranslation("application");
  const progress = useAppSelector((state) => state.globalState.batchDownloadProgress?.[downloadId]);

  return (
    <Box sx={{ display: "flex", alignItems: "center", gap: 1 }}>
      {progress && (
        <Typography variant="caption" sx={{ opacity: 0.7 }}>
          {t("fileManager.downloadCompleteSummary", {
            count: progress.totalFiles,
            size: sizeToString(progress.totalBytes),
          })}
        </Typography>
      )}
      <Button onClick={() => closeSnackbar(snackbarId)} color="inherit" size="small">
        {t("dismiss", { ns: "common", defaultValue: "Dismiss" })}
      </Button>
    </Box>
  );
};

export const BatchDownloadCompleteAction = (downloadId: string) => (snackbarId: SnackbarKey | undefined) => {
  return <BatchDownloadCompleteContent downloadId={downloadId} snackbarId={snackbarId} />;
};

export const ViewTaskAction =
  (path: string = "/tasks") =>
  (snackbarId: SnackbarKey | undefined) => {
    const { t } = useTranslation();
    const navigate = useNavigate();

    const Close = DefaultCloseAction(snackbarId);

    const viewDst = useCallback(() => {
      navigate(path);
      closeSnackbar(snackbarId);
    }, [navigate, snackbarId]);

    return (
      <>
        <Button onClick={viewDst} color="inherit" size="small">
          {t("application:modals.view")}
        </Button>
        {Close}
      </>
    );
  };

export const ServiceWorkerUpdateAction = (updateServiceWorker: () => void) => (snackbarId: SnackbarKey | undefined) => {
  const { t } = useTranslation();

  const handleLater = useCallback(() => {
    closeSnackbar(snackbarId);
  }, [snackbarId]);

  const handleUpdate = useCallback(() => {
    // 不在这里关闭提示：刷新可能被上传任务的确认框取消，
    // 此时提示需要保留，用户才能再次触发更新。
    updateServiceWorker();
  }, [updateServiceWorker]);

  return (
    <>
      <Button onClick={handleLater} color="inherit" size="small">
        {t("common:later")}
      </Button>
      <Button onClick={handleUpdate} color="inherit" size="small">
        {t("common:updateNow")}
      </Button>
    </>
  );
};
