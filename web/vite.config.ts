import react from "@vitejs/plugin-react-swc";
import { promises as fs } from "fs";
import { resolve } from "path";
import { defineConfig } from "vite";
// import mkcert from "vite-plugin-mkcert";
import { VitePWA } from "vite-plugin-pwa";
import { viteStaticCopy } from "vite-plugin-static-copy";

const backend = "http://localhost:5212";
const backendProxyOption = { target: backend, headers: { host: new URL(backend).host } };

// pnpm injects npm_package_version from web/package.json, which is pinned to the
// upstream version. The release pipeline needs the tag version instead, so an
// explicit CR_VERSION always wins.
const assetsVersion = process.env.CR_VERSION || process.env.npm_package_version;
const assetsName = process.env.CR_NAME || process.env.npm_package_name;

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [
    react(),
    VitePWA({
      // autoUpdate 会自动为生成的 SW 注入 skipWaiting + clientsClaim：
      // 新版本 SW 安装完成后立即接管页面，配合 App.tsx 中的 controllerchange
      // 监听即可让用户自动升级到新前端，无需手动点击「更新」。
      registerType: "autoUpdate",
      // 不注入任何客户端注册脚本，也不使用 virtual:pwa-register：
      // 该模块在 autoUpdate 模式下会于新 SW 激活时无条件 location.reload()，
      // 绕过业务侧的刷新守卫（会打断上传、编辑等操作）。SW 由 App.tsx 手动注册。
      injectRegister: null,
      manifest: false,
      workbox: {
        globIgnores: ["**/*leaflet*", "**/*mapbox*", "**/*Leaflet*", "**/*Mapbox*"],
        maximumFileSizeToCacheInBytes: 10000000,
        // 导航请求（页面地址）绝不能被 SW 用预缓存的 index.html 应答：
        // 短链 /{前缀}/{短码}、分享 /s/:id 等路径必须由服务端裁决（302 或提示页），
        // 而短链前缀是管理员可配置的，静态 denylist 无法穷举——曾经的 denylist
        // 漏掉自定义前缀，导致所有装了 SW 的浏览器打开短链直接得到 SPA 404 页。
        // 置空 navigateFallback 后 SW 不注册 NavigationRoute，导航一律走网络；
        // 代价仅是离线时无法打开页面（网盘场景可接受），静态资源仍被预缓存。
        navigateFallback: undefined,
        // 显式声明，避免依赖 registerType 的隐式行为：
        // 新 SW 安装完立即接管，无需等待所有标签页关闭
        skipWaiting: true,
        clientsClaim: true,
        // 新版本 SW 激活后清理旧版本遗留的预缓存条目，避免磁盘堆积与误命中
        cleanupOutdatedCaches: true,
      },
      devOptions: {
        // 开发环境不注册 SW，否则本地调试时极易命中旧缓存
        enabled: false,
      },
    }),
    viteStaticCopy({
      targets: [
        {
          src: "node_modules/pdfjs-dist/build/*.mjs",
          dest: "assets/pdfjs",
        },
      ],
    }),
    {
      name: "load-stylesheet-async",
      transformIndexHtml(html) {
        return html.replace(
          /<link rel="stylesheet" crossorigin href="(.+?)">/g,
          `<link rel="stylesheet" crossorigin href="$1" media="print" onload="this.media='all'">`,
        );
      },
    },
    {
      // CSS is itself a static file: a root-absolute url(/assets/*.woff2)
      // would keep resolving against the main site even when the stylesheet
      // is served from an acceleration domain. Rewriting to url(./...) makes
      // fonts follow whichever host delivered the CSS. In the default build
      // (CSS at /assets/index.css) ./... resolves identically, so there is no
      // behaviour change when CDN acceleration is off.
      name: "relative-asset-urls",
      enforce: "post",
      generateBundle(_options, bundle) {
        for (const file of Object.values(bundle)) {
          if (file.type === "asset" && typeof file.source === "string" && file.fileName.endsWith(".css")) {
            file.source = file.source.replace(/url\(\/assets\//g, "url(./");
          }
        }
      },
    },
    {
      // Vite compiles its preload helper to `h=function(o){return"/"+o},f={}`:
      // the modulepreload/stylesheet links it injects for lazy chunks are
      // root-absolute, so every lazy route preloads its deps from the main
      // site even when the entry itself is served from an acceleration
      // domain (and the same chunk then loads a second time from the CDN via
      // relative imports — two module instances of one file). Rewriting the
      // helper to consult window.__STATIC_BASE__ (injected into <head> by
      // the backend when acceleration is on, undefined otherwise) makes
      // preloads follow whichever host delivered the document. The `||""`
      // keeps behaviour byte-identical ("/"+o) when acceleration is off.
      // The trailing `,f={}` (the helper's seen-assets set) is part of Vite
      // 5.4's fixed emission and makes the match unambiguous — a bare
      // function returning "/"+arg could theoretically occur elsewhere.
      name: "static-base-preload-helper",
      enforce: "post",
      generateBundle(_options, bundle) {
        const helper = /(\w+)=function\((\w+)\)\{return"\/"\+\2\},(\w+)=\{\}/g;
        let patched = 0;
        for (const file of Object.values(bundle)) {
          if (file.type === "chunk" && typeof file.code === "string") {
            const next = file.code.replace(
              helper,
              `${"$1"}=function(${"$2"}){return(window.__STATIC_BASE__||"")+"/"+${"$2"}},${"$3"}={}`,
            );
            if (next !== file.code) {
              file.code = next;
              patched++;
            }
          }
        }
        // A silent miss would quietly reintroduce double-fetching from two
        // origins after a Vite upgrade, so fail loudly instead.
        if (patched === 0) {
          this.warn(
            "static-base-preload-helper: Vite preload helper pattern not found; " +
              "modulepreload URLs will not follow the acceleration domain",
          );
        }
      },
    },
    {
      name: "generate-version",
      async writeBundle(outputOptions) {
        const version = {
          name: assetsName,
          version: assetsVersion,
        };
        const path = resolve(__dirname, outputOptions.dir, "version.json");
        await fs.writeFile(path, JSON.stringify(version));
      },
    },
    // mkcert({
    //   hosts: ["devv5.cloudreve.org"],
    // }),
  ],
  define: {
    __ASSETS_VERSION__: JSON.stringify(assetsVersion),
    // The i18next localStorage cache version: it embeds the build date so
    // every rebuild invalidates the cached translation files - a new release
    // with new keys can no longer show raw keys for a week.
    __I18N_BUILD_VERSION__: JSON.stringify(`${assetsVersion}-${new Date().toISOString().slice(0, 10)}`),
  },
  build: {
    outDir: "build", // keep same as v3 with minimal changes
    rollupOptions: {
      output: {
        manualChunks: (id) => {
          const chunkMap = {
            common: [
              "vite/preload-helper",
              "vite/modulepreload-polyfill",
              "vite/dynamic-import-helper",
              "commonjsHelpers",
              "commonjs-dynamic-modules",
              "__vite-browser-external",
            ],
            monaco: ["monaco-editor"],
            codemirror: ["@codemirror"],
            excalidraw: [
              "node_modules/@excalidraw",
              "node_modules/browser-fs-access",
              "node_modules/image-blob-reduce",
              "node_modules/pica/",
            ],
            mermaid: ["node_modules/mermaid", "node_modules/katex"],
            leaflet: ["node_modules/leaflet", "node_modules/react-leaflet"],
            react: ["node_modules/react", "node_modules/react-dom"],
            mapbox: ["node_modules/mapbox-gl"],
          };

          // https://github.com/vitejs/vite/issues/5189#issuecomment-2175410148
          for (const [chunkName, patterns] of Object.entries(chunkMap)) {
            if (patterns.some((pattern) => id.includes(pattern))) {
              return chunkName;
            }
          }
        },
      },
    },
  },
  server: {
    host: "0.0.0.0",
    cors: false,
    proxy: {
      "/api": backendProxyOption,
      "/s/": backendProxyOption,
      "/f/": backendProxyOption,
      "/manifest.json": backendProxyOption,
    },
  },
});
