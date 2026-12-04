import {
  Box,
  Chip,
  CircularProgress,
  IconButton,
  Link,
  Paper,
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
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSnackbar } from "notistack";
import { getDavGatewayNodes, sendSetDavGatewayPreferred } from "../../../api/api.ts";
import { DavGatewayNode, DavGatewaySettings } from "../../../api/setting.ts";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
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
  // The card sits above a full-width account table; letting it overflow would
  // make the whole page scroll sideways on narrow screens.
  overflow: "hidden",
}));

/**
 * Keeps the row height identical between the "current default" caption and the
 * "use this node" button. Button's default min-height (spacing(4) = 32px) would
 * otherwise make rows jump by 4px depending on which one renders.
 */
const ActionSlot = styled(Box)({
  display: "flex",
  alignItems: "center",
  minHeight: 28,
  "& .MuiButton-root": {
    minHeight: 28,
    paddingTop: 0,
    paddingBottom: 0,
    lineHeight: 1.4,
  },
});

/**
 * The mount URL is long and unsplittable (no spaces, no hyphens to break on),
 * so it is clamped to one line with an ellipsis and exposed in full through a
 * tooltip and the copy button. Letting it wrap instead pushed a single row to
 * 3-5 lines and made the table below it look ragged.
 */
const UrlText = styled(Typography)({
  overflow: "hidden",
  textOverflow: "ellipsis",
  whiteSpace: "nowrap",
  minWidth: 0,
});

const DavGatewayNodesCard = () => {
  const { t } = useTranslation("dashboard");
  const theme = useTheme();
  // Below md the four-column table no longer fits: the mount URL column has
  // nothing to shrink to (it cannot wrap) and the action column would be
  // pushed off-screen. md also covers the 600-900px band where the table used
  // to render but was unreadable.
  const isCompact = useMediaQuery(theme.breakpoints.down("md"));
  const dispatch = useAppDispatch();
  const { enqueueSnackbar } = useSnackbar();
  // Operator-overridable help link; falls back to upstream docs when unset.
  const helpDocsUrl = useHelpDoc("gateway");
  // Operator-customisable copy. The backend only returns an override; when it
  // is unset we fall back to the translated default so every locale reads the
  // paragraph in its own language instead of a hardcoded one.
  const customHint = useAppSelector((state) => state.siteConfig.basic.config.dav_gateway_hint);
  const hint = customHint?.trim() ? customHint : t("davGateway.description");
  const [loading, setLoading] = useState(true);
  const [setting, setSetting] = useState<DavGatewaySettings | undefined>();
  const [switching, setSwitching] = useState<string | undefined>();

  const fetchNodes = useCallback(() => {
    setLoading(true);
    dispatch(getDavGatewayNodes())
      .then((res) => setSetting(res))
      .finally(() => setLoading(false));
  }, [dispatch]);

  useEffect(() => {
    fetchNodes();
  }, [fetchNodes]);

  const onPreferredChange = useCallback(
    (node: DavGatewayNode) => {
      if (node.preferred || switching) {
        return;
      }
      setSwitching(node.id);
      dispatch(sendSetDavGatewayPreferred(node.id))
        .then(() => {
          enqueueSnackbar({
            variant: "success",
            message: t("davGateway.preferredSaved"),
            action: DefaultCloseAction,
          });
          fetchNodes();
        })
        .finally(() => setSwitching(undefined));
    },
    [dispatch, enqueueSnackbar, t, fetchNodes, switching],
  );

  const nodeAction = (node: DavGatewayNode) => (
    <ActionSlot>
      {node.preferred ? (
        <Typography variant="caption" color="text.secondary" noWrap>
          {t("davGateway.currentPreferred")}
        </Typography>
      ) : (
        <SecondaryButton
          variant="contained"
          size="small"
          disabled={switching === node.id}
          onClick={() => onPreferredChange(node)}
        >
          {switching === node.id ? <CircularProgress size={16} /> : t("davGateway.useThisNode")}
        </SecondaryButton>
      )}
    </ActionSlot>
  );

  const statusChip = (node: DavGatewayNode) => (
    <Chip
      size="small"
      color={node.available ? "success" : "default"}
      label={t(node.available ? "davGateway.online" : "davGateway.offline")}
    />
  );

  // The mount URL is what users paste into RaiDrive/other WebDAV clients, so a
  // one-click copy next to it saves a manual select-and-copy of a long path.
  // copyToClipboard already surfaces the "copied"/"copy manually" toast.
  const mountUrl = (node: DavGatewayNode) => (
    <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, minWidth: 0, maxWidth: "100%" }}>
      <Tooltip title={node.server_url} placement="top">
        <UrlText variant="caption" color="text.secondary">
          {node.server_url}
        </UrlText>
      </Tooltip>
      <Tooltip title={t("davGateway.copyUrl")}>
        <IconButton
          size="small"
          aria-label={t("davGateway.copyUrl")}
          onClick={() => copyToClipboard(node.server_url)}
          sx={{ flexShrink: 0, p: 0.25 }}
        >
          <CopyOutlined sx={{ fontSize: 16 }} />
        </IconButton>
      </Tooltip>
    </Box>
  );

  if (loading && !setting) {
    return (
      <Box sx={{ display: "flex", justifyContent: "center", p: 2 }}>
        <CircularProgress size={24} />
      </Box>
    );
  }

  if (!setting?.enabled || (setting.nodes?.length ?? 0) === 0) {
    return null;
  }

  return (
    <StyledPaper sx={{ mb: 2 }}>
      <Box sx={{ display: "flex", alignItems: "center", gap: 1, mb: 1 }}>
        <Typography variant="h6" sx={{ minWidth: 0 }}>
          {t("davGateway.title")}
        </Typography>
        <Link href={helpDocsUrl} target="_blank" rel="noopener" sx={{ flexShrink: 0, display: "flex" }}>
          <QuestionCircle />
        </Link>
      </Box>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 1, wordBreak: "break-word" }}>
        {hint}
      </Typography>
      {isCompact ? (
        <Box sx={{ display: "flex", flexDirection: "column", gap: 1.5 }}>
          {setting.nodes.map((node) => (
            <Box
              key={node.id}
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
                <Typography
                  variant="body2"
                  fontWeight={600}
                  sx={{ wordBreak: "break-word", minWidth: 0, flex: "1 1 auto" }}
                >
                  {node.name}
                </Typography>
                {node.preferred && <Chip size="small" color="primary" label={t("davGateway.preferred")} />}
                {statusChip(node)}
              </Box>
              {mountUrl(node)}
              <Box sx={{ mt: 0.25 }}>{nodeAction(node)}</Box>
            </Box>
          ))}
        </Box>
      ) : (
        <TableContainer sx={{ overflowX: "auto", maxWidth: "100%" }}>
          {/*
            Column widths live on the header cells only. `tableLayout: fixed`
            with a percentage on both header and body cells used to disagree
            (24/42/14/20 vs the body's auto widths), which is what let the URL
            column collapse while the action button overflowed.
            minWidth 680 keeps the four columns readable; below md the card
            switches to the stacked layout instead of scrolling.
          */}
          <Table size="small" sx={{ minWidth: 680, tableLayout: "fixed", width: "100%" }}>
            <TableHead>
              <TableRow>
                <NoWrapTableCell sx={{ width: "20%" }}>
                  <CellHeaderWithPadding>{t("davGateway.nodeName")}</CellHeaderWithPadding>
                </NoWrapTableCell>
                <NoWrapTableCell>
                  <CellHeaderWithPadding>{t("davGateway.mountUrl")}</CellHeaderWithPadding>
                </NoWrapTableCell>
                {/* Status and actions are sized in pixels rather than percent:
                    their content is a translated chip and a translated button,
                    so the needed width depends on the locale. "Nicht erreichbar"
                    (de) and "Использовать этот узел" (ru) overflow a percentage
                    column while the URL column has slack to give away. */}
                <NoWrapTableCell sx={{ width: 118 }}>
                  <CellHeaderWithPadding>{t("davGateway.status")}</CellHeaderWithPadding>
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ width: 204 }}>
                  <CellHeaderWithPadding>{t("davGateway.actions")}</CellHeaderWithPadding>
                </NoWrapTableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {setting.nodes.map((node) => (
                <TableRow key={node.id} sx={{ "& td": { verticalAlign: "middle" } }}>
                  <NoWrapTableCell sx={{ overflow: "hidden" }}>
                    <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, minWidth: 0 }}>
                      <Tooltip title={node.name} placement="top">
                        <Typography
                          variant="body2"
                          fontWeight={600}
                          sx={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap", minWidth: 0 }}
                        >
                          {node.name}
                        </Typography>
                      </Tooltip>
                      {node.preferred && (
                        <Chip
                          size="small"
                          color="primary"
                          label={t("davGateway.preferred")}
                          sx={{ flexShrink: 0 }}
                        />
                      )}
                    </Box>
                  </NoWrapTableCell>
                  <NoWrapTableCell sx={{ minWidth: 0 }}>
                    {mountUrl(node)}
                  </NoWrapTableCell>
                  <NoWrapTableCell>{statusChip(node)}</NoWrapTableCell>
                  <NoWrapTableCell>{nodeAction(node)}</NoWrapTableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TableContainer>
      )}
    </StyledPaper>
  );
};

export default DavGatewayNodesCard;
