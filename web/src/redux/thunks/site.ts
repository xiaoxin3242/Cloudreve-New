import { getSiteConfig } from "../../api/api.ts";
import SessionManager from "../../session";
import { applySetting } from "../siteConfigSlice.ts";
import { AppThunk } from "../store.ts";

export function loadSiteConfig(section: string): AppThunk<Promise<boolean>> {
  return async (dispatch, _getState) => {
    try {
      const siteConfig = await dispatch(getSiteConfig(section));
      dispatch(
        applySetting({
          section: section,
          config: siteConfig,
        }),
      );
      localStorage.setItem(`siteConfigCache_${section}`, JSON.stringify(siteConfig));
      return true;
    } catch {
      // Callers use the boolean to show a retry state; throwing here produced an
      // unhandled rejection and, in the purchase dialog, an endless spinner.
      return false;
    }
  };
}

export function updateSiteConfig(): AppThunk {
  return async (dispatch, getState) => {
    await dispatch(loadSiteConfig("basic"));
    const {
      siteConfig: { basic },
    } = getState();
    if (basic.config.user) {
      SessionManager.updateUserIfExist(basic.config.user);
    }
  };
}
