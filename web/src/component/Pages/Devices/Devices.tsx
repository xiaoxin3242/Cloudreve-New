import PageHeader, { PageTabQuery } from "../PageHeader.tsx";
import { Button, Container, Grow } from "@mui/material";
import * as React from "react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router-dom";
import ResponsiveTabs from "../../Common/ResponsiveTabs.tsx";
import DavAccountList from "./DavAccountList.tsx";
import Add from "../../Icons/Add.tsx";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import { loadSiteConfig } from "../../../redux/thunks/site.ts";
import Nothing from "../../Common/Nothing.tsx";
import SessionManager from "../../../session";
import Boolset from "../../../util/boolset.ts";
import { GroupPermission } from "../../../api/user.ts";
import AppPromotion from "./AppPromotion.tsx";
import DesktopAppPromotion from "./DesktopAppPromotion.tsx";
import PageContainer from "../PageContainer.tsx";
import DavGatewayNodesCard from "./DavGatewayNodesCard.tsx";
import McpConnect from "./McpConnect.tsx";
import { getUserMe } from "../../../api/api.ts";

export enum DevicePageTab {
  Dav = "dav",
  Ftp = "ftp",
  Mcp = "mcp",
  App = "app",
  DesktopApp = "desktop",
}

const Devices = () => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const [searchParams, setSearchParams] = useSearchParams();
  const [creatAccountDialog, setCreateAccountDialog] = useState(false);
  const appPromotion = useAppSelector((state) => state.siteConfig.app.config?.app_promotion);
  const desktopAppPromotion = useAppSelector((state) => state.siteConfig.app.config?.desktop_app_promotion);

  // Group permissions are snapshotted into the login session at sign-in time and
  // persisted in localStorage, so switching a group's WebDAV/FTP access off does
  // not reach clients that are already signed in: their stored session still
  // carries the old permission bits and the tab stays visible. The backend does
  // reject those clients on connect, but showing a tab that cannot work is
  // worse than not showing it. Pull the user once on mount and fold the fresh
  // group back into the session so the tabs below recompute.
  const [permissionTick, setPermissionTick] = useState(0);
  useEffect(() => {
    const session = SessionManager.currentLoginOrNull();
    if (!session?.user?.id) {
      return;
    }
    dispatch(getUserMe())
      .then((u) => {
        SessionManager.updateUserIfExist(u);
        // The memoized flags read the session directly, so they need a reason
        // to re-evaluate after the stored user is replaced.
        setPermissionTick((v) => v + 1);
      })
      .catch(() => undefined);
  }, [dispatch]);

  const webDavEnabled = useMemo(() => {
    const user = SessionManager.currentLoginOrNull();
    let enabled = false;
    if (user && user.user.group?.permission) {
      const bs = new Boolset(user.user.group.permission);
      enabled = bs.enabled(GroupPermission.webdav);
    }

    return enabled;
  }, [permissionTick]);

  const ftpEnabled = useMemo(() => {
    const user = SessionManager.currentLoginOrNull();
    let enabled = false;
    if (user && user.user.group?.permission) {
      const bs = new Boolset(user.user.group.permission);
      enabled = bs.enabled(GroupPermission.ftp);
    }

    return enabled;
  }, [permissionTick]);

  // MCP is a per-group switch. When the bit is clear the tab is not added to the
  // list at all, so the page shows no trace of the feature — not a disabled tab,
  // not an empty panel, nothing. The backend independently refuses the endpoint,
  // so this is presentation only.
  const mcpEnabled = useMemo(() => {
    const user = SessionManager.currentLoginOrNull();
    let enabled = false;
    if (user && user.user.group?.permission) {
      const bs = new Boolset(user.user.group.permission);
      enabled = bs.enabled(GroupPermission.mcp);
    }

    return enabled;
  }, [permissionTick]);

  const tabs = useMemo(() => {
    const res = [];
    if (webDavEnabled) {
      res.push({
        label: t("application:setting.webdavAccounts"),
        value: DevicePageTab.Dav,
      });
    }
    if (ftpEnabled) {
      res.push({
        label: t("application:setting.ftpAccounts"),
        value: DevicePageTab.Ftp,
      });
    }
    if (mcpEnabled) {
      res.push({
        label: t("application:setting.mcpAgents"),
        value: DevicePageTab.Mcp,
      });
    }
    if (appPromotion) {
      res.push({
        label: t("application:setting.iOSApp"),
        value: DevicePageTab.App,
      });
    }
    if (desktopAppPromotion) {
      res.push({
        label: t("application:setting.desktopApp"),
        value: DevicePageTab.DesktopApp,
      });
    }
    return res;
  }, [webDavEnabled, ftpEnabled, mcpEnabled, appPromotion, desktopAppPromotion]);

  const [tab, setTab] = useState(
    searchParams.get(PageTabQuery) ??
      (webDavEnabled
        ? DevicePageTab.Dav
        : ftpEnabled
          ? DevicePageTab.Ftp
          : mcpEnabled
            ? DevicePageTab.Mcp
            : DevicePageTab.App),
  );

  useEffect(() => {
    dispatch(loadSiteConfig("app"));
  }, []);

  // A tab can disappear while it is selected — the permission fetch above may
  // report that the group lost FTP access after this page already rendered it,
  // or the user followed a bookmarked ?tab=ftp. Fall back to the first tab that
  // still exists so the page cannot render an empty body.
  useEffect(() => {
    if (tabs.some((x) => x.value === tab)) {
      return;
    }
    if (tabs.length > 0) {
      setTab(tabs[0].value as DevicePageTab);
    }
  }, [tabs, tab]);

  return (
    <PageContainer>
      <Container maxWidth="lg">
        <PageHeader
          secondaryAction={
            // The MCP tab reuses the same header button so both tabs create
            // through one visible entry point, matching the WebDAV layout.
            <Grow in={tab == DevicePageTab.Dav || tab == DevicePageTab.Ftp || (tab == DevicePageTab.Mcp && mcpEnabled)}>
              <Button variant={"contained"} startIcon={<Add />} onClick={() => setCreateAccountDialog(true)}>
                {t(tab == DevicePageTab.Mcp ? "setting.createNewToken" : "setting.createNewAccount")}
              </Button>
            </Grow>
          }
          title={t("application:navbar.connect")}
        />
        <ResponsiveTabs
          value={tab}
          onChange={(_e, newValue) => {
            // The create dialog is shared by the Dav/Ftp/Mcp tabs. Leaving it
            // open across a tab switch meant the flag stayed true while its
            // owner unmounted, so switching back re-opened the dialog out of
            // nowhere. Close it as part of the switch instead.
            setCreateAccountDialog(false);
            setTab(newValue);
          }}
          tabs={tabs}
        />
        {tab == DevicePageTab.Dav && webDavEnabled && (
          <>
            <DavGatewayNodesCard />
            <DavAccountList
              protocol="webdav"
              creatAccountDialog={creatAccountDialog}
              setCreateAccountDialog={setCreateAccountDialog}
            />
          </>
        )}
        {tab == DevicePageTab.Ftp && ftpEnabled && (
          <DavAccountList
            protocol="ftp"
            creatAccountDialog={creatAccountDialog}
            setCreateAccountDialog={setCreateAccountDialog}
          />
        )}
        {tab == DevicePageTab.Mcp && mcpEnabled && (
          <McpConnect createDialog={creatAccountDialog} setCreateDialog={setCreateAccountDialog} />
        )}
        {tab == DevicePageTab.App && appPromotion && <AppPromotion />}
        {tab == DevicePageTab.DesktopApp && desktopAppPromotion && <DesktopAppPromotion />}

        {!webDavEnabled && !ftpEnabled && !mcpEnabled && !appPromotion && !desktopAppPromotion && (
          <Nothing primary={t("setting.deviceNothing")} />
        )}
      </Container>
    </PageContainer>
  );
};

export default Devices;
