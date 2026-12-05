import { FormControl, Typography } from "@mui/material";
import { useContext } from "react";
import { useTranslation } from "react-i18next";
import type { HelpDocTopic } from "../../../../util/helpDocs.ts";
import { defaultHelpDocs } from "../../../../util/helpDocs.ts";
import { DenseFilledTextField } from "../../../Common/StyledComponents.tsx";
import SettingForm from "../../../Pages/Setting/SettingForm.tsx";
import { NoMarginHelperText, SettingSection, SettingSectionContent } from "../Settings.tsx";
import { SettingContext } from "../SettingWrapper.tsx";

/**
 * One row per in-app "learn more" link.
 *
 * These used to be hardcoded https://docs.cloudreve.org/... at each call site,
 * which sent every self-hosted instance's admins to upstream's guide. They are
 * listed individually rather than as one global URL because each points at a
 * different page (search, encryption, WOPI, …) and an operator replacing the
 * docs site rarely wants all thirteen to land on the same place.
 *
 * The stored value is the override only; leaving a field blank keeps the
 * upstream default for that topic. That is why the field's helper text shows
 * the effective fallback — an empty box does not mean "broken link".
 */
const TOPICS: { topic: HelpDocTopic; labelKey: string }[] = [
  { topic: "gateway", labelKey: "settings.helpDocGateway" },
  { topic: "mcp", labelKey: "settings.helpDocMcp" },
  { topic: "fulltext_search", labelKey: "settings.helpDocFullTextSearch" },
  { topic: "file_encryption", labelKey: "settings.helpDocFileEncryption" },
  { topic: "master_key", labelKey: "settings.helpDocMasterKey" },
  { topic: "wopi", labelKey: "settings.helpDocWopi" },
  { topic: "remote_download", labelKey: "settings.helpDocRemoteDownload" },
  { topic: "slave_node", labelKey: "settings.helpDocSlaveNode" },
  { topic: "thumbnails", labelKey: "settings.helpDocThumbnails" },
  { topic: "media_meta", labelKey: "settings.helpDocMediaMeta" },
  { topic: "oidc", labelKey: "settings.helpDocOidc" },
  { topic: "custom_payment", labelKey: "settings.helpDocCustomPayment" },
  { topic: "storage_compare", labelKey: "settings.helpDocStorageCompare" },
];

const HelpDocsSection = () => {
  const { t } = useTranslation("dashboard");
  const { setSettings, values } = useContext(SettingContext);

  return (
    <SettingSection>
      <Typography variant="h6" gutterBottom>
        {t("settings.helpDocs")}
      </Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
        {t("settings.helpDocsDes")}
      </Typography>
      <SettingSectionContent>
        {TOPICS.map(({ topic, labelKey }) => {
          const settingKey = `help_docs_${topic}`;
          return (
            <SettingForm key={topic} title={t(labelKey)} lgWidth={5}>
              <FormControl fullWidth>
                <DenseFilledTextField
                  fullWidth
                  onChange={(e) => setSettings({ [settingKey]: e.target.value })}
                  value={values[settingKey] ?? ""}
                  placeholder={defaultHelpDocs[topic]}
                />
                <NoMarginHelperText>
                  {t("settings.helpDocsFieldDes", { fallback: defaultHelpDocs[topic] })}
                </NoMarginHelperText>
              </FormControl>
            </SettingForm>
          );
        })}
      </SettingSectionContent>
    </SettingSection>
  );
};

export default HelpDocsSection;
