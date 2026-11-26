package explorer

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strings"

	htmlpkg "golang.org/x/net/html"
	"github.com/russross/blackfriday/v2"

	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/cluster/routes"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/manager"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	diag "github.com/cloudreve/Cloudreve/v4/service/diagnostics"
	"github.com/cloudreve/Cloudreve/v4/service/folderguard"
	"github.com/cloudreve/Cloudreve/v4/service/shortlink"
	"github.com/gin-gonic/gin"
)

type folderDirectLinkPage struct {
	SiteName string
	Folder   string
	Parent   string
	HasUp    bool
	Entries  []folderDirectLinkPageEntry
	// Readme is the sanitized HTML of the folder's README.md announcement;
	// empty when absent or when the feature is switched off. Rendered as
	// template.HTML because the markdown pipeline strips raw HTML.
	Readme template.HTML
}

type folderDirectLinkPageEntry struct {
	Name     string
	Url      string
	Size     string
	Folder   bool
	Updated  string
	IconText string
}

const folderDirectLinkPageTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<title>{{.Folder}} - {{.SiteName}}</title>
<style>
:root{color-scheme:light dark;--bg:#f7f8fa;--card:#fff;--fg:#1f2329;--muted:#6b7280;--line:#e5e7eb;--accent:#2563eb}
@media (prefers-color-scheme:dark){:root{--bg:#111418;--card:#181c21;--fg:#e6e8eb;--muted:#9aa3ad;--line:#2a2f36;--accent:#60a5fa}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Helvetica Neue",Arial,"Noto Sans",sans-serif}
.wrap{max-width:920px;margin:0 auto;padding:28px 16px 48px}
h1{font-size:20px;font-weight:600;margin:0 0 4px;word-break:break-all}
.meta{color:var(--muted);font-size:12px;margin-bottom:18px}
.list{background:var(--card);border:1px solid var(--line);border-radius:10px;overflow:hidden}
.row{display:flex;align-items:center;gap:12px;padding:11px 14px;border-top:1px solid var(--line);text-decoration:none;color:inherit}
.row:first-child{border-top:0}
.row:hover{background:rgba(37,99,235,.07)}
.icon{width:26px;height:26px;border-radius:6px;display:flex;align-items:center;justify-content:center;font-size:11px;font-weight:700;flex:0 0 auto;background:rgba(37,99,235,.12);color:var(--accent)}
.icon.folder{background:rgba(234,179,8,.16);color:#b45309}
.name{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.size{color:var(--muted);font-size:12px;white-space:nowrap}
.updated{color:var(--muted);font-size:12px;white-space:nowrap;width:150px;text-align:right}
@media (max-width:640px){.updated{display:none}.wrap{padding-top:18px}}
@media (max-width:400px){.size{display:none}}
.empty{padding:36px 16px;text-align:center;color:var(--muted)}
.readme{background:var(--card);border:1px solid var(--line);border-radius:10px;padding:14px 18px;margin-bottom:14px;max-height:480px;overflow:auto;font-size:13px;overflow-wrap:anywhere;word-break:break-word}
.readme h1,.readme h2,.readme h3{font-size:15px;margin:10px 0 6px}
.readme h1:first-child,.readme h2:first-child,.readme h3:first-child{margin-top:0}
.readme p{margin:6px 0}
.readme ul,.readme ol{margin:6px 0;padding-left:22px}
.readme code{background:rgba(127,127,127,.14);border-radius:4px;padding:1px 5px;font-family:ui-monospace,Consolas,monospace;font-size:12px}
.readme pre{background:rgba(127,127,127,.14);border-radius:8px;padding:10px 12px;overflow:auto}
.readme pre code{background:none;padding:0}
.readme table{border-collapse:collapse}
.readme td,.readme th{border:1px solid var(--line);padding:4px 10px}
.readme a{color:var(--accent)}
.readme img{max-width:100%}
.readme blockquote{border-left:3px solid var(--line);margin:6px 0;padding:2px 12px;color:var(--muted)}
</style>
</head>
<body>
<div class="wrap">
   <h1>{{.Folder}}</h1>
  <div class="meta">{{.SiteName}} &middot; {{len .Entries}} 个文件 / items</div>
  {{if .Readme}}<div class="readme">{{.Readme}}</div>{{end}}
  <div class="list">
    {{if .HasUp}}<a class="row" href="{{.Parent}}"><span class="icon folder">..</span><span class="name">..</span></a>{{end}}
    {{range .Entries}}
    <a class="row" href="{{.Url}}">
      <span class="icon{{if .Folder}} folder{{end}}">{{.IconText}}</span>
      <span class="name">{{.Name}}</span>
      <span class="size">{{.Size}}</span>
      <span class="updated">{{.Updated}}</span>
    </a>
    {{else}}
    <div class="empty">此文件夹为空 / This folder is empty.</div>
    {{end}}
  </div>
</div>
</body>
</html>`

var folderDirectLinkTemplate = template.Must(template.New("folder-direct-link").Parse(folderDirectLinkPageTemplate))

// RedirectFolderDirectLink renders a browse page for a folder direct link.
func RedirectFolderDirectLink(c *gin.Context, name string) error {
	dep := dependency.FromContext(c)
	settings := dep.SettingProvider()

	sourceLinkID := hashid.FromContext(c)
	ctx := context.WithValue(c, inventory.LoadDirectLinkFile{}, true)
	ctx = context.WithValue(ctx, inventory.LoadFileEntity{}, true)
	ctx = context.WithValue(ctx, inventory.LoadFileUser{}, true)
	ctx = context.WithValue(ctx, inventory.LoadUserGroup{}, true)
	dl, err := dep.DirectLinkClient().GetByNameID(ctx, sourceLinkID, name)
	if err != nil {
		// Folder links follow the same repair flow as file links: an admin rule
		// turns a dead path into a 302 instead of a 404.
		if target, ok := diag.LookupRedirect(c.Request.Context(), dep, c.Request.URL.Path); ok {
			c.Header("Cache-Control", "no-store")
			c.Redirect(http.StatusFound, target)
			return nil
		}
		return serializer.NewError(serializer.CodeNotFound, "direct link not found", err)
	}

	m := manager.NewFileManager(dep, dl.Edges.File.Edges.Owner)
	defer m.Recycle()

	// Optional password protection (opt-in per link): an empty hash passes
	// straight through, a protected link renders the unlock form until a
	// valid cookie is present. A failed hash lookup (e.g. the column not
	// migrated yet) degrades to "no password" with a warning instead of
	// turning every folder link into a 404. The "download only" scope leaves
	// the browsing page open on purpose.
	if hash, hashErr := dep.DirectLinkClient().GetPasswordHash(ctx, dl.ID); hashErr == nil {
		scope, scopeErr := dep.DirectLinkClient().GetPasswordScope(ctx, dl.ID)
		if scopeErr != nil || (scope != inventory.PasswordScopeListingOnly && scope != inventory.PasswordScopeDownloadOnly) {
			if !folderguard.Ensure(c, dep, dl.ID, hash) {
				return nil
			}
		}
	} else {
		dep.Logger().Warning("Failed to read the folder link password (id %d): %s", dl.ID, hashErr)
	}

	// The listing needs entity policy information to build child download URLs.
	managerCtx := context.WithValue(ctx, inventory.LoadFileEntity{}, true)
	listing, err := m.GetFolderDirectLinkEntries(managerCtx, dl)
	if err != nil {
		return err
	}

	// Download-only scope: the visitor may browse the listing, but the row
	// links must not hand out the direct child URLs - point them at the
	// guarded sub-path instead, so clicking a file leads through the
	// password gate (unlock bounces straight to the download).
	downloadOnlyLocked := false
	if hash, hashErr := dep.DirectLinkClient().GetPasswordHash(ctx, dl.ID); hashErr == nil && hash != "" {
		if scope, scopeErr := dep.DirectLinkClient().GetPasswordScope(ctx, dl.ID); scopeErr == nil &&
			scope == inventory.PasswordScopeDownloadOnly && !folderguard.Unlocked(c, dep, dl.ID, hash) {
			downloadOnlyLocked = true
		}
	}
	listingBase := c.Request.URL.EscapedPath()

	page := folderDirectLinkPage{
		SiteName: firstNonEmpty(settings.SiteBasic(c).Name, "Cloudreve"),
		Folder:   listing.Folder.Name(),
	}
	// Optional README.md announcement (opt-in per folder: the file must exist,
	// and the admin switch only gates whether the feature is available at all).
	// While a download-only lock is active the announcement must resolve
	// relative references to the guarded path too, or it would hand out the
	// direct download URLs for free.
	readmeGuardBase := ""
	if downloadOnlyLocked {
		readmeGuardBase = listingBase
	}
	if shortlink.LoadSettings(c, dep).FolderLinkReadme {
		page.Readme = fetchFolderReadme(managerCtx, m, listing.Entries, readmeGuardBase)
	}
	// Uri() is guaranteed non-nil here (GetFolderDirectLinkEntries rejects
	// otherwise), but DirUri is still called defensively.
	folderUri := listing.Folder.Uri(false)
	if folderUri == nil {
		return serializer.NewError(serializer.CodeNotFound, "direct link folder not found", nil)
	}
	parentUri := folderUri.DirUri()
	if parentUri != nil && !listing.Folder.IsRootFolder() {
		parentLink, parentErr := m.GetDirectLink(
			context.WithValue(ctx, manager.DirectLinkReuseCtx{}, true), parentUri)
		if parentErr == nil && len(parentLink) > 0 {
			page.Parent = parentLink[0].Url
			page.HasUp = true
		}
	}

	for _, entry := range listing.Entries {
		icon := strings.ToUpper(strings.TrimPrefix(extension(entry.File.Name()), "."))
		if icon == "" {
			icon = "FILE"
		}
		if len(icon) > 4 {
			icon = icon[:4]
		}
		if entry.Folder {
			icon = "DIR"
		}

		entryURL := entry.Url
		if downloadOnlyLocked && !entry.Folder {
			// Files point at the guarded sub-path (the download gate) until
			// the visitor unlocks. Folder rows keep their own link: browsing
			// a sub folder stays free in this scope, only downloads are gated.
			entryURL = listingBase + "/" + url.PathEscape(entry.File.Name())
		}
		page.Entries = append(page.Entries, folderDirectLinkPageEntry{
			Name:     entry.File.Name(),
			Url:      entryURL,
			Size:     formatDirectLinkSize(entry.File, entry.Folder),
			Folder:   entry.Folder,
			Updated:  entry.File.UpdatedAt().Local().Format("2006-01-02 15:04"),
			IconText: icon,
		})
	}

	c.Header("Cache-Control", "no-store")
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(http.StatusOK)
	return folderDirectLinkTemplate.Execute(c.Writer, page)
}

// RedirectFolderSubLink resolves a relative path under a folder direct link
// ("/f/{folder}/{folderName}/{sub/path}") to that child's own direct link and
// redirects the visitor to it. Intermediate segments must be folders; the last
// segment may be a file (302 to its direct link) or a folder (302 to the
// browsable listing of the whole folder).
func RedirectFolderSubLink(c *gin.Context, name, subpath string) error {
	dep := dependency.FromContext(c)

	sourceLinkID := hashid.FromContext(c)
	ctx := context.WithValue(c, inventory.LoadDirectLinkFile{}, true)
	ctx = context.WithValue(ctx, inventory.LoadFileEntity{}, true)
	ctx = context.WithValue(ctx, inventory.LoadFileUser{}, true)
	ctx = context.WithValue(ctx, inventory.LoadUserGroup{}, true)
	dl, err := dep.DirectLinkClient().GetByNameID(ctx, sourceLinkID, name)
	if err != nil {
		// Dead paths follow the same repair flow as every other direct link.
		if target, ok := diag.LookupRedirect(c.Request.Context(), dep, c.Request.URL.Path); ok {
			c.Header("Cache-Control", "no-store")
			c.Redirect(http.StatusFound, target)
			return nil
		}
		return serializer.NewError(serializer.CodeNotFound, "direct link not found", err)
	}

	if linkType, typeErr := dep.DirectLinkClient().GetType(ctx, dl.ID); typeErr != nil ||
		linkType != inventory.DirectLinkTypeFolder {
		return serializer.NewError(serializer.CodeNotFound, "direct link is not a folder", nil)
	}

	// Same optional password gate as the listing page: a protected folder
	// never resolves children without a valid unlock cookie - unless the
	// owner chose the "listing only" scope, where knowing the file name is
	// the intended access token. A failed hash lookup degrades to "no
	// password" with a warning, same as the listing.
	if hash, hashErr := dep.DirectLinkClient().GetPasswordHash(ctx, dl.ID); hashErr == nil {
		scope, scopeErr := dep.DirectLinkClient().GetPasswordScope(ctx, dl.ID)
		if scopeErr != nil || scope != inventory.PasswordScopeListingOnly {
			if !folderguard.Ensure(c, dep, dl.ID, hash) {
				return nil
			}
		}
	} else {
		dep.Logger().Warning("Failed to read the folder link password (id %d): %s", dl.ID, hashErr)
	}

	owner := dl.Edges.File.Edges.Owner
	m := manager.NewFileManager(dep, owner)
	defer m.Recycle()

	child, childErr := m.GetFolderDirectLinkChild(ctx, dl, subpath)
	if childErr != nil {
		var serErr *serializer.AppError
		if errors.As(childErr, &serErr) && serErr.Code == serializer.CodeEntityNotExist {
			// Dead child paths follow the same repair flow.
			if target, ok := diag.LookupRedirect(c.Request.Context(), dep, c.Request.URL.Path); ok {
				c.Header("Cache-Control", "no-store")
				c.Redirect(http.StatusFound, target)
				return nil
			}
		}
		return childErr
	}

	childUri := child.Uri(false)
	if childUri == nil {
		return serializer.NewError(serializer.CodeNotFound, "child has no resolvable URI", nil)
	}

	if child.Type() == types.FileTypeFolder {
		// Direct the visitor to the browsable listing of that sub folder.
		childHash := hashid.EncodeSourceLinkID(dep.HashIDEncoder(), dl.ID)
		c.Header("Cache-Control", "no-store")
		c.Redirect(http.StatusFound, routes.MasterFolderDirectLink(
			dep.SettingProvider().SiteURL(c), childHash, name).String())
		return nil
	}

	reuseCtx := context.WithValue(ctx, manager.DirectLinkReuseCtx{}, true)

	// File audit gate: a child flagged as violating must not be reachable via
	// the folder sub-path either. GetDirectLink below enforces the same rule
	// (its guard turns the request into an error), but checking here renders
	// the friendly blocked page instead of a bare 404 JSON.
	if child.Type() != types.FileTypeFolder {
		if err := inventory.FileAuditEnsureAllowed(c, child.ID(), inventory.FileAuditActionDirectLink); err != nil {
			shortlink.ViolatedPage(c, dep, child.ID())
			return nil
		}
	}

	links, linkErr := m.GetDirectLink(reuseCtx, childUri)
	if linkErr != nil || len(links) == 0 {
		return serializer.NewError(serializer.CodeNotFound, "failed to generate the child direct link", linkErr)
	}
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusFound, links[0].Url)
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// maxReadmeSize bounds the README.md announcement; larger files are ignored.
const maxReadmeSize = 256 * 1024

// fetchFolderReadme reads the README.md of the linked folder and renders it
// as the listing announcement. The feature is entirely optional and must
// never break the listing: a missing README, an oversize file or any read
// failure simply yields an empty announcement. Raw HTML inside the markdown
// is stripped by the renderer (SkipHTML) and the output additionally passes
// an attribute sanitizer, so it is safe to embed. Relative image/link
// references resolve to the direct link of the matching child entry - unless
// guardedBase is set (download-only scope, not yet unlocked), in which case
// they resolve to the password-guarded sub-path so the announcement cannot
// leak download URLs.
func fetchFolderReadme(ctx context.Context, m manager.FileManager, entries []manager.FolderDirectLinkEntry, guardedBase string) template.HTML {
	links := make(map[string]string, len(entries))
	for _, entry := range entries {
		if guardedBase != "" {
			links[entry.File.Name()] = guardedBase + "/" + url.PathEscape(entry.File.Name())
		} else {
			links[entry.File.Name()] = entry.Url
		}
	}
	for _, entry := range entries {
		if entry.Folder || !strings.EqualFold(entry.File.Name(), "README.md") {
			continue
		}
		if entry.File.Size() > maxReadmeSize {
			return ""
		}

		es, err := m.GetEntitySource(ctx, entry.File.PrimaryEntityID())
		if err != nil {
			return ""
		}
		raw, readErr := io.ReadAll(io.LimitReader(es, maxReadmeSize+1))
		_ = es.Close()
		if readErr != nil || len(raw) > maxReadmeSize || len(raw) == 0 {
			return ""
		}

		renderer := blackfriday.NewHTMLRenderer(blackfriday.HTMLRendererParameters{
			Flags: blackfriday.SkipHTML,
		})
		rendered := blackfriday.Run(raw, blackfriday.WithRenderer(renderer))
		rendered = []byte(sanitizeReadmeHTML(string(rendered), links, guardedBase != ""))
		return template.HTML(rendered)
	}
	return ""
}

// sanitizeReadmeHTML removes event handlers, dangerous URL schemes and
// script-class elements from the rendered announcement. The markdown
// renderer already strips raw HTML, but it does NOT validate the link
// scheme: a README could otherwise embed javascript: links that execute in
// the site origin for anonymous visitors. Relative image/link references
// are rewritten to the direct link of the matching child entry so that
// assets stored in the folder render correctly. While guarded (download-only
// scope, not yet unlocked) image nodes degrade into clickable links: an img
// whose src points at the password page would only render as a broken image.
func sanitizeReadmeHTML(rendered string, links map[string]string, guarded bool) string {
	doc, err := htmlpkg.Parse(strings.NewReader(rendered))
	if err != nil {
		return ""
	}
	sanitizeReadmeNode(doc, links, guarded)

	var body *htmlpkg.Node
	var findBody func(*htmlpkg.Node)
	findBody = func(n *htmlpkg.Node) {
		if body != nil {
			return
		}
		if n.Type == htmlpkg.ElementNode && n.Data == "body" {
			body = n
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			findBody(child)
		}
	}
	findBody(doc)
	if body == nil {
		return ""
	}

	var buf strings.Builder
	for child := body.FirstChild; child != nil; child = child.NextSibling {
		if err := htmlpkg.Render(&buf, child); err != nil {
			return ""
		}
	}
	return buf.String()
}

// attrValue returns the (case-insensitive) attribute value of a node.
func attrValue(attrs []htmlpkg.Attribute, key string) string {
	for _, a := range attrs {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func sanitizeReadmeNode(n *htmlpkg.Node, links map[string]string, guarded bool) {
	// Common attribute normalization first: strip event handlers, unsafe URL
	// schemes and resolve sibling references for src/href. This runs for
	// EVERY node - including the guarded img branch below, which builds its
	// link from the already-sanitized attributes.
	kept := n.Attr[:0]
	for _, a := range n.Attr {
		key := strings.ToLower(a.Key)
		// Event handlers are never safe here.
		if strings.HasPrefix(key, "on") {
			continue
		}
		if key == "href" || key == "src" {
			if !isSafeReadmeURL(a.Val) {
				continue
			}
			// A reference to a sibling entry (e.g. "![](shot.png)") resolves
			// to that child's direct link; unmatched relative paths would
			// only 404 against the listing URL, so they are dropped.
			if resolved, ok := resolveReadmeRef(a.Val, links); ok {
				a.Val = resolved
			} else if isRelativeReadmeRef(a.Val) {
				continue
			}
		}
		kept = append(kept, a)
	}
	n.Attr = kept

	// While guarded, an <img> whose src was resolved to the password page
	// renders as a broken image; degrade it into a clickable link instead
	// (unlocking on click makes the announcement usable again).
	if guarded && n.Type == htmlpkg.ElementNode && strings.EqualFold(n.Data, "img") {
		src := attrValue(n.Attr, "src")
		if src != "" {
			// Replace the img node with <a href="guarded">alt or src</a>;
			// the src has already passed the scheme check above.
			label := attrValue(n.Attr, "alt")
			if !isSafeReadmeURL(label) {
				label = ""
			}
			if label == "" {
				label = "🖼️"
			}
			link := &htmlpkg.Node{
				Type: htmlpkg.ElementNode,
				Data: "a",
				Attr: []htmlpkg.Attribute{{Key: "href", Val: src}},
			}
			link.AppendChild(&htmlpkg.Node{Type: htmlpkg.TextNode, Data: label})
			if n.Parent != nil {
				n.Parent.InsertBefore(link, n)
				n.Parent.RemoveChild(n)
			}
		}
		return
	}

	for child := n.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == htmlpkg.ElementNode {
			switch strings.ToLower(child.Data) {
			case "script", "iframe", "object", "embed":
				n.RemoveChild(child)
				child = next
				continue
			}
		}
		sanitizeReadmeNode(child, links, guarded)
		child = next
	}
}

// isSafeReadmeURL allows relative links and safe absolute schemes; data: is
// restricted to images (inline base64 assets).
func isSafeReadmeURL(v string) bool {
	t := strings.TrimSpace(strings.ToLower(v))
	if strings.HasPrefix(t, "javascript:") || strings.HasPrefix(t, "vbscript:") {
		return false
	}
	if strings.HasPrefix(t, "data:") && !strings.HasPrefix(t, "data:image/") {
		return false
	}
	return true
}

// isRelativeReadmeRef reports whether the reference points into the folder
// rather than at an absolute address or an in-page anchor.
func isRelativeReadmeRef(v string) bool {
	t := strings.TrimSpace(strings.ToLower(v))
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "/") ||
		strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") ||
		strings.HasPrefix(t, "mailto:") || strings.HasPrefix(t, "data:") {
		return false
	}
	for s := range readmeKnownSchemes {
		if strings.HasPrefix(t, s) {
			return false
		}
	}
	return true
}

// resolveReadmeRef rewrites a relative reference to the direct link of the
// matching child entry.
func resolveReadmeRef(v string, links map[string]string) (string, bool) {
	if url, ok := links[strings.TrimSpace(v)]; ok {
		return url, true
	}
	// Markdown authors often reference "sub/file.png": try the base name.
	if idx := strings.LastIndexAny(v, "/\\"); idx >= 0 {
		if url, ok := links[v[idx+1:]]; ok {
			return url, true
		}
	}
	return "", false
}

var readmeKnownSchemes = map[string]bool{
	"tel:": true, "ftp:": true, "ftps:": true, "ws:": true, "wss:": true,
}

func formatDirectLinkSize(file fs.File, folder bool) string {
	if folder {
		return ""
	}
	return humanSize(file.Size())
}

func humanSize(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit && exp < 5; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(size)/float64(div), "KMGTPE"[exp])
}

func extension(name string) string {
	idx := strings.LastIndex(name, ".")
	if idx < 0 {
		return ""
	}
	return name[idx:]
}
