import {
  Box,
  Breadcrumbs,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Link,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from "@mui/material";
import ArrowUpward from "@mui/icons-material/ArrowUpward";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { getAdminFolderChildren } from "../../../../api/api";
import { File } from "../../../../api/dashboard";
import { FileType } from "../../../../api/explorer";
import { useAppDispatch } from "../../../../redux/hooks";
import { sizeToString } from "../../../../util";
import TimeBadge from "../../../Common/TimeBadge";
import FacebookCircularProgress from "../../../Common/CircularProgress";
import FileIcon from "../../../FileManager/Explorer/FileIcon";
import TablePagination from "../../Common/TablePagination";
import FileDialog from "./FileDialog";

export interface FileFolderBrowserProps {
  open: boolean;
  onClose: () => void;
  // Numeric ID of the folder to browse. Files directly under a user root
  // reference the virtual root folder row, so the ID is always positive.
  folderID?: number;
}

interface BrowserCrumb {
  id: number;
  name?: string;
}

const PAGE_SIZE = 50;

// FileFolderBrowser lets admins walk through the folder containing a file
// (opened from the admin file detail dialog). Folders are navigable, files
// open the regular admin file detail dialog on top.
const FileFolderBrowser = ({ open, onClose, folderID }: FileFolderBrowserProps) => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");

  const [stack, setStack] = useState<number[]>([]);
  const [names, setNames] = useState<Record<number, string>>({});
  const [parentId, setParentId] = useState(0);
  const [children, setChildren] = useState<File[]>([]);
  const [page, setPage] = useState(1);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [detailID, setDetailID] = useState<number | undefined>(undefined);

  // Reset the path each time the dialog opens for a (possibly different) folder.
  useEffect(() => {
    if (open && folderID && folderID > 0) {
      setStack([folderID]);
      setNames({});
      setPage(1);
      setChildren([]);
      setTotal(0);
      setDetailID(undefined);
    }
  }, [open, folderID]);

  const current = stack.length > 0 ? stack[stack.length - 1] : 0;

  useEffect(() => {
    if (!open || !current) {
      return;
    }
    setLoading(true);
    dispatch(getAdminFolderChildren(current, page, PAGE_SIZE))
      .then((res) => {
        setChildren(res.children ?? []);
        setTotal(res.pagination?.total_items ?? 0);
        if (res.folder) {
          const f = res.folder;
          setNames((prev) => ({ ...prev, [f.id]: f.name ?? "" }));
          setParentId(f.file_children ?? 0);
        }
      })
      .finally(() => setLoading(false));
  }, [open, current, page]);

  const descend = (f: File) => {
    setStack((prev) => [...prev, f.id]);
    setNames((prev) => ({ ...prev, [f.id]: f.name ?? "" }));
    setPage(1);
  };

  const ascend = () => {
    if (stack.length > 1) {
      setStack((prev) => prev.slice(0, -1));
    } else if (parentId > 0) {
      // Already at the top crumb: follow the folder's own parent instead.
      setStack([parentId]);
    }
    setPage(1);
  };

  const crumbName = (crumb: BrowserCrumb) => {
    const name = crumb.name ?? names[crumb.id];
    if (name === undefined) {
      return "...";
    }
    return name === "" ? t("file.folderRoot") : name;
  };

  const canAscend = stack.length > 1 || parentId > 0;

  return (
    <>
      <Dialog open={open} onClose={onClose} fullWidth maxWidth={"md"}>
        <DialogTitle>{t("file.folderBrowserTitle")}</DialogTitle>
        <DialogContent dividers>
          <Box
            sx={{
              display: "flex",
              alignItems: "center",
              flexWrap: "wrap",
              gap: 0.5,
              mb: 1,
              minHeight: 32,
            }}
          >
            {canAscend && (
              <Button
                size={"small"}
                variant={"outlined"}
                startIcon={<ArrowUpward />}
                onClick={ascend}
                sx={{ mr: 1, flexShrink: 0 }}
              >
                {t("file.folderUp")}
              </Button>
            )}
            <Breadcrumbs maxItems={6} sx={{ minWidth: 0 }}>
              {stack.map((id, index) => (
                <Link
                  key={id}
                  component={"button"}
                  variant={"body2"}
                  underline={"hover"}
                  color={index === stack.length - 1 ? "textPrimary" : "inherit"}
                  sx={{ fontWeight: index === stack.length - 1 ? 600 : 400, minWidth: 0 }}
                  onClick={() => {
                    if (index < stack.length - 1) {
                      setStack((prev) => prev.slice(0, index + 1));
                      setPage(1);
                    }
                  }}
                >
                  <Typography
                    variant={"body2"}
                    component={"span"}
                    noWrap
                    sx={{ maxWidth: 200, display: "inline-block", verticalAlign: "bottom" }}
                  >
                    {crumbName({ id })}
                  </Typography>
                </Link>
              ))}
            </Breadcrumbs>
            {loading && <FacebookCircularProgress size={18} sx={{ ml: 1, flexShrink: 0 }} />}
          </Box>
          <TableContainer sx={{ maxHeight: 420 }}>
            <Table size={"small"} stickyHeader>
              <TableHead>
                <TableRow>
                  <TableCell>{t("file.name")}</TableCell>
                  <TableCell width={120}>{t("file.size")}</TableCell>
                  <TableCell width={160}>{t("file.createdAt")}</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {!loading && children.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={3} align={"center"} sx={{ py: 5 }}>
                      <Typography variant={"body2"} color={"text.secondary"}>
                        {t("file.folderEmpty")}
                      </Typography>
                    </TableCell>
                  </TableRow>
                )}
                {children.map((f) => {
                  const isFolder = f.type === FileType.folder;
                  return (
                    <TableRow key={f.id} hover sx={{ "&:last-child td": { borderBottom: 0 } }}>
                      <TableCell sx={{ maxWidth: 0 }}>
                        <Box sx={{ display: "flex", alignItems: "center", gap: 1, minWidth: 0 }}>
                          <FileIcon
                            file={{ type: isFolder ? FileType.folder : FileType.file, name: f.name ?? "" }}
                            iconProps={{ fontSize: "small" }}
                            sx={{ flexShrink: 0 }}
                          />
                          <Link
                            component={"button"}
                            variant={"body2"}
                            underline={"hover"}
                            sx={{ minWidth: 0 }}
                            onClick={() => (isFolder ? descend(f) : setDetailID(f.id))}
                          >
                            <Typography
                              variant={"body2"}
                              component={"span"}
                              noWrap
                              sx={{ display: "inline-block", verticalAlign: "bottom", maxWidth: 360 }}
                            >
                              {f.name}
                            </Typography>
                          </Link>
                        </Box>
                      </TableCell>
                      <TableCell>
                        <Typography variant={"body2"} color={"text.secondary"}>
                          {isFolder ? "-" : sizeToString(f.size ?? 0)}
                        </Typography>
                      </TableCell>
                      <TableCell>
                        <Typography variant={"body2"} color={"text.secondary"}>
                          {f.created_at ? <TimeBadge datetime={f.created_at} variant={"inherit"} /> : "-"}
                        </Typography>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </TableContainer>
        </DialogContent>
        <DialogActions sx={{ justifyContent: "space-between", px: 2 }}>
          <TablePagination
            page={page}
            rowsPerPage={PAGE_SIZE}
            totalItems={total}
            onChange={(_, value) => setPage(value)}
            rowsPerPageOptions={[PAGE_SIZE]}
          />
          <Button onClick={onClose}>{t("promotion.close")}</Button>
        </DialogActions>
      </Dialog>
      <FileDialog
        open={detailID !== undefined}
        onClose={() => setDetailID(undefined)}
        fileID={detailID}
      />
    </>
  );
};

export default FileFolderBrowser;
