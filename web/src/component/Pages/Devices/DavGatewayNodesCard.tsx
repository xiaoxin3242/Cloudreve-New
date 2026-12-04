import { Box, Chip, CircularProgress, IconButton, Link, Paper, Table, TableBody, TableContainer, TableHead, TableRow, Tooltip, Typography, styled, useMediaQuery, useTheme } from "@mui/material";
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
}));

const DavGatewayNodesCard = () => {
  const { t } = useTranslation("dashboard");
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down("sm"));
  const dispatch = useAppDispatch();
  const { enqueueSnackbar } = useSnackbar();
  // Operator-overridable help link; falls back to upstream docs when unset.
  const helpDocsUrl = useHelpDoc("gateway");
  // Operator-customisable copy. The backend only returns an override; when it is
  // unset we fall back to the translated default so every locale reads the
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

  const nodeAction = (node: DavGatewayNode) =>
    node.preferred ? (
      <Typography variant="caption" color="text.secondary">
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
    <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, minWidth: 0 }}>
      <Typography variant="caption" color="text.secondary" sx={{ wordBreak: "break-all", minWidth: 0 }}>
        {node.server_url}
      </Typography>
      <Tooltip title={t("davGateway.copyUrl")}>
        <IconButton
          size="small"
          aria-label={t("davGateway.copyUrl")}
          onClick={() => copyToClipboard(node.server_url)}
          sx={{ flexShrink: 0 }}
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
        <Typography variant="h6">{t("davGateway.title")}</Typography>
        <Link href={helpDocsUrl} target="_blank" rel="noopener">
          <QuestionCircle />
        </Link>
      </Box>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
        {hint}
      </Typography>
      {isMobile ? (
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
                <Typography variant="body2" fontWeight={600} sx={{ wordBreak: "break-word" }}>
                  {node.name}
                </Typography>
                {node.preferred && <Chip size="small" color="primary" label={t("davGateway.preferred")} />}
                {statusChip(node)}
              </Box>
              {mountUrl(node)}
              <Box>{nodeAction(node)}</Box>
            </Box>
          ))}
        </Box>
      ) : (
        <TableContainer sx={{ overflowX: "auto" }}>
          <Table size="small" sx={{ minWidth: 560, tableLayout: "fixed", width: "100%" }}>
            <TableHead>
              <TableRow>
                <NoWrapTableCell sx={{ width: "24%" }}>
                  <CellHeaderWithPadding>{t("davGateway.nodeName")}</CellHeaderWithPadding>
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ width: "42%" }}>
                  <CellHeaderWithPadding>{t("davGateway.mountUrl")}</CellHeaderWithPadding>
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ width: "14%" }}>
                  <CellHeaderWithPadding>{t("davGateway.status")}</CellHeaderWithPadding>
                </NoWrapTableCell>
                <NoWrapTableCell sx={{ width: "20%" }}>
                  <CellHeaderWithPadding>{t("davGateway.actions")}</CellHeaderWithPadding>
                </NoWrapTableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {setting.nodes.map((node) => (
                <TableRow key={node.id}>
                  <NoWrapTableCell sx={{ overflow: "hidden", textOverflow: "ellipsis" }}>
                    <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, minWidth: 0 }}>
                      <Typography
                        variant="body2"
                        fontWeight={600}
                        sx={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}
                      >
                        {node.name}
                      </Typography>
                      {node.preferred && <Chip size="small" color="primary" label={t("davGateway.preferred")} />}
                    </Box>
                  </NoWrapTableCell>
                  <NoWrapTableCell sx={{ whiteSpace: "normal", wordBreak: "break-all", minWidth: 0 }}>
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
