import { Box, IconButton, Tooltip, Typography } from "@mui/material";
import ArrowClockwiseFilled from "../Icons/ArrowClockwiseFilled.tsx";
import { useTranslation } from "react-i18next";
import PageTitle from "../../router/PageTitle.tsx";

export const PageTabQuery = "tab";

export interface PageHeaderProps {
  title: string;
  loading?: boolean;
  onRefresh?: () => void;
  skipChangingDocumentTitle?: boolean;
  secondaryAction?: React.ReactNode;
}

const PageHeader = ({ title, secondaryAction, onRefresh, loading, skipChangingDocumentTitle }: PageHeaderProps) => {
  const { t } = useTranslation();
  return (
    <Box sx={{ mb: 4 }}>
      {/* flexWrap: the title and the secondary action are both intrinsic-width
          (an h4 heading and a nowrap button). On a phone, or with a long
          localized title such as the German "Verbundene Geräte und Konten",
          they cannot both fit on one line and the button used to be pushed
          ~62px past the container edge. Wrapping drops the action to its own
          line instead of overflowing. */}
      <Box sx={{ display: "flex", alignItems: "center", flexWrap: "wrap", gap: 1 }}>
        <Typography variant={"h4"} fontWeight={600} sx={{ minWidth: 0, wordBreak: "break-word" }}>
          {title}
        </Typography>
        {!skipChangingDocumentTitle && <PageTitle title={title} />}
        {onRefresh && (
          <Tooltip title={t("application:fileManager.refresh")}>
            {/* No ml here: the row's `gap` already spaces the refresh button
                away from the title, and keeping both double-spaced it. */}
            <IconButton onClick={onRefresh} disabled={loading}>
              <ArrowClockwiseFilled />
            </IconButton>
          </Tooltip>
        )}
        <Box sx={{ flexGrow: 1 }} />
        {secondaryAction && secondaryAction}
      </Box>
    </Box>
  );
};

export default PageHeader;
