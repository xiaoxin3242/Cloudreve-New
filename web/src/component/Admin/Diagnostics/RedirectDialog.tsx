import {
  Alert,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Stack,
  TextField,
  Typography,
} from "@mui/material";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { upsertRedirectRules } from "../../../api/diagnostics.ts";

export interface RedirectDialogProps {
  open: boolean;
  /** Paths that will share the same target. */
  sources: string[];
  initialTarget?: string;
  onClose: () => void;
  onSaved: (saved: number) => void;
}

/**
 * Edits the 302 rule(s) for one or more 404 paths. A batch selection uses one
 * target for every path, which is the common case when a whole folder was moved
 * and all its links now return 404.
 */
const RedirectDialog = ({ open, sources, initialTarget, onClose, onSaved }: RedirectDialogProps) => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const [target, setTarget] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (open) {
      setTarget(initialTarget ?? "");
      setError("");
    }
  }, [open, initialTarget]);

  const save = () => {
    const value = target.trim();
    if (!value) {
      setError(t("diagnostics.redirectTargetRequired"));
      return;
    }

    setSaving(true);
    dispatch(upsertRedirectRules(sources.map((source) => ({ source_path: source, target_url: value }))))
      .then((resp) => {
        onSaved(resp?.saved ?? sources.length);
        onClose();
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("diagnostics.redirectSaveFailed")))
      .finally(() => setSaving(false));
  };

  return (
    <Dialog open={open} onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>{t("diagnostics.redirectTitle")}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <Typography variant="body2" color="text.secondary">
            {t("diagnostics.redirectHint")}
          </Typography>

          <Stack spacing={0.5}>
            <Typography variant="caption" color="text.secondary">
              {t("diagnostics.redirectSource")}
            </Typography>
            {sources.slice(0, 5).map((source) => (
              // break-all instead of noWrap: a long URL used to widen the dialog
              // and force horizontal scrolling on a phone, where the path cannot
              // be read at all once it is clipped.
              <Typography key={source} variant="body2" fontFamily="monospace" sx={{ wordBreak: "break-all" }}>
                {source}
              </Typography>
            ))}
            {sources.length > 5 && (
              <Typography variant="caption" color="text.secondary">
                {t("diagnostics.redirectMore", { count: sources.length - 5 })}
              </Typography>
            )}
          </Stack>

          <TextField
            autoFocus
            fullWidth
            size="small"
            label={t("diagnostics.redirectTargetField")}
            placeholder="https://example.com/new-file.zip"
            value={target}
            onChange={(e) => setTarget(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.nativeEvent.isComposing && sources.length > 0) {
                save();
              }
            }}
          />

          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={saving}>
          {t("diagnostics.close")}
        </Button>
        <Button variant="contained" disableElevation onClick={save} disabled={saving || sources.length === 0}>
          {t("diagnostics.redirectSave")}
        </Button>
      </DialogActions>
    </Dialog>
  );
};

export default RedirectDialog;
