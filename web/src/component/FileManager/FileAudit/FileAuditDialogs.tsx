import {
  Box,
  Button,
  Chip,
  CircularProgress,
  DialogContent,
  Divider,
  IconButton,
  List,
  ListItem,
  ListItemText,
  Stack,
  Typography,
} from "@mui/material";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { enqueueSnackbar } from "notistack";
import {
  FileAuditAppeal,
  FileAuditAppealImage,
  fileAuditCreateAppeal,
  fileAuditImagePreview,
  fileAuditListMyAppeals,
  fileAuditNotice,
  fileAuditStatus,
  fileAuditUploadImage,
} from "../../../api/fileAudit";

/** One row of the "my appeals" list: the appeal plus display fields. */
type MyAppealRow = FileAuditAppeal & { file_name?: string; images?: FileAuditAppealImage[] };
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import {
  closeAppealDialog,
  closeMyAppealsDialog,
  closeViolationDialog,
  openAppealDialog,
  showMyAppealsDialog,
} from "../../../redux/fileAuditSlice";
import { DenseFilledTextField, SecondaryButton } from "../../Common/StyledComponents";
import DraggableDialog from "../../Dialogs/DraggableDialog";
import AppealImageLightbox from "./AppealImageLightbox.tsx";
import Dismiss from "../../Icons/Dismiss.tsx";
import UploadFilled from "../../Icons/UploadFilled";
import { sanitizeHtml } from "../../../util/sanitizeHtml.ts";
import i18n from "../../../i18n.ts";

const HtmlContent = ({ html, fallback }: { html: string; fallback?: string }) => {
  if (html.trim()) {
    return (
      <Box
        sx={{
          fontSize: "0.875rem",
          wordBreak: "break-word",
          overflowWrap: "anywhere",
          "& img": { maxWidth: "100%", height: "auto" },
          "& table": { maxWidth: "100%", tableLayout: "fixed" },
          "& p": { my: 0.5 },
        }}
        dangerouslySetInnerHTML={{ __html: html }}
      />
    );
  }
  if (fallback) {
    return <Typography variant="body2">{fallback}</Typography>;
  }
  return null;
};

const appealChipColor = (status?: string): "error" | "success" | "warning" | "default" => {
  switch (status) {
    case "rejected":
      return "error";
    case "approved":
      return "success";
    case "pending":
      return "warning";
    default:
      return "default";
  }
};

/**
 * Violation notice dialog: opened globally when an action is rejected with
 * CodeFileViolated (40090). Renders the admin-customized HTML when present.
 */
const ViolationDialog = () => {
  const { t } = useTranslation("application");
  const dispatch = useAppDispatch();
  const open = useAppSelector((state) => state.fileAudit.violationOpen);
  const reason = useAppSelector((state) => state.fileAudit.violationReason);
  // Present when the blocked error carried a structured detail; enables the
  // direct appeal entry so users don't have to find the context menu.
  const fileID = useAppSelector((state) => state.fileAudit.violationFileID);
  const [noticeHTML, setNoticeHTML] = useState("");

  useEffect(() => {
    if (open) {
      dispatch(fileAuditNotice())
        .then((res) => setNoticeHTML(res?.notice_html ?? ""))
        .catch(() => setNoticeHTML(""));
    }
  }, [open]);

  // The admin-customized notice template supports the {{ .Reason }} placeholder
  // (same convention as the shortlink blocked page). Substitute it here before
  // sanitizing: the raw template travels from the settings, not the server
  // render, so an unsubstituted placeholder would show up verbatim to users.
  const escapeHtml = (s: string) =>
    s.replace(/[&<>"']/g, (ch) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[ch] ?? ch,
    );
  const reasonText = reason.trim();
  const rawNotice = noticeHTML.trim();
  const hasPlaceholder = /\{\{\s*\.Reason\s*\}\}/i.test(rawNotice);
  const substituted = hasPlaceholder
    ? rawNotice.replace(/\{\{\s*\.Reason\s*\}\}/gi, escapeHtml(reasonText))
    : rawNotice;
  const safeHTML = substituted ? sanitizeHtml(substituted) : "";

  return (
    <DraggableDialog
      dialogProps={{
        open,
        onClose: () => dispatch(closeViolationDialog()),
        maxWidth: "sm",
        fullWidth: true,
      }}
      title={t("fileAudit.violationTitle")}
      showActions
      secondaryAction={
        <SecondaryButton variant="text" color="secondary" onClick={() => dispatch(closeViolationDialog())}>
          {t("fileAudit.close")}
        </SecondaryButton>
      }
      onAccept={() => dispatch(closeViolationDialog())}
      okText={t("fileAudit.understood")}
    >
      <DialogContent sx={{ px: 3, pb: 2, pt: 1 }}>
        <Stack spacing={1.5}>
          {safeHTML ? (
            <>
              <HtmlContent html={safeHTML} />
              {/* Keep the concrete reason visible even with a custom template
                  that has no placeholder — the user must know why. */}
              {!hasPlaceholder && reasonText && (
                <Typography variant="body2">
                  <strong>{t("fileAudit.violationReasonLabel")}:</strong>{" "}
                  <Box component="span" sx={{ wordBreak: "break-word", overflowWrap: "anywhere" }}>
                    {reasonText}
                  </Box>
                </Typography>
              )}
            </>
          ) : (
            <>
              <Typography variant="body2">{t("fileAudit.violationMessage")}</Typography>
              {reasonText && (
              <Typography variant="body2">
                <strong>{t("fileAudit.violationReasonLabel")}:</strong>{" "}
                <Box component="span" sx={{ wordBreak: "break-word", overflowWrap: "anywhere" }}>
                  {reasonText}
                </Box>
              </Typography>
              )}
            </>
          )}
          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
            <Typography variant="caption" color="text.secondary">
              {fileID ? t("fileAudit.violationAppealHintDirect") : t("fileAudit.violationAppealHint")}
            </Typography>
            {fileID && (
              <SecondaryButton
                variant="text"
                size="small"
                sx={{ textTransform: "none" }}
                onClick={() => {
                  dispatch(closeViolationDialog());
                  dispatch(openAppealForFile(fileID));
                }}
              >
                {t("fileAudit.appealAction")}
              </SecondaryButton>
            )}
            <SecondaryButton
              variant="text"
              size="small"
              onClick={() => dispatch(showMyAppealsDialog())}
              sx={{ textTransform: "none" }}
            >
              {t("fileAudit.myAppealsView")}
            </SecondaryButton>
          </Stack>
        </Stack>
      </DialogContent>
    </DraggableDialog>
  );
};

interface UploadedImage {
  id: number;
  url?: string;
}

/**
 * Appeal dialog: reason text plus evidence images archived in the
 * admin-designated drive, mirroring the refund QR code flow.
 */
const AppealDialog = () => {
  const { t } = useTranslation("application");
  const dispatch = useAppDispatch();
  const open = useAppSelector((state) => state.fileAudit.appealOpen);
  const fileID = useAppSelector((state) => state.fileAudit.appealFileID);
  const fileName = useAppSelector((state) => state.fileAudit.appealFileName);
  const imageMax = useAppSelector((state) => state.fileAudit.appealImageMax);
  const imageMaxSize = useAppSelector((state) => state.fileAudit.appealImageMaxSize);
  // The opener (openAppealForFile) already fetched the notice payload and
  // stored the admin-written intro HTML and the reason library in the slice.
  const introHTML = useAppSelector((state) => state.fileAudit.appealIntroHTML);
  const quickReasons = useAppSelector((state) => state.fileAudit.appealReasons);

  const [reason, setReason] = useState("");
  const [images, setImages] = useState<UploadedImage[]>([]);
  const [submitting, setSubmitting] = useState(false);
  const [uploadingCount, setUploadingCount] = useState(0);
  const [formError, setFormError] = useState("");
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (open) {
      setReason("");
      setImages([]);
      setFormError("");
    }
  }, [open]);

  const safeIntro = introHTML.trim() ? sanitizeHtml(introHTML) : "";

  const uploadFiles = useCallback(
    (files: FileList | null) => {
      if (!files || files.length === 0) return;
      const room = imageMax - images.length;
      if (room <= 0) {
        setFormError(t("fileAudit.appealImageLimitReached", { max: imageMax }));
        return;
      }
      // Partial over-selection must be visible, not silently truncated.
      if (files.length > room) {
        setFormError(t("fileAudit.appealImageLimitReached", { max: imageMax }));
      }
      const picked = Array.from(files).slice(0, room);
      for (const f of picked) {
        if (!["image/png", "image/jpeg"].includes(f.type)) {
          setFormError(t("fileAudit.appealImageType"));
          continue;
        }
        if (f.size > imageMaxSize) {
          setFormError(t("fileAudit.appealImageTooLarge", { max: Math.round(imageMaxSize / 1024 / 1024) }));
          continue;
        }
        setUploadingCount((n) => n + 1);
        dispatch(fileAuditUploadImage(f))
          .then((img) => {
            setFormError("");
            const record: UploadedImage = { id: img.id };
            setImages((prev) => [...prev, record]);
            // Resolve a thumbnail for the visual feedback.
            dispatch(fileAuditImagePreview(img.id))
              .then((preview) => {
                setImages((prev) => prev.map((p) => (p.id === img.id ? { ...p, url: preview?.url } : p)));
              })
              .catch(() => undefined);
          })
          .catch(() => setFormError(t("fileAudit.appealImageUploadFailed")))
          .finally(() => setUploadingCount((n) => Math.max(0, n - 1)));
      }
      if (fileInputRef.current) {
        fileInputRef.current.value = "";
      }
    },
    [dispatch, imageMax, imageMaxSize, images.length, t],
  );

  const submit = () => {
    if (!fileID) return;
    if (!reason.trim()) {
      setFormError(t("fileAudit.appealReasonRequired"));
      return;
    }
    setSubmitting(true);
    dispatch(
      fileAuditCreateAppeal({
        file_id: fileID,
        reason: reason.trim(),
        image_ids: images.map((img) => img.id),
      }),
    )
      .then(() => {
        dispatch(closeAppealDialog());
        enqueueSnackbar(t("fileAudit.appealSubmitted"), { variant: "success" });
      })
      .catch((e: any) =>
        // Prefer the real backend message (already localized by AppError);
        // the generic fallback once mislead users into thinking the failure
        // was always "an appeal is already under review".
        setFormError(e?.message ? String(e.message) : t("fileAudit.appealSubmitFailed")),
      )
      .finally(() => setSubmitting(false));
  };

  return (
    <DraggableDialog
      dialogProps={{
        open,
        onClose: () => dispatch(closeAppealDialog()),
        maxWidth: "sm",
        fullWidth: true,
      }}
      title={t("fileAudit.appealTitle")}
      showActions
      secondaryAction={
        <SecondaryButton variant="text" color="secondary" onClick={() => dispatch(closeAppealDialog())}>
          {t("fileAudit.close")}
        </SecondaryButton>
      }
      onAccept={submit}
      loading={submitting || uploadingCount > 0}
      okText={t("fileAudit.appealSubmit")}
    >
      <DialogContent sx={{ px: 3, pb: 2, pt: 1 }}>
        <Stack spacing={2}>
          {fileName && (
            <Typography variant="body2" color="text.secondary" sx={{ wordBreak: "break-all" }}>
              {t("fileAudit.appealTarget", { name: fileName })}
            </Typography>
          )}
          {safeIntro && <HtmlContent html={safeIntro} />}
          {quickReasons.length > 0 && (
            <Box>
              <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 0.5 }}>
                {t("fileAudit.appealQuickReasons")}
              </Typography>
              <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap>
                {quickReasons.map((r) => (
                  <Chip
                    key={r}
                    label={r}
                    size="small"
                    variant={reason === r ? "filled" : "outlined"}
                    color={reason === r ? "primary" : "default"}
                    onClick={() => setReason(r)}
                    sx={{
                      maxWidth: "100%",
                      "& .MuiChip-label": {
                        overflow: "hidden",
                        textOverflow: "ellipsis",
                        whiteSpace: "nowrap",
                      },
                    }}
                  />
                ))}
              </Stack>
            </Box>
          )}
          <DenseFilledTextField
            label={t("fileAudit.appealReasonLabel")}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            multiline
            rows={4}
            fullWidth
            inputProps={{ maxLength: 2000 }}
            helperText={t("fileAudit.appealReasonHelp")}
          />
          <Box>
            <input
              ref={fileInputRef}
              type="file"
              accept="image/png,image/jpeg"
              multiple
              hidden
              onChange={(e) => uploadFiles(e.target.files)}
            />
            <Button
              variant="outlined"
              size="small"
              startIcon={<UploadFilled />}
              onClick={() => {
                setFormError("");
                fileInputRef.current?.click();
              }}
              disabled={images.length >= imageMax || uploadingCount > 0}
            >
              {t("fileAudit.appealUploadImage", {
                current: images.length,
                max: imageMax,
              })}
            </Button>
            {images.length > 0 && (
              <Stack direction="row" spacing={1} sx={{ mt: 1.5 }} flexWrap="wrap" useFlexGap>
                {images.map((img) => (
                  <Box key={img.id} sx={{ position: "relative" }}>
                    {img.url ? (
                      <Box
                        component="img"
                        src={img.url}
                        alt={`#${img.id}`}
                        sx={{
                          width: 72,
                          height: 72,
                          objectFit: "cover",
                          borderRadius: 1,
                          border: (theme) => `1px solid ${theme.palette.divider}`,
                          bgcolor: "action.hover",
                          display: "block",
                        }}
                      />
                    ) : (
                      <Box
                        sx={{
                          width: 72,
                          height: 72,
                          borderRadius: 1,
                          border: (theme) => `1px solid ${theme.palette.divider}`,
                          bgcolor: "action.hover",
                          display: "flex",
                          alignItems: "center",
                          justifyContent: "center",
                        }}
                      >
                        <CircularProgress size={20} />
                      </Box>
                    )}
                    <IconButton
                      size="small"
                      aria-label="remove"
                      disabled={submitting}
                      onClick={() => setImages((prev) => prev.filter((p) => p.id !== img.id))}
                      sx={{
                        position: "absolute",
                        top: -8,
                        right: -8,
                        p: 0.4,
                        bgcolor: "background.paper",
                        border: (theme) => `1px solid ${theme.palette.divider}`,
                        "&:hover": { bgcolor: "action.hover" },
                      }}
                    >
                      <Dismiss fontSize="inherit" sx={{ fontSize: "0.8rem" }} />
                    </IconButton>
                  </Box>
                ))}
              </Stack>
            )}
          </Box>
          {formError && (
            <Typography variant="caption" color="error">
              {formError}
            </Typography>
          )}
        </Stack>
      </DialogContent>
    </DraggableDialog>
  );
};

/**
 * "My appeals" dialog: the current user's appeal history with review
 * progress, reachable from the violation notice dialog. A stacked list
 * (not a table) keeps every entry readable on narrow screens.
 */
const MyAppealsDialog = () => {
  const { t } = useTranslation("application");
  const dispatch = useAppDispatch();
  const open = useAppSelector((state) => state.fileAudit.myAppealsOpen);
  const [loading, setLoading] = useState(false);
  const [appeals, setAppeals] = useState<MyAppealRow[]>([]);
  // The appeal whose detail is currently shown in the nested dialog.
  const [detail, setDetail] = useState<MyAppealRow | undefined>(undefined);

  useEffect(() => {
    if (open) {
      setLoading(true);
      dispatch(fileAuditListMyAppeals())
        .then((res) => setAppeals(res ?? []))
        .catch(() => setAppeals([]))
        .finally(() => setLoading(false));
    }
  }, [open]);

  useEffect(() => {
    // Closed parent closes the nested detail dialog too.
    if (!open) setDetail(undefined);
  }, [open]);

  return (
    <DraggableDialog
      dialogProps={{
        open,
        onClose: () => dispatch(closeMyAppealsDialog()),
        maxWidth: "sm",
        fullWidth: true,
      }}
      title={t("fileAudit.myAppealsTitle")}
      showActions
      secondaryAction={
        <SecondaryButton variant="text" color="secondary" onClick={() => dispatch(closeMyAppealsDialog())}>
          {t("fileAudit.close")}
        </SecondaryButton>
      }
      onAccept={() => dispatch(closeMyAppealsDialog())}
      okText={t("fileAudit.understood")}
    >
      <DialogContent sx={{ px: 3, pb: 2, pt: 1 }}>
        {loading ? (
          <Box sx={{ display: "flex", justifyContent: "center", py: 4 }}>
            <CircularProgress size={28} />
          </Box>
        ) : appeals.length === 0 ? (
          <Typography variant="body2" color="text.secondary" align="center" sx={{ py: 4 }}>
            {t("fileAudit.myAppealsEmpty")}
          </Typography>
        ) : (
          <List disablePadding>
            {appeals.map((appeal, index) => (
              <Box key={appeal.id}>
                {index > 0 && <Divider />}
                <ListItem
                  disableGutters
                  alignItems="flex-start"
                  sx={{ py: 1.5, cursor: "pointer", borderRadius: 1, "&:hover": { bgcolor: "action.hover" } }}
                  onClick={() => setDetail(appeal)}
                >
                  <ListItemText
                    primary={
                      <Stack
                        direction="row"
                        spacing={1}
                        alignItems="center"
                        flexWrap="wrap"
                        useFlexGap
                        sx={{ mb: 0.5 }}
                      >
                        <Chip
                          size="small"
                          label={t(`fileAudit.appealStatus.${appeal.status}`)}
                          color={appealChipColor(appeal.status)}
                          variant={appeal.status === "pending" ? "filled" : "outlined"}
                        />
                        <Typography variant="body2" sx={{ wordBreak: "break-all", flex: "1 1 120px", minWidth: 0 }}>
                          {appeal.file_name || `#${appeal.file_id}`}
                        </Typography>
                      </Stack>
                    }
                    secondary={
                      <Box component="span">
                        <Typography
                          component="span"
                          variant="body2"
                          color="text.primary"
                          sx={{ display: "block", whiteSpace: "pre-wrap", wordBreak: "break-word", overflowWrap: "anywhere" }}
                        >
                          {t("fileAudit.myAppealReason")}: {appeal.reason}
                        </Typography>
                        {appeal.admin_note && (
                          <Typography
                            component="span"
                            variant="caption"
                            color="text.secondary"
                            sx={{ display: "block", mt: 0.5, whiteSpace: "pre-wrap", wordBreak: "break-word", overflowWrap: "anywhere" }}
                          >
                            {t("fileAudit.myAppealNote")}: {appeal.admin_note}
                          </Typography>
                        )}
                        <Typography component="span" variant="caption" color="text.secondary" sx={{ display: "block", mt: 0.5 }}>
                          {appeal.created_at ? new Date(appeal.created_at).toLocaleString() : ""}
                          {(appeal.images?.length ?? 0) > 0 ? ` · ${t("fileAudit.evidenceImages")} × ${appeal.images?.length}` : ""}
                          {" · "}
                          {t("fileAudit.appealDetailViewHint")}
                        </Typography>
                      </Box>
                    }
                  />
                </ListItem>
              </Box>
            ))}
          </List>
        )}
      </DialogContent>
      <MyAppealDetailDialog appeal={detail} onClose={() => setDetail(undefined)} />
    </DraggableDialog>
  );
};

/**
 * Detail dialog for one appeal of the current user: full status, reason,
 * admin note and the evidence photo grid. Photos resolve their signed
 * preview URLs on open; clicking one opens the shared lightbox.
 */
const MyAppealDetailDialog = ({
  appeal,
  onClose,
}: {
  appeal: MyAppealRow | undefined;
  onClose: () => void;
}) => {
  const { t } = useTranslation("application");
  const dispatch = useAppDispatch();
  const [imageUrls, setImageUrls] = useState<Record<number, string>>({});
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null);

  const images = useMemo(() => appeal?.images ?? [], [appeal]);
  const lightboxImages = useMemo(
    () =>
      images
        .filter((img) => imageUrls[img.id])
        .map((img) => ({ id: img.id, src: imageUrls[img.id] })),
    [images, imageUrls],
  );

  useEffect(() => {
    if (appeal) {
      setImageUrls({});
      setLightboxIndex(null);
      (appeal.images ?? []).forEach((img) => {
        dispatch(fileAuditImagePreview(img.id))
          .then((res) => {
            if (res?.url) setImageUrls((prev) => ({ ...prev, [img.id]: res.url }));
          })
          .catch(() => undefined);
      });
    }
  }, [appeal?.id]);

  return (
    <DraggableDialog
      dialogProps={{
        open: !!appeal,
        onClose,
        maxWidth: "sm",
        fullWidth: true,
      }}
      title={t("fileAudit.appealDetailTitle")}
      showActions
      secondaryAction={
        <SecondaryButton variant="text" color="secondary" onClick={onClose}>
          {t("fileAudit.close")}
        </SecondaryButton>
      }
      onAccept={onClose}
      okText={t("fileAudit.understood")}
    >
      <DialogContent sx={{ px: 3, pb: 2, pt: 1 }}>
        {appeal && (
          <Stack spacing={1.5}>
            <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
              <Chip
                size="small"
                label={t(`fileAudit.appealStatus.${appeal.status}`)}
                color={appealChipColor(appeal.status)}
                variant={appeal.status === "pending" ? "filled" : "outlined"}
              />
              <Typography variant="body2" sx={{ wordBreak: "break-all", flex: "1 1 120px", minWidth: 0 }}>
                {appeal.file_name || `#${appeal.file_id}`}
              </Typography>
            </Stack>
            <Typography variant="caption" color="text.secondary">
              {t("fileAudit.appealSubmittedAt")}:{" "}
              {appeal.created_at ? new Date(appeal.created_at).toLocaleString() : "-"}
              {appeal.handled_at
                ? ` · ${t("fileAudit.appealHandledAt")}: ${new Date(appeal.handled_at).toLocaleString()}`
                : ""}
            </Typography>
            <Box>
              <Typography variant="body2" sx={{ mb: 0.5 }}>
                <strong>{t("fileAudit.myAppealReason")}:</strong>
              </Typography>
              <Typography
                variant="body2"
                sx={{ whiteSpace: "pre-wrap", wordBreak: "break-word", overflowWrap: "anywhere" }}
              >
                {appeal.reason}
              </Typography>
            </Box>
            {appeal.admin_note && (
              <Box>
                <Typography variant="body2" sx={{ mb: 0.5 }}>
                  <strong>{t("fileAudit.myAppealNote")}:</strong>
                </Typography>
                <Typography
                  variant="body2"
                  sx={{ whiteSpace: "pre-wrap", wordBreak: "break-word", overflowWrap: "anywhere" }}
                >
                  {appeal.admin_note}
                </Typography>
              </Box>
            )}
            {images.length > 0 && (
              <Box>
                <Typography variant="body2" sx={{ mb: 1 }}>
                  <strong>{t("fileAudit.evidenceImages")}:</strong>
                </Typography>
                <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                  {images.map((img) =>
                    imageUrls[img.id] ? (
                      <Box
                        key={img.id}
                        component="img"
                        src={imageUrls[img.id]}
                        alt={`#${img.id}`}
                        sx={{
                          width: 96,
                          height: 96,
                          objectFit: "cover",
                          borderRadius: 1,
                          border: (theme) => `1px solid ${theme.palette.divider}`,
                          cursor: "zoom-in",
                        }}
                        onClick={() =>
                          setLightboxIndex(lightboxImages.findIndex((li) => li.id === img.id))
                        }
                      />
                    ) : (
                      <Box
                        key={img.id}
                        sx={{
                          width: 96,
                          height: 96,
                          borderRadius: 1,
                          bgcolor: "action.hover",
                          display: "flex",
                          alignItems: "center",
                          justifyContent: "center",
                        }}
                      >
                        <CircularProgress size={20} />
                      </Box>
                    ),
                  )}
                </Stack>
              </Box>
            )}
          </Stack>
        )}
      </DialogContent>
      <AppealImageLightbox
        images={lightboxImages}
        index={lightboxIndex}
        onNavigate={setLightboxIndex}
        onClose={() => setLightboxIndex(null)}
      />
    </DraggableDialog>
  );
};

export const FileAuditDialogs = () => {
  return (
    <>
      <ViolationDialog />
      <AppealDialog />
      <MyAppealsDialog />
    </>
  );
};

export default FileAuditDialogs;

/** Opens the appeal dialog for one file after confirming its audit state. */
export const openAppealForFile =
  (fileID: string, fileName?: string) =>
  async (dispatch: any): Promise<FileAuditAppeal | undefined> => {
    try {
      const status = await Promise.resolve(dispatch(fileAuditStatus([fileID])));
      const item = status?.items?.[0];
      if (!item?.violated) {
        // The file is clean (or the record was lifted): tell the user instead
        // of failing silently, which felt like the entry did nothing.
        enqueueSnackbar(i18n.t("application:fileAudit.appealNotViolated"), { variant: "info" });
        return undefined;
      }
      // An appeal is already under review: tell the user right away instead
      // of letting them fill the form and only hit a conflict on submit.
      if (item.appealing) {
        enqueueSnackbar(i18n.t("application:fileAudit.appealAlreadyUnderReview"), { variant: "info" });
        return undefined;
      }
      let notice: any = undefined;
      try {
        notice = await Promise.resolve(dispatch(fileAuditNotice()));
      } catch {
        notice = undefined;
      }
      dispatch(
        openAppealDialog({
          fileID,
          fileName,
          introHTML: notice?.intro_html ?? "",
          reasons: notice?.reasons ?? [],
          imageMax: notice?.image_max ?? 3,
          imageMaxSize: notice?.image_max_size ?? 2097152,
        }),
      );
      return undefined;
    } catch {
      return undefined;
    }
  };
