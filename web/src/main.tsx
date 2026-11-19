import React from "react";
import ReactDOM from "react-dom/client";
import { Provider } from "react-redux";
import { store } from "./redux/store.ts";
import { router } from "./router";
import { RouterProvider } from "react-router-dom";
import "@fontsource/roboto/300.css";
import "@fontsource/roboto/400.css";
import "@fontsource/roboto/500.css";
import "@fontsource/roboto/700.css";
import { NuqsAdapter } from "nuqs/adapters/react-router/v6";

// Service Worker 自动更新后，旧版本带 hash 的 chunk 会被新 SW 清出预缓存，
// 已打开的旧页面在懒加载路由时可能请求到已被删除的文件（404），导致白屏。
// Vite 会为此派发 vite:preloadError，捕获后刷新到新版本恢复。
window.addEventListener("vite:preloadError", () => {
  try {
    const key = "chunk-preload-reload-at";
    const last = Number(sessionStorage.getItem(key) || 0);
    // 短时间内已经重试过，说明刷新也无法恢复，避免无限循环刷新
    if (Date.now() - last < 10000) {
      return;
    }
    sessionStorage.setItem(key, String(Date.now()));
  } catch {
    // sessionStorage 不可用（隐私模式等）时直接刷新
  }
  window.location.reload();
});

ReactDOM.createRoot(document.getElementById("root")!).render(
  <Provider store={store}>
    <NuqsAdapter>
      <RouterProvider router={router}></RouterProvider>
    </NuqsAdapter>
  </Provider>,
);
