import { IconButton, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Tooltip } from "@mui/material";
import { useCallback, useContext } from "react";
import { useTranslation } from "react-i18next";
import { createShortLink } from "../../../../api/shortlink.ts";
import { useAppDispatch } from "../../../../redux/hooks.ts";
import { copyToClipboard, sizeToString } from "../../../../util";
import {
  NoWrapCell,
  NoWrapTableCell,
  NoWrapTypography,
  StyledTableContainerPaper,
} from "../../../Common/StyledComponents";
import TimeBadge from "../../../Common/TimeBadge";
import Delete from "../../../Icons/Delete";
import Open from "../../../Icons/Open";
import BranchForkLink from "../../../Icons/BranchForkLink";
import { FileDialogContext } from "./FileDialog";

const FileDirectLinks = () => {
  const { t } = useTranslation("dashboard");
  const dispatch = useAppDispatch();
  const { setFile, values } = useContext(FileDialogContext);

  const handleDelete = (id: number) => {
    setFile((prev) => ({
      ...prev,
      edges: {
        ...prev.edges,
        direct_links: prev.edges?.direct_links?.filter((link) => link.id !== id),
      },
    }));
  };

  const handleOpen = (id: number) => {
    window.open(values?.direct_link_map?.[id] ?? "", "_blank");
  };

  // The admin file dialog only has the resolved direct link URL, so the short
  // link is created from the hashid embedded in its path.
  const handleShortLink = (id: number) => {
    const raw = values?.direct_link_map?.[id];
    if (!raw) return;
    let hashID = "";
    try {
      const parts = new URL(raw).pathname.split("/").filter(Boolean);
      // /f/{hashid}/{name} and /f/d/{hashid}/{name}
      hashID = parts[0] === "f" && parts[1] === "d" ? parts[2] : parts[1];
    } catch {
      return;
    }
    if (!hashID) return;
    dispatch(createShortLink({ direct_link_id: hashID }))
      .then((link) => {
        if (link?.url) {
          copyToClipboard(link.url);
        }
      })
      .catch(() => undefined);
  };

  const linkId = useCallback(
    (id: number) => {
      const url = new URL(values?.direct_link_map?.[id] ?? "");
      return url.pathname;
    },
    [values?.direct_link_map],
  );

  return (
    <TableContainer component={StyledTableContainerPaper} sx={{ maxHeight: "300px" }}>
      {/* minWidth: width:100% + tableLayout:"fixed" without a minWidth pins the
          table to the container, so the declared pixel widths were rescaled
          proportionally on narrow screens and the wrapped text raised every row. */}
      <Table size="small" stickyHeader sx={{ width: "100%", minWidth: 940, tableLayout: "fixed" }}>
        <TableHead>
          <TableRow>
            <NoWrapTableCell width={90}>{t("group.#")}</NoWrapTableCell>
            <NoWrapTableCell width={200}>{t("file.name")}</NoWrapTableCell>
            <NoWrapTableCell width={100}>{t("file.downloads")}</NoWrapTableCell>
            <NoWrapTableCell width={100}>{t("file.speed")}</NoWrapTableCell>
            <NoWrapTableCell width={150}>{t("file.directLinkId")}</NoWrapTableCell>
            <NoWrapTableCell width={200}>{t("file.createdAt")}</NoWrapTableCell>
            <NoWrapTableCell width={100} align="right"></NoWrapTableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {values?.edges?.direct_links?.map((option) => {
            const lid = linkId(option.id);
            return (
              <TableRow key={option.id} hover>
                <TableCell>
                  <NoWrapTypography variant="inherit">{option.id}</NoWrapTypography>
                </TableCell>
                <TableCell>
                  <NoWrapTypography variant="inherit">{option.name ?? ""}</NoWrapTypography>
                </TableCell>
                <TableCell>
                  <NoWrapTypography variant="inherit">{option.downloads ?? 0}</NoWrapTypography>
                </TableCell>
                <TableCell>
                  <NoWrapTypography variant="inherit">
                    {option.speed ? `${sizeToString(option.speed)}/s` : "-"}
                  </NoWrapTypography>
                </TableCell>
                <TableCell>
                  <Tooltip title={lid}>
                    <NoWrapTypography variant="inherit">{lid}</NoWrapTypography>
                  </Tooltip>
                </TableCell>
                <TableCell>
                  <NoWrapTypography variant="inherit">
                    <TimeBadge datetime={option.created_at ?? ""} variant="inherit" timeAgoThreshold={0} />
                  </NoWrapTypography>
                </TableCell>
                <TableCell align="right">
                  <Tooltip title={t("file.shortLink")}>
                    <IconButton size="small" onClick={() => handleShortLink(option.id)}>
                      <BranchForkLink fontSize="small" />
                    </IconButton>
                  </Tooltip>
                  <IconButton size="small" onClick={() => handleOpen(option.id)}>
                    <Open fontSize="small" />
                  </IconButton>
                  <IconButton size="small" onClick={() => handleDelete(option.id)}>
                    <Delete fontSize="small" />
                  </IconButton>
                </TableCell>
              </TableRow>
            );
          })}
          {!values?.edges?.direct_links?.length && (
            <TableRow>
              <NoWrapCell colSpan={6} align="center">
                {t("file.noRecords")}
              </NoWrapCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </TableContainer>
  );
};

export default FileDirectLinks;
