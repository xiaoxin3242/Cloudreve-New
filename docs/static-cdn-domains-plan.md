# 静态资源自定义加速域名 — 需求与技术方案（待确认）

> 状态：**规划中，未写任何代码**。需用户确认后再开始实现。  
> 日期：2026-12-05  
> **核心目标：尽量让主站所有页面的静态资源从自定义域名加载，把静态流量从主站域名剥离出去。**



---

## 一、需求复述

1. **范围**：管理端 + 用户端所有页面加载的静态资源，按实测清单（§2.3）逐项覆盖，不留死角。
2. **多域名**：可配置多个加速域名，每个可单独启用/停用；多个同时启用时轮询，只有一个时不轮询。
3. **防盗用 302**：每个加速域名单独配置一个 302 跳转地址；通过该域名访问**非静态资源** URL 时跳转到该地址。
4. **域名绑定**：域名由用户通过宝塔绑定到网盘站点（指向同一个 Cloudreve 实例），用 `Host` 头区分。
5. **默认关闭**：开启后自动替换，不需要重新构建前端。
6. **不打包上传**：实现后等用户明确指令再打包。

**明确不做**：`/f/*`、`/s/*` 是用户上传内容和分享，属于动态业务数据、需要会话鉴权，**不纳入静态加速**；API、登录、管理操作永远留主站。

---

## 二、现状调研（代码事实）

### 2.1 构建产物与投递方式

```
web/build/                    vite 产物
  ├─ index.html               引用 /assets/*.js|css（绝对路径，hash 文件名）
  ├─ assets/                  JS/CSS/字体 + assets/pdfjs/*（无 hash）
  ├─ locales/<lng>/<ns>.json
  ├─ static/img/*             硬编码在组件里的图片
  ├─ pdfviewer.html
  ├─ sw.js / workbox-*.js     Workbox precache（42 条相对路径）
  ├─ service-worker.js        旧 SW 注销脚本（338 B）
  └─ version.json
```

产物打包进 `src/application/statics/assets.zip` 由 Go 内嵌；也可用 `data/statics` 目录覆盖。

### 2.2 静态出口唯一

`src/middleware/frontend.go` 的 `FrontendFileHandler` 是唯一的静态出口：

- `/api`、`/dav`、`/f/`、`/s/`、`/manifest.json` → `c.Next()` 交后端；
- `/`、`/index.html`、不存在的路径 → 读 `index.html`，用 `util.Replace` 注入占位符后返回，`Cache-Control: no-store`；
- 存在的静态文件 → `http.FileServer` 送出，`/assets/` 为 immutable 一年。

**关键点**：`index.html` 每次请求动态生成，替换资源 URL **不需要重新构建前端**。

### 2.3 静态资源完整清单（实测，逐项决定去向）

| 类别                      | 实例                                                       | 引用位置                                                                                                                                                                    | 处理方式                                             |                                      |
| ----------------------- | -------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------ | ------------------------------------ |
| 入口 JS/CSS/modulepreload | `/assets/index-*.js` 等                                   | `index.html` 写死绝对路径                                                                                                                                                     | **服务端替换 HTML**                                   |                                      |
| 动态 import chunk         | `import("./common-xxx.js")`                              | JS 内部相对路径                                                                                                                                                               | 从 CDN 加载的 chunk 自动相对 CDN 取子 chunk，**天然跟随**       |                                      |
| CSS 字体                  | \`url(/assets/*.woff2                                    | woff)\` 共 **69 个唯一 URL**                                                                                                                                                | CSS 静态文件                                         | 构建时改成 `url(./`，跟随 CSS 所在域（见 §4 风险 1） |
| i18n 语言包                | `/locales/{lng}/{ns}.json?v=`                            | `web/src/i18n.ts`                                                                                                                                                       | 前端 `assetUrl()` 拼接                               |                                      |
| 硬编码图片                   | `/static/img/*`（约 16 处：存储策略图标、地图 marker、App 徽章等）         | 各组件                                                                                                                                                                     | 前端 `assetUrl()` 拼接                               |                                      |
| PDF 查看器                 | `/pdfviewer.html`、`/assets/pdfjs/*`                      | PDF 预览组件                                                                                                                                                                | 前端 `assetUrl()` 拼接                               |                                      |
| **PWA 图标**              | 默认 `/static/img/favicon.ico`、`logo192.png`、`logo512.png` | ① `index.html` 的 `{pwa_small_icon}`/`{pwa_medium_icon}` 占位符；② `controllers.Manifest` 返回的 `icons[].src`；③ **访客首页模板** `guesthome.go:228` 的 `PwaSmallIcon`/`PwaMediumIcon` | 三处都做"值以 `/` 开头才加 CDN 前缀"；管理员填外链则原样保留             |                                      |
| SW 文件                   | `sw.js`、`workbox-*.js`、`version.json`                    | SW 注册与更新检查                                                                                                                                                              | **方案 C：CDN 模式下不注册功能性 SW**，这三路不再产生页面流量（见 §4 风险 2） |                                      |
| 注销脚本                    | `service-worker.js`（338 B）                               | 当前 `App.tsx` 注册的是 `sw.js`；**方案 C 下改为注册这个**                                                                                                                              | 必须主站同域（被注册的那个脚本），仅 338 B                         |                                      |
| `manifest.json`         | 动态接口（非静态文件）                                              | `index.html` `<link>`                                                                                                                                                   | 留主站（约几百字节），但 `icons[].src` 要前缀化                  |                                      |
| HTML 文档                 | 动态生成                                                     | 浏览器导航                                                                                                                                                                   | 留主站，不可迁移                                         |                                      |
| 用户上传内容                  | `/f/*`、`/s/*`                                            | 文件下载/分享                                                                                                                                                                 | 明确不加速                                            |                                      |

#### 配置驱动、默认指向本地静态文件的图片（最容易被漏掉）

除了代码里写死的路径，还有一批**管理员可配置、但默认值就是 `/static/img/*`** 的图片。它们通过站点配置 API 下发，不处理就会继续回主站：

| 设置项                                                               | 默认值                                                             | 消费位置                                                                 | 建议处理                              |    |
| ----------------------------------------------------------------- | --------------------------------------------------------------- | -------------------------------------------------------------------- | --------------------------------- | -- |
| `site_logo` / `site_logo_light`                                   | `/static/img/logo.svg`、`/static/img/logo_light.svg`             | `Common/Logo.tsx`（来自 `siteConfig` 的 `logo`/`logo_light`）             | 在 `GetSiteConfig` 的 default 分支加前缀 |    |
| `file_viewers[].icon`（`Viewer` 结构**只有 `Icon`，没有 `img` 字段**）       | \`/static/img/viewers/*.svg                                     | png\`（gdrive、m365、artplayer、drawio、monaco、photopea、excalidraw 共 7 项） | `OpenWith.tsx`、`FileTypeIcon.tsx` | 同上 |
| `icons`（文件类型图标 JSON，项为 `FileTypeIconSetting`，字段是 `img` 而非 `icon`） | 默认值里 excalidraw 为 `/static/img/viewers/excalidraw.svg`，其余管理员自定义 | `FileTypeIcon.tsx`                                                   | 同上，解析 JSON 后逐项处理 `img`            |    |
| `login_providers[].icon`                                          | 管理员自定义，可填本地路径                                                   | 登录页 `PhaseCollectEmail.tsx`、`PhaseCollectPassword.tsx`               | 同上                                |    |
| `pwa_*_icon`                                                      | 见上表                                                             | 三处（已列）                                                               | HTML / Manifest / 访客模板三处处理        |    |

**集中处理方案**：`GetSiteConfig`（`service/basic/site.go:145`）有**多个提前 return 的分支**，不是单一出口，必须按分支分别处理：

- `login` 分支（`:150`）→ `LoginProviders[].Icon`
- `explorer` 分支（`:179`）→ `FileViewers[].Icon` + `Icons` JSON 里的 `img`
- default 分支（`:286` 起）→ `Logo` / `LogoLight`

建议在这三处返回前统一调用 `staticcdn.AssetURL()`（仅当值以 `/` 开头且尚未带 CDN 前缀时才加；外链原样保留），或**在 controller 层对 `*SiteConfig` 结果做一次统一后处理**以免漏掉某个分支。

这样做的好处：**管理端表单走的是另一套 admin settings API（`/admin/settings`，原始值，见 `api.ts:1740`），不会被回写污染**；而所有前台消费者——包括以后新增的组件——拿到的是已加速的 URL，不必逐个改组件。

**结论**：方案 C 落地后，主站静态流量只剩下 `service-worker.js`（338 B）和 `manifest.json`（几百字节），其余全部走自定义域名。

### 2.4 可复用的现成机制

- **按 Host 做 302**：`service/shortlink/redirect.go:412` 的 `TryDomainFallback` + `service/shortlink/domains.go:679` 的 `FallbackForHost`（小写+trim Host → 匹配 → 302 + `no-store`）。照此模式写独立包，不与短链耦合。
- **设置存储**：`inventory/setting.go` 的 `DefaultSettings` + `pkg/setting/provider.go` 强类型 Provider。
- **保存校验**：`service/admin/site.go:229` 的 `preprocessors` 钩子，保存前拒绝非法配置。
- **设置下发前端**：`service/basic/site.go` → `/api/v4/site/config/:section` → redux。但首屏资源在 JS 运行前就发出，所以**必须服务端注入**，不能只靠 API。

---

## 三、技术方案

### 3.1 总体思路

五条腿，全部默认关闭：

1. **后端设置**：总开关 + 域名列表（域名、启用、302 目标）。
2. **HTML 注入**：`FrontendFileHandler` 生成 `index.html` 时替换 `/assets/`、`/static/`、`/locales/`、`/pdfviewer.html` 等引用，并注入 `window.__STATIC_BASE__`。
3. **前端运行时**：`assetUrl()` 统一处理 i18n、写死的 `/static/img/*`、PDF；CSS 字体构建期相对化。
4. **配置下发**：`siteConfig` 按分支前缀化 Logo / 查看器图标 / 文件类型图标 / 登录图标，PWA 图标另走 HTML / Manifest / 访客模板三处；后台表单仍拿原始值。
5. **Host 守卫 + SW 让位**：加速域名的非静态请求 302；CDN 模式下不注册功能性 SW。

### 3.2 轮询策略

- 粒度：**每次 `index.html` 请求选一个域名**，页面内所有静态资源用同一个。
  - `index.html` 已是 `no-store`（`frontend.go:107`），每次导航服务端重新生成，天然适合做轮询点。
  - 逐资源轮询需要运行时改写每个 URL、多域名并发连接、缓存键分裂，收益几乎为零。
- 实现：进程内原子计数器对启用域名数取模；不持久化。只有一个启用域名时天然不轮询。
- **前提**：宝塔 CDN 必须遵守 `no-store`，不缓存 HTML，否则所有用户拿到同一份写死域名的 HTML，轮询失效。

### 3.3 配置数据结构

新增 `static_cdn_enabled = 0`（默认关）与 `static_cdn_domains`（JSON 数组字符串，默认 `[]`）：

```json
[
  { "domain": "cdn1.example.com", "enabled": true, "fallback": "https://www.example.com" },
  { "domain": "cdn2.example.com", "enabled": true, "fallback": "https://www.example.com" }
]
```

- `domain` 只存 host（不含 scheme/路径/端口），保存时小写 + trim；**不自动去 www**，Host 匹配要精确。
- `fallback` 必须是合法完整 URL（`http(s)://`），**建议 https**；**为空则拒绝保存**（`preprocessors` 钩子）。注意 302 的 `Location` 不受页面混合内容限制，强制 https 只是推荐而非浏览器硬性要求。
- 管理端 UI：站点信息 → 静态资源加速，表格增删行、逐行启停、逐行设置跳转地址，顶部总开关。

### 3.4 302 白名单与不可迁移项

放行（正常返回静态文件）：

```
/assets/*   /static/*   /locales/*   /pdfviewer.html
/version.json   /sw.js   /workbox-*.js   /service-worker.js
```

注：`favicon.ico` 不在构建产物根目录，实际图标是 `/static/img/favicon.ico`，已被 `/static/*` 覆盖，无需单列。

302 跳转：`/`、`/index.html`、SPA 路由（含 `/admin/*`）、`/api/*`、`/dav/*`、`/f/*`、`/s/*`、`/manifest.json` 及一切未列入白名单的路径。

**守卫注册位置（关键）**：必须放在 `FrontendFileHandler` 返回函数的最开头（`frontend.go:54` 之后、`:58` 的 `/api` 跳过之前），并且 `fs == nil` 时的 `ignoreFunc` 也要加。否则 `/api` 等会先被 `c.Next()` 放给后端，绕过 302；同时要早于 `guesthome.TryServe` 和 `shortlink.TryServe`，避免访客首页/短链抢先接管 CDN 域名的 `/`。

### 3.5 需要改动的文件

**后端**

- `src/inventory/setting.go`：两个默认设置项。
- `src/pkg/setting/types.go` + `provider.go`：`StaticCDN()` 强类型读取 + JSON 解析缓存。
- `src/service/staticcdn/`（新）：域名匹配、轮询选择器、302 守卫、`AssetURL()` 前缀化工具（供 HTML、Manifest、访客模板、SiteConfig 共用，内部去重避免重复加前缀）。
- `src/middleware/frontend.go`：守卫前置；HTML 注入 base 与替换；静态响应加 CORS 头。
- `src/service/basic/site.go`：`GetSiteConfig` 的 login / explorer / default 三个分支分别前缀化（或 controller 层统一后处理）。
- `src/routers/controllers/site.go`：`Manifest` 的 `icons[].src` 前缀化。
- `src/service/guesthome/guesthome.go`：模板中的 `PwaSmallIcon` / `PwaMediumIcon` 前缀化。
- `src/service/admin/site.go`：设置保存校验（preprocessor）。
- 单元测试：域名匹配、轮询、白名单、HTML 替换、PWA 图标、302。

**前端**

- `web/src/util/assetUrl.ts`（新）：读取 `window.__STATIC_BASE__`，只对以 `/` 开头的本地路径拼接。
- `web/src/i18n.ts`：`loadPath` 走 `assetUrl`。
- 组件里写死的 `/static/img/*`（16 处）与 `/pdfviewer.html`（1 处）改走 `assetUrl`。`/assets/pdfjs/*` 无需改：`pdfviewer.html` 内部用的是相对路径 `assets/pdfjs/...`，页面从 CDN 加载时自动跟随。
- `web/src/App.tsx`：按服务端注入的开关决定注册注销脚本（方案 C）。
- `web/vite.config.ts`：CSS `url(/assets/` → `url(./` 的构建期插件。
- 多语言文案（zh-CN / en-US）、`CHANGELOG.md`。

### 3.6 守卫与注入的实现边界（已加固）

以下是实现阶段发现、必须显式处理的三处边界。三条都属于"不处理也能跑，但会在特定输入下静默失效或失守"，已全部落地并有测试覆盖。

**（1）路径穿越必须先于白名单判断**

`gin` 的 `c.Request.URL.Path` 是**已解码**的路径，所以 `/assets/../api/v4/user` 会以字面形式进入 `IsStaticPath`，命中 `/assets/` 前缀后被放行给 `http.FileServer`，绕过 302 守卫。白名单是 fail-closed 设计，因此 `IsStaticPath` 在匹配前缀**之前**直接拒绝任何含 `..` 的路径：

```go
if strings.Contains(path, "..") {
    return false
}
```

注意 `./` 不在拒绝范围内：单个点段本身无害（`http.FileServer` 会自行清理），且不是穿越。

**（2）`__STATIC_BASE__` 的注入点不能依赖精确的 `<head>`**

原实现用 `strings.Replace(html, "<head>", "<head>"+script, 1)`。一旦模板变成 `<head lang="zh">`、`<HEAD>` 或被构建工具改写，替换会**静默不命中**——前端仍能正常工作，但所有静态资源会悄悄退回主站域名，且没有任何报错。改为三级 fallback：

1. 大小写不敏感地找 `<head`，跳到该标签的 `>` 之后插入（容忍属性与 `<head/>`）；
2. 找不到则插到 `<body` 之前；
3. 都没有则前置到文档开头。

**（3）提前 return 的分支必须显式 flush**

`gin` 的 `c.Status(code)` 只写 context 内部的 `w.status`，真正落盘依赖引擎调用链收尾的 `WriteHeaderNow()`。守卫在 302 / 204 分支里是**提前 `return true`**，链收尾不保证发生，实测会落回 200。因此：

- 302 分支：`c.Status(302)` + `c.Writer.WriteHeaderNow()`；HEAD 请求走此路径，天然无 body（不用 `http.Redirect`，它会写 body）。
- 静态分支补 OPTIONS 预检：204 + `Access-Control-Allow-Headers` / `Access-Control-Max-Age`，同样显式 flush 后 `c.Abort()`。当前 SPA 请求的静态资源都是简单请求、不会触发预检，这里只是让守卫自洽，避免将来某个资源需要预检时被 200 空响应误导。

---

## 四、风险与对策

### 风险 1：CSS 字体 `url(/assets/...)`（必须处理）

CSS 是静态文件，`url(/assets/xxx.woff2)` 是根绝对路径，浏览器会回主站。**对策**：构建后把 `url(/assets/` 改成 `url(./`（相对 CSS 自身）。主站模式行为不变，CDN 模式字体自动跟随 CDN，无需运行时干预。

### 风险 2：Service Worker —— 决定能否真的全部剥离（必须决策）

实测：`sw.js` 内含 42 条相对路径 precache（主要 JS chunk、`index.html`、`pdfviewer.html`），安装/更新时全部从主站下载；`workbox-*.js`（15 KB）由 `importScripts` 从主站加载。

**方案 A 达不到目标**：HTML 资源 URL 改成 CDN 后，precache 仍是主站相对路径，两套 URL 不一致 → 同一资源主站下一遍、CDN 再下一遍，主站流量翻倍。**A 已排除。**

| 选项        | 做法                                                                   | 静态资源是否 100% 走 CDN | 主站剩余流量                                                           | 代价                                                                                                                                       |
| --------- | -------------------------------------------------------------------- | ----------------- | ---------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| B         | precache URL 与 `importScripts` 留占位符，服务端按启用的 CDN 域名替换；静态响应加 CORS      | 是                 | HTML + `sw.js`（3 KB） + `manifest.json`                           | 跨域 precache 依赖 CORS；失败会让 SW 安装失败（页面不受影响）；precache 清单必须排除 `index.html` 和 `service-worker.js`——前者不在 302 白名单里（会被 302 导致预缓存失败），后者是注销脚本、不该被缓存 |
| **C（推荐）** | CDN 模式下不注册功能性 SW，注册 `service-worker.js` 注销旧 SW 并补 `caches.keys()` 清理 | **是**             | HTML + `service-worker.js`（338 B） + `manifest.json`，比 B 再省约 3 KB | 失去本地离线缓存；但 `navigateFallback: undefined` 本来离线就打不开页面，重复访问缓存由 CDN 承担                                                                       |

按"尽量把静态资源走自定义域名"的目标，**推荐 C**：实现最简单、没有跨域 precache 失败路径。

补充核对：方案 C 下 `sw.js` / `workbox-*.js` / `version.json` **根本不会被请求**（App.tsx 改为只注册注销脚本）；"SW 必须同域"只约束**被注册的那一个脚本**，所以方案 B 下 `sw.js`、方案 C 下 `service-worker.js` 留在主站，其余 SW 文件的域归属不重要。

### 风险 3：CORS 与 `crossorigin`

`index.html` 的 `<script>`/`<link>` 带 `crossorigin`，跨域时必须返回 `Access-Control-Allow-Origin`。域名都指向同一实例，在 `FrontendFileHandler` 对白名单静态路径统一加 `Access-Control-Allow-Origin: *`、`Access-Control-Allow-Methods: GET, HEAD`。资源不带凭证，`*` 对 JS/CSS/字体都够用。

### 风险 4：缓存与版本错配

- hash 资源 immutable 一年；域名切换后旧域名缓存不过期，但内容一致，无风险。
- `/sw.js`、`/version.json`、`/pdfviewer.html` 已是 `no-store`，保持。
- 语言包 `?v=` 带构建版本，保持。
- **HTML 必须 `no-store`**，否则轮询失效（见 §3.2）。

### 风险 5：Host 匹配的可靠性

以 `c.Request.Host` 为准，小写 + trim + 去端口；**不信任 `X-Forwarded-Host`**（可伪造，会导致主站域名被触发 302 开放重定向）。若宝塔改写回源 Host，需要运维侧保留原 Host；这只影响 302 守卫，不影响静态资源正常提供。

### 风险 6：HTTPS 与混合内容

加速域名必须支持 HTTPS，否则主站 HTTPS 页面加载 HTTP 资源会被浏览器拦截。`fallback` 是 302 的 `Location`，不受混合内容限制，允许 http(s) 但建议 https；`domain` 只存 host，证书由运维保证。

### 风险 7：从旧版 SW 切换过来的过渡期

升级前浏览器可能已被旧版 `sw.js` 接管，它会用缓存中的主站资源应答请求，**开启 CDN 后的第一次访问仍可能命中旧缓存**。方案 C 必须：

1. 检测总开关，开启时注册 `service-worker.js`（注销脚本）而非 `sw.js`；
2. 注销脚本 `activate` 时执行 `caches.keys()` + `caches.delete()` 清掉 Workbox 缓存；
3. 注销后对当前页做一次受控刷新（沿用现有 `client.navigate(client.url)` 模式），让后续请求真正走 CDN。

这是**一次性**代价，之后不再有 SW 介入。


### 风险 8：管理员配置的本地图片路径（易漏，§2.3 已列全）

PWA 三个图标、站点 Logo、查看器图标、文件类型图标、登录图标都是管理员可配置字符串。其中前四类的默认值就是 `/static/img/*`，登录图标由管理员自行填写（也可能填本地路径），不处理都会回主站。处理原则：

- **只在值以 `/` 开头时加前缀**，`http(s)://` 外链原样保留，避免把第三方 URL 拼坏。
- **幂等**：若值已带当前 CDN 前缀则不再重复加（同一 URL 会经过 HTML 注入、Manifest、SiteConfig 多条路径）。
- 后台表单走 admin settings API 拿原始值，前台走 `siteConfig` 拿加速值，二者必须分开，不能让加速后的 URL 被保存回数据库。

### 风险 9：CDN 不可用与轮询的固有代价

- **无自动降级**：资源 URL 已写死为加速域名，某域名不可达时浏览器不会自动回主站。运维上需保证域名可用；管理端保留总开关，出问题可一键关掉恢复。第一版不做自动探测/回退（见 §5 第 6 项）。
- **轮询牺牲跨标签页缓存复用**：不同标签页可能分到不同域名，同一 hash 资源会在浏览器里缓存多份。这是"多域名轮询"的固有代价，用流量分摊换缓存效率，符合本需求。若某天改为按用户固定域名，可消除该代价（不在本次范围）。
- 已确认**没有 CSP / CORP 阻断**：全站唯一的 `Content-Security-Policy: sandbox` 只加在文件预览接口（`router.go:94`、`router.go:897`），静态资源不受影响。
- `siteScript` / `custom_html` 是管理员自由填写的 HTML，其中若引用静态路径由管理员自行保证；本功能不解析任意 HTML。

---

## 五、待确认问题与推荐方案

> 全部结合代码给出推荐；**待用户逐项拍板，当前均未擅自决定。**

| # | 待确认项                    | 推荐方案                                         | 代码/实际依据                                                                                   |
| - | ----------------------- | -------------------------------------------- | ----------------------------------------------------------------------------------------- |
| 1 | SW 策略：B 还是 C（A 已排除）     | **C**：CDN 模式下不注册功能性 SW                       | `navigateFallback: undefined`，SW 本就不支持离线打开页面；A 会造成主站+CDN 双重下载                             |
| 2 | 轮询粒度                    | **每次 `index.html` 请求选一个域名**，页面内统一            | `index.html` 已 `no-store`（`frontend.go:107`）；逐资源轮询收益几乎为零                                  |
| 3 | fallback 留空             | **保存时直接拒绝空值**（前端禁用保存 + 后端报错）                 | `service/admin/site.go:229` 的 `preprocessors` 可直接接入；短链 `FallbackForHost` 空值放行请求，对本功能是安全漏洞 |
| 4 | 是否信任 `X-Forwarded-Host` | **不信任**，只用 `c.Request.Host`（小写 + trim + 去端口） | 现有 `FallbackForHost`（`domains.go:679`）只做了小写 + trim、**未去端口**，新实现额外去端口更稳；信任可伪造头会导致开放重定向     |
| 5 | 域名是否都指向同一实例             | **必须是，请确认**                                  | 302 守卫、CORS 头、静态文件都由本实例提供；代码无法替你验证宝塔绑定                                                    |
| 6 | 预热/测试按钮                 | **第一版不做**                                    | 无现成健康检测设施；手工访问 `https://域名/assets/<hash文件>` 即可验证                                          |

---

## 六、验收标准

1. 功能关闭时，所有行为与现在完全一致（回归零差异）。
2. 开启并配置 1 个域名：抓包确认入口 JS/CSS、动态 chunk、字体、i18n 语言包、`/static/img/*`、PDF 资源、PWA 图标、访客首页图标、站点 Logo、查看器/文件类型图标、登录图标**全部从该域名加载**；主站只收到 HTML 文档、`manifest.json`、`service-worker.js`（338 B）。
3. 开启并配置 N 个域名：连续刷新，页面内静态资源域名在 N 个之间轮换；N=1 时不轮换（前提是 HTML 未被下游 CDN 缓存）。
4. 用加速域名访问 `/`、`/index.html`、`/admin/*`、`/api/*`、`/dav/*`、`/f/*`、`/s/*`、`/manifest.json`：全部 302 到该域名配置的跳转地址；访问 `/assets/xxx.js` 正常 200。
5. 管理端可增删域名、逐行启停、逐行设置跳转地址；总开关默认关；fallback 为空无法保存。
6. `go test` / `go build` / `npm run build` 全绿；无新增 tsc 错误。

---

## 七、工作量与交付顺序（确认后）

1. 后端设置项 + Provider + 管理端保存校验（含测试）
2. 302 守卫（含测试）
3. HTML 注入 + 静态响应 CORS（含测试）
4. PWA 图标三处前缀化（HTML / Manifest / 访客模板）
5. `GetSiteConfig` 按 login / explorer / default 分支前缀化 LoginProviders / Viewers+Icons / Logo
6. 前端 `assetUrl` 改造 + CSS 相对化插件
7. SW 策略落地（选项 C：按开关切换注册逻辑 + 注销脚本补清缓存）
8. 管理端 UI + 多语言
9. 全量验证
10. **等待你的打包指令**
