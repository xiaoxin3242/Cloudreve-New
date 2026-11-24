// Front-end copy of the built-in guest home template; the backend serves the
// same content when the custom HTML is empty (service/guesthome/template.go).
export const DEFAULT_GUEST_HOME_TEMPLATE = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{SiteTitle}</title>
<meta name="description" content="{SiteDescription}">
<link rel="icon" href="{PwaSmallIcon}">
<style>
:root{--bg:#f7f8fa;--card:#fff;--fg:#1f2329;--muted:#6b7280;--line:#e5e7eb;--accent:{DefaultThemeColor};--accent-fg:#fff}
@media (prefers-color-scheme:dark){:root{--bg:#111418;--card:#181c21;--fg:#e6e8eb;--muted:#9aa3ad;--line:#2a2f36;--accent:{DefaultThemeColor}}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Helvetica Neue",Arial,"Noto Sans SC",sans-serif}
.topbar{display:flex;align-items:center;gap:10px;max-width:1080px;margin:0 auto;padding:16px 20px}
.topbar img{width:28px;height:28px;border-radius:6px}
.topbar .brand{font-weight:700;font-size:16px}
.topbar .spacer{flex:1}
.topbar a{color:var(--accent);text-decoration:none;font-size:14px;margin-left:14px;white-space:nowrap}
.hero{max-width:820px;margin:0 auto;padding:72px 20px 48px;text-align:center}
.hero h1{font-size:clamp(26px,5vw,42px);margin:0 0 14px;line-height:1.25}
.hero p{color:var(--muted);font-size:clamp(14px,2.4vw,17px);margin:0 auto 30px;max-width:560px}
.actions{display:flex;gap:12px;justify-content:center;flex-wrap:wrap}
.btn{display:inline-block;padding:11px 28px;border-radius:10px;text-decoration:none;font-size:15px;font-weight:600;transition:filter .15s}
.btn:hover{filter:brightness(.94)}
.btn.primary{background:var(--accent);color:var(--accent-fg)}
.btn.ghost{border:1px solid var(--line);color:var(--fg);background:var(--card)}
.features{max-width:1080px;margin:0 auto;padding:16px 20px 56px;display:grid;grid-template-columns:repeat(4,1fr);gap:14px}
.feature{background:var(--card);border:1px solid var(--line);border-radius:12px;padding:20px 16px;text-align:center}
.feature .fi{font-size:26px;margin-bottom:8px}
.feature h3{font-size:15px;margin:0 0 6px}
.feature p{color:var(--muted);font-size:13px;margin:0}
footer{border-top:1px solid var(--line);color:var(--muted);font-size:13px;text-align:center;padding:22px 16px}
footer a{color:var(--muted)}
@media (max-width:900px){.features{grid-template-columns:repeat(2,1fr)}}
@media (max-width:520px){.features{grid-template-columns:1fr}.hero{padding:48px 16px 36px}}
</style>
</head>
<body>
<div class="topbar">
  <img src="{PwaMediumIcon}" alt="">
  <span class="brand">{SiteName}</span>
  <span class="spacer"></span>
  <a href="{LoginURL}">登录</a>
  {if RegisterEnabled}<a href="{RegisterURL}">注册</a>{/if}
</div>
<div class="hero">
  <h1>{SiteName}</h1>
  <p>{SiteDescription}</p>
  <div class="actions">
    <a class="btn primary" href="{LoginURL}">立即登录</a>
    {if RegisterEnabled}<a class="btn ghost" href="{RegisterURL}">免费注册</a>{/if}
  </div>
</div>
<div class="features">
  <div class="feature"><div class="fi">⚡</div><h3>极速上传</h3><p>大文件秒传与断点续传</p></div>
  <div class="feature"><div class="fi">🔗</div><h3>直链外发</h3><p>一键生成文件直链与短链</p></div>
  <div class="feature"><div class="fi">📁</div><h3>文件夹分享</h3><p>整个文件夹一条链接直达</p></div>
  <div class="feature"><div class="fi">🛡️</div><h3>安全可控</h3><p>密码、防盗链与访问统计</p></div>
</div>
<footer>
  &copy; {Year} {SiteName} · 共 {UserCount} 位用户 · {Version}
</footer>
{SiteScript}
</body>
</html>`;

/** Variable reference shown in the admin editor. */
export const GUEST_HOME_VARIABLES: { name: string; en: string }[] = [
  { name: "{SiteName}", en: "Site name" },
  { name: "{SiteTitle}", en: "Site title" },
  { name: "{SiteDescription}", en: "Site description" },
  { name: "{SiteNotice}", en: "Site notice text" },
  { name: "{SiteURL}", en: "Site URL" },
  { name: "{LoginURL}", en: "Login page URL" },
  { name: "{RegisterURL}", en: "Register page URL" },
  { name: "{RegisterEnabled}", en: `"1" when registration is open (use with {if} blocks)` },
  { name: "{PwaSmallIcon}", en: "Small PWA icon URL" },
  { name: "{PwaMediumIcon}", en: "Medium PWA icon URL" },
  { name: "{DefaultThemeColor}", en: "Default theme color" },
  { name: "{SiteScript}", en: "Custom site script (injected at the end of body)" },
  { name: "{Year}", en: "Current year" },
  { name: "{Version}", en: "Program version" },
  { name: "{UserCount}", en: "Registered user count (cached 10 min)" },
];
