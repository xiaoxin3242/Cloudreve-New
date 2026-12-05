import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  IconButton,
  InputLabel,
  Link,
  MenuItem,
  Paper,
  Select,
  Switch,
  Table,
  TableBody,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Tooltip,
  Typography,
  styled,
  useMediaQuery,
  useTheme,
} from "@mui/material";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSnackbar } from "notistack";
import { createMcpAgentToken, listMcpAgentTokens, revokeMcpAgentToken } from "../../../api/api.ts";
import { AgentTokenList, AgentTokenView } from "../../../api/mcp.ts";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { copyToClipboard } from "../../../util/index.ts";
import { useHelpDoc } from "../../../util/helpDocs.ts";
import { DefaultCloseAction } from "../../Common/Snackbar/snackbar.tsx";
import { NoWrapTableCell, SecondaryButton } from "../../Common/StyledComponents.tsx";
import { CellHeaderWithPadding } from "../../FileManager/Dialogs/LockConflictDetails.tsx";
import CopyOutlined from "../../Icons/CopyOutlined.tsx";
import QuestionCircle from "../../Icons/QuestionCircle.tsx";

const StyledPaper = styled(Paper)(({ theme }) => ({
  padding: theme.spacing(2),
  boxShadow: "initial",
  border: "1px solid " + theme.palette.divider,
  overflow: "hidden",
}));

// The token is a long unbreakable JWT. Clamping it to one line with a copy
// button keeps the create dialog from growing a 20-line text block.
const TokenText = styled(Typography)({
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
  minWidth: 0,
  fontFamily: "monospace",
});

const McpConnect = () => {
  const { t } = useTranslation(["dashboard", "application"]);
  const theme = useTheme();
  const isCompact = useMediaQuery(theme.breakpoints.down("md"));
  const dispatch = useAppDispatch();
  const { enqueueSnackbar } = useSnackbar();
  // Reuses the "gateway" help topic rather than adding a new one: HelpDocTopic
  // is a closed union mirrored by the backend's setting.HelpDocTopic, and MCP
  // lives on the same Connect & Mount page, so the same doc link applies.
  const helpDocsUrl = useHelpDoc("gateway");

  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<AgentTokenList | undefined>();
  const [createOpen, setCreateOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const [createdToken, setCreatedToken] = useState<string | undefined>();
  const [revoking, setRevoking] = useState<string | undefined>();
  // Creating a token can legitimately fail (unknown scope, real-name gate,
  // permission revoked in another tab). Swallowing the error left the button
  // spinning and then doing nothing, so the message is surfaced instead.
  const [createError, setCreateError] = useState<string | undefined>();

  // Form state for the create dialog.
  const [name, setName] = useState("");
  const [expiresInDays, setExpiresInDays] = useState(30);
  const [readOnly, setReadOnly] = useState(false);
  const [restrictRoots, setRestrictRoots] = useState(false);
  const [roots, setRoots] = useState("");

  const fetchTokens = useCallback(() => {
    setLoading(true);
    dispatch(listMcpAgentTokens())
      .then((res) => setData(res))
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [dispatch]);

  useEffect(() => {
    fetchTokens();
  }, [fetchTokens]);

  const resetForm = () => {
    setName("");
    setExpiresInDays(30);
    setReadOnly(false);
    setRestrictRoots(false);
    setRoots("");
    setCreatedToken(undefined);
    setCreateError(undefined);
  };

  const onCreate = () => {
    setCreating(true);
    setCreateError(undefined);
    dispatch(
      createMcpAgentToken({
        name: name.trim() || undefined,
        expires_in_days: expiresInDays,
        // Read-only is expressed by simply omitting the Write scopes. Sending an
        // empty list would mean "unrestricted", which is the opposite intent.
        scopes: readOnly ? ["Files.Read", "Shares.Read"] : undefined,
        roots: restrictRoots
          ? roots
              .split("\n")
              .map((line) => line.trim())
              .filter(Boolean)
          : undefined,
      }),
    )
      .then((res) => {
        setCreatedToken(res.token);
        fetchTokens();
      })
      .catch((e) => setCreateError(e instanceof Error ? e.message : t("dashboard:mcp.createFailed")))
      .finally(() => setCreating(false));
  };

  const onRevoke = (token: AgentTokenView) => {
    setRevoking(token.id);
    dispatch(revokeMcpAgentToken({ id: token.id }))
      .then(() => {
        enqueueSnackbar({
          variant: "success",
          message: t("dashboard:mcp.revoked"),
          action: DefaultCloseAction,
        });
        fetchTokens();
      })
      .catch(() => undefined)
      .finally(() => setRevoking(undefined));
  };

  const endpoint = data?.endpoint ?? "";

  const endpointRow = useMemo(
    () => (
      <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, minWidth: 0, maxWidth: "100%" }}>
        <Tooltip title={endpoint} placement="top">
          <TokenText variant="caption" color="text.secondary">
            {endpoint}
          </TokenText>
        </Tooltip>
        <Tooltip title={t("dashboard:mcp.copyEndpoint")}>
          <IconButton
            size="small"
            aria-label={t("dashboard:mcp.copyEndpoint")}
            onClick={() => copyToClipboard(endpoint)}
            sx={{ flexShrink: 0, p: 0.25 }}
          >
            <CopyOutlined sx={{ fontSize: 16 }} />
          </IconButton>
        </Tooltip>
      </Box>
    ),
    [endpoint, t],
  );

  if (loading && !data) {
    return (
      <Box sx={{ display: "flex", justifyContent: "center", p: 2 }}>
        <CircularProgress size={24} />
      </Box>
    );
  }

  // The group switch is authoritative. When the backend says the feature is off
  // we render nothing at all, matching the requirement that a group without MCP
  // sees no trace of it.
  if (!data?.enabled) {
    return null;
  }

  const tokenRows = data.tokens ?? [];

  return (
    <>
      <StyledPaper sx={{ mb: 2 }}>
        <Box sx={{ display: "flex", alignItems: "center", gap: 1, mb: 1 }}>
          <Typography variant="h6" sx={{ minWidth: 0 }}>
            {t("dashboard:mcp.title")}
          </Typography>
          <Link href={helpDocsUrl} target="_blank" rel="noopener" sx={{ flexShrink: 0, display: "flex" }}>
            <QuestionCircle />
          </Link>
        </Box>

        <Typography variant="body2" color="text.secondary" sx={{ mb: 1, wordBreak: "break-word" }}>
          {t("dashboard:mcp.description")}
        </Typography>

        <Box
          sx={{
            border: "1px solid " + theme.palette.divider,
            borderRadius: 1,
            p: 1.5,
            mb: 2,
            minWidth: 0,
          }}
        >
          <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 0.5 }}>
            {t("dashboard:mcp.endpointLabel")}
          </Typography>
          {endpointRow}
          <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 1.5 }}>
            {t("dashboard:mcp.howTo")}
          </Typography>
        </Box>

        <Box sx={{ display: "flex", alignItems: "center", gap: 1, mb: 1, flexWrap: "wrap" }}>
          <Typography variant="subtitle1" sx={{ minWidth: 0, flex: "1 1 auto" }}>
            {t("dashboard:mcp.tokens")}
          </Typography>
          <Button
            variant="contained"
            size="small"
            onClick={() => {
              resetForm();
              setCreateOpen(true);
            }}
          >
            {t("dashboard:mcp.create")}
          </Button>
        </Box>

        {tokenRows.length === 0 ? (
          <Typography variant="body2" color="text.secondary">
            {t("dashboard:mcp.empty")}
          </Typography>
        ) : isCompact ? (
          <Box sx={{ display: "flex", flexDirection: "column", gap: 1.5 }}>
            {tokenRows.map((token) => (
              <Box
                key={token.id}
                sx={{
                  border: "1px solid " + theme.palette.divider,
                  borderRadius: 1,
                  p: 1.5,
                  display: "flex",
                  flexDirection: "column",
                  gap: 0.75,
                  minWidth: 0,
                }}
              >
                <Box sx={{ display: "flex", alignItems: "center", gap: 1, flexWrap: "wrap", minWidth: 0 }}>
                  <TokenText variant="body2" fontWeight={600}>
                    {token.name || token.id}
                  </TokenText>
                  <Chip
                    size="small"
                    color={token.expired ? "default" : "success"}
                    label={t(token.expired ? "dashboard:mcp.expired" : "dashboard:mcp.active")}
                  />
                </Box>
                <Typography variant="caption" color="text.secondary" sx={{ wordBreak: "break-word" }}>
                  {token.expires_at
                    ? t("dashboard:mcp.expiresAt", { time: new Date(token.expires_at).toLocaleString() })
                    : t("dashboard:mcp.neverExpires")}
                </Typography>
                <Typography variant="caption" color="text.secondary" sx={{ wordBreak: "break-word" }}>
                  {token.scopes?.length
                    ? t("dashboard:mcp.scopesValue", { scopes: token.scopes.join(", ") })
                    : t("dashboard:mcp.scopesAll")}
                </Typography>
                <Box>
                  <SecondaryButton
                    variant="outlined"
                    size="small"
                    color="error"
                    disabled={revoking === token.id}
                    onClick={() => onRevoke(token)}
                  >
                    {revoking === token.id ? <CircularProgress size={16} /> : t("dashboard:mcp.revoke")}
                  </SecondaryButton>
                </Box>
              </Box>
            ))}
          </Box>
        ) : (
          <TableContainer sx={{ overflowX: "auto", maxWidth: "100%" }}>
            {/*
              Widths are declared on the header cells only, and the scope column
              is left widthless so it absorbs whatever the fixed columns leave.
              Summing the fixed ones to less than minWidth keeps the scope column
              from being squeezed to nothing.
            */}
            <Table size="small" sx={{ minWidth: 720, tableLayout: "fixed", width: "100%" }}>
              <TableHead>
                <TableRow>
                  <NoWrapTableCell sx={{ width: "26%" }}>
                    <CellHeaderWithPadding>{t("dashboard:mcp.colId")}</CellHeaderWithPadding>
                  </NoWrapTableCell>
                  <NoWrapTableCell sx={{ width: 150 }}>
                    <CellHeaderWithPadding>{t("dashboard:mcp.colExpires")}</CellHeaderWithPadding>
                  </NoWrapTableCell>
                  <NoWrapTableCell>
                    <CellHeaderWithPadding>{t("dashboard:mcp.colScopes")}</CellHeaderWithPadding>
                  </NoWrapTableCell>
                  <NoWrapTableCell sx={{ width: 96 }}>
                    <CellHeaderWithPadding>{t("dashboard:mcp.colActions")}</CellHeaderWithPadding>
                  </NoWrapTableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {tokenRows.map((token) => (
                  <TableRow key={token.id} sx={{ "& td": { verticalAlign: "middle" } }}>
                    <NoWrapTableCell sx={{ overflow: "hidden" }}>
                      <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, minWidth: 0 }}>
                        <Tooltip title={token.name || token.id} placement="top">
                          <TokenText variant="caption">{token.name || token.id}</TokenText>
                        </Tooltip>
                        <Chip
                          size="small"
                          color={token.expired ? "default" : "success"}
                          label={t(token.expired ? "dashboard:mcp.expired" : "dashboard:mcp.active")}
                          sx={{ flexShrink: 0 }}
                        />
                      </Box>
                    </NoWrapTableCell>
                    <NoWrapTableCell>
                      <Typography variant="caption" color="text.secondary" noWrap>
                        {token.expires_at
                          ? new Date(token.expires_at).toLocaleDateString()
                          : t("dashboard:mcp.neverExpires")}
                      </Typography>
                    </NoWrapTableCell>
                    <NoWrapTableCell sx={{ minWidth: 0, overflow: "hidden" }}>
                      <Tooltip
                        title={token.scopes?.length ? token.scopes.join(", ") : t("dashboard:mcp.scopesAll")}
                        placement="top"
                      >
                        <Typography
                          variant="caption"
                          color="text.secondary"
                          sx={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap", display: "block" }}
                        >
                          {token.scopes?.length ? token.scopes.join(", ") : t("dashboard:mcp.scopesAll")}
                        </Typography>
                      </Tooltip>
                    </NoWrapTableCell>
                    <NoWrapTableCell>
                      <SecondaryButton
                        variant="outlined"
                        size="small"
                        color="error"
                        disabled={revoking === token.id}
                        onClick={() => onRevoke(token)}
                        sx={{ minWidth: 0, px: 0.75 }}
                      >
                        {revoking === token.id ? <CircularProgress size={16} /> : t("dashboard:mcp.revoke")}
                      </SecondaryButton>
                    </NoWrapTableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableContainer>
        )}
      </StyledPaper>

      <Dialog open={createOpen} onClose={() => setCreateOpen(false)} fullWidth maxWidth="sm">
        <DialogTitle>{t("dashboard:mcp.createTitle")}</DialogTitle>
        <DialogContent>
          {createError && (
            <Alert severity="error" onClose={() => setCreateError(undefined)} sx={{ mb: 2 }}>
              {createError}
            </Alert>
          )}
          {createdToken ? (
            <>
              <Alert severity="warning" sx={{ mb: 2 }}>
                {t("dashboard:mcp.copyOnceWarning")}
              </Alert>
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
                  <TokenText variant="caption" sx={{ flex: "1 1 auto" }}>
                    {createdToken}
                  </TokenText>
                </Tooltip>
                <IconButton size="small" aria-label={t("dashboard:mcp.copyToken")} onClick={() => copyToClipboard(createdToken)}>
                  <CopyOutlined sx={{ fontSize: 16 }} />
                </IconButton>
              </Box>
              <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 1.5 }}>
                {t("dashboard:mcp.clientHint")}
              </Typography>
            </>
          ) : (
            <>
              <TextField
                fullWidth
                size="small"
                margin="dense"
                label={t("dashboard:mcp.nameLabel")}
                value={name}
                onChange={(e) => setName(e.target.value)}
                inputProps={{ maxLength: 64 }}
              />
              <FormControl fullWidth size="small" margin="dense">
                <InputLabel id="mcp-expires-label">{t("dashboard:mcp.expiresLabel")}</InputLabel>
                <Select
                  labelId="mcp-expires-label"
                  label={t("dashboard:mcp.expiresLabel")}
                  value={expiresInDays}
                  onChange={(e) => setExpiresInDays(Number(e.target.value))}
                >
                  <MenuItem value={7}>{t("dashboard:mcp.days7")}</MenuItem>
                  <MenuItem value={30}>{t("dashboard:mcp.days30")}</MenuItem>
                  <MenuItem value={90}>{t("dashboard:mcp.days90")}</MenuItem>
                  <MenuItem value={365}>{t("dashboard:mcp.days365")}</MenuItem>
                  <MenuItem value={0}>{t("dashboard:mcp.neverExpires")}</MenuItem>
                </Select>
              </FormControl>

              <FormControlLabel
                sx={{ mt: 1 }}
                control={<Switch checked={readOnly} onChange={(e) => setReadOnly(e.target.checked)} />}
                label={t("dashboard:mcp.readOnly")}
              />
              <Typography variant="caption" color="text.secondary" display="block">
                {t("dashboard:mcp.readOnlyHint")}
              </Typography>

              <FormControlLabel
                sx={{ mt: 1 }}
                control={<Switch checked={restrictRoots} onChange={(e) => setRestrictRoots(e.target.checked)} />}
                label={t("dashboard:mcp.restrictRoots")}
              />
              <Typography variant="caption" color="text.secondary" display="block">
                {t("dashboard:mcp.restrictRootsHint")}
              </Typography>
              {restrictRoots && (
                <TextField
                  fullWidth
                  multiline
                  minRows={3}
                  size="small"
                  margin="dense"
                  placeholder={"cloudreve://my/Documents\ncloudreve://my/Projects"}
                  value={roots}
                  onChange={(e) => setRoots(e.target.value)}
                />
              )}
            </>
          )}
        </DialogContent>
        <DialogActions>
          {createdToken ? (
            <Button
              onClick={() => {
                setCreateOpen(false);
                resetForm();
              }}
            >
              {t("dashboard:mcp.done")}
            </Button>
          ) : (
            <>
              <Button onClick={() => setCreateOpen(false)}>{t("dashboard:mcp.cancel")}</Button>
              <Button variant="contained" disabled={creating} onClick={onCreate}>
                {creating ? <CircularProgress size={16} /> : t("dashboard:mcp.create")}
              </Button>
            </>
          )}
        </DialogActions>
      </Dialog>
    </>
  );
};

export default McpConnect;
