import { Box, styled, useMediaQuery, useTheme } from "@mui/material";
import Grid from "@mui/material/Grid2";
import { useAppSelector } from "../../redux/hooks.ts";
import { getFileLinkedUri } from "../../util"; // Grid version 2
import ContextMenu from "./ContextMenu/ContextMenu.tsx";
import { FileManager, FileManagerIndex } from "./FileManager.tsx";
import TreeNavigation from "./TreeView/TreeNavigation.tsx";

const StyledGridItem = styled(Grid)(() => ({
  display: "flex",
  height: "100%",
}));

export const useFolderSelector = () => {
  const currentPath = useAppSelector((state) => state.fileManager[FileManagerIndex.selector].pure_path);
  const selected = useAppSelector((state) => state.fileManager[FileManagerIndex.selector].selected);

  if (selected && Object.keys(selected).length > 0) {
    const selectedFile = selected[Object.keys(selected)[0]];
    return [selectedFile, getFileLinkedUri(selectedFile)] as const;
  }

  return [undefined, currentPath] as const;
};

export interface FolderPickerProps {
  disableSharedWithMe?: boolean;
  disableTrash?: boolean;
  initialPath?: string;
  /**
   * The file list is not rendered on phones by default: the classic pickers
   * (copy/move destinations) only need the folder tree, and the list would be
   * dead weight there. Pickers that must select a concrete file - the short
   * link target for example - pass false to always render it.
   */
  skipRender?: boolean;
  /**
   * Hides the folder tree entirely: file-oriented pickers browse through the
   * file list itself, so the tree would only duplicate the navigation.
   */
  hideTree?: boolean;
}

const FolderPicker = ({ disableSharedWithMe, disableTrash, initialPath, skipRender, hideTree }: FolderPickerProps) => {
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down("sm"));
  const path = useAppSelector((state) => state.fileManager[FileManagerIndex.main].path);

  return (
    <Box sx={{ width: "100%", display: "flex" }}>
      <Grid container columnSpacing={2} sx={{ width: "100%", margin: "0 -4px" }}>
        {!hideTree && (
          <StyledGridItem
            size={{
              xs: 12,
              md: 2,
            }}
            sx={{
              overflowY: "auto",
              overflowX: "hidden",
              // On phones the tree is stacked above the file list: cap its height
              // so the file list below stays visible without endless scrolling.
              maxHeight: isMobile ? 200 : "none",
            }}
          >
            <TreeNavigation
              index={FileManagerIndex.selector}
              disableSharedWithMe={disableSharedWithMe}
              disableTrash={disableTrash}
            />
          </StyledGridItem>
        )}
        <StyledGridItem
          size={{
            xs: 12,
            md: hideTree ? 12 : 10,
          }}
          sx={{
            height: isMobile ? "initial" : "100%",
            minHeight: isMobile ? 320 : undefined,
          }}
        >
          <FileManager
            index={FileManagerIndex.selector}
            initialPath={initialPath ?? path}
            skipRender={skipRender ?? isMobile}
          />
        </StyledGridItem>
        <ContextMenu fmIndex={FileManagerIndex.selector} />
      </Grid>
    </Box>
  );
};
export default FolderPicker;
