import { Icon as Iconify } from "@iconify/react";
import { Box, SvgIconProps, useTheme } from "@mui/material";
import SvgIcon from "@mui/material/SvgIcon/SvgIcon";
import { memo, useEffect, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { useLocation, useNavigate } from "react-router-dom";
import { useSnackbar } from "notistack";
import { getRealnameStatus } from "../../../api/realname.ts";
import { GroupPermission } from "../../../api/user.ts";
import { confirmOperation } from "../../../redux/thunks/dialog.ts";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks.ts";
import SessionManager, { SESSION_KEY } from "../../../session";
import { GroupBS } from "../../../session/utils.ts";
import BoxMultiple from "../../Icons/BoxMultiple.tsx";
import Broom from "../../Icons/Broom.tsx";
import BoxMultipleFilled from "../../Icons/BoxMultipleFilled.tsx";
import CloudDownload from "../../Icons/CloudDownload.tsx";
import CloudDownloadOutlined from "../../Icons/CloudDownloadOutlined.tsx";
import CubeSync from "../../Icons/CubeSync.tsx";
import CubeSyncFilled from "../../Icons/CubeSyncFilled.tsx";
import CubeTree from "../../Icons/CubeTree.tsx";
import CubeTreeFilled from "../../Icons/CubeTreeFilled.tsx";
import DataHistogram from "../../Icons/DataHistogram.tsx";
import DataHistogramFilled from "../../Icons/DataHistogramFilled.tsx";
import BranchForkLink from "../../Icons/BranchForkLink.tsx";
import Folder from "../../Icons/Folder.tsx";
import FolderOutlined from "../../Icons/FolderOutlined.tsx";
import HomeOutlined from "../../Icons/HomeOutlined.tsx";
import Payment from "../../Icons/Payment.tsx";
import PaymentFilled from "../../Icons/PaymentFilled.tsx";
import BuildingShop from "../../Icons/BuildingShop.tsx";
import BuildingShopFilled from "../../Icons/BuildingShopFilled.tsx";
import People from "../../Icons/People.tsx";
import PeopleFilled from "../../Icons/PeopleFilled.tsx";
import Person from "../../Icons/Person.tsx";
import PersonOutlined from "../../Icons/PersonOutlined.tsx";
import PhoneLaptop from "../../Icons/PhoneLaptop.tsx";
import PhoneLaptopOutlined from "../../Icons/PhoneLaptopOutlined.tsx";
import SendLogging from "../../Icons/SendLogging.tsx";
import SendLoggingFilled from "../../Icons/SendLoggingFilled.tsx";
import Server from "../../Icons/Server.tsx";
import ServerFilled from "../../Icons/ServerFilled.tsx";
import Setting from "../../Icons/Setting.tsx";
import SettingsOutlined from "../../Icons/SettingsOutlined.tsx";
import ShareAndroid from "../../Icons/ShareAndroid.tsx";
import ShareOutlined from "../../Icons/ShareOutlined.tsx";
import ShieldLock from "../../Icons/ShieldLock.tsx";
import ShieldLockFilled from "../../Icons/ShieldLockFilled.tsx";
import Storage from "../../Icons/Storage.tsx";
import StorageOutlined from "../../Icons/StorageOutlined.tsx";
import Warning from "../../Icons/Warning.tsx";
import WarningOutlined from "../../Icons/WarningOutlined.tsx";
import WrenchSettings from "../../Icons/WrenchSettings.tsx";
import NavIconTransition from "./NavIconTransition.tsx";
import SideNavItem from "./SideNavItem.tsx";

export interface NavigationItem {
  label: string;
  icon?: ((props: SvgIconProps) => JSX.Element)[] | (typeof SvgIcon)[];
  iconifyName?: string;
  path: string;
  /** When set, clicking runs this instead of navigating to path. */
  onClick?: () => void;
}

let NavigationItems: NavigationItem[];
NavigationItems = [
  {
    label: "navbar.myShare",
    icon: [ShareAndroid, ShareOutlined],
    path: "/shares",
  },
];

const ShortLinkNavigationItem: NavigationItem = {
  label: "navbar.myShortLinks",
  icon: [BranchForkLink, BranchForkLink],
  path: "/shortlink",
};

const ConnectNavigationItem: NavigationItem = {
  label: "navbar.connect",
  icon: [PhoneLaptop, PhoneLaptopOutlined],
  path: "/connect",
};

const TaskNavigationItem: NavigationItem = {
  label: "navbar.taskQueue",
  icon: [CubeSyncFilled, CubeSync],
  path: "/tasks",
};

const RemoteDownloadNavigationItem: NavigationItem = {
  label: "navbar.remoteDownload",
  icon: [CloudDownload, CloudDownloadOutlined],
  path: "/downloads",
};

const ShopNavigationItem: NavigationItem = {
  label: "navbar.shop",
  icon: [BuildingShopFilled, BuildingShop],
  path: "/shop",
};

const RealnameNavigationItem: NavigationItem = {
  label: "realname.title",
  icon: [Person, PersonOutlined],
  path: "/realname",
};

const PromotionNavigationItem: NavigationItem = {
  label: "promotion.title",
  icon: [People, People],
  path: "/promotion",
};

// Action entry, not a route: the path is only there to satisfy the item shape
// and is chosen so the "active" highlighting can never match a real page.
const ClearCacheNavigationItem: NavigationItem = {
  label: "navbar.clearCache",
  icon: [Broom, Broom],
  path: "/__clear_browser_cache",
};

export const SideNavItemComponent = ({ item }: { item: NavigationItem }) => {
  const { t } = useTranslation("application");
  const navigate = useNavigate();
  const location = useLocation();
  const theme = useTheme();
  const active = useMemo(() => {
    return location.pathname == item.path || location.pathname.startsWith(item.path + "/");
  }, [location.pathname, item.path]);
  return (
    <>
      <SideNavItem
        key={item.label}
        onClick={() =>
          item.onClick ? item.onClick() : item.iconifyName ? window.open(item.path, "_blank") : navigate(item.path)
        }
        label={t(item.label)}
        active={active}
        icon={
          !item.icon ? (
            <Box
              sx={{
                width: 20,
                height: 20,
              }}
            >
              <Iconify
                icon={item.iconifyName ?? ""}
                height={20}
                style={{
                  color: theme.palette.action.active,
                }}
              />
            </Box>
          ) : (
            <NavIconTransition
              sx={{ px: 0, py: 0, pr: "14px", height: "20px" }}
              iconProps={{ fontSize: "small", color: "action" }}
              fileIcon={item.icon}
              active={active}
            />
          )
        }
      />
    </>
  );
};

let AdminNavigationItems: NavigationItem[];
AdminNavigationItems = [
  {
    label: "dashboard:nav.summary",
    icon: [DataHistogramFilled, DataHistogram],
    path: "/admin/home",
  },
  {
    label: "dashboard:nav.settings",
    icon: [Setting, SettingsOutlined],
    path: "/admin/settings",
  },
  {
    label: "dashboard:nav.fileSystem",
    icon: [CubeTreeFilled, CubeTree],
    path: "/admin/filesystem",
  },
  {
    label: "dashboard:nav.storagePolicy",
    icon: [Storage, StorageOutlined],
    path: "/admin/policy",
  },
  {
    label: "dashboard:nav.nodes",
    icon: [ServerFilled, Server],
    path: "/admin/node",
  },
  {
    label: "dashboard:nav.groups",
    icon: [PeopleFilled, People],
    path: "/admin/group",
  },
  {
    label: "dashboard:nav.users",
    icon: [Person, PersonOutlined],
    path: "/admin/user",
  },
  {
    label: "dashboard:nav.realname",
    icon: [ShieldLockFilled, ShieldLock],
    path: "/admin/realname",
  },
  {
    label: "dashboard:nav.diagnostics",
    icon: [DataHistogramFilled, DataHistogram],
    path: "/admin/diagnostics",
  },
  {
    label: "dashboard:nav.shortlink",
    icon: [BranchForkLink, BranchForkLink],
    path: "/admin/shortlink",
  },
  {
    label: "dashboard:nav.files",
    icon: [Folder, FolderOutlined],
    path: "/admin/file",
  },
  {
    label: "dashboard:nav.fileAudit",
    icon: [Warning, WarningOutlined],
    path: "/admin/file-audit",
  },
  {
    label: "dashboard:nav.promotion",
    icon: [People, People],
    path: "/admin/promotion",
  },
  {
    label: "dashboard:nav.entities",
    icon: [BoxMultipleFilled, BoxMultiple],
    path: "/admin/blob",
  },
  {
    label: "dashboard:nav.shares",
    icon: [ShareAndroid, ShareOutlined],
    path: "/admin/share",
  },
  {
    label: "dashboard:nav.tasks",
    icon: [CubeSyncFilled, CubeSync],
    path: "/admin/task",
  },
  {
    label: "dashboard:vas.orders",
    icon: [PaymentFilled, Payment],
    path: "/admin/payment",
  },
  {
    label: "dashboard:nav.events",
    icon: [SendLoggingFilled, SendLogging],
    path: "/admin/event",
  },
  {
    label: "dashboard:nav.abuseReport",
    icon: [Warning, WarningOutlined],
    path: "/admin/abuse",
  },
  {
    label: "dashboard:nav.oauthClients",
    icon: [ShieldLockFilled, ShieldLock],
    path: "/admin/oauth",
  },
];

export const AdminPageNavigation = memo(() => {
  return (
    <>
      <SideNavItemComponent key={AdminNavigationItems[0].label} item={AdminNavigationItems[0]} />
      <Box>
        {AdminNavigationItems.slice(1).map((item) => (
          <SideNavItemComponent key={item.label} item={item} />
        ))}
      </Box>
      <SideNavItemComponent
        item={{
          label: "navbar.backToHomepage",
          icon: [HomeOutlined, HomeOutlined],
          path: "/home",
        }}
      />
    </>
  );
});

const PageNavigation = () => {
  const dispatch = useAppDispatch();
  const { t } = useTranslation("application");
  const { enqueueSnackbar } = useSnackbar();
  const shopNavEnabled = useAppSelector((state) => state.siteConfig.basic.config.shop_nav_enabled);
  const realnameEnabled = useAppSelector((state) => state.siteConfig.basic.config.realname_enabled);
  const realnameEntryVisible = useAppSelector((state) => state.siteConfig.basic.config.realname_entry_visible);
  const shortlinkEnabled = useAppSelector((state) => state.siteConfig.basic.config.shortlink_enabled);
  const promotionNavEnabled = useAppSelector((state) => state.siteConfig.basic.config.promotion_nav_enabled);
  const cacheCleanupEnabled = useAppSelector((state) => state.siteConfig.basic.config.cache_cleanup_enabled);
  const appPromotionEnabled = useAppSelector((state) => state.siteConfig.basic.config.app_promotion);
  const user = SessionManager.currentLoginOrNull();
  const isAdmin = useMemo(() => {
    return GroupBS(user?.user).enabled(GroupPermission.is_admin);
  }, [user?.user?.group?.permission]);
  const remoteDownloadEnabled = useMemo(() => {
    return GroupBS(user?.user).enabled(GroupPermission.remote_download);
  }, [user?.user?.group?.permission]);
  const connectEnabled = useMemo(() => {
    return GroupBS(user?.user).enabled(GroupPermission.webdav) || appPromotionEnabled;
  }, [user?.user?.group?.permission, appPromotionEnabled]);
  const isLogin = !!user;

  useEffect(() => {
    if (!isLogin || !realnameEnabled) return;
    const key = "realname_expiry_notice:" + new Date().toDateString();
    try {
      if (sessionStorage.getItem(key)) return;
    } catch {
      // ignore storage failures
    }
    dispatch(getRealnameStatus())
      .then((status) => {
        if (!status) return;
        // Only the "about to expire" hint belongs here. The expired case is a
        // dialog rendered by RealnameNotice, which honours the "notify on login"
        // setting; showing it here as a snackbar too duplicated the prompt for
        // users who have that switch on and ignored it for the ones who do not.
        if (!status.expiring_soon) return;
        enqueueSnackbar({
          message: t("realname.expiryLoginSoon"),
          variant: "warning",
        });
        try {
          sessionStorage.setItem(key, "1");
        } catch {
          // ignore storage failures
        }
      })
      .catch(() => undefined);
  }, [dispatch, enqueueSnackbar, isLogin, realnameEnabled]);
  const customNavItems = useAppSelector((state) => state.siteConfig.basic.config.custom_nav_items);

  // Unregister the service worker, wipe every cache layer (CacheStorage,
  // sessionStorage, localStorage) and reload. The login session is the only
  // survivor: everything else — PWA precache, translation files, cached site
  // config, upload resume contexts, UI state — is dropped so the app boots
  // from a clean slate. Each step is isolated: a failure in one layer must
  // not skip the others.
  const clearBrowserCache = () => {
    dispatch(confirmOperation(t("navbar.clearCacheConfirm")))
      .then(async () => {
        try {
          if ("serviceWorker" in navigator) {
            const registrations = await navigator.serviceWorker.getRegistrations();
            await Promise.all(registrations.map((registration) => registration.unregister()));
          }
        } catch {
          // Best effort: the SW re-registers on the next boot anyway.
        }
        try {
          if ("caches" in window) {
            const keys = await caches.keys();
            await Promise.all(keys.map((key) => caches.delete(key)));
          }
        } catch {
          // Best effort: HTTP cache still refreshes what it can.
        }
        // Transient UI state (realname notice flags, promotion visit
        // dedup, ...) carries no credentials: drop it entirely.
        try {
          sessionStorage.clear();
        } catch {
          // ignore storage failures
        }
        try {
          Object.keys(localStorage).forEach((key) => {
            if (key !== SESSION_KEY) {
              localStorage.removeItem(key);
            }
          });
        } catch {
          // ignore storage failures
        }
        window.location.reload();
      })
      .catch(() => undefined);
  };

  return (
    <>
      {isLogin && (
        <Box>
          <>
            {NavigationItems.map((item) => (
              <SideNavItemComponent key={item.label} item={item} />
            ))}
            {shortlinkEnabled && <SideNavItemComponent item={ShortLinkNavigationItem} />}
            {connectEnabled && <SideNavItemComponent item={ConnectNavigationItem} />}
            <SideNavItemComponent item={TaskNavigationItem} />
            {remoteDownloadEnabled && <SideNavItemComponent item={RemoteDownloadNavigationItem} />}
            {shopNavEnabled && <SideNavItemComponent item={ShopNavigationItem} />}
            {promotionNavEnabled && <SideNavItemComponent item={PromotionNavigationItem} />}
            {realnameEnabled && realnameEntryVisible !== false && (
              <SideNavItemComponent item={RealnameNavigationItem} />
            )}
            {cacheCleanupEnabled && (
              <SideNavItemComponent
                item={{ ...ClearCacheNavigationItem, onClick: clearBrowserCache }}
              />
            )}
          </>
        </Box>
      )}
      {customNavItems && customNavItems.length > 0 && (
        <Box>
          {customNavItems.map((item) => (
            <SideNavItemComponent
              key={item.name}
              item={{
                label: item.name,
                iconifyName: item.icon,
                path: item.url,
              }}
            />
          ))}
        </Box>
      )}
      {isLogin && isAdmin && (
        <SideNavItemComponent
          item={{
            label: "navbar.dashboard",
            icon: [WrenchSettings, WrenchSettings],
            path: "/admin/home",
          }}
        />
      )}
    </>
  );
};

export default PageNavigation;
