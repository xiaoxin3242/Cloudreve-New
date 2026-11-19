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
        navigateFallbackDenylist: [
          /^\/pdfviewer.html/,
          /^\/api\/(.+)/,
          /^\/f\/(.+)/,
          /^\/s\/(.+)/,
          // 版本信息需原样返回，不能被导航回落成 index.html
          /^\/version\.json/,
        ],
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
