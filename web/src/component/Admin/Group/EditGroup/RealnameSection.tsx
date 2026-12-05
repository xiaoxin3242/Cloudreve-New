import {
  FormControl,
  FormControlLabel,
  MenuItem,
  Switch,
  TextField,
  Typography,
} from "@mui/material";
import { useCallback, useContext, useEffect, useState } from "react";
import { getGroupList } from "../../../../api/api";
import { GroupEnt, GroupSetting } from "../../../../api/dashboard";
import { listRealnameTemplates, RealnameTemplate } from "../../../../api/realname";
import { GroupPermission } from "../../../../api/user";
import { useAppDispatch } from "../../../../redux/hooks";
import Boolset from "../../../../util/boolset";
import SettingForm from "../../../Pages/Setting/SettingForm";
import { NoMarginHelperText, SettingSection, SettingSectionContent } from "../../Settings/Settings";
import { GroupSettingContext } from "./GroupSettingWrapper";
import { useTranslation } from "react-i18next";

const permissionToggles = [
  ["realname_required", "realname.permRequired", "realname.permRequiredHint"],
  ["realname_share", "realname.permShare", "realname.permShareHint"],
  ["realname_share_download", "realname.permShareDownload", "realname.permShareDownloadHint"],
  ["realname_direct_link", "realname.permDirectLink", "realname.permDirectLinkHint"],
  ["realname_upload", "realname.permUpload", "realname.permUploadHint"],
  ["realname_download", "realname.permDownload", "realname.permDownloadHint"],
  ["realname_webdav", "realname.permWebdav", "realname.permWebdavHint"],
  // FTP sits next to WebDAV: the backend already enforces realname_ftp in
  // pkg/ftp/driver.go and middleware/auth.go, but the toggle was missing here,
  // so the permission could only be flipped by editing the bitmask directly.
  ["realname_ftp", "realname.permFtp", "realname.permFtpHint"],
  // MCP joins FTP here for the same reason: pkg/mcp enforces realname_mcp on the
  // agent endpoint, but without a toggle the bit could only be set by editing the
  // group's permission bitmask by hand.
  ["realname_mcp", "realname.permMcp", "realname.permMcpHint"],
  ["realname_remote_download", "realname.permRemoteDownload", "realname.permRemoteDownloadHint"],
] as const;

// datetime-local needs "YYYY-MM-DDTHH:mm" in local time while the setting is
// stored as RFC3339 (UTC), so the two helpers convert between them.
const toLocalInput = (raw?: string) => {
  if (!raw) {
    return "";
  }
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) {
    return "";
  }
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
};

const toRFC3339 = (value: string) => {
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? "" : d.toISOString();
};

const RealnameSection = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const { values, setGroup } = useContext(GroupSettingContext);
  const [templates, setTemplates] = useState<RealnameTemplate[]>([]);
  const [groups, setGroups] = useState<GroupEnt[]>([]);

  useEffect(() => {
    dispatch(listRealnameTemplates())
      .then((resp) => setTemplates(resp ?? []))
      .catch(() => undefined);
  }, [dispatch]);

  useEffect(() => {
    dispatch(
      getGroupList({
        page: 1,
        page_size: 1000,
        order_by: "id",
        order_direction: "asc",
      }),
    )
      .then((resp) => setGroups(resp?.groups ?? []))
      .catch(() => undefined);
  }, [dispatch]);

  const updateSettings = useCallback(
    (patch: Partial<GroupSetting>) => {
      setGroup((prev: GroupEnt) => ({
        ...prev,
        settings: { ...prev.settings, ...patch },
      }));
    },
    [setGroup],
  );

  const onTemplateChange = useCallback(
    (templateID: number) => {
      updateSettings({ realname_template_id: templateID });
    },
    [updateSettings],
  );

  const onPermissionChange = useCallback(
    (permission: number) => (e: React.ChangeEvent<HTMLInputElement>) => {
      setGroup((prev: GroupEnt) => ({
        ...prev,
        permissions: new Boolset(prev.permissions).set(permission, e.target.checked).toString(),
      }));
    },
    [setGroup],
  );

  const enabled = (permission: number) => new Boolset(values.permissions ?? "").enabled(permission);
  const templateID = values.settings?.realname_template_id ?? 0;
  const legacyExempt = !!values.settings?.realname_legacy_exempt;
  const upgradeGroupID = values.settings?.realname_upgrade_group_id ?? 0;

  return (
    <SettingSection>
      <Typography variant="h6" gutterBottom>
        {t("realname.sectionTitle")}
      </Typography>
      <SettingSectionContent>
        <SettingForm lgWidth={5}>
          <FormControl fullWidth>
            <TextField
              select
              size="small"
              label={t("realname.templateLabel")}
              value={templateID}
              onChange={(e) => onTemplateChange(Number(e.target.value))}
            >
              <MenuItem value={0}>{t("realname.noTemplate")}</MenuItem>
              {templates
                // Keep the bound template even when it was disabled: filtering it
                // out made the select render empty and hid the broken binding.
                .filter((tpl) => tpl.enabled || tpl.id === templateID)
                .map((tpl) => (
                  <MenuItem key={tpl.id} value={tpl.id}>
                    {tpl.enabled ? tpl.name : `${tpl.name} · ${t("realname.disabledTag")}`}
                  </MenuItem>
                ))}
            </TextField>
            <NoMarginHelperText>
              {t("realname.templateHint")}
            </NoMarginHelperText>
          </FormControl>
        </SettingForm>

        <SettingForm lgWidth={5}>
          <FormControl fullWidth>
            <FormControlLabel
              control={
                <Switch
                  checked={legacyExempt}
                  onChange={(e) => {
                    // 关闭父开关时同步清掉 WebDAV 子开关，避免留下“豁免已关
                    // 但 WebDAV 仍被放行”的隐性状态。
                    updateSettings(
                      e.target.checked
                        ? { realname_legacy_exempt: true }
                        : { realname_legacy_exempt: false, realname_legacy_webdav: false },
                    );
                  }}
                  disabled={templateID === 0}
                />
              }
              label={t("realname.legacyExempt")}
            />
            <NoMarginHelperText>{t("realname.legacyExemptHint")}</NoMarginHelperText>
          </FormControl>
        </SettingForm>

        {legacyExempt && (
          <>
            <SettingForm lgWidth={5}>
              <FormControl fullWidth>
                <TextField
                  size="small"
                  type="datetime-local"
                  label={t("realname.legacyCutoff")}
                  value={toLocalInput(values.settings?.realname_legacy_cutoff)}
                  onChange={(e) => updateSettings({ realname_legacy_cutoff: toRFC3339(e.target.value) })}
                  InputLabelProps={{ shrink: true }}
                />
                <NoMarginHelperText>{t("realname.legacyCutoffHint")}</NoMarginHelperText>
              </FormControl>
            </SettingForm>

            <SettingForm lgWidth={5}>
              <FormControl fullWidth>
                <FormControlLabel
                  control={
                    <Switch
                      checked={!!values.settings?.realname_legacy_webdav}
                      onChange={(e) => updateSettings({ realname_legacy_webdav: e.target.checked })}
                    />
                  }
                  label={t("realname.legacyWebdav")}
                />
                <NoMarginHelperText>{t("realname.legacyWebdavHint")}</NoMarginHelperText>
              </FormControl>
            </SettingForm>
          </>
        )}

        <SettingForm lgWidth={5}>
          <FormControl fullWidth>
            <TextField
              select
              size="small"
              label={t("realname.upgradeGroup")}
              value={upgradeGroupID}
              disabled={templateID === 0}
              onChange={(e) => updateSettings({ realname_upgrade_group_id: Number(e.target.value) })}
            >
              <MenuItem value={0}>{t("realname.noUpgrade")}</MenuItem>
              {groups
                .filter(
                  (g) =>
                    g.id !== values.id &&
                    !new Boolset(g.permissions ?? "").enabled(GroupPermission.is_anonymous) &&
                    !new Boolset(g.permissions ?? "").enabled(GroupPermission.is_admin),
                )
                .map((g) => (
                  <MenuItem key={g.id} value={g.id}>
                    {g.name}
                  </MenuItem>
                ))}
            </TextField>
            <NoMarginHelperText>{t("realname.upgradeGroupHint")}</NoMarginHelperText>
          </FormControl>
        </SettingForm>

        {upgradeGroupID > 0 && (
          <SettingForm lgWidth={5}>
            <FormControl fullWidth>
              <FormControlLabel
                control={
                  <Switch
                    checked={!!values.settings?.realname_upgrade_paid_only}
                    onChange={(e) =>
                      updateSettings({ realname_upgrade_paid_only: e.target.checked })
                    }
                  />
                }
                label={t("realname.upgradePaidOnly")}
              />
              <NoMarginHelperText>{t("realname.upgradePaidOnlyHint")}</NoMarginHelperText>
            </FormControl>
          </SettingForm>
        )}

        {permissionToggles.map(([key, label, description]) => (
          <SettingForm key={key} lgWidth={5}>
            <FormControl fullWidth>
              <FormControlLabel
                control={
                  <Switch
                    checked={enabled(GroupPermission[key])}
                    onChange={onPermissionChange(GroupPermission[key])}
                    disabled={templateID === 0 && key === "realname_required"}
                  />
                }
                label={t(label)}
              />
              <NoMarginHelperText>{t(description)}</NoMarginHelperText>
            </FormControl>
          </SettingForm>
        ))}
      </SettingSectionContent>
    </SettingSection>
  );
};

export default RealnameSection;