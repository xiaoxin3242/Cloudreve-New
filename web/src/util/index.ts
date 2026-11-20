// changeThemeColor changes the theme color of the browser
import i18next from "i18next";
import { enqueueSnackbar } from "notistack";
import { MutableRefObject, RefCallback } from "react";
import { useLocation } from "react-router-dom";
import { FileResponse, Metadata } from "../api/explorer.ts";
import { DefaultCloseAction } from "../component/Common/Snackbar/snackbar.tsx";

export const changeThemeColor = (color: string) => {
  const metaThemeColor = window.document.querySelector("meta[name=theme-color]");
  if (metaThemeColor) {
    metaThemeColor.setAttribute("content", color);
  }
};

export const useQuery = (): URLSearchParams => {
  return new URLSearchParams(useLocation().search);
};

// getFileLinkedUri returns the linked uri of the file.
export const getFileLinkedUri = (file: FileResponse) => {
  if (file.metadata && file.metadata[Metadata.share_redirect]) {
    return file.metadata[Metadata.share_redirect];
  }

  return file.path;
};

export const sleep = (ms: number) => {
  return new Promise((resolve) => setTimeout(resolve, ms));
};

export const sizeToString = (bytes: number) => {
  // Negative or NaN input made log() produce NaN and the unit index undefined,
  // rendering "NaN undefined" (a negative remaining quota, for example).
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  const k = 1024;
  const sizes = ["B", "KB", "MB", "GB", "TB", "PB", "EB", "ZB", "YB"];
  const i = Math.floor(Math.log(bytes) / Math.log(k));
  return (bytes / Math.pow(k, i)).toFixed(1) + " " + sizes[i];
};

export type MutableRefList<T> = Array<RefCallback<T> | MutableRefObject<T> | undefined | null>;

export function mergeRefs<T>(...refs: MutableRefList<T>): RefCallback<T> {
  return (val: T) => {
    setRef(val, ...refs);
  };
}

export function setRef<T>(val: T, ...refs: MutableRefList<T>): void {
  refs.forEach((ref) => {
    if (typeof ref === "function") {
      ref(val);
    } else if (ref != null) {
      ref.current = val;
    }
  });
}

export const copyToClipboard = async (text: string) => {
  if (navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text);
      enqueueSnackbar(i18next.t("setting.copied"), {
        action: DefaultCloseAction,
      });
    } catch {
      // Browsers reject writeText on plain http, inside a sandboxed iframe or
      // when the user denies permission. Reporting "copied" regardless was
      // simply wrong, and the rejected promise was left unhandled.
      enqueueSnackbar(i18next.t("setting.pleaseManuallyCopy"), {
        variant: "warning",
        action: DefaultCloseAction,
      });
    }
    return;
  }
  enqueueSnackbar(i18next.t("setting.pleaseManuallyCopy"), {
    variant: "warning",
    action: DefaultCloseAction,
  });
};

export const sendLink = async (name: string, url: string) => {
  if (navigator.share) {
    try {
      await navigator.share({
        title: name,
        url: url,
      });
    } catch {
      // Dismissing the system share sheet rejects with AbortError; that is a
      // normal action, not a failure worth reporting (and it used to surface as
      // an unhandled rejection).
    }
    return;
  }
  enqueueSnackbar(i18next.t("setting.browserNotSupported"), {
    variant: "warning",
    action: DefaultCloseAction,
  });
};

export const fileExtension = (name: string) => {
  return name.split(".").pop()?.toLowerCase();
};

export function fileNameNoExt(filename: string) {
  return filename.substring(0, filename.lastIndexOf(".")) || filename;
}

export async function dataUrlToBytes(dataUrl: string) {
  const res = await fetch(dataUrl);
  return new Uint8Array(await res.arrayBuffer());
}

export const fileBase = (path: string): string => {
  return path.split("/").pop() || "";
};

export const formatPrice = (mark: string, price: number, currency_unit: number) => {
  // 非法/缺失的货币单位会让 log10 得到 -Infinity，toFixed 直接抛 RangeError 白屏
  const unit = currency_unit > 0 ? currency_unit : 100;
  return `${mark}${(price / unit).toFixed(Math.floor(Math.log10(unit)))}`;
};

export function bufferDecode(v: string) {
  return Uint8Array.from(atob(v), (c) => c.charCodeAt(0));
}

export function urlBase64BufferDecode(v: string) {
  // Replace non-url compatible chars with base64 standard chars
  v = v.replace(/-/g, "+").replace(/_/g, "/");

  // Pad out with standard base64 required padding characters
  var pad = v.length % 4;
  if (pad) {
    if (pad === 1) {
      throw new Error("InvalidLengthError: Input base64url string is the wrong length to determine padding");
    }
    v += new Array(5 - pad).join("=");
  }

  return bufferDecode(v);
}

export function bufferEncode(value: ArrayBuffer) {
  // @ts-ignore
  return btoa(String.fromCharCode.apply(null, new Uint8Array(value)))
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=/g, "");
}

export function uuidv4() {
  if (crypto && crypto.getRandomValues) {
    return "10000000-1000-4000-8000-100000000000".replace(/[018]/g, (c) =>
      (+c ^ (crypto.getRandomValues(new Uint8Array(1))[0] & (15 >> (+c / 4)))).toString(16),
    );
  } else {
    return "xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx".replace(/[xy]/g, function (c) {
      const r = (Math.random() * 16) | 0,
        v = c == "x" ? r : (r & 0x3) | 0x8;
      return v.toString(16);
    });
  }
}

export function randomString(length: number) {
  // include uppercase, lowercase and numbers
  const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";
  const out = new Array<string>(length);
  // This generates the slave node key, so it must not come from Math.random:
  // that generator is predictable and the key authenticates master/slave
  // traffic. Web Crypto is available on every https deployment.
  if (typeof crypto !== "undefined" && typeof crypto.getRandomValues === "function") {
    const seed = new Uint32Array(length);
    crypto.getRandomValues(seed);
    for (let i = 0; i < length; i++) {
      out[i] = chars.charAt(seed[i] % chars.length);
    }
    return out.join("");
  }
  for (let i = 0; i < length; i++) {
    out[i] = chars.charAt(Math.floor(Math.random() * chars.length));
  }
  return out.join("");
}
