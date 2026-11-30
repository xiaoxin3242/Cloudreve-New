import {
  Badge,
  Box,
  Chip,
  Checkbox,
  Container,
  DialogContent,
  Divider,
  FormControlLabel,
  Link,
  MenuItem,
  Stack,
  Switch,
  Tab,
  Tabs,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TableSortLabel,
  Typography,
} from "@mui/material";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useQueryState } from "nuqs";
import { bindPopover, bindTrigger, usePopupState } from "material-ui-popup-state/hooks";
import { getFlattenFileList, getSettings, sendSetSetting } from "../../../api/api";
import { File } from "../../../api/dashboard";
import { FileType, Metadata } from "../../../api/explorer";
import {
  FileAuditAppealRow,
  FileAuditPermissions,
  FileAuditRecord,
  fileAuditAdminAppeals,
  fileAuditAdminImagePreview,
  fileAuditAdminMark,
  fileAuditAdminRecords,
  fileAuditAdminResolve,
} from "../../../api/fileAudit";
import { isTrueVal } from "../../../session/utils";
import { useAppDispatch } from "../../../redux/hooks";
import {
  DenseFilledTextField,
  NoWrapTableCell,
  SecondaryButton,
  StyledTableContainerPaper,
} from "../../Common/StyledComponents";
import Add from "../../Icons/Add";
import ArrowSync from "../../Icons/ArrowSync";
import Filter from "../../Icons/Filter";
import Folder from "../../Icons/Folder";
import DraggableDialog from "../../Dialogs/DraggableDialog";
import UserDialog from "../User/UserDialog/UserDialog";
import FileDialog from "./FileDialog/FileDialog";
import AppealImageLightbox, { AppealLightboxImage } from "../../FileManager/FileAudit/AppealImageLightbox.tsx";
import FileFilterPopover from "./FileFilterPopover";
import PageContainer from "../../Pages/PageContainer";
import PageHeader from "../../Pages/PageHeader";
import TablePagination from "../Common/TablePagination";
import { PageSizeQuery, PageQuery } from "../StoragePolicy/StoragePolicySetting";

const AuditPageQuery = "audit_page";
const AuditOwnerQuery = "audit_owner";
const AuditNameQuery = "audit_name";
const AuditPolicyQuery = "audit_policy";
const AuditDirectLinkQuery = "audit_direct_link";
const AuditSharedQuery = "audit_shared";
const AuditUploadingQuery = "audit_uploading";
const AuditTabQuery = "audit_tab";

const PERM_KEYS: { key: keyof FileAuditPermissions; labelKey: string }[] = [
  { key: "download", labelKey: "fileAudit.permDownload" },
  { key: "direct_link", labelKey: "fileAudit.permDirectLink" },
  { key: "shortlink", labelKey: "fileAudit.permShortLink" },
  { key: "preview", labelKey: "fileAudit.permPreview" },
  { key: "webdav_visible", labelKey: "fileAudit.permWebDAVVisible" },
  { key: "webdav_download", labelKey: "fileAudit.permWebDAVDownload" },
  { key: "webdav_modify", labelKey: "fileAudit.permWebDAVModify" },
];

const AUDIT_SETTING_KEYS = [
  "file_audit_enabled",
  "file_audit_violation_reasons",
  "file_audit_appeal_reasons",
  "file_audit_violation_notice_html",
  "file_audit_appeal_intro_html",
  "file_audit_appeal_result_html",
  "file_audit_notify_owner",
  "file_audit_appeal_image_owner_uid",
  "file_audit_appeal_image_folder",
  "file_audit_appeal_image_max_size",
  "file_audit_appeal_image_max_per_appeal",
];

const parsePermissions = (raw?: string): FileAuditPermissions => {
  if (!raw) return {};
  try {
    return JSON.parse(raw) ?? {};
  } catch {
    return {};
  }
};

const statusChipColor = (status?: string): "error" | "success" | "warning" | "default" => {
  switch (status) {
    case "violation":
    case "rejected":
      return "error";
    case "normal":
    case "approved":
      return "success";
    case "pending":
      return "warning";
    default:
      return "default";
  }
};

/** Ellipsis-clamped cell content that never stretches the row height. */
const ClampedText = ({ text, maxWidth }: { text?: string; maxWidth: number }) => (
  <Typography noWrap sx={{ maxWidth, fontSize: "inherit", lineHeight: "inherit" }} title={text || undefined}>
    {text || "-"}
  </Typography>
);

const formatSize = (size?: number): string => {
  if (!size || size <= 0) return "-";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = size;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value.toFixed(unit === 0 ? 0 : 1)} ${units[unit]}`;
};

const SettingSection = ({ title, children }: { title: string; children: React.ReactNode }) => (
  <Box>
    <Typography variant="subtitle2" sx={{ mb: 1 }}>
      {title}
    </Typography>
    <Stack spacing={1}>{children}</Stack>
  </Box>
);

const ImageThumbs = ({
  appeal,
  imageUrls,
  onOpen,
}: {
  appeal: FileAuditAppealRow;
  imageUrls: Record<number, string>;
  onOpen: (appeal: FileAuditAppealRow) => void;
}) => {
  const images = appeal.images ?? [];
  if (images.length === 0) return <>-</>;
  return (
    // Clamp inside the fixed-width column: thumbs never stretch the row or
    // bleed into the neighbouring status column on narrow screens.
    <Stack direction="row" spacing={0.5} sx={{ maxWidth: "100%", overflow: "hidden" }} flexWrap="nowrap" useFlexGap>
      {images.slice(0, 3).map((img) =>
        imageUrls[img.id] ? (
          <Box
            key={img.id}
            component="img"
            src={imageUrls[img.id]}
            alt={`#${img.id}`}
            sx={{ width: 24, height: 24, flexShrink: 0, objectFit: "cover", borderRadius: 0.5, cursor: "pointer" }}
            onClick={() => onOpen(appeal)}
          />
        ) : (
          <Box key={img.id} sx={{ width: 24, height: 24, flexShrink: 0, borderRadius: 0.5, bgcolor: "action.hover" }} />
        ),
      )}
      {images.length > 3 && (
        <Typography
          variant="caption"
          noWrap
          sx={{ lineHeight: "24px" }}
          title={images.map((img) => `#${img.id}`).join(", ")}
        >
          +{images.length - 3}
        </Typography>
      )}
    </Stack>
  );
};

const FileAuditSetting = () => {
  const { t } = useTranslation("dashboard");
  const dispatch = useAppDispatch();
  const [tab, setTab] = useQueryState(AuditTabQuery, { defaultValue: "files" });

  // ------------------------------------------------------------------
  // Files tab state
  // ------------------------------------------------------------------
  const [loading, setLoading] = useState(true);
  const [files, setFiles] = useState<File[]>([]);
  const [count, setCount] = useState(0);
  const [page, setPage] = useQueryState(PageQuery, { defaultValue: "1" });
  const [pageSize, setPageSize] = useQueryState(PageSizeQuery, { defaultValue: "20" });
  const [orderBy, setOrderBy] = useQueryState("audit_order_by", { defaultValue: "" });
  const [orderDirection, setOrderDirection] = useQueryState("audit_order_dir", { defaultValue: "desc" });
  // File filters (same semantics as /admin/file, namespaced query keys).
  const [filterOwner, setFilterOwner] = useQueryState(AuditOwnerQuery, { defaultValue: "" });
  const [filterName, setFilterName] = useQueryState(AuditNameQuery, { defaultValue: "" });
  const [filterPolicy, setFilterPolicy] = useQueryState(AuditPolicyQuery, { defaultValue: "" });
  const [filterDirectLink, setFilterDirectLink] = useQueryState(AuditDirectLinkQuery, { defaultValue: "" });
  const [filterShared, setFilterShared] = useQueryState(AuditSharedQuery, { defaultValue: "" });
  const [filterUploading, setFilterUploading] = useQueryState(AuditUploadingQuery, { defaultValue: "" });
  const filterPopupState = usePopupState({
    variant: "popover",
    popupId: "auditFileFilterPopover",
  });
  const [selected, setSelected] = useState<readonly number[]>([]);
  const [auditRecords, setAuditRecords] = useState<Record<number, FileAuditRecord>>({});
  const recordsSeq = useRef(0);

  // mark dialog (batch or single)
  const [markOpen, setMarkOpen] = useState(false);
  const [markFileIDs, setMarkFileIDs] = useState<number[]>([]);
  const [markStatus, setMarkStatus] = useState<"violation" | "normal">("violation");
  const [markReason, setMarkReason] = useState("");
  const [markPerms, setMarkPerms] = useState<FileAuditPermissions>({});
  const [markReasons, setMarkReasons] = useState<string[]>([]);
  const [markLoading, setMarkLoading] = useState(false);
  const [detailFile, setDetailFile] = useState<File | undefined>(undefined);
  // Cross-navigation from audit detail dialogs to the file / user consoles.
  const [fileDetailOpen, setFileDetailOpen] = useState(false);
  const [fileDetailID, setFileDetailID] = useState<number | undefined>(undefined);
  const [userDialogOpen, setUserDialogOpen] = useState(false);
  const [userDialogID, setUserDialogID] = useState<number | undefined>(undefined);
  const openFileDetail = (id: number) => {
    setFileDetailID(id);
    setFileDetailOpen(true);
  };
  const openUserDetail = (id?: number) => {
    if (!id || id <= 0) return;
    setUserDialogID(id);
    setUserDialogOpen(true);
  };

  // ------------------------------------------------------------------
  // Appeals tab state
  // ------------------------------------------------------------------
  const [appealsLoading, setAppealsLoading] = useState(false);
  const [appeals, setAppeals] = useState<FileAuditAppealRow[]>([]);
  const [appealsTotal, setAppealsTotal] = useState(0);
  const [appealsPage, setAppealsPage] = useQueryState(AuditPageQuery, { defaultValue: "1" });
  const [appealStatusFilter, setAppealStatusFilter] = useState("");
  const [resolving, setResolving] = useState<FileAuditAppealRow | undefined>(undefined);
  const [resolveDecision, setResolveDecision] = useState<"approve" | "reject">("approve");
  const [resolveNote, setResolveNote] = useState("");
  const [resolveLoading, setResolveLoading] = useState(false);
  const [imageUrls, setImageUrls] = useState<Record<number, string>>({});
  // Evidence photo lightbox: images of the appeal being viewed plus the
  // currently enlarged photo index (null = closed).
  const [lightboxImages, setLightboxImages] = useState<AppealLightboxImage[]>([]);
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null);

  // ------------------------------------------------------------------
  // Settings tab state
  // ------------------------------------------------------------------
  const [settings, setSettings] = useState<Record<string, string>>({});
  const [settingsLoading, setSettingsLoading] = useState(false);
  const [settingsDirty, setSettingsDirty] = useState(false);
  const [settingsSaving, setSettingsSaving] = useState(false);
  const [newReason, setNewReason] = useState("");
  const [newAppealReason, setNewAppealReason] = useState("");

  const setSetting = (key: string, value: string) => {
    setSettings((prev) => ({ ...prev, [key]: value }));
    setSettingsDirty(true);
  };

  // ------------------------------------------------------------------
  // Data loading
  // ------------------------------------------------------------------
  const loadFiles = useCallback(() => {
    setLoading(true);
    setSelected([]);
    dispatch(
      getFlattenFileList({
        page: parseInt(page) || 1,
        page_size: parseInt(pageSize) || 20,
        order_by: orderBy ?? "",
        order_direction: orderDirection ?? "desc",
        conditions: {
          file_policy: filterPolicy,
          file_user: filterOwner,
          file_name: filterName,
          file_direct_link: filterDirectLink === "true" ? "true" : "",
          file_shared: filterShared === "true" ? "true" : "",
          file_metadata: filterUploading === "true" ? Metadata.upload_session_id : "",
        },
      }),
    )
      .then((res) => {
        setFiles(res.files);
        setPageSize(res.pagination.page_size.toString());
        setCount(res.pagination.total_items ?? 0);
      })
      .finally(() => setLoading(false));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, pageSize, orderBy, orderDirection, filterPolicy, filterOwner, filterName, filterDirectLink, filterShared, filterUploading]);

  const clearFilters = useCallback(() => {
    setFilterPolicy("");
    setFilterOwner("");
    setFilterName("");
    setFilterDirectLink("");
    setFilterShared("");
    setFilterUploading("");
  }, [setFilterPolicy, setFilterOwner, setFilterName, setFilterDirectLink, setFilterShared, setFilterUploading]);

  const hasActiveFilters = useMemo(
    () => !!(filterPolicy || filterOwner || filterName || filterDirectLink || filterShared || filterUploading),
    [filterPolicy, filterOwner, filterName, filterDirectLink, filterShared, filterUploading],
  );

  const loadRecords = useCallback((fileList: File[]) => {
    const ids = fileList.map((f) => f.id);
    if (ids.length === 0) {
      return;
    }
    // Sequence-guarded: a slow response from a previous page must never
    // overwrite the records of the current one (rapid pagination).
    recordsSeq.current += 1;
    const seq = recordsSeq.current;
    dispatch(fileAuditAdminRecords(ids))
      .then((res) => {
        if (seq !== recordsSeq.current) {
          return;
        }
        const map: Record<number, FileAuditRecord> = {};
        for (const [k, v] of Object.entries(res?.records ?? {})) {
          map[Number(k)] = v;
        }
        setAuditRecords(map);
      })
      .catch(() => undefined);
  }, []);

  const loadReasons = useCallback(() => {
    dispatch(getSettings({ keys: ["file_audit_violation_reasons"] }))
      .then((res) => {
        try {
          const parsed = JSON.parse(res["file_audit_violation_reasons"] || "[]");
          setMarkReasons(Array.isArray(parsed) ? parsed : []);
        } catch {
          setMarkReasons([]);
        }
      })
      .catch(() => setMarkReasons([]));
  }, []);

  useEffect(() => {
    loadFiles();
    loadReasons();
  }, [loadFiles, loadReasons]);

  useEffect(() => {
    if (files.length > 0) {
      loadRecords(files);
    }
  }, [files, loadRecords]);

  const loadAppeals = useCallback(() => {
    setAppealsLoading(true);
    dispatch(fileAuditAdminAppeals(parseInt(appealsPage) || 1, 20, appealStatusFilter || undefined))
      .then((res) => {
        setAppeals(res?.appeals ?? []);
        setAppealsTotal(res?.total ?? 0);
      })
      .finally(() => setAppealsLoading(false));
  }, [appealsPage, appealStatusFilter]);

  useEffect(() => {
    if (tab === "appeals") {
      loadAppeals();
    }
  }, [tab, loadAppeals]);

  const loadSettings = useCallback(() => {
    setSettingsLoading(true);
    dispatch(getSettings({ keys: AUDIT_SETTING_KEYS }))
      .then((res) => {
        setSettings(res ?? {});
        setSettingsDirty(false);
      })
      .finally(() => setSettingsLoading(false));
  }, []);

  useEffect(() => {
    if (tab === "settings") {
      loadSettings();
    }
  }, [tab, loadSettings]);

  // ------------------------------------------------------------------
  // Mark actions
  // ------------------------------------------------------------------
  const openBatchMark = (status: "violation" | "normal") => {
    // Audit records are file-scoped: marking a folder would create a record
    // that can never block anything (every guard skips non-file nodes), so
    // folders are filtered out defensively here.
    const selectedFiles = files.filter((f) => selected.includes(f.id) && f.type !== FileType.folder);
    setMarkFileIDs(selectedFiles.map((f) => f.id));
    setDetailFile(undefined);
    setMarkStatus(status);
    setMarkReason("");
    setMarkPerms({});
    loadReasons();
    setMarkOpen(true);
  };

  const openDetailMark = (file: File) => {
    const rec = auditRecords[file.id];
    const violated = rec?.status === "violation";
    setDetailFile(file);
    setMarkFileIDs([file.id]);
    setMarkStatus(violated ? "violation" : "normal");
    setMarkReason(rec?.reason ?? "");
    setMarkPerms(parsePermissions(rec?.permissions));
    loadReasons();
    setMarkOpen(true);
  };

  const submitMark = () => {
    setMarkLoading(true);
    const req: Parameters<typeof fileAuditAdminMark>[0] = {
      file_ids: markFileIDs,
      status: markStatus,
    };
    if (markStatus === "violation") {
      req.reason = markReason;
      // Explicit full-flag JSON: missing flags mean "allowed" on the backend,
      // so every key must be written out. Default deny — the admin opts in
      // per action, otherwise flagging would have no blocking effect.
      const perms: FileAuditPermissions = {};
      for (const { key } of PERM_KEYS) {
        perms[key] = markPerms[key] === true;
      }
      req.permissions = perms;
    }
    dispatch(fileAuditAdminMark(req))
      .then(() => {
        setMarkOpen(false);
        setDetailFile(undefined);
        loadFiles();
      })
      .finally(() => setMarkLoading(false));
  };

  const violationCount = useMemo(
    () => files.filter((f) => auditRecords[f.id]?.status === "violation").length,
    [files, auditRecords],
  );

  const orderById = orderBy === "id" || orderBy === "";
  const direction = (orderDirection as "asc" | "desc") ?? "desc";
  const onSortClick = (field: string) => () => {
    const alreadySorted = orderBy === field || (field === "id" && orderById);
    setOrderBy(field);
    setOrderDirection(alreadySorted ? (direction === "asc" ? "desc" : "asc") : "asc");
  };

  const handleSelectAllClick = (event: React.ChangeEvent<HTMLInputElement>) => {
    if (event.target.checked) {
      // Folders are not auditable (guards skip non-file nodes): exclude them
      // from bulk selection so "mark violation" never targets a folder.
      setSelected(files.filter((n) => n.type !== FileType.folder).map((n) => n.id));
      return;
    }
    setSelected([]);
  };

  const handleSelect = (id: number) => {
    const index = selected.indexOf(id);
    if (index === -1) {
      setSelected([...selected, id]);
    } else {
      setSelected(selected.filter((v) => v !== id));
    }
  };

  // ------------------------------------------------------------------
  // Appeal actions
  // ------------------------------------------------------------------
  useEffect(() => {
    // Resolve preview URLs for appeal evidence images. A page holds at most
    // 20 rows × 3 images = 60 thumbnails, so nothing is left unresolved.
    const missing = appeals
      .flatMap((a) => (a.images ?? []).map((img) => img.id))
      .filter((id) => !imageUrls[id]);
    for (const id of missing.slice(0, 60)) {
      dispatch(fileAuditAdminImagePreview(id))
        .then((res) => {
          setImageUrls((prev) => ({ ...prev, [id]: res?.url ?? "" }));
        })
        .catch(() => {
          setImageUrls((prev) => ({ ...prev, [id]: "" }));
        });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [appeals]);

  const submitResolve = () => {
    if (!resolving) return;
    setResolveLoading(true);
    dispatch(fileAuditAdminResolve({ id: resolving.id, decision: resolveDecision, admin_note: resolveNote }))
      .then(() => {
        setResolving(undefined);
        loadAppeals();
        loadFiles();
      })
      .finally(() => setResolveLoading(false));
  };

  // ------------------------------------------------------------------
  // Settings actions
  // ------------------------------------------------------------------
  const saveSettings = () => {
    setSettingsSaving(true);
    dispatch(sendSetSetting({ settings }))
      .then(() => {
        setSettingsDirty(false);
      })
      .finally(() => setSettingsSaving(false));
  };

  const reasonsList = useMemo(() => {
    try {
      const parsed = JSON.parse(settings["file_audit_violation_reasons"] || "[]");
      return Array.isArray(parsed) ? (parsed as string[]) : [];
    } catch {
      return [];
    }
  }, [settings]);

  const appealReasonsList = useMemo(() => {
    try {
      const parsed = JSON.parse(settings["file_audit_appeal_reasons"] || "[]");
      return Array.isArray(parsed) ? (parsed as string[]) : [];
    } catch {
      return [];
    }
  }, [settings]);

  const addReason = () => {
    const v = newReason.trim();
    if (!v || reasonsList.includes(v)) return;
    setSetting("file_audit_violation_reasons", JSON.stringify([...reasonsList, v]));
    setNewReason("");
  };

  const addAppealReason = () => {
    const v = newAppealReason.trim();
    if (!v || appealReasonsList.includes(v)) return;
    setSetting("file_audit_appeal_reasons", JSON.stringify([...appealReasonsList, v]));
    setNewAppealReason("");
  };

  // ==================================================================
  // Render
  // ==================================================================
  return (
    <PageContainer>
      <Container maxWidth="xl">
        <PageHeader title={t("nav.fileAudit")} />
        <Tabs
          value={tab}
          onChange={(_, v) => setTab(v)}
          variant="scrollable"
          scrollButtons="auto"
          sx={{ mb: 2, borderBottom: 1, borderColor: "divider" }}
        >
          <Tab label={t("fileAudit.tabFiles", { count: violationCount })} value="files" sx={{ minWidth: 120 }} />
          <Tab label={t("fileAudit.tabAppeals")} value="appeals" sx={{ minWidth: 120 }} />
          <Tab label={t("fileAudit.tabSettings")} value="settings" sx={{ minWidth: 120 }} />
        </Tabs>

        {/* ------------------------------------------------ Files tab */}
        {tab === "files" && (
          <>
            <Stack direction="row" spacing={1} sx={{ mb: 2 }} flexWrap="wrap" useFlexGap>
              <FileFilterPopover
                {...bindPopover(filterPopupState)}
                storagePolicy={filterPolicy}
                setStoragePolicy={(v) => {
                  setFilterPolicy(v);
                  setPage("1");
                }}
                owner={filterOwner}
                setOwner={(v) => {
                  setFilterOwner(v);
                  setPage("1");
                }}
                name={filterName}
                setName={(v) => {
                  setFilterName(v);
                  setPage("1");
                }}
                clearFilters={() => {
                  clearFilters();
                  setPage("1");
                }}
                hasDirectLink={filterDirectLink === "true"}
                setHasDirectLink={(value: boolean) => {
                  setFilterDirectLink(value ? "true" : "");
                  setPage("1");
                }}
                hasShareLink={filterShared === "true"}
                setHasShareLink={(value: boolean) => {
                  setFilterShared(value ? "true" : "");
                  setPage("1");
                }}
                isUploading={filterUploading === "true"}
                setIsUploading={(value: boolean) => {
                  setFilterUploading(value ? "true" : "");
                  setPage("1");
                }}
              />
              <Badge color="primary" variant="dot" invisible={!hasActiveFilters}>
                <SecondaryButton startIcon={<Filter />} variant="contained" {...bindTrigger(filterPopupState)}>
                  {t("user.filter")}
                </SecondaryButton>
              </Badge>
              <SecondaryButton onClick={loadFiles} disabled={loading} variant="contained" startIcon={<ArrowSync />}>
                {t("node.refresh")}
              </SecondaryButton>
              {selected.length > 0 && (
                <>
                  <Divider orientation="vertical" flexItem />
                  <SecondaryButton variant="contained" color="error" onClick={() => openBatchMark("violation")}>
                    {t("fileAudit.markViolation", { num: selected.length })}
                  </SecondaryButton>
                  <SecondaryButton variant="contained" color="success" onClick={() => openBatchMark("normal")}>
                    {t("fileAudit.markNormal", { num: selected.length })}
                  </SecondaryButton>
                </>
              )}
            </Stack>
            <TableContainer component={StyledTableContainerPaper} sx={{ overflowX: "auto" }}>
              {/* minWidth equals the exact sum of the declared column widths:
                  with tableLayout "fixed" the browser must NOT rescale the
                  columns, so every ClampedText maxWidth matches its column. */}
              <Table size="small" stickyHeader sx={{ width: "100%", minWidth: 1026, tableLayout: "fixed" }}>
                <TableHead>
                  <TableRow>
                    <NoWrapTableCell padding="checkbox" sx={{ width: "36px!important" }}>
                      <Checkbox
                        size="small"
                        disableRipple
                        color="primary"
                        checked={files.length > 0 && selected.length === files.length}
                        indeterminate={selected.length > 0 && selected.length < files.length}
                        onChange={handleSelectAllClick}
                      />
                    </NoWrapTableCell>
                    <NoWrapTableCell width={60} sortDirection={orderById ? direction : false}>
                      <TableSortLabel active={orderById} direction={direction} onClick={onSortClick("id")}>
                        {t("group.#")}
                      </TableSortLabel>
                    </NoWrapTableCell>
                    <NoWrapTableCell width={260}>
                      <TableSortLabel active={orderBy === "name"} direction={direction} onClick={onSortClick("name")}>
                        {t("file.name")}
                      </TableSortLabel>
                    </NoWrapTableCell>
                    <NoWrapTableCell width={90}>{t("file.size")}</NoWrapTableCell>
                    <NoWrapTableCell width={150}>{t("file.uploader")}</NoWrapTableCell>
                    <NoWrapTableCell width={160}>
                      <TableSortLabel
                        active={orderBy === "created_at"}
                        direction={direction}
                        onClick={onSortClick("created_at")}
                      >
                        {t("file.createdAt")}
                      </TableSortLabel>
                    </NoWrapTableCell>
                    <NoWrapTableCell width={120}>{t("fileAudit.statusHeader")}</NoWrapTableCell>
                    <NoWrapTableCell width={150}>{t("fileAudit.reasonHeader")}</NoWrapTableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {!loading &&
                    files.map((file) => {
                      const rec = auditRecords[file.id];
                      const violated = rec?.status === "violation";
                      const isFolder = file.type === FileType.folder;
                      return (
                        <TableRow
                          key={file.id}
                          hover={!isFolder}
                          onClick={() => {
                            if (!isFolder) {
                              openDetailMark(file);
                            }
                          }}
                          sx={{ cursor: isFolder ? "default" : "pointer" }}
                        >
                          <NoWrapTableCell padding="checkbox" onClick={(e) => e.stopPropagation()}>
                            <Checkbox
                              size="small"
                              disableRipple
                              color="primary"
                              disabled={isFolder}
                              checked={selected.includes(file.id)}
                              onChange={() => handleSelect(file.id)}
                            />
                          </NoWrapTableCell>
                          <NoWrapTableCell>{file.id}</NoWrapTableCell>
                          <NoWrapTableCell>
                            <Stack direction="row" spacing={0.75} alignItems="center" sx={{ maxWidth: 230 }}>
                              {isFolder && <Folder fontSize="small" sx={{ fontSize: "0.9rem", flexShrink: 0 }} />}
                              <ClampedText text={file.name} maxWidth={isFolder ? 205 : 230} />
                            </Stack>
                          </NoWrapTableCell>
                          <NoWrapTableCell>{formatSize(file.size)}</NoWrapTableCell>
                          <NoWrapTableCell>
                            <ClampedText
                              text={file.edges?.owner?.nick || file.edges?.owner?.email || String(file.owner_id ?? "-")}
                              maxWidth={130}
                            />
                          </NoWrapTableCell>
                          <NoWrapTableCell>
                            <ClampedText
                              text={file.created_at ? new Date(file.created_at).toLocaleString() : ""}
                              maxWidth={140}
                            />
                          </NoWrapTableCell>
                          <NoWrapTableCell>
                            <Chip
                              size="small"
                              label={violated ? t("fileAudit.statusViolation") : t("fileAudit.statusNormal")}
                              color={violated ? "error" : "success"}
                              variant={violated ? "filled" : "outlined"}
                            />
                          </NoWrapTableCell>
                          <NoWrapTableCell>
                            <ClampedText text={violated ? rec?.reason : ""} maxWidth={130} />
                          </NoWrapTableCell>
                        </TableRow>
                      );
                    })}
                  {loading &&
                    Array.from(Array(8)).map((_, index) => (
                      <TableRow key={`loading-${index}`}>
                        <TableCell colSpan={8}>
                          <Box sx={{ height: 20 }} />
                        </TableCell>
                      </TableRow>
                    ))}
                </TableBody>
              </Table>
            </TableContainer>
            {count > 0 && (
              <Box sx={{ mt: 1 }}>
                <TablePagination
                  page={parseInt(page) || 1}
                  totalItems={count}
                  rowsPerPage={parseInt(pageSize) || 20}
                  rowsPerPageOptions={[10, 20, 25, 50, 100]}
                  onRowsPerPageChange={(value) => setPageSize(value.toString())}
                  onChange={(_, value) => setPage(value.toString())}
                />
              </Box>
            )}
          </>
        )}

        {/* ------------------------------------------------ Appeals tab */}
        {tab === "appeals" && (
          <>
            <Stack direction="row" spacing={1} sx={{ mb: 2 }} flexWrap="wrap" useFlexGap>
              {["", "pending", "approved", "rejected"].map((st) => (
                <Chip
                  key={st || "all"}
                  label={st ? t(`fileAudit.appealStatus.${st}`) : t("fileAudit.appealStatusAll")}
                  color={appealStatusFilter === st ? "primary" : "default"}
                  variant={appealStatusFilter === st ? "filled" : "outlined"}
                  onClick={() => {
                    setAppealStatusFilter(st);
                    setAppealsPage("1");
                  }}
                />
              ))}
              <SecondaryButton
                variant="outlined"
                onClick={loadAppeals}
                disabled={appealsLoading}
                startIcon={<ArrowSync />}
              >
                {t("node.refresh")}
              </SecondaryButton>
            </Stack>
            <TableContainer component={StyledTableContainerPaper} sx={{ overflowX: "auto" }}>
              <Table size="small" stickyHeader sx={{ width: "100%", minWidth: 1160, tableLayout: "fixed" }}>
                <TableHead>
                  <TableRow>
                    <NoWrapTableCell width={60}>{t("group.#")}</NoWrapTableCell>
                    <NoWrapTableCell width={200}>{t("file.name")}</NoWrapTableCell>
                    <NoWrapTableCell width={170}>{t("application:login.email")}</NoWrapTableCell>
                    <NoWrapTableCell width={220}>{t("fileAudit.appealReason")}</NoWrapTableCell>
                    <NoWrapTableCell width={100}>{t("fileAudit.evidenceImages")}</NoWrapTableCell>
                    <NoWrapTableCell width={110}>{t("fileAudit.appealStatusHeader")}</NoWrapTableCell>
                    <NoWrapTableCell width={150}>{t("fileAudit.appealCreatedAt")}</NoWrapTableCell>
                    <NoWrapTableCell width={150} align="right" />
                  </TableRow>
                </TableHead>
                <TableBody>
                  {!appealsLoading &&
                    appeals.map((appeal) => (
                      <TableRow
                        key={appeal.id}
                        hover
                        onClick={() => setResolving(appeal)}
                        sx={{ cursor: "pointer" }}
                      >
                        <NoWrapTableCell>{appeal.id}</NoWrapTableCell>
                        <NoWrapTableCell>
                          <ClampedText text={appeal.file_name || `#${appeal.file_id}`} maxWidth={180} />
                        </NoWrapTableCell>
                        <NoWrapTableCell>
                          <ClampedText text={appeal.email} maxWidth={150} />
                        </NoWrapTableCell>
                        <NoWrapTableCell>
                          <ClampedText text={appeal.reason} maxWidth={200} />
                        </NoWrapTableCell>
                        <NoWrapTableCell>
                          <ImageThumbs appeal={appeal} imageUrls={imageUrls} onOpen={setResolving} />
                        </NoWrapTableCell>
                        <NoWrapTableCell>
                          <Chip
                            size="small"
                            label={t(`fileAudit.appealStatus.${appeal.status}`)}
                            color={statusChipColor(appeal.status)}
                            variant={appeal.status === "pending" ? "filled" : "outlined"}
                          />
                        </NoWrapTableCell>
                        <NoWrapTableCell>
                          <ClampedText
                            text={appeal.created_at ? new Date(appeal.created_at).toLocaleString() : ""}
                            maxWidth={130}
                          />
                        </NoWrapTableCell>
                        <NoWrapTableCell align="right">
                          {appeal.status === "pending" && (
                            // Stacked vertically: the action column is narrow
                            // and must not overflow on small screens. The click
                            // must not bubble to the row handler, which would
                            // reopen the dialog without the preset decision.
                            <Stack
                              direction="column"
                              spacing={1}
                              alignItems="flex-end"
                              onClick={(e) => e.stopPropagation()}
                            >
                              <SecondaryButton
                                variant="contained"
                                color="success"
                                size="small"
                                onClick={() => {
                                  setResolving(appeal);
                                  setResolveDecision("approve");
                                  setResolveNote("");
                                }}
                              >
                                {t("fileAudit.appealApprove")}
                              </SecondaryButton>
                              <SecondaryButton
                                variant="contained"
                                color="error"
                                size="small"
                                onClick={() => {
                                  setResolving(appeal);
                                  setResolveDecision("reject");
                                  setResolveNote("");
                                }}
                              >
                                {t("fileAudit.appealReject")}
                              </SecondaryButton>
                            </Stack>
                          )}
                        </NoWrapTableCell>
                      </TableRow>
                    ))}
                  {appealsLoading &&
                    Array.from(Array(5)).map((_, index) => (
                      <TableRow key={`appeal-loading-${index}`}>
                        <TableCell colSpan={8}>
                          <Box sx={{ height: 20 }} />
                        </TableCell>
                      </TableRow>
                    ))}
                  {!appealsLoading && appeals.length === 0 && (
                    <TableRow>
                      <TableCell colSpan={8} align="center">
                        <Typography variant="caption" color="text.secondary">
                          {t("fileAudit.appealEmpty")}
                        </Typography>
                      </TableCell>
                    </TableRow>
                  )}
                </TableBody>
              </Table>
            </TableContainer>
            {appealsTotal > 20 && (
              <Box sx={{ mt: 1 }}>
                <TablePagination
                  page={parseInt(appealsPage) || 1}
                  totalItems={appealsTotal}
                  rowsPerPage={20}
                  rowsPerPageOptions={[20]}
                  onRowsPerPageChange={() => undefined}
                  onChange={(_, value) => setAppealsPage(value.toString())}
                />
              </Box>
            )}
          </>
        )}

        {/* ------------------------------------------------ Settings tab */}
        {tab === "settings" && (
          <Stack spacing={2} sx={{ maxWidth: 760 }}>
            <SettingSection title={t("fileAudit.settingsBasic")}>
              <FormControlLabel
                control={
                  <Switch
                    checked={isTrueVal(settings["file_audit_enabled"])}
                    onChange={(e) => setSetting("file_audit_enabled", e.target.checked ? "1" : "0")}
                  />
                }
                label={t("fileAudit.settingsEnabled")}
              />
              <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
                {t("fileAudit.settingsEnabledHelp")}
              </Typography>
              <FormControlLabel
                control={
                  <Switch
                    checked={isTrueVal(settings["file_audit_notify_owner"])}
                    onChange={(e) => setSetting("file_audit_notify_owner", e.target.checked ? "1" : "0")}
                  />
                }
                label={t("fileAudit.settingsNotifyOwner")}
              />
            </SettingSection>

            <SettingSection title={t("fileAudit.settingsReasons")}>
              <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
                {t("fileAudit.settingsReasonsHelp")}
              </Typography>
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap sx={{ mb: 1 }}>
                {reasonsList.map((r) => (
                  <Chip
                    key={r}
                    label={r}
                    onDelete={() =>
                      setSetting("file_audit_violation_reasons", JSON.stringify(reasonsList.filter((x) => x !== r)))
                    }
                  />
                ))}
                {reasonsList.length === 0 && (
                  <Typography variant="caption" color="text.secondary">
                    {t("fileAudit.settingsReasonsEmpty")}
                  </Typography>
                )}
              </Stack>
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                <DenseFilledTextField
                  value={newReason}
                  onChange={(e) => setNewReason(e.target.value)}
                  placeholder={t("fileAudit.settingsNewReason")}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      addReason();
                    }
                  }}
                  sx={{ flex: "1 1 220px", minWidth: 0 }}
                />
                <SecondaryButton variant="contained" startIcon={<Add />} onClick={addReason}>
                  {t("fileAudit.add")}
                </SecondaryButton>
              </Stack>
            </SettingSection>

            <SettingSection title={t("fileAudit.settingsAppealReasons")}>
              <Typography variant="caption" color="text.secondary" sx={{ display: "block" }}>
                {t("fileAudit.settingsAppealReasonsHelp")}
              </Typography>
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap sx={{ mb: 1 }}>
                {appealReasonsList.map((r) => (
                  <Chip
                    key={r}
                    label={r}
                    onDelete={() =>
                      setSetting("file_audit_appeal_reasons", JSON.stringify(appealReasonsList.filter((x) => x !== r)))
                    }
                  />
                ))}
                {appealReasonsList.length === 0 && (
                  <Typography variant="caption" color="text.secondary">
                    {t("fileAudit.settingsAppealReasonsEmpty")}
                  </Typography>
                )}
              </Stack>
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                <DenseFilledTextField
                  value={newAppealReason}
                  onChange={(e) => setNewAppealReason(e.target.value)}
                  placeholder={t("fileAudit.settingsNewAppealReason")}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") {
                      e.preventDefault();
                      addAppealReason();
                    }
                  }}
                  sx={{ flex: "1 1 220px", minWidth: 0 }}
                />
                <SecondaryButton variant="contained" startIcon={<Add />} onClick={addAppealReason}>
                  {t("fileAudit.add")}
                </SecondaryButton>
              </Stack>
            </SettingSection>

            <SettingSection title={t("fileAudit.settingsNoticeHtml")}>
              <DenseFilledTextField
                value={settings["file_audit_violation_notice_html"] ?? ""}
                onChange={(e) => setSetting("file_audit_violation_notice_html", e.target.value)}
                multiline
                rows={5}
                fullWidth
                helperText={t("fileAudit.settingsNoticeHtmlHelp")}
              />
            </SettingSection>

            <SettingSection title={t("fileAudit.settingsIntroHtml")}>
              <DenseFilledTextField
                value={settings["file_audit_appeal_intro_html"] ?? ""}
                onChange={(e) => setSetting("file_audit_appeal_intro_html", e.target.value)}
                multiline
                rows={5}
                fullWidth
              />
            </SettingSection>

            <SettingSection title={t("fileAudit.settingsResultHtml")}>
              <DenseFilledTextField
                value={settings["file_audit_appeal_result_html"] ?? ""}
                onChange={(e) => setSetting("file_audit_appeal_result_html", e.target.value)}
                multiline
                rows={4}
                fullWidth
              />
            </SettingSection>

            <SettingSection title={t("fileAudit.settingsImageArchive")}>
              <Stack spacing={2}>
                <DenseFilledTextField
                  label={t("fileAudit.settingsImageOwnerUID")}
                  value={settings["file_audit_appeal_image_owner_uid"] ?? "1"}
                  type="number"
                  fullWidth
                  inputProps={{ min: 1 }}
                  helperText={t("fileAudit.settingsImageOwnerUIDHelp")}
                  onChange={(e) => setSetting("file_audit_appeal_image_owner_uid", e.target.value)}
                />
                <DenseFilledTextField
                  label={t("fileAudit.settingsImageFolder")}
                  value={settings["file_audit_appeal_image_folder"] ?? "/违规申诉举证"}
                  fullWidth
                  onChange={(e) => setSetting("file_audit_appeal_image_folder", e.target.value)}
                />
                <DenseFilledTextField
                  label={t("fileAudit.settingsImageMaxSize")}
                  value={settings["file_audit_appeal_image_max_size"] ?? "2097152"}
                  type="number"
                  fullWidth
                  inputProps={{ min: 1 }}
                  helperText={t("fileAudit.settingsImageMaxSizeHelp")}
                  onChange={(e) => setSetting("file_audit_appeal_image_max_size", e.target.value)}
                />
                <DenseFilledTextField
                  label={t("fileAudit.settingsImageMaxCount")}
                  value={settings["file_audit_appeal_image_max_per_appeal"] ?? "3"}
                  type="number"
                  fullWidth
                  inputProps={{ min: 1, max: 20 }}
                  onChange={(e) => setSetting("file_audit_appeal_image_max_per_appeal", e.target.value)}
                />
              </Stack>
            </SettingSection>

            <SecondaryButton
              variant="contained"
              onClick={saveSettings}
              disabled={settingsLoading || settingsSaving || !settingsDirty}
            >
              {t("fileAudit.save")}
            </SecondaryButton>
          </Stack>
        )}
      </Container>

      {/* ------------------------------------------------ Mark dialog */}
      <DraggableDialog
        dialogProps={{
          open: markOpen,
          onClose: () => {
            setMarkOpen(false);
            setDetailFile(undefined);
          },
          maxWidth: "sm",
          fullWidth: true,
        }}
        title={
          detailFile
            ? t("fileAudit.detailTitle", { name: detailFile.name ?? `#${detailFile.id}` })
            : markStatus === "violation"
              ? t("fileAudit.markDialogTitle", { num: markFileIDs.length })
              : t("fileAudit.restoreDialogTitle", { num: markFileIDs.length })
        }
        showActions
        secondaryAction={
          <SecondaryButton
            onClick={() => {
              setMarkOpen(false);
              setDetailFile(undefined);
            }}
            variant="text"
            color="secondary"
          >
            {t("common:cancel")}
          </SecondaryButton>
        }
        onAccept={submitMark}
        loading={markLoading}
        okText={t("fileAudit.save")}
      >
        <DialogContent sx={{ px: 3, pb: 2, pt: 1 }}>
        <Stack spacing={2}>
          {detailFile && (
            <Box>
              <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
                {t("fileAudit.detailFileID", { id: detailFile.id })} ·{" "}
                <Link
                  component="button"
                  type="button"
                  underline="hover"
                  onClick={(e) => {
                    e.stopPropagation();
                    openFileDetail(detailFile.id);
                  }}
                  title={t("fileAudit.viewFile")}
                >
                  {detailFile.name || `#${detailFile.id}`}
                </Link>{" "}
                · {formatSize(detailFile.size)}
              </Typography>
              <Typography variant="body2" color="text.secondary">
                {t("fileAudit.detailOwner", { owner: "" })}
                <Link
                  component="button"
                  type="button"
                  underline="hover"
                  onClick={(e) => {
                    e.stopPropagation();
                    openUserDetail(detailFile.owner_id);
                  }}
                  title={t("fileAudit.viewUser")}
                >
                  {detailFile.edges?.owner?.nick || detailFile.edges?.owner?.email || "-"}
                </Link>
              </Typography>
            </Box>
          )}
          <Stack direction="row" spacing={1}>
            <Chip
              label={t("fileAudit.statusViolation")}
              color={markStatus === "violation" ? "error" : "default"}
              variant={markStatus === "violation" ? "filled" : "outlined"}
              onClick={() => setMarkStatus("violation")}
            />
            <Chip
              label={t("fileAudit.statusNormal")}
              color={markStatus === "normal" ? "success" : "default"}
              variant={markStatus === "normal" ? "filled" : "outlined"}
              onClick={() => setMarkStatus("normal")}
            />
          </Stack>
          {markStatus === "violation" && (
            <>
              <DenseFilledTextField
                select
                label={t("fileAudit.reasonFromLibrary")}
                value={markReasons.includes(markReason) ? markReason : ""}
                onChange={(e) => {
                  if (e.target.value) setMarkReason(e.target.value);
                }}
                fullWidth
              >
                {markReasons.map((r) => (
                  <MenuItem key={r} value={r}>
                    {r}
                  </MenuItem>
                ))}
                {markReasons.length === 0 && (
                  <MenuItem value="" disabled>
                    {t("fileAudit.settingsReasonsEmpty")}
                  </MenuItem>
                )}
              </DenseFilledTextField>
              <DenseFilledTextField
                label={t("fileAudit.reasonLabel")}
                value={markReason}
                onChange={(e) => setMarkReason(e.target.value)}
                multiline
                rows={2}
                fullWidth
              />
              <Box>
                <Typography variant="body2" sx={{ mb: 0.5 }}>
                  {t("fileAudit.permissionsTitle")}
                </Typography>
                <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 1 }}>
                  {t("fileAudit.permissionsHelp")}
                </Typography>
                <Box sx={{ display: "flex", flexWrap: "wrap" }}>
                  {PERM_KEYS.map(({ key, labelKey }) => (
                    <FormControlLabel
                      key={key}
                      control={
                        <Switch
                          size="small"
                          checked={markPerms[key] === true}
                          onChange={(e) => setMarkPerms((prev) => ({ ...prev, [key]: e.target.checked }))}
                        />
                      }
                      label={<Typography variant="body2">{t(labelKey)}</Typography>}
                      sx={{ mr: 3 }}
                    />
                  ))}
                </Box>
              </Box>
            </>
          )}
        </Stack>
        </DialogContent>
      </DraggableDialog>

      {/* ------------------------------------------------ Appeal detail / resolve dialog */}
      <DraggableDialog
        dialogProps={{
          open: !!resolving,
          onClose: () => setResolving(undefined),
          maxWidth: "sm",
          fullWidth: true,
        }}
        title={t("fileAudit.appealDetailTitle", { id: resolving?.id ?? 0 })}
        showActions
        hideOk={resolving?.status !== "pending"}
        secondaryAction={
          <SecondaryButton onClick={() => setResolving(undefined)} variant="text" color="secondary">
            {t("common:close")}
          </SecondaryButton>
        }
        onAccept={submitResolve}
        loading={resolveLoading}
        okText={resolveDecision === "approve" ? t("fileAudit.appealApprove") : t("fileAudit.appealReject")}
      >
        {resolving && (
          <DialogContent sx={{ px: 3, pb: 2, pt: 1 }}>
          <Stack spacing={2}>
            {/* Status badge so handled appeals read at a glance. */}
            <Stack direction="row" spacing={1} alignItems="center">
              <Chip
                size="small"
                label={t(`fileAudit.appealStatus.${resolving.status}`)}
                color={statusChipColor(resolving.status)}
                variant={resolving.status === "pending" ? "filled" : "outlined"}
              />
            </Stack>
            <Typography variant="body2" sx={{ wordBreak: "break-all" }}>
              <strong>{t("file.name")}:</strong>{" "}
              <Link
                component="button"
                type="button"
                underline="hover"
                onClick={() => openFileDetail(resolving.file_id)}
                title={t("fileAudit.viewFile")}
              >
                {resolving.file_name || `#${resolving.file_id}`}
              </Link>
            </Typography>
            <Typography variant="body2">
              <strong>{t("application:login.email")}:</strong>{" "}
              <Link
                component="button"
                type="button"
                underline="hover"
                onClick={() => openUserDetail(resolving.user_id)}
                title={t("fileAudit.viewUser")}
              >
                {resolving.email || "-"}
              </Link>
            </Typography>
            {resolving.violation?.status === "violation" && (
              <Typography variant="body2" sx={{ wordBreak: "break-word", overflowWrap: "anywhere" }}>
                <strong>{t("fileAudit.statusViolation")}:</strong> {resolving.violation.reason || "-"}
              </Typography>
            )}
            <Box>
              <Typography variant="body2" sx={{ mb: 0.5 }}>
                <strong>{t("fileAudit.appealReason")}:</strong>
              </Typography>
              <Typography variant="body2" sx={{ whiteSpace: "pre-wrap", wordBreak: "break-word", overflowWrap: "anywhere" }}>
                {resolving.reason}
              </Typography>
            </Box>
            {(resolving.images ?? []).length > 0 && (
              <Box>
                <Typography variant="body2" sx={{ mb: 1 }}>
                  <strong>{t("fileAudit.evidenceImages")}:</strong>
                </Typography>
                <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                  {(resolving.images ?? []).map((img) =>
                    imageUrls[img.id] ? (
                      <Box
                        key={img.id}
                        component="img"
                        src={imageUrls[img.id]}
                        alt={`#${img.id}`}
                        sx={{
                          width: 96,
                          height: 96,
                          objectFit: "cover",
                          borderRadius: 1,
                          border: (theme) => `1px solid ${theme.palette.divider}`,
                          cursor: "zoom-in",
                        }}
                        onClick={() => {
                          const current = (resolving.images ?? [])
                            .filter((im) => imageUrls[im.id])
                            .map((im) => ({ id: im.id, src: imageUrls[im.id] }));
                          setLightboxImages(current);
                          setLightboxIndex(current.findIndex((li) => li.id === img.id));
                        }}
                      />
                    ) : (
                      <Box key={img.id} sx={{ width: 96, height: 96, borderRadius: 1, bgcolor: "action.hover" }} />
                    ),
                  )}
                </Stack>
              </Box>
            )}
            {resolving.status === "pending" ? (
              <>
                <DenseFilledTextField
                  select
                  label={t("fileAudit.resolveDecision")}
                  value={resolveDecision}
                  onChange={(e) => setResolveDecision(e.target.value as "approve" | "reject")}
                >
                  <MenuItem value="approve">{t("fileAudit.appealApprove")}</MenuItem>
                  <MenuItem value="reject">{t("fileAudit.appealReject")}</MenuItem>
                </DenseFilledTextField>
                <DenseFilledTextField
                  label={t("fileAudit.resolveNote")}
                  value={resolveNote}
                  onChange={(e) => setResolveNote(e.target.value)}
                  multiline
                  rows={2}
                  fullWidth
                />
              </>
            ) : (
              <>
                <Typography variant="body2">
                  <strong>{t("fileAudit.resolveNote")}:</strong> {resolving.admin_note || "-"}
                </Typography>
                {resolving.handled_at && (
                  <Typography variant="body2">
                    <strong>{t("fileAudit.appealHandledAt")}:</strong>{" "}
                    {new Date(resolving.handled_at).toLocaleString()}
                  </Typography>
                )}
              </>
            )}
          </Stack>
          </DialogContent>
        )}
      </DraggableDialog>

      {/* Cross-navigation dialogs opened from audit / appeal details. */}
      <FileDialog
        open={fileDetailOpen}
        onClose={() => setFileDetailOpen(false)}
        fileID={fileDetailID}
      />
      <UserDialog open={userDialogOpen} onClose={() => setUserDialogOpen(false)} userID={userDialogID} />

      {/* Shared evidence photo lightbox, opened from the appeal detail dialog. */}
      <AppealImageLightbox
        images={lightboxImages}
        index={lightboxIndex}
        onNavigate={setLightboxIndex}
        onClose={() => setLightboxIndex(null)}
      />
    </PageContainer>
  );
};

export default FileAuditSetting;
