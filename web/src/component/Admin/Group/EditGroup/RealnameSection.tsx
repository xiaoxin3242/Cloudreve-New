import { FormControl, FormControlLabel, MenuItem, Switch, TextField, Typography } from "@mui/material";
import { useCallback, useContext, useEffect, useState } from "react";
import { GroupEnt } from "../../../../api/dashboard";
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
  ["realname_remote_download", "realname.permRemoteDownload", "realname.permRemoteDownloadHint"],
] as const;

const RealnameSection = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("dashboard");
  const { values, setGroup } = useContext(GroupSettingContext);
  const [templates, setTemplates] = useState<RealnameTemplate[]>([]);

  useEffect(() => {
    dispatch(listRealnameTemplates())
      .then((resp) => setTemplates(resp ?? []))
      .catch(() => undefined);
  }, [dispatch]);

  const onTemplateChange = useCallback(
    (templateID: number) => {
      setGroup((prev: GroupEnt) => ({
        ...prev,
        settings: {
          ...prev.settings,
          realname_template_id: templateID,
        },
      }));
    },
    [setGroup],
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
                .filter((tpl) => tpl.enabled)
                .map((tpl) => (
                  <MenuItem key={tpl.id} value={tpl.id}>
                    {tpl.name}
                  </MenuItem>
                ))}
            </TextField>
            <NoMarginHelperText>
              {t("realname.templateHint")}
            </NoMarginHelperText>
          </FormControl>
        </SettingForm>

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