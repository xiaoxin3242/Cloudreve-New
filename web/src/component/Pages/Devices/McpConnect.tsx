import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Box,
  Chip,
  CircularProgress,
  IconButton,
  Link,
  ListItemText,
  Menu,
  Paper,
  Stack,
  Table,
  TableBody,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
  styled,
  useMediaQuery,
  useTheme,
} from "@mui/material";
import { bindMenu, bindTrigger, usePopupState } from "material-ui-popup-state/hooks";
import { useTranslation } from "react-i18next";
import { useSnackbar } from "notistack";
import { listMcpAgentTokens, revokeMcpAgentToken, updateMcpAgentToken } from "../../../api/api.ts";
import { AgentTokenList, AgentTokenView } from "../../../api/mcp.ts";
import { FileType } from "../../../api/explorer.ts";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { copyToClipboard } from "../../../util/index.ts";
import { useHelpDoc } from "../../../util/helpDocs.ts";
import FileBadge from "../../FileManager/FileBadge.tsx";
import { SquareMenuItem } from "../../FileManager/ContextMenu/ContextMenu.tsx";
import {
  NoWrapCell,
  NoWrapTableCell,
  NoWrapTypography,
  SquareChip,
} from "../../Common/StyledComponents.tsx";
import { DefaultCloseAction } from "../../Common/Snackbar/snackbar.tsx";
import { CellHeaderWithPadding } from "../../FileManager/Dialogs/LockConflictDetails.tsx";
import CopyOutlined from "../../Icons/CopyOutlined.tsx";
import MoreVertical from "../../Icons/MoreVertical.tsx";
import QuestionCircle from "../../Icons/QuestionCircle.tsx";
import McpTokenDialog from "./McpTokenDialog.tsx";

const StyledPaper = styled(Paper)(({ theme }) => ({
  padding: theme.spacing(2),
  boxShadow: "initial",
  border: "1px solid " + theme.palette.divider,
  // The card sits above a full-width token table; letting it overflow would make
  // the whole page scroll sideways on narrow screens.
  overflow: "hidden",
}));

// Column budget for the >= md table. minWidth must be at least the sum of these,
// otherwise tableLayout:"fixed" crushes every column proportionally instead of
// letting the container scroll.
const colName = 220;
const colRoots = 280;
const colScopes = 170;
const colExpires = 150;
const colCreated = 150;
const colActions = 56;
// Below md the table drops "created at" and tightens the two text columns.
// Keep the narrow widths as named constants so minWidth below is literally the
// sum of the columns actually rendered — hardcoding 700 here had made the
// fixed layout crush 36px out of the columns on small screens.
const colNameNarrow = 170;
const colRootsNarrow = 190;

export interface McpConnectProps {
  // The create dialog lives in the page header next to "new account", exactly
  // like the WebDAV tab, so the two tabs share one visual entry point.
  createDialog: boolean;
  setCreateDialog: (value: boolean) => void;
}

const McpConnect = ({ createDialog, setCreateDialog }: McpConnectProps) => {
  const { t } = useTranslation(["dashboard", "application"]);
  const theme = useTheme();
  const dispatch = useAppDispatch();
  const { enqueueSnackbar } = useSnackbar();
  // Below md the created-at column is dropped, matching DavAccountList.
  const isNarrow = useMediaQuery(theme.breakpoints.down("md"));
  // Its own help topic: the WebDAV gateway guide is about node failover, which
  // has nothing to do with agent tokens. Operators can override the two links
  // separately in admin -> settings -> site information.
  const helpDocsUrl = useHelpDoc("mcp");

  const [loading, setLoading] = useState(true);
  const [data, setData] = useState<AgentTokenList | undefined>();
  const [editOpen, setEditOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<AgentTokenView | undefined>();
  const [busyId, setBusyId] = useState<string | undefined>();

  const fetchTokens = useCallback(() => {
    setLoading(true);
    dispatch(listMcpAgentTokens())
      .then((res) => setData(res))
      .catch(() =>
        enqueueSnackbar({
          variant: "error",
          message: t("dashboard:mcp.loadFailed"),
          action: DefaultCloseAction,
        }),
      )
      .finally(() => setLoading(false));
  }, [dispatch, enqueueSnackbar, t]);

  useEffect(() => {
    fetchTokens();
  }, [fetchTokens]);

  const endpoint = data?.endpoint ?? "";

  const onRevoke = (token: AgentTokenView) => {
    setBusyId(token.id);
    dispatch(revokeMcpAgentToken({ id: token.id }))
      .then(() => {
        enqueueSnackbar({
          variant: "success",
          message: t("dashboard:mcp.revoked"),
          action: DefaultCloseAction,
        });
        // Local removal instead of a refetch: revoke returns no body and the
        // list is the only thing that changes.
        setData((prev) =>
          prev ? { ...prev, tokens: prev.tokens.filter((item) => item.id !== token.id) } : prev,
        );
      })
      .catch((e) =>
        enqueueSnackbar({
          variant: "error",
          message: e instanceof Error ? e.message : t("dashboard:mcp.revokeFailed"),
          action: DefaultCloseAction,
        }),
      )
      .finally(() => setBusyId(undefined));
  };

  const onToggleDisabled = (token: AgentTokenView) => {
    setBusyId(token.id);
    dispatch(updateMcpAgentToken({ id: token.id, disabled: !token.disabled }))
      .then((view) => {
        setData((prev) =>
          prev ? { ...prev, tokens: prev.tokens.map((item) => (item.id === view.id ? view : item)) } : prev,
        );
        enqueueSnackbar({
          variant: "success",
          message: t(view.disabled ? "dashboard:mcp.disabledToast" : "dashboard:mcp.enabledToast"),
          action: DefaultCloseAction,
        });
      })
      .catch((e) =>
        enqueueSnackbar({
          variant: "error",
          message: e instanceof Error ? e.message : t("dashboard:mcp.toggleFailed"),
          action: DefaultCloseAction,
        }),
      )
      .finally(() => setBusyId(undefined));
  };

  const onEditOpen = (token: AgentTokenView) => {
    setEditTarget(token);
    setEditOpen(true);
  };

  const endpointRow = useMemo(
    () => (
      <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, minWidth: 0, maxWidth: "100%" }}>
        <Tooltip title={endpoint} placement="top">
          <NoWrapTypography variant="caption" color="text.secondary" sx={{ fontFamily: "monospace" }}>
            {endpoint}
          </NoWrapTypography>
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
    <Box>
      <McpTokenDialog
        open={createDialog}
        onClose={() => setCreateDialog(false)}
        onTokenAdded={(token) => setData((prev) => (prev ? { ...prev, tokens: [token, ...prev.tokens] } : prev))}
      />
      <McpTokenDialog
        open={editOpen}
        editTarget={editTarget}
        onClose={() => setEditOpen(false)}
        onTokenUpdated={(view) =>
          setData((prev) =>
            prev ? { ...prev, tokens: prev.tokens.map((item) => (item.id === view.id ? view : item)) } : prev,
          )
        }
      />

      {/* Mirrors DavGatewayNodesCard: a Paper info card on top, then the bare
          account table below it, so the two tabs read as the same page. */}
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
      </StyledPaper>

      <TableContainer sx={{ mt: 1, overflowX: "auto", maxWidth: "100%" }}>
        <Table
          size="small"
          sx={{
            width: "100%",
            minWidth: isNarrow
              ? colNameNarrow + colRootsNarrow + colScopes + colExpires + colActions
              : colName + colRoots + colScopes + colExpires + colCreated + colActions,
            tableLayout: "fixed",
          }}
        >
          <TableHead>
            <TableRow>
              <NoWrapTableCell width={isNarrow ? colNameNarrow : colName}>
                <CellHeaderWithPadding>{t("dashboard:mcp.colName")}</CellHeaderWithPadding>
              </NoWrapTableCell>
              <NoWrapTableCell width={isNarrow ? colRootsNarrow : colRoots}>
                <CellHeaderWithPadding>{t("dashboard:mcp.colRoots")}</CellHeaderWithPadding>
              </NoWrapTableCell>
              <NoWrapTableCell width={colScopes}>
                <CellHeaderWithPadding>{t("dashboard:mcp.colScopes")}</CellHeaderWithPadding>
              </NoWrapTableCell>
              <NoWrapTableCell width={colExpires}>
                <CellHeaderWithPadding>{t("dashboard:mcp.colExpires")}</CellHeaderWithPadding>
              </NoWrapTableCell>
              {!isNarrow && (
                <NoWrapTableCell width={colCreated}>
                  <CellHeaderWithPadding>{t("application:fileManager.createdAt")}</CellHeaderWithPadding>
                </NoWrapTableCell>
              )}
              <NoWrapTableCell width={colActions}>
                <CellHeaderWithPadding>{t("application:fileManager.actions")}</CellHeaderWithPadding>
              </NoWrapTableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {tokenRows.map((token) => (
              <McpTokenRow
                key={token.id}
                token={token}
                isNarrow={isNarrow}
                busy={busyId === token.id}
                onEdit={() => onEditOpen(token)}
                onRevoke={() => onRevoke(token)}
                onToggleDisabled={() => onToggleDisabled(token)}
              />
            ))}
          </TableBody>
        </Table>
      </TableContainer>
      {/* Empty state lives OUTSIDE the scroll container, for the same reason as
          DavAccountList: inside a minWidth-sized canvas text-align:center would
          centre against the scroll canvas rather than the visible box. */}
      {tokenRows.length === 0 && (
        <Box sx={{ p: 1, textAlign: "center" }}>
          <Typography variant="caption" color="text.secondary">
            {t("dashboard:mcp.empty")}
          </Typography>
        </Box>
      )}
    </Box>
  );
};

interface McpTokenRowProps {
  token: AgentTokenView;
  isNarrow: boolean;
  busy: boolean;
  onEdit: () => void;
  onRevoke: () => void;
  onToggleDisabled: () => void;
}

const McpTokenRow = ({ token, isNarrow, busy, onEdit, onRevoke, onToggleDisabled }: McpTokenRowProps) => {
  const { t } = useTranslation(["dashboard", "application"]);
  const actionMenuState = usePopupState({ variant: "popover", popupId: "mcpTokenAction" + token.id });
  const { onClose, ...rest } = bindMenu(actionMenuState);

  // Both arrays are arrays on the wire, but an older server can still emit
  // null for an unrestricted token. Guard here as well so a stale backend
  // cannot take down the whole list page.
  const allRoots = token.roots ?? [];
  const scopes = token.scopes ?? [];
  const activeRoots = allRoots.filter((root) => root.enabled);
  const scopesLabel = scopes.length ? scopes.join(", ") : t("dashboard:mcp.scopesAll");

  // Three distinct states, not two: a paused token is neither active nor
  // expired, and collapsing it into "expired" would suggest it cannot be
  // revived with one click.
  const status = token.expired ? "expired" : token.disabled ? "disabled" : "active";
  const statusColor = status === "active" ? "success" : status === "disabled" ? "warning" : "default";

  const run = (action: () => void) => () => {
    onClose && onClose();
    action();
  };

  // The first enabled folder is shown as a badge; the rest fold into a +N chip
  // so a token scoped to ten folders cannot push the row onto a second line.
  const primaryRoot = activeRoots[0] ?? allRoots[0];

  return (
    <TableRow hover sx={{ "& td": { verticalAlign: "middle" } }}>
      <NoWrapCell sx={{ maxWidth: 0 }}>
        <Stack direction="row" spacing={0.5} alignItems="center" sx={{ minWidth: 0 }}>
          <Tooltip title={token.name || token.id} placement="top">
            <NoWrapTypography variant="body2" fontWeight={600}>
              {token.name || token.id}
            </NoWrapTypography>
          </Tooltip>
          <Chip
            size="small"
            color={statusColor}
            label={t(`dashboard:mcp.status${status.charAt(0).toUpperCase()}${status.slice(1)}`)}
            sx={{ flexShrink: 0, maxWidth: "100%" }}
          />
        </Stack>
      </NoWrapCell>

      <NoWrapCell>
        {allRoots.length === 0 ? (
          <Typography variant="caption" color="text.secondary" noWrap>
            {t("dashboard:mcp.rootsAll")}
          </Typography>
        ) : (
          <Stack direction="row" spacing={0.5} alignItems="center" sx={{ minWidth: 0 }}>
            <FileBadge
              variant="outlined"
              clickable={false}
              simplifiedFile={{ path: primaryRoot.path, type: FileType.folder }}
              sx={{ px: 1, minHeight: "28px", maxWidth: "100%" }}
            />
            {allRoots.length > 1 && (
              <Tooltip
                placement="top"
                title={
                  <Box>
                    {allRoots.map((root) => (
                      <Typography
                        key={root.path}
                        variant="caption"
                        display="block"
                        sx={{ opacity: root.enabled ? 1 : 0.6 }}
                      >
                        {root.enabled ? root.path : `${root.path} (${t("dashboard:mcp.rootOff")})`}
                      </Typography>
                    ))}
                  </Box>
                }
              >
                <SquareChip size="small" label={`+${allRoots.length - 1}`} sx={{ flexShrink: 0 }} />
              </Tooltip>
            )}
            {activeRoots.length === 0 && (
              <SquareChip size="small" color="warning" label={t("dashboard:mcp.rootAllOff")} sx={{ flexShrink: 0 }} />
            )}
          </Stack>
        )}
      </NoWrapCell>

      <NoWrapCell>
        <Tooltip title={scopesLabel} placement="top">
          <Typography
            variant="caption"
            color="text.secondary"
            sx={{ display: "block", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}
          >
            {scopesLabel}
          </Typography>
        </Tooltip>
      </NoWrapCell>

      <NoWrapCell>
        <Typography variant="caption" color="text.secondary" noWrap>
          {token.expires_at ? new Date(token.expires_at).toLocaleDateString() : t("dashboard:mcp.neverExpires")}
        </Typography>
      </NoWrapCell>

      {!isNarrow && (
        <NoWrapCell>
          <Typography variant="caption" color="text.secondary" noWrap>
            {new Date(token.created_at).toLocaleDateString()}
          </Typography>
        </NoWrapCell>
      )}

      <NoWrapCell>
        {busy ? (
          <CircularProgress size={16} />
        ) : (
          <IconButton size="small" {...bindTrigger(actionMenuState)} aria-label={t("application:fileManager.actions")}>
            <MoreVertical fontSize="small" />
          </IconButton>
        )}
      </NoWrapCell>

      <Menu onClose={onClose} slotProps={{ paper: { sx: { minWidth: 160 } } }} {...rest}>
        <SquareMenuItem dense onClick={run(onEdit)}>
          <ListItemText>{t("application:fileManager.edit")}</ListItemText>
        </SquareMenuItem>
        <SquareMenuItem dense onClick={run(onToggleDisabled)} disabled={token.expired}>
          <ListItemText>{t(token.disabled ? "dashboard:mcp.enableToken" : "dashboard:mcp.disableToken")}</ListItemText>
        </SquareMenuItem>
        <SquareMenuItem dense onClick={run(onRevoke)} sx={{ color: "error.main" }}>
          <ListItemText>{t("dashboard:mcp.revoke")}</ListItemText>
        </SquareMenuItem>
      </Menu>
    </TableRow>
  );
};

export default McpConnect;
