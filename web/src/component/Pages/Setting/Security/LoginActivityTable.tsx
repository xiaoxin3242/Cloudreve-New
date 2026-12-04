import { Icon } from "@iconify/react";
import {
  Box,
  Chip,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from "@mui/material";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { UserSettings } from "../../../../api/user";
import { useAppSelector } from "../../../../redux/hooks";
import TimeBadge from "../../../Common/TimeBadge";
import Password from "../../../Icons/Password";
import PersonPasskey from "../../../Icons/PersonPasskey";
import PhoneLaptopOutlined from "../../../Icons/PhoneLaptopOutlined";
import SSO from "../../../Icons/SSO";

interface LoginActivityTableProps {
  settings: UserSettings;
}

const LoginActivityTable = ({ settings }: LoginActivityTableProps) => {
  const { t } = useTranslation();
  const loginProviders = useAppSelector((s) => s.siteConfig.login.config.login_providers ?? []);

  const columns = useMemo(
    () => [
      t("setting.loginWith"),
      t("setting.result"),
      t("setting.device"),
      t("setting.ip"),
      t("setting.time"),
    ],
    [t],
  );

  const renderLoginWith = (activity: NonNullable<UserSettings["login_activity"]>[number]) => {
    if (activity.webdav) {
      return (
        <>
          <PhoneLaptopOutlined fontSize="small" />
          {t("modals.webdav")}
        </>
      );
    }

    if (activity.login_with === "passkey") {
      return (
        <>
          <PersonPasskey fontSize="small" />
          {t("setting.loginWithPasskey", { name: activity.passkey })}
        </>
      );
    }

    if (activity.login_with === "openid") {
      const provider = loginProviders.find((item) => item.id === activity.open_id_provider);
      if (!provider) {
        return null;
      }
      return (
        <>
          {provider.icon ? <Icon icon={provider.icon} style={{ fontSize: 20 }} /> : <SSO fontSize="small" />}
          {t(provider.name)}
        </>
      );
    }

    return (
      <>
        <Password fontSize="small" />
        {t("login.password")}
      </>
    );
  };

  // Explicit column widths. tableLayout:"fixed" divides the table width evenly
  // between columns that declare none, which at minWidth 560 gave every column
  // 112px — not enough for the browser/os/device string, so it was ellipsized to
  // nothing while the 4-character result column kept its wasted share.
  //
  // The device column is deliberately left widthless so it absorbs whatever is
  // left over: it is the only column whose content length varies wildly (UA
  // strings), and it already ellipsizes with a title tooltip. The others hold
  // predictable content (a chip, an IPv4, a timestamp) and get fixed widths
  // sized to their longest realistic value so they never wrap to a second line.
  const columnWidths = useMemo<(string | number | undefined)[]>(
    () => [150, 100, undefined, 160, 170],
    [],
  );

  return (
    <TableContainer sx={{ mt: 1, overflowX: "auto" }}>
      {/* tableLayout: fixed + NoWrap keeps the browser/os/device string (its
          length is whatever the UA parser produced) from stretching the table
          and raising every row's height. minWidth lets a phone scroll instead
          of squeezing the columns to unreadable widths. */}
      <Table size="small" sx={{ width: "100%", minWidth: 720, tableLayout: "fixed" }}>
        <TableHead>
          <TableRow>
            {columns.map((column, index) => (
              <TableCell key={column} sx={{ whiteSpace: "nowrap", width: columnWidths[index] }}>
                {column}
              </TableCell>
            ))}
          </TableRow>
        </TableHead>
        <TableBody>
          {settings.login_activity?.map((activity, index) => (
            <TableRow key={index} hover>
              <TableCell sx={{ whiteSpace: "nowrap" }}>
                <Box sx={{ display: "flex", alignItems: "center", gap: 1 }}>{renderLoginWith(activity)}</Box>
              </TableCell>
              <TableCell sx={{ whiteSpace: "nowrap" }}>
                <Chip
                  color={activity.success ? "success" : "error"}
                  size="small"
                  label={t(`setting.${activity.success ? "success" : "failed"}`)}
                />
              </TableCell>
              <TableCell sx={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                <Typography
                  variant="body2"
                  noWrap
                  title={`${activity.browser ?? ""} - ${activity.os ?? ""} - ${activity.device ?? ""}`}
                >
                  {`${activity.browser ?? ""} - ${activity.os ?? ""} - ${activity.device ?? ""}`}
                </Typography>
              </TableCell>
              <TableCell sx={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                <Typography variant="body2" fontFamily="monospace" noWrap title={activity.ip}>
                  {activity.ip}
                </Typography>
              </TableCell>
              <TableCell sx={{ whiteSpace: "nowrap" }}>
                <TimeBadge datetime={activity.created_at} variant="inherit" />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {!settings.login_activity?.length && (
        <Box sx={{ p: 1, width: "100%", textAlign: "center" }}>
          <Typography variant="caption" color="text.secondary">
            {t("application:setting.listEmpty")}
          </Typography>
        </Box>
      )}
    </TableContainer>
  );
};

export default LoginActivityTable;
