import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { PaymentStatus, ProductType } from "../../../api/dashboard";

// Shared by the payment list rows and the order detail dialog so both render
// identical product/status labels.
export const usePaymentLabels = () => {
  const { t } = useTranslation("dashboard");
  return useMemo(
    () => ({
      product: {
        [ProductType.share_link]: t("application:modals.shareLink"),
        [ProductType.group]: t("application:setting.group"),
        [ProductType.storage]: t("application:vas.extendStorage"),
        [ProductType.points]: t("application:vas.points"),
        [ProductType.realname]: t("application:realname.title"),
      } as Record<number, string>,
      status: {
        [PaymentStatus.created]: t("application:vas.unpaid"),
        [PaymentStatus.paid]: t("application:vas.paid"),
        fulfilling: t("application:vas.fulfilling"),
        [PaymentStatus.fulfilled]: t("application:setting.finished"),
        [PaymentStatus.fulfill_failed]: t("application:vas.fulfillFailedStatus"),
        [PaymentStatus.canceled]: t("application:setting.canceled"),
        [PaymentStatus.refunded]: t("application:vas.refunded"),
      } as Record<string, string>,
    }),
    [t],
  );
};
