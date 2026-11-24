package folderguard

import "html/template"

// The password page reuses the visual language of the folder listing page:
// same CSS variables, light/dark aware, mobile friendly.

const passwordPageTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>Password required</title>
<style>
:root{color-scheme:light dark;--bg:#f7f8fa;--card:#fff;--fg:#1f2329;--muted:#6b7280;--line:#e5e7eb;--accent:#2563eb}
@media (prefers-color-scheme:dark){:root{--bg:#111418;--card:#181c21;--fg:#e6e8eb;--muted:#9aa3ad;--line:#2a2f36;--accent:#60a5fa}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Helvetica Neue",Arial,"Noto Sans",sans-serif}
.wrap{max-width:380px;margin:0 auto;padding:64px 16px}
.card{background:var(--card);border:1px solid var(--line);border-radius:10px;padding:24px}
h1{font-size:17px;font-weight:600;margin:0 0 6px}
p{color:var(--muted);font-size:13px;margin:0 0 16px}
.err{color:#dc2626;font-size:13px;margin:0 0 12px}
input[type=password]{width:100%;padding:9px 12px;border:1px solid var(--line);border-radius:8px;background:var(--bg);color:var(--fg);font-size:16px;margin-bottom:12px}
button{width:100%;padding:9px 12px;border:0;border-radius:8px;background:var(--accent);color:#fff;font-size:14px;font-weight:600;cursor:pointer}
button:hover{filter:brightness(.94)}
@media (max-width:400px){.wrap{padding:32px 12px}.card{padding:18px 16px}}
</style>
</head>
<body>
<div class="wrap">
  <div class="card">
    <h1>此文件夹受密码保护 / Password required</h1>
    <p>请输入所有者提供的访问密码继续。 / Enter the password provided by the owner to continue.</p>
    {{if .Message}}<p class="err">{{.Message}}</p>{{end}}
    <form method="post" action="{{.Action}}">
      <input type="password" name="password" placeholder="访问密码 / Password" autofocus required>
      <button type="submit">解锁 / Unlock</button>
    </form>
  </div>
</div>
</body>
</html>`

var passwordTemplate = template.Must(template.New("folder-password").Parse(passwordPageTemplate))
