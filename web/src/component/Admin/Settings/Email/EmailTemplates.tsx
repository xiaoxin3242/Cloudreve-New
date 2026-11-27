import { ExpandMoreRounded } from "@mui/icons-material";
import { Box, Typography } from "@mui/material";
import AccordionDetails from "@mui/material/AccordionDetails";
import React, { useContext } from "react";
import { useTranslation } from "react-i18next";
import SettingForm from "../../../Pages/Setting/SettingForm.tsx";
import { MagicVar } from "../../Common/MagicVarDialog.tsx";
import { SettingContext } from "../SettingWrapper.tsx";
import { SettingSection, SettingSectionContent } from "../Settings.tsx";
import { AccordionSummary, StyledAccordion } from "../UserSession/SSOSettings.tsx";
import EmailTemplateEditor from "./EmailTemplateEditor.tsx";
const commonMagicVars: MagicVar[] = [
  {
    value: "settings.mainTitle",
    name: "{{ .CommonContext.SiteBasic.Name }}",
    example: "Cloudreve",
  },
  {
    value: "settings.siteDescription",
    name: "{{ .CommonContext.SiteBasic.Description }}",
    example: "Another Cloudreve instance",
  },
  {
    value: "settings.siteID",
    name: "{{ .CommonContext.SiteBasic.ID }}",
    example: "123e4567-e89b-12d3-a456-426614174000",
  },
  {
    value: "settings.logo",
    name: "{{ .CommonContext.Logo.Normal }}",
    example: "https://cloudreve.org/logo.svg",
  },
  {
    value: "settings.logo",
    name: "{{ .CommonContext.Logo.Light }}",
    example: "https://cloudreve.org/logo_light.svg",
  },
  {
    value: "settings.siteURL",
    name: "{{ .CommonContext.SiteUrl }}",
    example: "https://cloudreve.org",
  },
];

const userMagicVars: MagicVar[] = [
  {
    value: "policy.magicVar.uid",
    name: "{{ .User.ID }}",
    example: "2534",
  },
  {
    value: "application:login.email",
    name: "{{ .User.Email }}",
    example: "example@cloudreve.org",
  },
  {
    value: "application:setting.nickname",
    name: "{{ .User.Nick }}",
    example: "Aaron Liu",
  },
  {
    value: "user.usedStorage",
    name: "{{ .User.Storage }}",
    example: "123221000",
  },
];

const EmailTemplates: React.FC = () => {
  const { t } = useTranslation("dashboard");
  const { setSettings, values } = useContext(SettingContext);
  // Template setting keys
  const templateSettings = [
    {
      key: "mail_receipt_template",
      title: "receiptEmailTemplate",
      description: "receiptEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        { value: "vas.paymentId", name: "{{ .Payment.ID }}", example: "123" },
        { value: "vas.orderNumber", name: "{{ .Payment.TradeNo }}", example: "202406061234" },
        { value: "settings.orderTitle", name: "{{ .Payment.Name }}", example: "Storage Plan" },
        { value: "settings.currencyUnit", name: "{{ .Payment.PriceOneUnit }}", example: "1000" },
        { value: "settings.currencySymbol", name: "{{ .Payment.PriceMark }}", example: "¥" },
        { value: "settings.currencyCode", name: "{{ .Payment.PriceID }}", example: "price_123" },
        { value: "vas.price", name: "{{ .Payment.PriceUnit }}", example: "100" },
        { value: "giftCodes.giftCodeQuantity", name: "{{ .Payment.Qyt }}", example: "1" },
      ],
    },
    {
      key: "mail_activation_template",
      title: "activationEmailTemplate",
      description: "activationEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        {
          value: "settings.activateUrl",
          name: "{{ .Url }}",
          example: "https://cloudreve.org/activate",
        },
      ],
    },
    {
      key: "mail_exceed_quota_template",
      title: "quotaExceededEmailTemplate",
      description: "quotaExceededEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        { value: "settings.exceedToleranceDays", name: "{{ .Days }}", example: "30" },
      ],
    },
    {
      key: "mail_reset_template",
      title: "resetPasswordEmailTemplate",
      description: "resetPasswordEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        {
          value: "settings.resetUrl",
          name: "{{ .Url }}",
          example: "https://cloudreve.org/reset",
        },
      ],
    },
    {
      key: "mail_refund_approved_template",
      title: "refundApprovedEmailTemplate",
      description: "refundApprovedEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        { value: "settings.paymentName", name: "{{ .Payment.Name }}", example: "Membership Plan" },
        { value: "settings.paymentTradeNo", name: "{{ .Payment.TradeNo }}", example: "p_20260101_abc" },
        { value: "settings.refundAmountFormatted", name: "{{ .Refund.AmountFormatted }}", example: "￥28.50" },
        { value: "settings.refundAmount", name: "{{ .Refund.Amount }}", example: "1275" },
        { value: "settings.refundReason", name: "{{ .Refund.Reason }}", example: "-" },
      ],
    },
    {
      key: "mail_refund_rejected_template",
      title: "refundRejectedEmailTemplate",
      description: "refundRejectedEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        { value: "settings.paymentName", name: "{{ .Payment.Name }}", example: "Membership Plan" },
        { value: "settings.paymentTradeNo", name: "{{ .Payment.TradeNo }}", example: "p_20260101_abc" },
        { value: "settings.refundReason", name: "{{ .Refund.Reason }}", example: "-" },
      ],
    },
    {
      key: "mail_audit_violation_template",
      title: "auditViolationEmailTemplate",
      description: "auditViolationEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        { value: "fileAudit.magicFileName", name: "{{ .FileName }}", example: "report.pdf" },
        { value: "fileAudit.magicFilePath", name: "{{ .FilePath }}", example: "/Docs/Reports" },
        { value: "fileAudit.magicReason", name: "{{ .Reason }}", example: "Copyright infringement" },
      ],
    },
    {
      key: "mail_audit_appeal_approved_template",
      title: "auditAppealApprovedEmailTemplate",
      description: "auditAppealApprovedEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        { value: "fileAudit.magicFileName", name: "{{ .FileName }}", example: "report.pdf" },
        { value: "fileAudit.magicFilePath", name: "{{ .FilePath }}", example: "/Docs/Reports" },
        { value: "fileAudit.magicNote", name: "{{ .Note }}", example: "Appeal accepted" },
      ],
    },
    {
      key: "mail_audit_appeal_rejected_template",
      title: "auditAppealRejectedEmailTemplate",
      description: "auditAppealRejectedEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        { value: "fileAudit.magicFileName", name: "{{ .FileName }}", example: "report.pdf" },
        { value: "fileAudit.magicFilePath", name: "{{ .FilePath }}", example: "/Docs/Reports" },
        { value: "fileAudit.magicNote", name: "{{ .Note }}", example: "Evidence insufficient" },
      ],
    },
    {
      key: "mail_promotion_apply_result_template",
      title: "promotionApplyResultEmailTemplate",
      description: "promotionApplyResultEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        { value: "promotion.mailResult", name: "{{ .Result }}", example: "approved" },
        { value: "promotion.mailNote", name: "{{ .Note }}", example: "-" },
      ],
    },
    {
      key: "mail_promotion_reward_template",
      title: "promotionRewardEmailTemplate",
      description: "promotionRewardEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        { value: "promotion.mailDetail", name: "{{ .Detail }}", example: "cash: 1200; days: 7" },
      ],
    },
    {
      key: "mail_promotion_withdrawal_result_template",
      title: "promotionWithdrawalResultEmailTemplate",
      description: "promotionWithdrawalResultEmailTemplateDes",
      magicVars: [
        ...commonMagicVars,
        ...userMagicVars,
        { value: "promotion.mailResult", name: "{{ .Result }}", example: "approved" },
        { value: "promotion.mailNote", name: "{{ .Note }}", example: "Paid via Alipay" },
      ],
    },
  ];

  return (
    <SettingSection>
      <Typography variant="h6" gutterBottom>
        {t("settings.emailTemplates")}
      </Typography>
      <SettingSectionContent>
        <Box>
          {templateSettings.map((template) => (
            <StyledAccordion
              disableGutters
              key={template.key}
              TransitionProps={{ unmountOnExit: true }}
            >
              <AccordionSummary expandIcon={<ExpandMoreRounded />}>
                <Typography>{t("settings." + template.title)}</Typography>
              </AccordionSummary>
              <AccordionDetails sx={{ display: "block" }}>
                <Typography variant="body2" color="textSecondary" sx={{ mb: 2 }}>
                  {t("settings." + template.description)}{" "}
                </Typography>
                <SettingForm noContainer lgWidth={12}>
                  <Box sx={{ width: "100%" }}>
                    <EmailTemplateEditor
                      magicVars={template.magicVars || []}
                      value={values[template.key] || "[]"}
                      onChange={(value) => setSettings({ [template.key]: value })}
                      templateType={template.key}
                    />
                  </Box>
                </SettingForm>
              </AccordionDetails>
            </StyledAccordion>
          ))}
        </Box>
      </SettingSectionContent>
    </SettingSection>
  );
};

export default EmailTemplates;
