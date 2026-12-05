import { createTheme, CssBaseline, GlobalStyles, styled, ThemeProvider, useMediaQuery, useTheme } from "@mui/material";
import { grey } from "@mui/material/colors";
import { ThemeOptions } from "@mui/material/styles/createTheme";
import i18next from "i18next";
import { enqueueSnackbar, MaterialDesignContent, SnackbarProvider } from "notistack";
import { Suspense, useEffect, useMemo, useRef } from "react";
import { useTranslation } from "react-i18next";
import { Outlet, useLocation } from "react-router-dom";
import FileIconSnackbar from "./component/Common/Snackbar/FileIconSnackbar.tsx";
import LoadingSnackbar from "./component/Common/Snackbar/LoadingSnackbar.tsx";
import { ServiceWorkerUpdateAction } from "./component/Common/Snackbar/snackbar.tsx";
import GlobalDialogs from "./component/Dialogs/GlobalDialogs.tsx";
import { GrowDialogTransition } from "./component/FileManager/Search/SearchPopup.tsx";
import Warning from "./component/Icons/Warning.tsx";
import { useAppSelector } from "./redux/hooks.ts";
import { changeThemeColor } from "./util";
import { staticCdnEnabled } from "./util/assetUrl.ts";
import { capturePromoRef } from "./util/promotionAttribution";

export const applyThemeWithOverrides = (themeConfig: ThemeOptions): ThemeOptions => {
  return {
    ...themeConfig,
    shape: {
      ...themeConfig.shape,
      borderRadius: 12,
    },
    components: {
      MuiCssBaseline: {
        styleOverrides: {
          body: {
            overscrollBehavior: "none",
          },
        },
      },
      MuiTooltip: {
        defaultProps: {
          enterDelay: 500,
        },
      },
      MuiToggleButton: {
        styleOverrides: {
          root: {
            textTransform: "none",
          },
        },
      },
      MuiButton: {
        styleOverrides: {
          root: {
            textTransform: "none",
          },
        },
        defaultProps: {
          disableElevation: true,
        },
      },
      MuiAlert: {
        defaultProps: {
          iconMapping: {
            warning: <Warning color={"inherit"} />,
          },
        },
      },
      MuiListItemButton: {
        styleOverrides: {
          root: {
            borderRadius: 12,
          },
        },
      },
      MuiTab: {
        styleOverrides: {
          root: {
            textTransform: "none",
          },
        },
      },
      MuiSkeleton: {
        defaultProps: {
          animation: "wave",
        },
      },
      MuiMenu: {
        styleOverrides: {
          paper: {
            borderRadius: "8px",
          },
          list: {
            padding: "4px 0",
          },
        },
        defaultProps: {
          slotProps: {
            paper: {
              elevation: 3,
            },
          },
        },
      },
      MuiDialogContent: {
        styleOverrides: {
          root: {
            paddingTop: 0,
          },
        },
      },
      MuiMenuItem: {
        styleOverrides: {
          root: {
            borderRadius: "8px",
            margin: "0px 4px",
            paddingLeft: "8px",
            paddingRight: "8px",
          },
        },
      },
      MuiDialog: {
        defaultProps: {
          TransitionComponent: GrowDialogTransition,
        },
      },
      MuiFilledInput: {
        styleOverrides: {
          root: {
            "&::before, &::after": {
              borderBottom: "none",
            },
            "&:hover:not(.Mui-disabled, .Mui-error):before": {
              borderBottom: "none",
            },
            borderRadius: 12,
            // '&:hover:not(.Mui-disabled, .Mui-error):before': {
            //   borderBottom: '2px solid var(--TextField-brandBorderHoverColor)',
            // },
            // '&.Mui-focused:after': {
            //   borderBottom: '2px solid var(--TextField-brandBorderFocusedColor)',
            // },
          },
        },
      },
    },
  };
};

export const useGeneratedTheme = (preferedDark?: boolean, subTheme?: boolean) => {
  const themes = useAppSelector((state) => state.siteConfig.basic.config.themes);
  const defaultTheme = useAppSelector((state) => state.siteConfig.basic.config.default_theme);
  const preferredTheme = useAppSelector((state) => state.globalState.preferredTheme);
  let darkMode = useAppSelector((state) => state.globalState.darkMode);
  darkMode = darkMode;
  const prefersDarkMode = useMediaQuery("(prefers-color-scheme: dark)");
  const mode =
    preferedDark !== undefined
      ? preferedDark
        ? "dark"
        : "light"
      : darkMode === undefined
        ? prefersDarkMode
          ? "dark"
          : "light"
        : darkMode
          ? "dark"
          : "light";
  const theme = useMemo(() => {
    // Determine preferred theme
    var themeConfig = {} as ThemeOptions;
    if (themes) {
      try {
        const themeOptions = JSON.parse(themes) as themeOptions;
        themeConfig = getPreferredTheme(themeOptions, mode, preferredTheme, defaultTheme);
      } catch (e) {
        console.log("failed to parse theme config, using default", e);
      }
    }

    themeConfig = {
      ...themeConfig,
      palette: {
        ...themeConfig.palette,
        mode: mode,
      },
    };

    const t = createTheme(applyThemeWithOverrides(themeConfig));
    if (!subTheme) {
      changeThemeColor(themeConfig?.palette?.mode === "light" ? t.palette.grey[100] : t.palette.grey[900]);
    }
    return t;
  }, [prefersDarkMode, preferredTheme, defaultTheme, themes, darkMode]);

  return theme;
};

const removeI18nCache = () => {
  Object.keys(localStorage).forEach(function (key) {
    if (key && key.startsWith("i18next_res_")) {
      localStorage.removeItem(key);
    }
  });
};

// 页面长时间驻留时浏览器不会主动检查 SW，需要定期拉取以尽早发现新版本
const SW_UPDATE_CHECK_INTERVAL = 60 * 60 * 1000;
// 只有页面刚加载的这段时间内才允许自动刷新：此时用户尚未产生上传、
// 编辑等状态，刷新不会造成任何数据丢失。超出后一律只提示，由用户决定。
const AUTO_RELOAD_WINDOW = 10 * 1000;
// 定期检查 SW 更新的定时器句柄，模块级保存以避免重复注册时叠加
let swUpdateCheckTimer: number | undefined;

export const App = () => {
  const theme = useGeneratedTheme();
  const { t } = useTranslation();

  // 页面加载时是否已被 Service Worker 接管。首次访问时为空，新装的 SW 通过
  // clientsClaim 接管页面同样会触发 controllerchange，此时不能刷新，
  // 否则每个新访客都会白刷一次。
  const hadController = useRef<boolean>(!!navigator.serviceWorker?.controller);
  const isReloading = useRef<boolean>(false);
  const updatePending = useRef<boolean>(false);
  // 页面挂载时刻，用于判断是否处于可安全自动刷新的窗口期
  const loadedAt = useRef<number>(Date.now());
  // 用户是否已产生任何交互。一旦交互过，说明页面可能已有上传、编辑等状态，
  // 此后一律不再自动刷新，改由用户点击提示自行决定刷新时机。
  const userInteracted = useRef<boolean>(false);

  useEffect(() => {
    const markInteracted = () => {
      userInteracted.current = true;
    };
    // 覆盖点击、键盘、滚动、触摸、拖拽文件、粘贴等所有可能产生状态的入口
    const events = ["pointerdown", "mousedown", "keydown", "wheel", "touchstart", "dragenter", "drop", "paste"];
    events.forEach((event) => window.addEventListener(event, markInteracted, { capture: true, passive: true }));
    return () => {
      events.forEach((event) => window.removeEventListener(event, markInteracted, { capture: true }));
    };
  }, []);

  // 手动注册 SW，不使用 virtual:pwa-register：该模块在 autoUpdate 模式下
  // 会在新 SW 激活时无条件 location.reload()，绕过下方的刷新守卫。
  useEffect(() => {
    // 开发环境没有产物 sw.js，注册会拿到 dev server 回落的 index.html 并报 MIME 错误
    if (!import.meta.env.PROD || !("serviceWorker" in navigator)) {
      return;
    }

    // 静态资源加速开启时绝不注册功能性 SW：它的 precache 使用主站相对路径，
    // 会让同一资源主站、CDN 各下一遍。若浏览器里还残留旧的功能性 SW，注册
    // 一次性注销脚本清掉它和 Workbox 缓存后受控刷新一次。注销脚本会在
    // navigate 之前 unregister 自身，因此刷新后 getRegistrations() 为空，
    // 不会陷入「注册→刷新→再注册」的死循环。
    if (staticCdnEnabled()) {
      navigator.serviceWorker.getRegistrations().then((registrations) => {
        if (registrations.length === 0) {
          return;
        }
        navigator.serviceWorker
          .register(`${import.meta.env.BASE_URL}service-worker.js`)
          .catch((error) => console.log("SW cleanup registration error", error));
      });
      return;
    }

    let cancelled = false;

    navigator.serviceWorker
      .register(`${import.meta.env.BASE_URL}sw.js`)
      .then((registration) => {
        // 组件在注册完成前卸载时不再创建定时器，避免无法清理
        if (cancelled) {
          return;
        }
        // 页面长时间驻留时浏览器不会主动检查 SW，需要定期拉取
        if (swUpdateCheckTimer) {
          window.clearInterval(swUpdateCheckTimer);
        }
        swUpdateCheckTimer = window.setInterval(() => {
          registration.update().catch(() => undefined);
        }, SW_UPDATE_CHECK_INTERVAL);
      })
      .catch((error) => {
        console.log("SW registration error", error);
      });

    return () => {
      cancelled = true;
      if (swUpdateCheckTimer) {
        window.clearInterval(swUpdateCheckTimer);
        swUpdateCheckTimer = undefined;
      }
    };
  }, []);

  useEffect(() => {
    if (!("serviceWorker" in navigator)) {
      return;
    }
    // CDN 模式下没有功能性 SW 需要更新；注销脚本激活时的 controllerchange
    // 不应再触发一次刷新（它自己已经 navigate 过了）。
    if (staticCdnEnabled()) {
      return;
    }

    const reloadToNewVersion = () => {
      if (isReloading.current) {
        return;
      }
      isReloading.current = true;
      // 语言包也会随版本更新，刷新前清掉 i18n 本地缓存
      removeI18nCache();
      window.location.reload();
      // reload 可能被上传任务的 beforeunload 确认框取消（用户点「取消」）。
      // 若页面仍在运行说明刷新未生效，恢复标志以便后续仍可再次刷新。
      window.setTimeout(() => {
        isReloading.current = false;
      }, 1000);
    };

    const onControllerChange = () => {
      // 首次安装而非版本更新，忽略
      if (!hadController.current || isReloading.current) {
        return;
      }

      // 仅当页面刚加载且用户尚未产生任何交互时才自动刷新：
      // 此时不可能存在上传、下载、编辑等状态，刷新不会丢失任何数据
      if (!userInteracted.current && Date.now() - loadedAt.current < AUTO_RELOAD_WINDOW) {
        reloadToNewVersion();
        return;
      }

      if (updatePending.current) {
        return;
      }

      // 其余情况只提示，由用户自行决定刷新时机，避免打断上传、下载或编辑
      updatePending.current = true;
      enqueueSnackbar({
        message: i18next.t("common:newVersionRefresh"),
        variant: "default",
        persist: true,
        anchorOrigin: { vertical: "bottom", horizontal: "center" },
        action: ServiceWorkerUpdateAction(reloadToNewVersion),
      });
    };

    navigator.serviceWorker.addEventListener("controllerchange", onControllerChange);
    return () => {
      navigator.serviceWorker.removeEventListener("controllerchange", onControllerChange);
    };
  }, []);

  return (
    <Suspense fallback={<div>Loading...</div>}>
      <ThemeProvider theme={theme}>
        <AppContent />
      </ThemeProvider>
    </Suspense>
  );
};

interface themeOptions {
  [key: string]: singleThemeOption;
}

interface singleThemeOption {
  light: ThemeOptions;
  dark?: ThemeOptions;
}

const getPreferredTheme = (
  opts: themeOptions,
  mode: "dark" | "light",
  preferredTheme?: string,
  defaultTheme?: string,
): ThemeOptions => {
  let themeConfig = {} as singleThemeOption;
  if (defaultTheme && opts[defaultTheme]) {
    themeConfig = opts[defaultTheme];
  }
  if (preferredTheme && opts[preferredTheme]) {
    themeConfig = opts[preferredTheme];
  }

  if (!themeConfig?.light) {
    themeConfig = Object.values(opts)[0];
  }

  if (mode === "dark" && themeConfig.dark) {
    return themeConfig.dark;
  }

  return themeConfig.light;
};

const StyledMaterialDesignContent = styled(MaterialDesignContent)(({ theme }) => ({
  "&.notistack-MuiContent": {
    borderRadius: 12,
  },
  "&.notistack-MuiContent-success": {
    backgroundColor: theme.palette.success.main,
  },
  "&.notistack-MuiContent-error": {
    backgroundColor: theme.palette.error.main,
  },
  "&.notistack-MuiContent-warning": {
    backgroundColor: theme.palette.warning.main,
  },
}));

const AppContent = () => {
  const title = useAppSelector((state) => state.siteConfig.basic.config.title);
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down("sm"));
  const scrollBar = {
    "&::-webkit-scrollbar-button": {
      width: 0,
      height: 0,
    },
    "&::-webkit-scrollbar-corner": {
      background: "0 0",
    },
    "&::-webkit-scrollbar-thumb": {
      borderRadius: 4,
      backgroundColor: "transparent",
    },
    "&::-webkit-scrollbar-track": {
      borderRadius: 4,
    },
    "&::-webkit-scrollbar-track:hover": {
      backgroundColor: theme.palette.mode == "light" ? grey[200] : grey[800],
    },
    "&::-webkit-scrollbar-thumb:hover": {
      backgroundColor: theme.palette.primary.main + "!important",
    },
    "& :hover::-webkit-scrollbar-thumb,:hover>:first-child::-webkit-scrollbar-thumb": {
      backgroundColor: theme.palette.mode == "light" ? grey[400] : grey[600],
    },
    "&::-webkit-scrollbar ": {
      width: 8,
      height: 8,
    },
  };

  useEffect(() => {
    const loader = document.getElementById("app-loader");
    if (loader) loader.style.display = "none";
  }, []);

  // Promotion referral attribution: any page loaded with ?ref=CODE writes the
  // attribution cookie and reports one (deduplicated) visit. Track the search
  // string so SPA navigation to a referral link is also captured.
  const location = useLocation();
  useEffect(() => {
    try {
      capturePromoRef();
    } catch {
      // Attribution must never break the app.
    }
  }, [location.search]);

  return (
    <>
      <CssBaseline />
      <GlobalStyles
        styles={() => ({
          html: {
            scrollbarWidth: isMobile ? "initial" : "thin",
            //scrollbarColor: theme.palette.action.selected + " transparent",
          },
          ...(isMobile ? undefined : scrollBar),
          body: {
            overflowY: isMobile ? "initial" : "hidden",
          },
          ".highlight-marker": {
            backgroundColor: "#ffc1079e",
            borderRadius: "4px",
            boxShadow: "0 0 0 2px #ffc1079e",
          },
        })}
      />
      <SnackbarProvider
        anchorOrigin={{
          horizontal: "left",
          vertical: "bottom",
        }}
        Components={{
          success: StyledMaterialDesignContent,
          error: StyledMaterialDesignContent,
          warning: StyledMaterialDesignContent,
          loading: LoadingSnackbar,
          default: StyledMaterialDesignContent,
          file: FileIconSnackbar,
        }}
      >
        <GlobalDialogs />
        <Outlet />
      </SnackbarProvider>
    </>
  );
};
