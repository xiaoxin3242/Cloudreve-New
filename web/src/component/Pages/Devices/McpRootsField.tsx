import { Box, IconButton, Tooltip, Typography, useTheme } from "@mui/material";
import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import { FileType } from "../../../api/explorer.ts";
import { AgentRootView } from "../../../api/mcp.ts";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { selectPath } from "../../../redux/thunks/dialog.ts";
import FileBadge from "../../FileManager/FileBadge.tsx";
import { DefaultButton } from "../../Common/StyledComponents.tsx";
import Add from "../../Icons/Add.tsx";
import DeleteOutlined from "../../Icons/DeleteOutlined.tsx";
import Pause from "../../Icons/Pause.tsx";
import Play from "../../Icons/Play.tsx";

export interface McpRootsFieldProps {
  roots: AgentRootView[];
  onChange: (roots: AgentRootView[]) => void;
  disabled?: boolean;
}

// McpRootsField is the multi-folder counterpart of PathSelectorForm. That
// component is single-select by construction — it wraps one selectPath promise
// and resolves exactly one path — so it cannot express "add another folder".
// Here every "add" click opens the very same picker WebDAV account creation
// uses (variant davAccountRoot), which is the point: the interaction should be
// identical, only repeatable.
const McpRootsField = ({ roots, onChange, disabled }: McpRootsFieldProps) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const theme = useTheme();

  const onAdd = useCallback(() => {
    // No initial path: passing the previous selection would make the picker
    // open one level deeper every time, which is wrong for "add a folder".
    dispatch(selectPath("davAccountRoot", undefined, false))
      .then((path) => {
        if (!path) {
          return;
        }
        // Re-picking an existing folder is a no-op rather than a duplicate row:
        // two rows for one path would have contradictory enabled flags.
        if (roots.some((root) => root.path === path)) {
          return;
        }
        onChange([...roots, { path, enabled: true }]);
      })
      .catch(() => undefined);
  }, [dispatch, onChange, roots]);

  const onRemove = (path: string) => {
    onChange(roots.filter((root) => root.path !== path));
  };

  const onToggle = (path: string) => {
    onChange(roots.map((root) => (root.path === path ? { ...root, enabled: !root.enabled } : root)));
  };

  return (
    <Box sx={{ minWidth: 0 }}>
      <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 0.5 }}>
        {t("dashboard:mcp.rootsLabel")}
      </Typography>

      {roots.length === 0 ? (
        <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 1 }}>
          {t("dashboard:mcp.rootsEmpty")}
        </Typography>
      ) : (
        <Box sx={{ display: "flex", flexDirection: "column", gap: 0.75, mb: 1, minWidth: 0 }}>
          {roots.map((root) => (
            <Box
              key={root.path}
              sx={{
                display: "flex",
                alignItems: "center",
                gap: 0.5,
                minWidth: 0,
                // A suspended folder stays visible but visibly muted, so it is
                // obvious that it is still configured and one click away.
                opacity: root.enabled ? 1 : 0.55,
                border: "1px solid " + theme.palette.divider,
                borderRadius: 1,
                py: 0.25,
                pl: 0.5,
                pr: 0.25,
              }}
            >
              <Box sx={{ minWidth: 0, flex: "1 1 auto", overflow: "hidden" }}>
                <FileBadge
                  variant="outlined"
                  clickable={false}
                  simplifiedFile={{ path: root.path, type: FileType.folder }}
                  sx={{ px: 1, minHeight: "28px", maxWidth: "100%" }}
                />
              </Box>
              <Tooltip title={t(root.enabled ? "dashboard:mcp.disableRoot" : "dashboard:mcp.enableRoot")}>
                <IconButton
                  size="small"
                  disabled={disabled}
                  onClick={() => onToggle(root.path)}
                  sx={{ flexShrink: 0, p: 0.5 }}
                  aria-label={t(root.enabled ? "dashboard:mcp.disableRoot" : "dashboard:mcp.enableRoot")}
                >
                  {root.enabled ? <Pause sx={{ fontSize: 16 }} /> : <Play sx={{ fontSize: 16 }} />}
                </IconButton>
              </Tooltip>
              <Tooltip title={t("dashboard:mcp.removeRoot")}>
                <IconButton
                  size="small"
                  disabled={disabled}
                  onClick={() => onRemove(root.path)}
                  sx={{ flexShrink: 0, p: 0.5 }}
                  aria-label={t("dashboard:mcp.removeRoot")}
                >
                  <DeleteOutlined sx={{ fontSize: 16 }} />
                </IconButton>
              </Tooltip>
            </Box>
          ))}
        </Box>
      )}

      <DefaultButton
        size="small"
        variant="outlined"
        disabled={disabled}
        onClick={onAdd}
        startIcon={<Add sx={{ fontSize: 16 }} />}
      >
        {t("dashboard:mcp.addRoot")}
      </DefaultButton>
    </Box>
  );
};

export default McpRootsField;
