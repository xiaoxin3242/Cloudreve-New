import {
  Alert,
  Box,
  Checkbox,
  DialogContent,
  DialogProps,
  FormGroup,
  IconButton,
  ListItemText,
  Stack,
  Tooltip,
  Typography,
  useTheme,
} from "@mui/material";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { createMcpAgentToken, updateMcpAgentToken } from "../../../api/api.ts";
import { AgentRootView, AgentTokenView } from "../../../api/mcp.ts";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { copyToClipboard } from "../../../util/index.ts";
import { OutlineIconTextField } from "../../Common/Form/OutlineIconTextField.tsx";
import { DenseSelect, SmallFormControlLabel } from "../../Common/StyledComponents.tsx";
import { SquareMenuItem } from "../../FileManager/ContextMenu/ContextMenu.tsx";
import DialogAccordion from "../../Dialogs/DialogAccordion.tsx";
import DraggableDialog from "../../Dialogs/DraggableDialog.tsx";
import CopyOutlined from "../../Icons/CopyOutlined.tsx";
import Tag from "../../Icons/Tag.tsx";
import McpRootsField from "./McpRootsField.tsx";

export interface McpTokenDialogProps extends DialogProps {
  onTokenAdded?: (token: AgentTokenView) => void;
  onTokenUpdated?: (token: AgentTokenView) => void;
  editTarget?: AgentTokenView;
  // The primary MCP endpoint URL, shown next to the freshly created token so
  // the client config (URL + Authorization header) can be copied in one go —
  // the same all-in-one presentation as the WebDAV connection info dialog.
  endpoint?: string;
}

const expiryOptions = [7, 30, 90, 365, 0];

// McpTokenDialog mirrors CreateDAVAccountDialog: same DraggableDialog shell,
// same field order, same "advanced options" accordion, same accept/disabled
// semantics. The only structural difference is the folder field, which is a
// repeatable list because a token may be scoped to several folders at once.
const McpTokenDialog = ({
  onClose,
  onTokenAdded,
  onTokenUpdated,
  editTarget,
  endpoint,
  open,
  ...rest
}: McpTokenDialogProps) => {
  const { t } = useTranslation(["dashboard", "application"]);
  const dispatch = useAppDispatch();
  const theme = useTheme();

  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | undefined>();
  const [name, setName] = useState("");
  const [expiresInDays, setExpiresInDays] = useState(30);
  const [readOnly, setReadOnly] = useState(false);
  const [restrictRoots, setRestrictRoots] = useState(false);
  const [roots, setRoots] = useState<AgentRootView[]>([]);
  // Tracks whether the operator actually touched the read-only switch while
  // editing. Without it, saving an unrelated change would re-derive the scope
  // list from the checkbox and could widen it: a token built via the API with
  // scopes ["Files.Read"] shows as read-only here, and re-deriving turns that
  // into ["Files.Read","Shares.Read"], granting access the user never chose.
  const [scopesTouched, setScopesTouched] = useState(false);
  // Only populated right after a successful create: the secret is returned once
  // and never again, so it lives in this dialog's state rather than the list.
  const [createdToken, setCreatedToken] = useState<string | undefined>();

  useEffect(() => {
    if (!open) {
      return;
    }
    setError(undefined);
    setCreatedToken(undefined);
    setScopesTouched(false);
    if (editTarget) {
      setName(editTarget.name ?? "");
      // A server older than the array-normalisation fix can return null here.
      // Treat it as "no restriction" rather than throwing while opening the
      // edit dialog.
      const scopes = editTarget.scopes ?? [];
      const roots = editTarget.roots ?? [];
      setReadOnly(
        // Read-only is not a stored flag; it is the absence of the write scopes.
        scopes.length > 0 && !scopes.some((scope) => scope.endsWith(".Write")),
      );
      setRestrictRoots(roots.length > 0);
      setRoots(roots);
      // An edit cannot express "keep the current expiry" through the day-based
      // selector without rounding it, so the field starts from the closest
      // bucket and only sends expires_in_days if the user actually changes it.
      setExpiresInDays(-1);
    } else {
      setName("");
      setExpiresInDays(30);
      setReadOnly(false);
      setRestrictRoots(false);
      setRoots([]);
    }
  }, [open, editTarget]);

  const onAccept = () => {
    setLoading(true);
    setError(undefined);

    const payloadRoots = restrictRoots ? roots : undefined;
    if (editTarget) {
      dispatch(
        updateMcpAgentToken({
          id: editTarget.id,
          // Sent unconditionally, including as an empty string: `undefined`
          // means "leave unchanged" on this endpoint, so omitting a cleared
          // name would silently keep the old one.
          name: name.trim(),
          // -1 is the sentinel for "leave the expiry untouched".
          expires_in_days: expiresInDays < 0 ? undefined : expiresInDays,
          // Read-only is expressed by omitting the Write scopes. Sending an
          // empty list would mean "unrestricted", the opposite intent, so the
          // read-only pair is sent explicitly instead.
          //
          // Only sent when the switch was actually operated: an untouched
          // switch must leave the stored scopes exactly as they are.
          scopes: scopesTouched ? (readOnly ? ["Files.Read", "Shares.Read"] : []) : undefined,
          // An explicit empty array clears the restriction, which is different
          // from omitting the field (that keeps the stored roots).
          roots: payloadRoots ?? [],
        }),
      )
        .then((view) => {
          onClose && onClose({}, "escapeKeyDown");
          onTokenUpdated && onTokenUpdated(view);
        })
        .catch((e) => setError(e instanceof Error ? e.message : t("dashboard:mcp.updateFailed")))
        .finally(() => setLoading(false));
      return;
    }

    dispatch(
      createMcpAgentToken({
        name: name.trim() || undefined,
        expires_in_days: expiresInDays,
        scopes: readOnly ? ["Files.Read", "Shares.Read"] : undefined,
        roots: payloadRoots,
      }),
    )
      .then((res) => {
        setCreatedToken(res.token);
        onTokenAdded && onTokenAdded(res.token_info);
      })
      .catch((e) => setError(e instanceof Error ? e.message : t("dashboard:mcp.createFailed")))
      .finally(() => setLoading(false));
  };

  const isCreated = !!createdToken;
  // An empty folder list cannot express "deny everything": the backend reads a
  // blank roots array as "no restriction", i.e. the whole drive. Turning the
  // switch on and then picking nothing would therefore widen the token instead
  // of narrowing it, so that combination blocks the accept button.
  const emptyRestriction = restrictRoots && roots.length === 0;
  // The name is labelled "optional" and the backend accepts an empty one
  // (binding:"max=64", no required), so the accept button must not demand it.
  // The only hard blocker is an enabled folder restriction with nothing in it.
  const acceptDisabled = isCreated ? false : emptyRestriction;

  return (
    <DraggableDialog
      title={editTarget ? t("dashboard:mcp.editTitle") : t("dashboard:mcp.createTitle")}
      showActions
      loading={loading}
      // After a successful create the only sensible action is "I saved it", so
      // the cancel button is dropped rather than left as a second way to close.
      showCancel={!isCreated}
      onAccept={isCreated ? () => onClose && onClose({}, "escapeKeyDown") : onAccept}
      okText={isCreated ? t("dashboard:mcp.done") : undefined}
      disabled={acceptDisabled}
      dialogProps={{
        onClose: onClose,
        open: open,
        fullWidth: true,
        maxWidth: "xs",
        disableRestoreFocus: true,
        ...rest,
      }}
    >
      <DialogContent sx={{ pt: 1 }}>
        {error && (
          <Alert severity="error" onClose={() => setError(undefined)} sx={{ mb: 2 }}>
            {error}
          </Alert>
        )}

        {isCreated ? (
          <Stack spacing={2} direction="column">
            <Alert severity="warning">{t("dashboard:mcp.copyOnceWarning")}</Alert>
            {endpoint && (
              <Box>
                <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 0.5 }}>
                  {t("dashboard:mcp.endpointLabel")}
                </Typography>
                <Box
                  sx={{
                    display: "flex",
                    alignItems: "center",
                    gap: 0.5,
                    border: "1px solid " + theme.palette.divider,
                    borderRadius: 1,
                    p: 1,
                    minWidth: 0,
                  }}
                >
                  <Tooltip title={endpoint} placement="top">
                    <Typography
                      variant="caption"
                      sx={{
                        flex: "1 1 auto",
                        minWidth: 0,
                        overflow: "hidden",
                        textOverflow: "ellipsis",
                        whiteSpace: "nowrap",
                        fontFamily: "monospace",
                      }}
                    >
                      {endpoint}
                    </Typography>
                  </Tooltip>
                  <IconButton
                    size="small"
                    aria-label={t("dashboard:mcp.copyEndpoint")}
                    onClick={() => copyToClipboard(endpoint)}
                    sx={{ flexShrink: 0 }}
                  >
                    <CopyOutlined sx={{ fontSize: 16 }} />
                  </IconButton>
                </Box>
              </Box>
            )}
            <Box>
              <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 0.5 }}>
                {t("dashboard:mcp.tokenLabel")}
              </Typography>
              <Box
                sx={{
                  display: "flex",
                  alignItems: "center",
                  gap: 0.5,
                  border: "1px solid " + theme.palette.divider,
                  borderRadius: 1,
                  p: 1,
                  minWidth: 0,
                }}
              >
                <Tooltip title={createdToken} placement="top">
                  <Typography
                    variant="caption"
                    sx={{
                      flex: "1 1 auto",
                      minWidth: 0,
                      overflow: "hidden",
                      textOverflow: "ellipsis",
                      whiteSpace: "nowrap",
                      fontFamily: "monospace",
                    }}
                  >
                    {createdToken}
                  </Typography>
                </Tooltip>
                <IconButton
                  size="small"
                  aria-label={t("dashboard:mcp.copyToken")}
                  onClick={() => copyToClipboard(createdToken ?? "")}
                  sx={{ flexShrink: 0 }}
                >
                  <CopyOutlined sx={{ fontSize: 16 }} />
                </IconButton>
              </Box>
            </Box>
            <Typography variant="caption" color="text.secondary">
              {t("dashboard:mcp.clientHint")}
            </Typography>
          </Stack>
        ) : (
          <Stack spacing={2} direction="column">
            <OutlineIconTextField
              icon={<Tag />}
              variant="outlined"
              value={name}
              multiline
              onChange={(e) => setName(e.target.value)}
              label={t("dashboard:mcp.nameLabel")}
              inputProps={{ maxLength: 64 }}
              fullWidth
            />

            <DenseSelect
              fullWidth
              value={expiresInDays}
              onChange={(e) => setExpiresInDays(Number(e.target.value))}
              label={t("dashboard:mcp.expiresLabel")}
            >
              {/* -1 only exists in edit mode: it means "do not touch the stored
                  expiry", which a create can never mean. Keep it in the list
                  after another option is picked, otherwise changing one's mind
                  about the expiry would have no way back. */}
              {editTarget && (
                <SquareMenuItem value={-1}>
                  <ListItemText
                    primary={t("dashboard:mcp.keepExpiry")}
                    slotProps={{ primary: { variant: "body2" } }}
                  />
                </SquareMenuItem>
              )}
              {expiryOptions.map((days) => (
                <SquareMenuItem key={days} value={days}>
                  <ListItemText
                    primary={
                      days === 0
                        ? t("dashboard:mcp.neverExpires")
                        : t("dashboard:mcp.days", { days })
                    }
                    slotProps={{ primary: { variant: "body2" } }}
                  />
                </SquareMenuItem>
              ))}
            </DenseSelect>

            <DialogAccordion
              accordionDetailProps={{ sx: { pt: 0, pl: "30px" } }}
              defaultExpanded={readOnly || restrictRoots}
              title={t("application:modals.advanceOptions")}
            >
              <FormGroup>
                <SmallFormControlLabel
                  control={
                    <Checkbox
                      size="small"
                      onChange={(e) => {
                        setReadOnly(e.target.checked);
                        setScopesTouched(true);
                      }}
                      checked={readOnly}
                    />
                  }
                  label={t("dashboard:mcp.readOnly")}
                />
                <Typography sx={{ pl: "27px" }} variant="caption" color="text.secondary">
                  {t("dashboard:mcp.readOnlyHint")}
                </Typography>

                <SmallFormControlLabel
                  sx={{ mt: 1 }}
                  control={
                    <Checkbox
                      size="small"
                      onChange={(e) => setRestrictRoots(e.target.checked)}
                      checked={restrictRoots}
                    />
                  }
                  label={t("dashboard:mcp.restrictRoots")}
                />
                <Typography sx={{ pl: "27px" }} variant="caption" color="text.secondary">
                  {t("dashboard:mcp.restrictRootsHint")}
                </Typography>
              </FormGroup>

              {restrictRoots && (
                <Box sx={{ pl: "27px", pt: 1.5, minWidth: 0 }}>
                  <McpRootsField roots={roots} onChange={setRoots} disabled={loading} />
                  {/* Explains the disabled accept button instead of leaving the
                      user stuck with no visible reason. */}
                  {emptyRestriction && (
                    <Typography variant="caption" color="warning.main" display="block" sx={{ mt: 1 }}>
                      {t("dashboard:mcp.rootsRequired")}
                    </Typography>
                  )}
                </Box>
              )}
            </DialogAccordion>
          </Stack>
        )}
      </DialogContent>
    </DraggableDialog>
  );
};

export default McpTokenDialog;
