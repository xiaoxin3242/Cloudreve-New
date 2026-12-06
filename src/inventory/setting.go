package inventory

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/ent/setting"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/cache"
	"github.com/cloudreve/Cloudreve/v4/pkg/util"
	"github.com/gofrs/uuid"
)

type (
	SettingClient interface {
		TxOperator
		// Get gets a setting value from DB, returns error if setting cannot be found.
		Get(ctx context.Context, name string) (string, error)
		// Set sets a setting value to DB.
		Set(ctx context.Context, settings map[string]string) error
		// Gets gets multiple setting values from DB, returns error if any setting cannot be found.
		Gets(ctx context.Context, names []string) (map[string]string, error)
	}
)

// NewSettingClient creates a new SettingClient
func NewSettingClient(client *ent.Client, kv cache.Driver) SettingClient {
	return &settingClient{client: client, kv: kv}
}

type settingClient struct {
	client *ent.Client
	kv     cache.Driver
}

// SetClient sets the client for the setting client
func (c *settingClient) SetClient(newClient *ent.Client) TxOperator {
	return &settingClient{client: newClient, kv: c.kv}
}

// GetClient gets the client for the setting client
func (c *settingClient) GetClient() *ent.Client {
	return c.client
}

func (c *settingClient) Get(ctx context.Context, name string) (string, error) {
	s, err := c.client.Setting.Query().Where(setting.Name(name)).Only(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to query setting %q from DB: %w", name, err)
	}

	return s.Value, nil
}

func (c *settingClient) Gets(ctx context.Context, names []string) (map[string]string, error) {
	settings := make(map[string]string)
	res, err := c.client.Setting.Query().Where(setting.NameIn(names...)).All(ctx)
	if err != nil {
		return nil, err
	}

	for _, s := range res {
		settings[s.Name] = s.Value
	}

	return settings, nil
}

func (c *settingClient) Set(ctx context.Context, settings map[string]string) error {
	for k, v := range settings {
		// Settings added by a later version (for example the real-name in-progress
		// notice) may not exist in the table yet. A plain UPDATE then affects zero
		// rows without returning an error, so the admin page reported "saved" while
		// the value was silently dropped.
		affected, err := c.client.Setting.Update().Where(setting.Name(k)).SetValue(v).Save(ctx)
		if err != nil {
			return fmt.Errorf("failed to update setting %q: %w", k, err)
		}
		if affected > 0 {
			continue
		}

		if _, err := c.client.Setting.Create().SetName(k).SetValue(v).Save(ctx); err != nil {
			if ent.IsConstraintError(err) {
				// A concurrent save inserted the row first; update it instead.
				if _, retryErr := c.client.Setting.Update().Where(setting.Name(k)).SetValue(v).Save(ctx); retryErr == nil {
					continue
				}
			}
			return fmt.Errorf("failed to create setting %q: %w", k, err)
		}
	}

	return nil
}

var (
	defaultIcons = []types.FileTypeIconSetting{
		{
			Exts:  []string{"mp3", "flac", "ape", "wav", "acc", "ogg", "m4a"},
			Icon:  "audio",
			Color: "#651fff",
		},
		{
			Exts:  []string{"m3u8", "mp4", "flv", "avi", "wmv", "mkv", "rm", "rmvb", "mov", "ogv"},
			Icon:  "video",
			Color: "#d50000",
		},
		{
			Exts:  []string{"bmp", "iff", "png", "gif", "jpg", "jpeg", "psd", "svg", "webp", "heif", "heic", "tiff", "avif"},
			Icon:  "image",
			Color: "#d32f2f",
		},
		{
			Exts:  []string{"3fr", "ari", "arw", "bay", "braw", "crw", "cr2", "cr3", "cap", "dcs", "dcr", "dng", "drf", "eip", "erf", "fff", "gpr", "iiq", "k25", "kdc", "mdc", "mef", "mos", "mrw", "nef", "nrw", "obm", "orf", "pef", "ptx", "pxn", "r3d", "raf", "raw", "rwl", "rw2", "rwz", "sr2", "srf", "srw", "tif", "x3f"},
			Icon:  "raw",
			Color: "#d32f2f",
		},
		{
			Exts:  []string{"pdf"},
			Color: "#f44336",
			Icon:  "pdf",
		},
		{
			Exts:  []string{"doc", "docx"},
			Color: "#538ce5",
			Icon:  "word",
		},
		{
			Exts:  []string{"ppt", "pptx"},
			Color: "#EF633F",
			Icon:  "ppt",
		},
		{
			Exts:  []string{"xls", "xlsx", "csv"},
			Color: "#4caf50",
			Icon:  "excel",
		},
		{
			Exts:  []string{"txt", "html"},
			Color: "#607d8b",
			Icon:  "text",
		},
		{
			Exts:  []string{"torrent"},
			Color: "#5c6bc0",
			Icon:  "torrent",
		},
		{
			Exts:  []string{"zip", "gz", "xz", "tar", "rar", "7z", "bz2", "z"},
			Color: "#f9a825",
			Icon:  "zip",
		},
		{
			Exts:  []string{"exe", "msi"},
			Color: "#1a237e",
			Icon:  "exe",
		},
		{
			Exts:  []string{"apk"},
			Color: "#8bc34a",
			Icon:  "android",
		},
		{
			Exts:  []string{"go"},
			Color: "#16b3da",
			Icon:  "go",
		},
		{
			Exts:  []string{"py"},
			Color: "#3776ab",
			Icon:  "python",
		},
		{
			Exts:  []string{"c"},
			Color: "#a4c639",
			Icon:  "c",
		},
		{
			Exts:  []string{"cpp"},
			Color: "#f34b7d",
			Icon:  "cpp",
		},
		{
			Exts:  []string{"js", "jsx"},
			Color: "#f4d003",
			Icon:  "js",
		},
		{
			Exts:  []string{"epub"},
			Color: "#81b315",
			Icon:  "book",
		},
		{
			Exts:      []string{"rs"},
			Color:     "#000",
			ColorDark: "#fff",
			Icon:      "rust",
		},
		{
			Exts:  []string{"drawio"},
			Color: "#F08705",
			Icon:  "flowchart",
		},
		{
			Exts:  []string{"dwb"},
			Color: "#F08705",
			Icon:  "whiteboard",
		},
		{
			Exts:      []string{"md"},
			Color:     "#383838",
			ColorDark: "#cbcbcb",
			Icon:      "markdown",
		},
		{
			Img:  "/static/img/viewers/excalidraw.svg",
			Exts: []string{"excalidraw"},
		},
	}

	defaultFileViewers = []types.ViewerGroup{
		{
			Viewers: []types.Viewer{
				{
					ID:          "music",
					Type:        types.ViewerTypeBuiltin,
					DisplayName: "fileManager.musicPlayer",
					Exts:        []string{"mp3", "ogg", "wav", "flac", "m4a"},
				},
				{
					ID:          "epub",
					Type:        types.ViewerTypeBuiltin,
					DisplayName: "fileManager.epubViewer",
					Exts:        []string{"epub"},
				},
				{
					ID:          "googledocs",
					Type:        types.ViewerTypeCustom,
					DisplayName: "fileManager.googledocs",
					Icon:        "/static/img/viewers/gdrive.png",
					Url:         "https://docs.google.com/gview?url={$src}&embedded=true",
					Exts:        []string{"jpeg", "png", "gif", "tiff", "bmp", "webm", "mpeg4", "3gpp", "mov", "avi", "mpegps", "wmv", "flv", "txt", "css", "html", "php", "c", "cpp", "h", "hpp", "js", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "pdf", "pages", "ai", "psd", "tiff", "dxf", "svg", "eps", "ps", "ttf", "xps"},
					MaxSize:     26214400,
				},
				{
					ID:          "m365online",
					Type:        types.ViewerTypeCustom,
					DisplayName: "fileManager.m365viewer",
					Icon:        "/static/img/viewers/m365.svg",
					Url:         "https://view.officeapps.live.com/op/view.aspx?src={$src}",
					Exts:        []string{"doc", "docx", "docm", "dotm", "dotx", "xlsx", "xlsb", "xls", "xlsm", "pptx", "ppsx", "ppt", "pps", "pptm", "potm", "ppam", "potx", "ppsm"},
					MaxSize:     10485760,
				},
				{
					ID:          "pdf",
					Type:        types.ViewerTypeBuiltin,
					DisplayName: "fileManager.pdfViewer",
					Exts:        []string{"pdf"},
				},
				{
					ID:          "video",
					Type:        types.ViewerTypeBuiltin,
					Icon:        "/static/img/viewers/artplayer.png",
					DisplayName: "Artplayer",
					Exts:        []string{"mp4", "mkv", "webm", "avi", "mov", "m3u8", "flv"},
				},
				{
					ID:          "markdown",
					Type:        types.ViewerTypeBuiltin,
					DisplayName: "fileManager.markdownEditor",
					Exts:        []string{"md"},
					Templates: []types.NewFileTemplate{
						{
							Ext:         "md",
							DisplayName: "Markdown",
						},
					},
				},
				{
					ID:          "drawio",
					Type:        types.ViewerTypeBuiltin,
					Icon:        "/static/img/viewers/drawio.svg",
					DisplayName: "draw.io",
					Exts:        []string{"drawio", "dwb"},
					Props: map[string]string{
						"host": "https://embed.diagrams.net",
					},
					Templates: []types.NewFileTemplate{
						{
							Ext:         "drawio",
							DisplayName: "fileManager.diagram",
						},
						{
							Ext:         "dwb",
							DisplayName: "fileManager.whiteboard",
						},
					},
				},
				{
					ID:          "image",
					Type:        types.ViewerTypeBuiltin,
					DisplayName: "fileManager.imageViewer",
					Exts:        []string{"bmp", "png", "gif", "jpg", "jpeg", "svg", "webp", "heic", "heif"},
				},
				{
					ID:          "monaco",
					Type:        types.ViewerTypeBuiltin,
					Icon:        "/static/img/viewers/monaco.svg",
					DisplayName: "fileManager.monacoEditor",
					Exts:        []string{"md", "txt", "json", "php", "py", "bat", "c", "h", "cpp", "hpp", "cs", "css", "dockerfile", "go", "html", "htm", "ini", "java", "js", "jsx", "less", "lua", "sh", "sql", "xml", "yaml"},
					Templates: []types.NewFileTemplate{
						{
							Ext:         "txt",
							DisplayName: "fileManager.text",
						},
					},
				},
				{
					ID:          "photopea",
					Type:        types.ViewerTypeBuiltin,
					Icon:        "/static/img/viewers/photopea.png",
					DisplayName: "Photopea",
					Exts:        []string{"psd", "ai", "indd", "xcf", "xd", "fig", "kri", "clip", "pxd", "pxz", "cdr", "ufo", "afphoyo", "svg", "esp", "pdf", "pdn", "wmf", "emf", "png", "jpg", "jpeg", "gif", "webp", "ico", "icns", "bmp", "avif", "heic", "jxl", "ppm", "pgm", "pbm", "tiff", "dds", "iff", "anim", "tga", "dng", "nef", "cr2", "cr3", "arw", "rw2", "raf", "orf", "gpr", "3fr", "fff"},
				},
				{
					ID:          "excalidraw",
					Type:        types.ViewerTypeBuiltin,
					Icon:        "/static/img/viewers/excalidraw.svg",
					DisplayName: "Excalidraw",
					Exts:        []string{"excalidraw"},
					Templates: []types.NewFileTemplate{
						{
							Ext:         "excalidraw",
							DisplayName: "Excalidraw",
						},
					},
				},
				{
					ID:          "archive",
					Type:        types.ViewerTypeBuiltin,
					DisplayName: "fileManager.archivePreview",
					Exts:        []string{"zip", "7z"},
					RequiredGroupPermission: []types.GroupPermission{
						types.GroupPermissionArchiveTask,
					},
				},
			},
		},
	}

	defaultFileProps = []types.CustomProps{
		{
			ID:   "description",
			Type: types.CustomPropsTypeText,
			Name: "fileManager.description",
			Icon: "fluent:slide-text-24-filled",
		},
		{
			ID:   "rating",
			Type: types.CustomPropsTypeRating,
			Name: "fileManager.rating",
			Icon: "fluent:data-bar-vertical-star-24-filled",
			Max:  5,
		},
	}

	defaultActiveMailBody = `<html lang=[[ .Language ]] xmlns=http://www.w3.org/1999/xhtml xmlns:o=urn:schemas-microsoft-com:office:office xmlns:v=urn:schemas-microsoft-com:vml><title></title><meta charset=UTF-8><meta content="text/html; charset=UTF-8"http-equiv=Content-Type><!--[if !mso]>--><meta content="IE=edge"http-equiv=X-UA-Compatible><!--<![endif]--><meta content=""name=x-apple-disable-message-reformatting><meta content="target-densitydpi=device-dpi"name=viewport><meta content=true name=HandheldFriendly><meta content="width=device-width"name=viewport><meta content="telephone=no, date=no, address=no, email=no, url=no"name=format-detection><style>table{border-collapse:separate;table-layout:fixed;mso-table-lspace:0;mso-table-rspace:0}table td{border-collapse:collapse}.ExternalClass{width:100%}.ExternalClass,.ExternalClass div,.ExternalClass font,.ExternalClass p,.ExternalClass span,.ExternalClass td{line-height:100%}a,body,h1,h2,h3,li,p{-ms-text-size-adjust:100%;-webkit-text-size-adjust:100%}html{-webkit-text-size-adjust:none!important}#innerTable,body{-webkit-font-smoothing:antialiased;-moz-osx-font-smoothing:grayscale}#innerTable img+div{display:none;display:none!important}img{Margin:0;padding:0;-ms-interpolation-mode:bicubic}a,h1,h2,h3,p{line-height:inherit;overflow-wrap:normal;white-space:normal;word-break:break-word}a{text-decoration:none}h1,h2,h3,p{min-width:100%!important;width:100%!important;max-width:100%!important;display:inline-block!important;border:0;padding:0;margin:0}a[x-apple-data-detectors]{color:inherit!important;text-decoration:none!important;font-size:inherit!important;font-family:inherit!important;font-weight:inherit!important;line-height:inherit!important}u+#body a{color:inherit;text-decoration:none;font-size:inherit;font-family:inherit;font-weight:inherit;line-height:inherit}a[href^=mailto],a[href^=sms],a[href^=tel]{color:inherit;text-decoration:none}</style><style>@media (min-width:481px){.hd{display:none!important}}</style><style>@media (max-width:480px){.hm{display:none!important}}</style><style>@media (max-width:480px){.t41,.t46{mso-line-height-alt:0!important;line-height:0!important;display:none!important}.t42{padding:40px!important}.t44{border-radius:0!important;width:480px!important}.t15,.t39,.t9{width:398px!important}.t32{text-align:left!important}.t25{display:revert!important}.t27,.t31{vertical-align:top!important;width:auto!important;max-width:100%!important}}</style><!--[if !mso]>--><link href="https://fonts.googleapis.com/css2?family=Montserrat:wght@700&family=Sofia+Sans:wght@700&family=Open+Sans:wght@400;500;600&display=swap"rel=stylesheet><!--<![endif]--><!--[if mso]><xml><o:officedocumentsettings><o:allowpng><o:pixelsperinch>96</o:pixelsperinch></o:officedocumentsettings></xml><![endif]--><body class=t49 id=body style=min-width:100%;Margin:0;padding:0;background-color:#fff><div style=background-color:#fff class=t48><table cellpadding=0 cellspacing=0 role=presentation align=center border=0 width=100%><tr><td class=t47 style=font-size:0;line-height:0;mso-line-height-rule:exactly;background-color:#fff align=center valign=top><!--[if mso]><v:background xmlns:v=urn:schemas-microsoft-com:vml fill=true stroke=false><v:fill color=#FFFFFF></v:background><![endif]--><table cellpadding=0 cellspacing=0 role=presentation align=center border=0 width=100% id=innerTable><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:50px;line-height:50px;font-size:1px;display:block class=t41>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t45 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t44 style="background-color:#fff;border:1px solid #ebebeb;overflow:hidden;width:600px;border-radius:12px 12px 12px 12px"width=600><![endif]--><!--[if !mso]>--><td class=t44 style="background-color:#fff;border:1px solid #ebebeb;overflow:hidden;width:600px;border-radius:12px 12px 12px 12px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t43 style=width:100% width=100%><tr><td class=t42 style="padding:44px 42px 32px 42px"><table cellpadding=0 cellspacing=0 role=presentation style=width:100%!important width=100%><tr><td align=left><table cellpadding=0 cellspacing=0 role=presentation class=t4 style=Margin-right:auto><tr><!--[if mso]><td class=t3 style=width:42px width=42><![endif]--><!--[if !mso]>--><td class=t3 style=width:100px><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t2 style=width:100% width=100%><tr><td class=t1><div style=font-size:0><a href="{{ .CommonContext.SiteUrl }}"><img alt=""class=t0 height=100 src="{{ .CommonContext.Logo.Normal }}"style=display:block;border:0;height:auto;width:100%;Margin:0;max-width:100%></a></div></table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:22px;line-height:22px;font-size:1px;display:block class=t5>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t10 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t9 style="border-bottom:1px solid #eff1f4;width:514px"width=514><![endif]--><!--[if !mso]>--><td class=t9 style="border-bottom:1px solid #eff1f4;width:514px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t8 style=width:100% width=100%><tr><td class=t7 style="padding:0 0 18px 0"><h1 class=t6 style="margin:0;Margin:0;font-family:Montserrat,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:28px;font-weight:700;font-style:normal;font-size:24px;text-decoration:none;text-transform:none;letter-spacing:-1px;direction:ltr;color:#141414;text-align:left;mso-line-height-rule:exactly;mso-text-raise:1px">[[ .ActiveTitle ]]</h1></table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:18px;line-height:18px;font-size:1px;display:block class=t11>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t16 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t15 style=width:514px width=514><![endif]--><!--[if !mso]>--><td class=t15 style=width:514px><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t14 style=width:100% width=100%><tr><td class=t13><p class=t12 style="margin:0;Margin:0;font-family:Open Sans,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:25px;font-weight:400;font-style:normal;font-size:15px;text-decoration:none;text-transform:none;letter-spacing:-.1px;direction:ltr;color:#141414;text-align:left;mso-line-height-rule:exactly;mso-text-raise:3px">[[ .ActiveDes ]]</table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:24px;line-height:24px;font-size:1px;display:block class=t18>  </div><tr><td align=left><a href="{{ .Url }}"><table cellpadding=0 cellspacing=0 role=presentation class=t22 style=margin-right:auto><tr><!--[if mso]><td class=t21 style="background-color:#0666eb;overflow:hidden;width:auto;border-radius:40px 40px 40px 40px"><![endif]--><!--[if !mso]>--><td class=t21 style="background-color:#0666eb;overflow:hidden;width:auto;border-radius:40px 40px 40px 40px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t20 style=width:auto><tr><td class=t19 style="line-height:34px;mso-line-height-rule:exactly;mso-text-raise:5px;padding:0 23px 0 23px"><span class=t17 style="display:block;margin:0;Margin:0;font-family:Sofia Sans,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:34px;font-weight:700;font-style:normal;font-size:16px;text-decoration:none;text-transform:none;letter-spacing:-.2px;direction:ltr;color:#fff;mso-line-height-rule:exactly;mso-text-raise:5px">[[ .ActiveButton ]]</span></table></table></a><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:40px;line-height:40px;font-size:1px;display:block class=t36>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t40 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t39 style="border-top:1px solid #dfe1e4;width:514px"width=514><![endif]--><!--[if !mso]>--><td class=t39 style="border-top:1px solid #dfe1e4;width:514px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t38 style=width:100% width=100%><tr><td class=t37 style="padding:24px 0 0 0"><div style=width:100%;text-align:left class=t35><div style=display:inline-block class=t34><table cellpadding=0 cellspacing=0 role=presentation class=t33 align=left valign=top><tr class=t32><td><td class=t27 valign=top><table cellpadding=0 cellspacing=0 role=presentation class=t26 style=width:auto width=100%><tr><td class=t24 style=background-color:#fff;line-height:20px;mso-line-height-rule:exactly;mso-text-raise:2px><span class=t23 style="margin:0;Margin:0;font-family:Open Sans,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:20px;font-weight:600;font-style:normal;font-size:14px;text-decoration:none;direction:ltr;color:#222;mso-line-height-rule:exactly;mso-text-raise:2px">{{ .CommonContext.SiteBasic.Name }}</span> <span class=t28 style="margin:0;Margin:0;font-family:Open Sans,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:20px;font-weight:500;font-style:normal;font-size:14px;text-decoration:none;direction:ltr;color:#b4becc;mso-line-height-rule:exactly;mso-text-raise:2px;margin-left:8px">[[ .EmailIsAutoSend ]]</span><td class=t25 style=width:20px width=20></table><td></table></div></div></table></table></table></table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:50px;line-height:50px;font-size:1px;display:block class=t46>  </div></table></table></div><div style="display:none;white-space:nowrap;font:15px courier;line-height:0"class=gmail-fix>                                                           </div>`
	defaultResetMailBody  = `<html lang=[[ .Language ]] xmlns=http://www.w3.org/1999/xhtml xmlns:o=urn:schemas-microsoft-com:office:office xmlns:v=urn:schemas-microsoft-com:vml><title></title><meta charset=UTF-8><meta content="text/html; charset=UTF-8"http-equiv=Content-Type><!--[if !mso]>--><meta content="IE=edge"http-equiv=X-UA-Compatible><!--<![endif]--><meta content=""name=x-apple-disable-message-reformatting><meta content="target-densitydpi=device-dpi"name=viewport><meta content=true name=HandheldFriendly><meta content="width=device-width"name=viewport><meta content="telephone=no, date=no, address=no, email=no, url=no"name=format-detection><style>table{border-collapse:separate;table-layout:fixed;mso-table-lspace:0;mso-table-rspace:0}table td{border-collapse:collapse}.ExternalClass{width:100%}.ExternalClass,.ExternalClass div,.ExternalClass font,.ExternalClass p,.ExternalClass span,.ExternalClass td{line-height:100%}a,body,h1,h2,h3,li,p{-ms-text-size-adjust:100%;-webkit-text-size-adjust:100%}html{-webkit-text-size-adjust:none!important}#innerTable,body{-webkit-font-smoothing:antialiased;-moz-osx-font-smoothing:grayscale}#innerTable img+div{display:none;display:none!important}img{Margin:0;padding:0;-ms-interpolation-mode:bicubic}a,h1,h2,h3,p{line-height:inherit;overflow-wrap:normal;white-space:normal;word-break:break-word}a{text-decoration:none}h1,h2,h3,p{min-width:100%!important;width:100%!important;max-width:100%!important;display:inline-block!important;border:0;padding:0;margin:0}a[x-apple-data-detectors]{color:inherit!important;text-decoration:none!important;font-size:inherit!important;font-family:inherit!important;font-weight:inherit!important;line-height:inherit!important}u+#body a{color:inherit;text-decoration:none;font-size:inherit;font-family:inherit;font-weight:inherit;line-height:inherit}a[href^=mailto],a[href^=sms],a[href^=tel]{color:inherit;text-decoration:none}</style><style>@media (min-width:481px){.hd{display:none!important}}</style><style>@media (max-width:480px){.hm{display:none!important}}</style><style>@media (max-width:480px){.t41,.t46{mso-line-height-alt:0!important;line-height:0!important;display:none!important}.t42{padding:40px!important}.t44{border-radius:0!important;width:480px!important}.t15,.t39,.t9{width:398px!important}.t32{text-align:left!important}.t25{display:revert!important}.t27,.t31{vertical-align:top!important;width:auto!important;max-width:100%!important}}</style><!--[if !mso]>--><link href="https://fonts.googleapis.com/css2?family=Montserrat:wght@700&family=Sofia+Sans:wght@700&family=Open+Sans:wght@400;500;600&display=swap"rel=stylesheet><!--<![endif]--><!--[if mso]><xml><o:officedocumentsettings><o:allowpng><o:pixelsperinch>96</o:pixelsperinch></o:officedocumentsettings></xml><![endif]--><body class=t49 id=body style=min-width:100%;Margin:0;padding:0;background-color:#fff><div style=background-color:#fff class=t48><table cellpadding=0 cellspacing=0 role=presentation align=center border=0 width=100%><tr><td class=t47 style=font-size:0;line-height:0;mso-line-height-rule:exactly;background-color:#fff align=center valign=top><!--[if mso]><v:background xmlns:v=urn:schemas-microsoft-com:vml fill=true stroke=false><v:fill color=#FFFFFF></v:background><![endif]--><table cellpadding=0 cellspacing=0 role=presentation align=center border=0 width=100% id=innerTable><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:50px;line-height:50px;font-size:1px;display:block class=t41>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t45 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t44 style="background-color:#fff;border:1px solid #ebebeb;overflow:hidden;width:600px;border-radius:12px 12px 12px 12px"width=600><![endif]--><!--[if !mso]>--><td class=t44 style="background-color:#fff;border:1px solid #ebebeb;overflow:hidden;width:600px;border-radius:12px 12px 12px 12px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t43 style=width:100% width=100%><tr><td class=t42 style="padding:44px 42px 32px 42px"><table cellpadding=0 cellspacing=0 role=presentation style=width:100%!important width=100%><tr><td align=left><table cellpadding=0 cellspacing=0 role=presentation class=t4 style=Margin-right:auto><tr><!--[if mso]><td class=t3 style=width:42px width=42><![endif]--><!--[if !mso]>--><td class=t3 style=width:100px><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t2 style=width:100% width=100%><tr><td class=t1><div style=font-size:0><a href="{{ .CommonContext.SiteUrl }}"><img alt=""class=t0 height=100 src="{{ .CommonContext.Logo.Normal }}"style=display:block;border:0;height:auto;width:100%;Margin:0;max-width:100%></a></div></table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:22px;line-height:22px;font-size:1px;display:block class=t5>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t10 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t9 style="border-bottom:1px solid #eff1f4;width:514px"width=514><![endif]--><!--[if !mso]>--><td class=t9 style="border-bottom:1px solid #eff1f4;width:514px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t8 style=width:100% width=100%><tr><td class=t7 style="padding:0 0 18px 0"><h1 class=t6 style="margin:0;Margin:0;font-family:Montserrat,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:28px;font-weight:700;font-style:normal;font-size:24px;text-decoration:none;text-transform:none;letter-spacing:-1px;direction:ltr;color:#141414;text-align:left;mso-line-height-rule:exactly;mso-text-raise:1px">[[ .ResetTitle ]]</h1></table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:18px;line-height:18px;font-size:1px;display:block class=t11>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t16 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t15 style=width:514px width=514><![endif]--><!--[if !mso]>--><td class=t15 style=width:514px><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t14 style=width:100% width=100%><tr><td class=t13><p class=t12 style="margin:0;Margin:0;font-family:Open Sans,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:25px;font-weight:400;font-style:normal;font-size:15px;text-decoration:none;text-transform:none;letter-spacing:-.1px;direction:ltr;color:#141414;text-align:left;mso-line-height-rule:exactly;mso-text-raise:3px">[[ .ResetDes ]]</table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:24px;line-height:24px;font-size:1px;display:block class=t18>  </div><tr><td align=left><a href="{{ .Url }}"><table cellpadding=0 cellspacing=0 role=presentation class=t22 style=margin-right:auto><tr><!--[if mso]><td class=t21 style="background-color:#0666eb;overflow:hidden;width:auto;border-radius:40px 40px 40px 40px"><![endif]--><!--[if !mso]>--><td class=t21 style="background-color:#0666eb;overflow:hidden;width:auto;border-radius:40px 40px 40px 40px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t20 style=width:auto><tr><td class=t19 style="line-height:34px;mso-line-height-rule:exactly;mso-text-raise:5px;padding:0 23px 0 23px"><span class=t17 style="display:block;margin:0;Margin:0;font-family:Sofia Sans,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:34px;font-weight:700;font-style:normal;font-size:16px;text-decoration:none;text-transform:none;letter-spacing:-.2px;direction:ltr;color:#fff;mso-line-height-rule:exactly;mso-text-raise:5px">[[ .ResetButton ]]</span></table></table></a><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:40px;line-height:40px;font-size:1px;display:block class=t36>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t40 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t39 style="border-top:1px solid #dfe1e4;width:514px"width=514><![endif]--><!--[if !mso]>--><td class=t39 style="border-top:1px solid #dfe1e4;width:514px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t38 style=width:100% width=100%><tr><td class=t37 style="padding:24px 0 0 0"><div style=width:100%;text-align:left class=t35><div style=display:inline-block class=t34><table cellpadding=0 cellspacing=0 role=presentation class=t33 align=left valign=top><tr class=t32><td><td class=t27 valign=top><table cellpadding=0 cellspacing=0 role=presentation class=t26 style=width:auto width=100%><tr><td class=t24 style=background-color:#fff;line-height:20px;mso-line-height-rule:exactly;mso-text-raise:2px><span class=t23 style="margin:0;Margin:0;font-family:Open Sans,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:20px;font-weight:600;font-style:normal;font-size:14px;text-decoration:none;direction:ltr;color:#222;mso-line-height-rule:exactly;mso-text-raise:2px">{{ .CommonContext.SiteBasic.Name }}</span> <span class=t28 style="margin:0;Margin:0;font-family:Open Sans,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:20px;font-weight:500;font-style:normal;font-size:14px;text-decoration:none;direction:ltr;color:#b4becc;mso-line-height-rule:exactly;mso-text-raise:2px;margin-left:8px">[[ .EmailIsAutoSend ]]</span><td class=t25 style=width:20px width=20></table><td></table></div></div></table></table></table></table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:50px;line-height:50px;font-size:1px;display:block class=t46>  </div></table></table></div><div style="display:none;white-space:nowrap;font:15px courier;line-height:0"class=gmail-fix>                                                           </div>`
)

// defaultRefundMailShell is the receipt-style mail shell (shared with the
// official receipt mail) used by the built-in refund templates. Placeholders
// are filled per language by the initializer.
const defaultRefundMailShell = `<html lang=[[ .Lang ]] xmlns=http://www.w3.org/1999/xhtml xmlns:o=urn:schemas-microsoft-com:office:office xmlns:v=urn:schemas-microsoft-com:vml><title></title><meta charset=UTF-8><meta content="text/html; charset=UTF-8"http-equiv=Content-Type><!--[if !mso]>--><meta content="IE=edge"http-equiv=X-UA-Compatible><!--<![endif]--><meta content=""name=x-apple-disable-message-reformatting><meta content="target-densitydpi=device-dpi"name=viewport><meta content=true name=HandheldFriendly><meta content="width=device-width"name=viewport><meta content="telephone=no, date=no, address=no, email=no, url=no"name=format-detection><style>table{border-collapse:separate;table-layout:fixed;mso-table-lspace:0;mso-table-rspace:0}table td{border-collapse:collapse}.ExternalClass{width:100%}.ExternalClass,.ExternalClass div,.ExternalClass font,.ExternalClass p,.ExternalClass span,.ExternalClass td{line-height:100%}a,body,h1,h2,h3,li,p{-ms-text-size-adjust:100%;-webkit-text-size-adjust:100%}html{-webkit-text-size-adjust:none!important}#innerTable,body{-webkit-font-smoothing:antialiased;-moz-osx-font-smoothing:grayscale}#innerTable img+div{display:none;display:none!important}img{Margin:0;padding:0;-ms-interpolation-mode:bicubic}a,h1,h2,h3,p{line-height:inherit;overflow-wrap:normal;white-space:normal;word-break:break-word}a{text-decoration:none}h1,h2,h3,p{min-width:100%!important;width:100%!important;max-width:100%!important;display:inline-block!important;border:0;padding:0;margin:0}a[x-apple-data-detectors]{color:inherit!important;text-decoration:none!important;font-size:inherit!important;font-family:inherit!important;font-weight:inherit!important;line-height:inherit!important}u+#body a{color:inherit;text-decoration:none;font-size:inherit;font-family:inherit;font-weight:inherit;line-height:inherit}a[href^=mailto],a[href^=sms],a[href^=tel]{color:inherit;text-decoration:none}</style><style>@media (min-width:481px){.hd{display:none!important}}</style><style>@media (max-width:480px){.hm{display:none!important}}</style><style>@media (max-width:480px){.t41,.t46{mso-line-height-alt:0!important;line-height:0!important;display:none!important}.t39,.t9{width:398px!important}.t32{text-align:left!important}.t25{display:revert!important}.t27,.t31{vertical-align:top!important;width:auto!important;max-width:100%!important}}</style><!--[if !mso]>--><link href="https://fonts.googleapis.com/css2?family=Montserrat:wght@700&family=Sofia+Sans:wght@700&family=Open+Sans:wght@400;500;600&display=swap"rel=stylesheet><!--<![endif]--><!--[if mso]><xml><o:officedocumentsettings><o:allowpng><o:pixelsperinch>96</o:pixelsperinch></o:officedocumentsettings></xml><![endif]--><body class=t49 id=body style=min-width:100%;Margin:0;padding:0;background-color:#fff><div style=background-color:#fff class=t48><table cellpadding=0 cellspacing=0 role=presentation align=center border=0 width=100%><tr><td class=t47 style=font-size:0;line-height:0;mso-line-height-rule:exactly;background-color:#fff align=center valign=top><!--[if mso]><v:background xmlns:v=urn:schemas-microsoft-com:vml fill=true stroke=false><v:fill color=#FFFFFF></v:background><![endif]--><table cellpadding=0 cellspacing=0 role=presentation align=center border=0 width=100% id=innerTable><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:50px;line-height:50px;font-size:1px;display:block class=t41>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t45 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t44 style="background-color:#fff;border:1px solid #ebebeb;overflow:hidden;width:600px;border-radius:12px 12px 12px 12px"width=600><![endif]--><!--[if !mso]>--><td class=t44 style="background-color:#fff;border:1px solid #ebebeb;overflow:hidden;width:600px;border-radius:12px 12px 12px 12px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t43 style=width:100% width=100%><tr><td class=t42 style="padding:44px 42px 32px 42px"><table cellpadding=0 cellspacing=0 role=presentation style=width:100%!important width=100%><tr><td align=left><table cellpadding=0 cellspacing=0 role=presentation class=t4 style=Margin-right:auto><tr><!--[if mso]><td class=t3 style=width:42px width=42><![endif]--><!--[if !mso]>--><td class=t3 style=width:100px><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t2 style=width:100% width=100%><tr><td class=t1><div style=font-size:0><a href="{{ .CommonContext.SiteUrl }}"><img alt=""class=t0 height=100 src="{{ .CommonContext.Logo.Normal }}"style=display:block;border:0;height:auto;width:100%;Margin:0;max-width:100%></a></div></table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:22px;line-height:22px;font-size:1px;display:block class=t5>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t10 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t9 style="border-bottom:1px solid #eff1f4;width:514px"width=514><![endif]--><!--[if !mso]>--><td class=t9 style="border-bottom:1px solid #eff1f4;width:514px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t8 style=width:100% width=100%><tr><td class=t7 style="padding:0 0 18px 0"><h1 class=t6 style="margin:0;Margin:0;font-family:Montserrat,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:28px;font-weight:700;font-style:normal;font-size:24px;text-decoration:none;text-transform:none;letter-spacing:-1px;direction:ltr;color:#141414;text-align:left;mso-line-height-rule:exactly;mso-text-raise:1px">[[ .Title ]]</h1></table></table><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t86 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t85 style=background-color:#fff;width:514px width=514><![endif]--><!--[if !mso]>--><td class=t85 style=background-color:#fff;width:514px><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t84 style=width:100% width=100%><tr><td class=t83><table cellpadding=0 cellspacing=0 role=presentation style=width:100%!important width=100%><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t29 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t28 style="border-top:1px solid #ccc;width:514px"width=514><![endif]--><!--[if !mso]>--><td class=t28 style=width:514px><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t27 style=width:100% width=100%><tr><td class=t26 style="padding:20px 0 20px 0"><div style=width:100%;text-align:left class=t25><div style=display:inline-block class=t24><table cellpadding=0 cellspacing=0 role=presentation class=t23 align=left valign=top><tr class=t22><td><td class=t17 valign=top width=257><table cellpadding=0 cellspacing=0 role=presentation class=t16 style=width:100% width=100%><tr><td class=t15><p class=t14 style="margin:0;Margin:0;font-family:Inter Tight,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:24px;font-weight:700;font-style:normal;font-size:16px;text-decoration:none;text-transform:none;direction:ltr;color:#777;text-align:left;mso-line-height-rule:exactly;mso-text-raise:2px">{{ .Payment.Name }}</table><td class=t21 valign=top width=257><table cellpadding=0 cellspacing=0 role=presentation class=t20 style=width:100% width=100%><tr><td class=t19><p class=t18 style="margin:0;Margin:0;font-family:Inter Tight,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:24px;font-weight:700;font-style:normal;font-size:16px;text-decoration:none;text-transform:none;direction:ltr;color:#777;text-align:right;mso-line-height-rule:exactly;mso-text-raise:2px">[[ .ItemRight ]]</table><td></table></div></div></table></table><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t45 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t44 style="border-top:1px solid #ccc;width:514px"width=514><![endif]--><!--[if !mso]>--><td class=t44 style="border-top:1px solid #eff1f4;width:514px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t43 style=width:100% width=100%><tr><td class=t42 style="padding:20px 0 20px 0"><div style=width:100%;text-align:left class=t41-2><div style=display:inline-block class=t40><table cellpadding=0 cellspacing=0 role=presentation class=t39-2 align=left valign=top><tr class=t38><td><td class=t33 valign=top width=257><table cellpadding=0 cellspacing=0 role=presentation class=t32 style=width:100% width=100%><tr><td class=t31><p class=t30 style="margin:0;Margin:0;font-family:Inter Tight,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:44px;font-weight:800;font-style:normal;font-size:34px;text-decoration:none;text-transform:none;direction:ltr;color:#222;text-align:left;mso-line-height-rule:exactly;mso-text-raise:3px">[[ .TotalLeft ]]</table><td class=t37 valign=top width=257><table cellpadding=0 cellspacing=0 role=presentation class=t36 style=width:100% width=100%><tr><td class=t35><p class=t34 style="margin:0;Margin:0;font-family:Inter Tight,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:44px;font-weight:800;font-style:normal;font-size:34px;text-decoration:none;text-transform:none;direction:ltr;color:#222;text-align:right;mso-line-height-rule:exactly;mso-text-raise:3px">[[ .TotalRight ]]</table><td></table></div></div></table></table><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t77 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t76 style=width:514px width=514><![endif]--><!--[if !mso]>--><td class=t76 style=width:514px><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t75 style=width:100% width=100%><tr><td class=t74><div style=width:100%;text-align:left class=t73><div style=display:inline-block class=t72><table cellpadding=0 cellspacing=0 role=presentation class=t71 align=left valign=top><tr class=t70><td><td class=t65 valign=top width=257><table cellpadding=0 cellspacing=0 role=presentation class=t64 style=width:100% width=100%><tr><td class=t63><p class=t62 style="margin:0;Margin:0;font-family:Inter Tight,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:24px;font-weight:500;font-style:normal;font-size:16px;text-decoration:none;text-transform:none;direction:ltr;color:#777;text-align:left;mso-line-height-rule:exactly;mso-text-raise:2px">[[ .TradeNoLabel ]]</table><td class=t69 valign=top width=257><table cellpadding=0 cellspacing=0 role=presentation class=t68 style=width:100% width=100%><tr><td class=t67><p class=t66 style="margin:0;Margin:0;font-family:Inter Tight,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:24px;font-weight:700;font-style:normal;font-size:16px;text-decoration:none;text-transform:none;direction:ltr;color:#777;text-align:right;mso-line-height-rule:exactly;mso-text-raise:2px">{{ .Payment.TradeNo }}</table><td></table></div></div></table></table>[[ .PathRow ]]<tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t77 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t76 style=width:514px width=514><![endif]--><!--[if !mso]>--><td class=t76 style=width:514px><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t75 style=width:100% width=100%><tr><td class=t74><div style=width:100%;text-align:left class=t73><div style=display:inline-block class=t72><table cellpadding=0 cellspacing=0 role=presentation class=t71 align=left valign=top><tr class=t70><td><td class=t65 valign=top width=257><table cellpadding=0 cellspacing=0 role=presentation class=t64 style=width:100% width=100%><tr><td class=t63><p class=t62 style="margin:0;Margin:0;font-family:Inter Tight,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:24px;font-weight:500;font-style:normal;font-size:16px;text-decoration:none;text-transform:none;direction:ltr;color:#777;text-align:left;mso-line-height-rule:exactly;mso-text-raise:2px">[[ .NoteLabel ]]</table><td class=t69 valign=top width=257><table cellpadding=0 cellspacing=0 role=presentation class=t68 style=width:100% width=100%><tr><td class=t67><p class=t66 style="margin:0;Margin:0;font-family:Inter Tight,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:24px;font-weight:700;font-style:normal;font-size:16px;text-decoration:none;text-transform:none;direction:ltr;color:#777;text-align:right;mso-line-height-rule:exactly;mso-text-raise:2px">[[ .NoteValue ]]</table><td></table></div></div></table></table><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t82 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t81 style=width:514px width=514><![endif]--><!--[if !mso]>--><td class=t81 style=width:514px><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t80 style=width:100% width=100%><tr><td class=t79><p class=t78 style="margin:0;Margin:0;font-family:Inter Tight,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:24px;font-weight:500;font-style:normal;font-size:14px;text-decoration:none;text-transform:none;direction:ltr;color:#b4becc;text-align:left;mso-line-height-rule:exactly;mso-text-raise:3px;margin-top:16px">[[ .Tail ]]</table></table></table></table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:40px;line-height:40px;font-size:1px;display:block class=t36>  </div><tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t40 style=Margin-left:auto;Margin-right:auto><tr><!--[if mso]><td class=t39 style="border-top:1px solid #dfe1e4;width:514px"width=514><![endif]--><!--[if !mso]>--><td class=t39 style="border-top:1px solid #dfe1e4;width:514px"><!--<![endif]--><table cellpadding=0 cellspacing=0 role=presentation class=t38 style=width:100% width=100%><tr><td class=t37 style="padding:24px 0 0 0"><div style=width:100%;text-align:left class=t35><div style=display:inline-block class=t34><table cellpadding=0 cellspacing=0 role=presentation class=t33 align=left valign=top><tr class=t32><td><td class=t27 valign=top><table cellpadding=0 cellspacing=0 role=presentation class=t26 style=width:auto width=100%><tr><td class=t24 style=background-color:#fff;line-height:20px;mso-line-height-rule:exactly;mso-text-raise:2px><span style="margin:0;Margin:0;font-family:Open Sans,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:20px;font-weight:600;font-style:normal;font-size:14px;text-decoration:none;direction:ltr;color:#222;mso-line-height-rule:exactly;mso-text-raise:2px"class=t23>{{ .CommonContext.SiteBasic.Name }}</span> <span style="margin:0;Margin:0;font-family:Open Sans,BlinkMacSystemFont,Segoe UI,Helvetica Neue,Arial,sans-serif;line-height:20px;font-weight:500;font-style:normal;font-size:14px;text-decoration:none;direction:ltr;color:#b4becc;mso-line-height-rule:exactly;mso-text-raise:2px;margin-left:8px"class=t28>[[ .Sig ]]</span><td class=t25 style=width:20px width=20></table><td></table></div></div></table></table></table></table></table><tr><td><div style=mso-line-height-rule:exactly;mso-line-height-alt:50px;line-height:50px;font-size:1px;display:block class=t46>  </div></table></table></div><div style="display:none;white-space:nowrap;font:15px courier;line-height:0"class=gmail-fix>                                                          </div>
`

type MailTemplateContent struct {
	Language        string
	EmailIsAutoSend string // Translation of `此邮件由系统自动发送。`

	ActiveTitle  string // Translation of `激活你的账号`
	ActiveDes    string // Translation of `请点击下方按钮确认你的电子邮箱并完成账号注册，此链接有效期为 24 小时。`
	ActiveButton string // Translation of `确认激活`

	ResetTitle  string // Translation of `重设密码`
	ResetDes    string // Translation of `请点击下方按钮重设你的密码，此链接有效期为 1 小时。`
	ResetButton string // Translation of `重设密码`

	// Built-in refund notification templates (HTML fragments inside the shared
	// mail shell). Go-template variables ({{ .Refund.* }}, {{ .Payment.* }} …)
	// are kept intact for runtime rendering.
	RefundApprovedTitle  string
	RefundRejectedTitle  string
	RefundRejectedButton string
	RefundItemRight      string // 退款申请 / Refund request
	RefundTotalLeft      string // 退款金额 / Refund amount
	RefundTradeNoLabel   string // 订单号 / Order No.
	RefundNoteApproved   string // 审核备注 / Admin note
	RefundNoteRejected   string // 未通过原因 / Reason
	RefundTailApproved   string
	RefundTailRejected   string

	// Built-in file audit notification templates (same shared mail shell).
	// Runtime variables: {{ .FileName }}, {{ .Reason }}, {{ .Note }}.
	AuditViolationTitle string // 文件违规通知 / File flagged as violating
	AuditApprovedTitle  string // 申诉已通过 / Appeal approved
	AuditRejectedTitle  string // 申诉未通过 / Appeal rejected
	AuditItemRight      string // 文件审核 / File audit
	AuditStatusLeft     string // 审核状态 / Status
	AuditStatusViolated string // 已违规 / Violating
	AuditStatusRestored string // 已恢复 / Restored
	AuditStatusKept     string // 维持违规 / Still violating
	AuditFileLabel      string // 文件 / File
	AuditPathLabel      string // 存放位置 / Location
	AuditReasonLabel    string // 违规原因 / Reason
	AuditNoteLabel      string // 审核备注 / Admin note
	AuditTailViolation  string
	AuditTailApproved   string
	AuditTailRejected   string

	// Built-in referral program notification templates (same shared shell).
	// Runtime variables: {{ .Result }}, {{ .Detail }}, {{ .Note }}.
	PromotionApplyTitle      string
	PromotionRewardTitle     string
	PromotionWithdrawalTitle string
	PromotionItemRight       string // 推介计划 / Referral program
	PromotionStatusLeft      string // 状态 / Status
	PromotionResultApproved  string // 已通过 / Approved
	PromotionResultRejected  string // 未通过 / Rejected
	PromotionResultGranted   string // 已发放 / Granted
	PromotionDetailLabel     string // 详情 / Detail
	PromotionNoteLabel       string // 备注 / Note
	PromotionTailApply       string
	PromotionTailReward      string
	PromotionTailWithdrawal  string
}

var mailTemplateContents = []MailTemplateContent{
	{
		Language:             "en-US",
		EmailIsAutoSend:      "This email is sent automatically.",
		ActiveTitle:          "Confirm your account",
		ActiveDes:            "Please click the button below to confirm your email address and finish setting up your account. This link is valid for 24 hours.",
		ActiveButton:         "Confirm",
		ResetTitle:           "Reset your password",
		ResetDes:             "Please click the button below to reset your password. This link is valid for 1 hour.",
		ResetButton:          "Reset",
		RefundApprovedTitle:  "Refund approved",
		RefundRejectedTitle:  "Refund rejected",
		RefundRejectedButton: "Refund rejected",
		RefundItemRight:      "Refund request",
		RefundTotalLeft:      "Refund amount",
		RefundTradeNoLabel:   "Order No.",
		RefundNoteApproved:   "Admin note",
		RefundNoteRejected:   "Reason",
		RefundTailApproved:   "The refund will be issued via the payout method you provided. Contact the site administrator if you have any questions.",
		RefundTailRejected:   "Unfortunately your refund request was not approved. Contact the site administrator if you have any questions.",

		AuditViolationTitle:      "File flagged as violating",
		AuditApprovedTitle:       "Appeal approved",
		AuditRejectedTitle:       "Appeal rejected",
		AuditItemRight:           "File audit",
		AuditStatusLeft:          "Status",
		AuditStatusViolated:      "Violating",
		AuditStatusRestored:      "Restored",
		AuditStatusKept:          "Still violating",
		AuditFileLabel:           "File",
		AuditPathLabel:           "Location",
		AuditReasonLabel:         "Reason",
		AuditNoteLabel:           "Admin note",
		AuditTailViolation:       "You can submit an appeal for this file via its context menu after signing in.",
		AuditTailApproved:        "The file has been restored and is accessible again.",
		AuditTailRejected:        "The file stays flagged as violating. Contact the site administrator if you have any questions.",
		PromotionApplyTitle:      "Referral program application result",
		PromotionRewardTitle:     "Referral reward granted",
		PromotionWithdrawalTitle: "Payout request result",
		PromotionItemRight:       "Referral program",
		PromotionStatusLeft:      "Status",
		PromotionResultApproved:  "Approved",
		PromotionResultRejected:  "Rejected",
		PromotionResultGranted:   "Granted",
		PromotionDetailLabel:     "Detail",
		PromotionNoteLabel:       "Admin note",
		PromotionTailApply:       "Thank you for your interest in the referral program.",
		PromotionTailReward:      "The reward has been credited to your account.",
		PromotionTailWithdrawal:  "Contact the site administrator if you have any questions.",
	},
	{
		Language:             "zh-CN",
		EmailIsAutoSend:      "此邮件由系统自动发送。",
		ActiveTitle:          "激活你的账号",
		ActiveDes:            "请点击下方按钮确认你的电子邮箱并完成账号注册，此链接有效期为 24 小时。",
		ActiveButton:         "确认激活",
		ResetTitle:           "重设密码",
		ResetDes:             "请点击下方按钮重设你的密码，此链接有效期为 1 小时。",
		ResetButton:          "重设密码",
		RefundApprovedTitle:  "退款已通过",
		RefundRejectedTitle:  "退款未通过",
		RefundRejectedButton: "退款未通过",
		RefundItemRight:      "退款申请",
		RefundTotalLeft:      "退款金额",
		RefundTradeNoLabel:   "订单号",
		RefundNoteApproved:   "审核备注",
		RefundNoteRejected:   "未通过原因",
		RefundTailApproved:   "退款金额将按您提供的收款方式完成打款，如果对此退款有疑问，请联系站点管理人员。",
		RefundTailRejected:   "很抱歉您的退款申请未能通过审核，如对此结果有疑问，请联系站点管理人员。",

		AuditViolationTitle:      "文件违规通知",
		AuditApprovedTitle:       "申诉已通过",
		AuditRejectedTitle:       "申诉未通过",
		AuditItemRight:           "文件审核",
		AuditStatusLeft:          "审核状态",
		AuditStatusViolated:      "已违规",
		AuditStatusRestored:      "已恢复",
		AuditStatusKept:          "维持违规",
		AuditFileLabel:           "文件",
		AuditPathLabel:           "存放位置",
		AuditReasonLabel:         "违规原因",
		AuditNoteLabel:           "审核备注",
		AuditTailViolation:       "登录站点后，您可以在该文件的右键菜单中发起违规申诉。",
		AuditTailApproved:        "文件已恢复正常访问。",
		AuditTailRejected:        "文件仍处于违规拦截状态，如有疑问请联系站点管理人员。",
		PromotionApplyTitle:      "推介计划申请结果",
		PromotionRewardTitle:     "推介奖励到账",
		PromotionWithdrawalTitle: "提现申请结果",
		PromotionItemRight:       "推介计划",
		PromotionStatusLeft:      "状态",
		PromotionResultApproved:  "已通过",
		PromotionResultRejected:  "未通过",
		PromotionResultGranted:   "已发放",
		PromotionDetailLabel:     "详情",
		PromotionNoteLabel:       "管理员备注",
		PromotionTailApply:       "感谢你对推介计划的关注。",
		PromotionTailReward:      "奖励已发放到你的账户。",
		PromotionTailWithdrawal:  "如有疑问请联系站点管理人员。",
	},
	{
		Language:             "zh-TW",
		EmailIsAutoSend:      "此郵件由系統自動發送。",
		ActiveTitle:          "激活你的帳號",
		ActiveDes:            "請點擊下方按鈕確認你的電子郵箱並完成帳號註冊，此連結有效期為 24 小時。",
		ActiveButton:         "確認激活",
		ResetTitle:           "重設密碼",
		ResetDes:             "請點擊下方按鈕重設你的密碼，此連結有效期為 1 小時。",
		ResetButton:          "重設密碼",
		RefundApprovedTitle:  "退款已通過",
		RefundRejectedTitle:  "退款未通過",
		RefundRejectedButton: "退款未通過",
		RefundItemRight:      "退款申請",
		RefundTotalLeft:      "退款金額",
		RefundTradeNoLabel:   "訂單編號",
		RefundNoteApproved:   "審核備註",
		RefundNoteRejected:   "未通過原因",
		RefundTailApproved:   "退款金額將按您提供的收款方式完成打款，如果對此退款有疑問，請聯繫站點管理人員。",
		RefundTailRejected:   "很抱歉您的退款申請未能通過審核，如對此結果有疑問，請聯繫站點管理人員。",

		AuditViolationTitle:      "檔案違規通知",
		AuditApprovedTitle:       "申訴已通過",
		AuditRejectedTitle:       "申訴未通過",
		AuditItemRight:           "檔案審核",
		AuditStatusLeft:          "審核狀態",
		AuditStatusViolated:      "已違規",
		AuditStatusRestored:      "已恢復",
		AuditStatusKept:          "維持違規",
		AuditFileLabel:           "檔案",
		AuditPathLabel:           "存放位置",
		AuditReasonLabel:         "違規原因",
		AuditNoteLabel:           "審核備註",
		AuditTailViolation:       "登入站點後，您可以在該檔案的右鍵選單中發起違規申訴。",
		AuditTailApproved:        "檔案已恢復正常存取。",
		AuditTailRejected:        "檔案仍處於違規攔截狀態，如有疑問請聯繫站點管理人員。",
		PromotionApplyTitle:      "推介計畫申請結果",
		PromotionRewardTitle:     "推介獎勵到帳",
		PromotionWithdrawalTitle: "提領申請結果",
		PromotionItemRight:       "推介計畫",
		PromotionStatusLeft:      "狀態",
		PromotionResultApproved:  "已通過",
		PromotionResultRejected:  "未通過",
		PromotionResultGranted:   "已發放",
		PromotionDetailLabel:     "詳情",
		PromotionNoteLabel:       "管理員備註",
		PromotionTailApply:       "感謝你對推介計畫的關注。",
		PromotionTailReward:      "獎勵已發放到你的帳戶。",
		PromotionTailWithdrawal:  "如有疑問請聯繫站點管理人員。",
	},
	{
		Language:        "de-DE",
		EmailIsAutoSend: "Diese E-Mail wird automatisch vom System gesendet.",
		ActiveTitle:     "Bestätigen Sie Ihr Konto",
		ActiveDes:       "Bitte klicken Sie auf die Schaltfläche unten, um Ihre E-Mail-Adresse zu bestätigen und Ihr Konto einzurichten. Dieser Link ist 24 Stunden lang gültig.",
		ActiveButton:    "Bestätigen",
		ResetTitle:      "Passwort zurücksetzen",
		ResetDes:        "Bitte klicken Sie auf die Schaltfläche unten, um Ihr Passwort zurückzusetzen. Dieser Link ist 1 Stunde lang gültig.",
		ResetButton:     "Passwort zurücksetzen",
	},
	{
		Language:        "es-ES",
		EmailIsAutoSend: "Este correo electrónico se envía automáticamente.",
		ActiveTitle:     "Confirma tu cuenta",
		ActiveDes:       "Por favor, haz clic en el botón de abajo para confirmar tu dirección de correo electrónico y completar la configuración de tu cuenta. Este enlace es válido por 24 horas.",
		ActiveButton:    "Confirmar",
		ResetTitle:      "Restablecer tu contraseña",
		ResetDes:        "Por favor, haz clic en el botón de abajo para restablecer tu contraseña. Este enlace es válido por 1 hora.",
		ResetButton:     "Restablecer",
	},
	{
		Language:        "fr-FR",
		EmailIsAutoSend: "Cet e-mail est envoyé automatiquement.",
		ActiveTitle:     "Confirmer votre compte",
		ActiveDes:       "Veuillez cliquer sur le bouton ci-dessous pour confirmer votre adresse e-mail et terminer la configuration de votre compte. Ce lien est valable 24 heures.",
		ActiveButton:    "Confirmer",
		ResetTitle:      "Réinitialiser votre mot de passe",
		ResetDes:        "Veuillez cliquer sur le bouton ci-dessous pour réinitialiser votre mot de passe. Ce lien est valable 1 heure.",
		ResetButton:     "Réinitialiser",
	},
	{
		Language:        "it-IT",
		EmailIsAutoSend: "Questa email è inviata automaticamente.",
		ActiveTitle:     "Conferma il tuo account",
		ActiveDes:       "Per favore, clicca sul pulsante qui sotto per confermare il tuo indirizzo email e completare la configurazione del tuo account. Questo link è valido per 24 ore.",
		ActiveButton:    "Conferma",
		ResetTitle:      "Reimposta la tua password",
		ResetDes:        "Per favore, clicca sul pulsante qui sotto per reimpostare la tua password. Questo link è valido per 1 ora.",
		ResetButton:     "Reimposta",
	},
	{
		Language:        "ja-JP",
		EmailIsAutoSend: "このメールはシステムによって自動的に送信されました。",
		ActiveTitle:     "アカウントを確認する",
		ActiveDes:       "アカウントの設定を完了するために、以下のボタンをクリックしてメールアドレスを確認してください。このリンクは24時間有効です。",
		ActiveButton:    "確認する",
		ResetTitle:      "パスワードをリセットする",
		ResetDes:        "以下のボタンをクリックしてパスワードをリセットしてください。このリンクは1時間有効です。",
		ResetButton:     "リセットする",
	},
	{
		Language:        "ko-KR",
		EmailIsAutoSend: "이 이메일은 시스템에 의해 자동으로 전송됩니다.",
		ActiveTitle:     "계정 확인",
		ActiveDes:       "아래 버튼을 클릭하여 이메일 주소를 확인하고 계정을 설정하세요. 이 링크는 24시간 동안 유효합니다.",
		ActiveButton:    "확인",
		ResetTitle:      "비밀번호 재설정",
		ResetDes:        "아래 버튼을 클릭하여 비밀번호를 재설정하세요. 이 링크는 1시간 동안 유효합니다.",
		ResetButton:     "비밀번호 재설정",
	},
	{
		Language:        "pt-BR",
		EmailIsAutoSend: "Este e-mail é enviado automaticamente.",
		ActiveTitle:     "Confirme sua conta",
		ActiveDes:       "Por favor, clique no botão abaixo para confirmar seu endereço de e-mail e concluir a configuração da sua conta. Este link é válido por 24 horas.",
		ActiveButton:    "Confirmar",
		ResetTitle:      "Redefinir sua senha",
		ResetDes:        "Por favor, clique no botão abaixo para redefinir sua senha. Este link é válido por 1 hora.",
		ResetButton:     "Redefinir",
	},
	{
		Language:        "ru-RU",
		EmailIsAutoSend: "Это письмо отправлено автоматически.",
		ActiveTitle:     "Подтвердите вашу учетную запись",
		ActiveDes:       "Пожалуйста, нажмите кнопку ниже, чтобы подтвердить ваш адрес электронной почты и завершить настройку вашей учетной записи. Эта ссылка действительна в течение 24 часов.",
		ActiveButton:    "Подтвердить",
		ResetTitle:      "Сбросить ваш пароль",
		ResetDes:        "Пожалуйста, нажмите кнопку ниже, чтобы сбросить ваш пароль. Эта ссылка действительна в течение 1 часа.",
		ResetButton:     "Сбросить пароль",
	},
}

var DefaultSettings = map[string]string{
	"siteURL":    `http://localhost:5212`,
	"siteName":   `Cloudreve`,
	"siteDes":    "Cloudreve",
	"siteID":     uuid.Must(uuid.NewV4()).String(),
	"siteTitle":  "Cloud storage for everyone",
	"siteScript": "",
	// Static asset CDN acceleration. Off by default; when on, the backend
	// rewrites every page's static asset URLs to one of the configured hosts.
	"static_cdn_enabled": `0`,
	"static_cdn_domains": `[]`,
	// Dedicated MCP endpoint hosts. The default main-site endpoint is enabled
	// unless the operator turns it off; every custom host only serves the MCP
	// API path and 302-redirects everything else to its fallback.
	"mcp_endpoint_default_enabled":               `1`,
	"mcp_endpoint_domains":                       `[]`,
	"dav_endpoint_default_enabled":               `1`,
	"dav_endpoint_redirect":                      ``,
	"pwa_small_icon":                             "/static/img/favicon.ico",
	"pwa_medium_icon":                            "/static/img/logo192.png",
	"pwa_large_icon":                             "/static/img/logo512.png",
	"pwa_display":                                "standalone",
	"pwa_theme_color":                            "#000000",
	"pwa_background_color":                       "#ffffff",
	"register_enabled":                           `1`,
	"default_group":                              `2`,
	"fromName":                                   `Cloudreve`,
	"mail_keepalive":                             `30`,
	"fromAdress":                                 `no-reply@cloudreve.org`,
	"smtpHost":                                   `smtp.cloudreve.com`,
	"smtpPort":                                   `25`,
	"replyTo":                                    `support@cloudreve.org`,
	"smtpUser":                                   `smtp.cloudreve.com`,
	"smtpPass":                                   ``,
	"smtpEncryption":                             `0`,
	"ban_time":                                   `604800`,
	"maxEditSize":                                `52428800`,
	"archive_timeout":                            `600`,
	"upload_session_timeout":                     `86400`,
	"slave_api_timeout":                          `60`,
	"folder_props_timeout":                       `300`,
	"chunk_retries":                              `5`,
	"use_temp_chunk_buffer":                      `1`,
	"login_captcha":                              `0`,
	"reg_captcha":                                `0`,
	"email_active":                               `0`,
	"forget_captcha":                             `0`,
	"abuse_report_captcha":                       `0`,
	"siteNotice":                                 ``,
	"app_feedback_link":                          ``,
	"app_forum_link":                             ``,
	"default_symbolics":                          `[]`,
	"disable_sub_adress_email":                   `0`,
	"email_provider_filter_mode":                 `0`,
	"email_provider_filter_rules":                ``,
	"mail_domain_filter":                         `0`,
	"mail_domain_filter_list":                    ``,
	"mail_receipt_template":                      `[]`,
	"mail_exceed_quota_template":                 `[]`,
	"audit_enabled_flags":                        `////////////////////`,
	"audit_record_ip":                            `1`,
	"shared_with_me_acl":                         `0`,
	"score_enabled":                              `0`,
	"score_price":                                `1`,
	"share_score_rate":                           `80`,
	"anonymous_purchase":                         `0`,
	"shop_nav_enabled":                           `0`,
	"payment":                                    `{"currency_code":"CNY","currency_mark":"¥","currency_unit":100,"providers":[]}`,
	"storage_products":                           `[]`,
	"group_sell_data":                            `[]`,
	"cron_notify_user":                           `@every 1h`,
	"cron_ban_user":                              `@every 1h`,
	"vas_credit_enabled":                         `0`,
	"vas_credit_per_unit":                        `1`,
	"vas_share_score_rate":                       `80`,
	"vas_ban_buffer_period":                      `86400`,
	"vas_anonymous_purchase":                     `0`,
	"vas_shop_nav_enabled":                       `0`,
	"vas_local_payment_enabled":                  `0`,
	"vas_currency_code":                          `CNY`,
	"vas_currency_symbol":                        `¥`,
	"vas_refund_enabled":                         `0`,
	"vas_refund_calc_mode":                       `full`,
	"vas_refund_fees":                            `[]`,
	"vas_refund_min_amount":                      `1`,
	"vas_refund_channels":                        `[]`,
	"vas_refund_cancel_membership":               `0`,
	"vas_refund_cancel_storage":                  `0`,
	"vas_refund_mail_approved":                   `0`,
	"vas_refund_mail_rejected":                   `0`,
	"vas_refund_notice_html":                     ``,
	"vas_refund_terms_html":                      ``,
	"vas_refund_qrcode_owner_uid":                `1`,
	"vas_refund_qrcode_folder":                   `/退款收款码`,
	"vas_refund_qrcode_max_size":                 `2097152`,
	"vas_refund_qrcode_max_per_user":             `3`,
	"file_audit_enabled":                         `0`,
	"file_audit_violation_reasons":               `["违反法律法规","侵犯版权","色情低俗","垃圾广告","恶意软件"]`,
	"file_audit_appeal_reasons":                  `["内容为本人原创或已获授权","文件未违反站点规定，属于误判","此文件为个人备份或学习资料"]`,
	"file_audit_violation_notice_html":           ``,
	"file_audit_appeal_intro_html":               ``,
	"file_audit_appeal_result_html":              ``,
	"file_audit_notify_owner":                    `1`,
	"file_audit_appeal_image_owner_uid":          `1`,
	"file_audit_appeal_image_folder":             `/违规申诉举证`,
	"file_audit_appeal_image_max_size":           `2097152`,
	"file_audit_appeal_image_max_per_appeal":     `3`,
	"promotion_enabled":                          `0`,
	"promotion_nav_enabled":                      `0`,
	"promotion_cash_enabled":                     `0`,
	"promotion_days_enabled":                     `0`,
	"promotion_require_realname":                 `0`,
	"promotion_apply_review":                     `0`,
	"promotion_intro_html":                       ``,
	"promotion_confirm_days":                     `7`,
	"promotion_mask_invitee":                     `1`,
	"promotion_ban_silent":                       `1`,
	"promotion_blacklist":                        `[]`,
	"promotion_preview_groups":                   `[]`,
	"promotion_claim_group_mode":                 `convert`,
	"promotion_claim_choice":                     `0`,
	"promotion_cash_percent":                     `0`,
	"promotion_withdraw_min_minor":               `0`,
	"promotion_withdraw_methods":                 `支付宝,微信`,
	"promotion_qrcode_folder":                    `/推介收款码`,
	"promotion_qrcode_owner_uid":                 `1`,
	"promotion_qrcode_max_size":                  `2097152`,
	"promotion_qrcode_max_per_user":              `3`,
	"promotion_days_percent":                     `0`,
	"promotion_days_cap":                         `365`,
	"promotion_days_permanent_mode":              `skip`,
	"promotion_days_permanent_group":             `0`,
	"promotion_confirm_notice_html":              ``,
	"promotion_no_refund_notice_html":            ``,
	"promotion_rank_enabled":                     `0`,
	"promotion_rank_top_n":                       `20`,
	"promotion_rank_day_value":                   `10`,
	"promotion_rank_mask":                        `0`,
	"promotion_register_cookie_days":             `30`,
	"promotion_promo_texts":                      `[{"id":"welcome","title":"基础邀请文案","content":"我正在使用 {{site_name}}，超大容量、高速下载！点击我的专属链接注册：{{invite_link}} （邀请码：{{invite_code}}）","enabled":true},{"id":"quota","title":"容量福利文案","content":"新人注册就送容量！{{site_name}} 网盘邀请链接：{{invite_link}}，邀请码 {{invite_code}}，手慢无～","enabled":true},{"id":"short","title":"短文案","content":"{{site_name}} 网盘，注册送福利：{{invite_link}}","enabled":true}]`,
	"cron_promotion_confirm":                     `@every 30m`,
	"cron_node_announce":                         `@every 5m`,
	"vas_currency_unit":                          `100`,
	"vas_payment_providers":                      `[]`,
	"vas_storage_products":                       `[]`,
	"vas_group_products":                         `[]`,
	"cron_vas_notify_user":                       `@every 1h`,
	"cron_vas_ban_user":                          `@every 1h`,
	"gravatar_server":                            `https://www.gravatar.com/`,
	"defaultTheme":                               `#1976d2`,
	"theme_options":                              `{"#1976d2":{"light":{"palette":{"primary":{"main":"#1976d2","light":"#42a5f5","dark":"#1565c0"},"secondary":{"main":"#9c27b0","light":"#ba68c8","dark":"#7b1fa2"}}},"dark":{"palette":{"primary":{"main":"#90caf9","light":"#e3f2fd","dark":"#42a5f5"},"secondary":{"main":"#ce93d8","light":"#f3e5f5","dark":"#ab47bc"}}}},"#3f51b5":{"light":{"palette":{"primary":{"main":"#3f51b5"},"secondary":{"main":"#f50057"}}},"dark":{"palette":{"primary":{"main":"#9fa8da"},"secondary":{"main":"#ff4081"}}}}}`,
	"max_parallel_transfer":                      `4`,
	"secret_key":                                 util.RandStringRunesCrypto(256),
	"temp_path":                                  "temp",
	"avatar_path":                                "avatar",
	"avatar_size":                                "4194304",
	"avatar_size_l":                              "200",
	"cron_garbage_collect":                       "@every 30m",
	"cron_entity_collect":                        "@every 15m",
	"cron_trash_bin_collect":                     "@every 33m",
	"cron_oauth_cred_refresh":                    "@every 230h",
	"cron_realname_expiry":                       "0 9 * * *",
	"cron_realname_payment_sync":                 "*/2 * * * *",
	"authn_enabled":                              "1",
	"oidc_enabled":                               "0",
	"oidc_name":                                  "",
	"oidc_client_id":                             "",
	"oidc_client_secret":                         "",
	"oidc_issuer":                                "",
	"oidc_wellknown":                             "",
	"oidc_scopes":                                "",
	"oidc_direct_sso":                            "",
	"external_login_providers":                   `{}`,
	"captcha_type":                               "normal",
	"captcha_height":                             "60",
	"captcha_width":                              "240",
	"captcha_mode":                               "3",
	"captcha_ComplexOfNoiseText":                 "0",
	"captcha_ComplexOfNoiseDot":                  "0",
	"captcha_IsShowHollowLine":                   "0",
	"captcha_IsShowNoiseDot":                     "1",
	"captcha_IsShowNoiseText":                    "0",
	"captcha_IsShowSlimeLine":                    "1",
	"captcha_IsShowSineLine":                     "0",
	"captcha_CaptchaLen":                         "6",
	"captcha_ReCaptchaKey":                       "defaultKey",
	"captcha_ReCaptchaSecret":                    "defaultSecret",
	"captcha_turnstile_site_key":                 "",
	"captcha_turnstile_site_secret":              "",
	"captcha_cap_instance_url":                   "",
	"captcha_cap_site_key":                       "",
	"captcha_cap_secret_key":                     "",
	"captcha_cap_asset_server":                   "jsdelivr",
	"thumb_width":                                "400",
	"thumb_height":                               "300",
	"thumb_entity_suffix":                        "{blob_path}/{blob_name}._thumb",
	"thumb_slave_sidecar_suffix":                 "._thumb_sidecar",
	"thumb_encode_method":                        "png",
	"thumb_gc_after_gen":                         "0",
	"thumb_encode_quality":                       "95",
	"thumb_builtin_enabled":                      "1",
	"thumb_builtin_max_size":                     "78643200", // 75 MB
	"thumb_vips_max_size":                        "78643200", // 75 MB
	"thumb_vips_enabled":                         "0",
	"thumb_vips_exts":                            "3fr,ari,arw,bay,braw,crw,cr2,cr3,cap,data,dcs,dcr,dng,drf,eip,erf,fff,gpr,iiq,k25,kdc,mdc,mef,mos,mrw,nef,nrw,obm,orf,pef,ptx,pxn,r3d,raf,raw,rwl,rw2,rwz,sr2,srf,srw,tif,x3f,csv,mat,img,hdr,pbm,pgm,ppm,pfm,pnm,svg,svgz,j2k,jp2,jpt,j2c,jpc,gif,png,jpg,jpeg,jpe,webp,tif,tiff,fits,fit,fts,exr,jxl,pdf,heic,heif,avif,svs,vms,vmu,ndpi,scn,mrxs,svslide,bif,raw",
	"thumb_ffmpeg_enabled":                       "0",
	"thumb_vips_path":                            "vips",
	"thumb_ffmpeg_path":                          "ffmpeg",
	"thumb_ffmpeg_max_size":                      "10737418240", // 10 GB
	"thumb_ffmpeg_exts":                          "3g2,3gp,asf,asx,avi,divx,flv,m2ts,m2v,m4v,mkv,mov,mp4,mpeg,mpg,mts,mxf,ogv,rm,swf,webm,wmv",
	"thumb_ffmpeg_seek":                          "00:00:01.00",
	"thumb_ffmpeg_extra_args":                    "-hwaccel auto",
	"thumb_libreoffice_path":                     "soffice",
	"thumb_libreoffice_max_size":                 "78643200", // 75 MB
	"thumb_libreoffice_enabled":                  "0",
	"thumb_libreoffice_exts":                     "txt,pdf,md,ods,ots,fods,uos,xlsx,xml,xls,xlt,dif,dbf,html,slk,csv,xlsm,docx,dotx,doc,dot,rtf,xlsm,xlst,xls,xlw,xlc,xlt,pptx,ppsx,potx,pomx,ppt,pps,ppm,pot,pom",
	"thumb_music_cover_enabled":                  "1",
	"thumb_music_cover_exts":                     "mp3,m4a,ogg,flac",
	"thumb_music_cover_max_size":                 "1073741824", // 1 GB
	"thumb_libraw_enabled":                       "0",
	"thumb_libraw_path":                          "simple_dcraw",
	"thumb_libraw_max_size":                      "78643200", // 75 MB
	"thumb_libraw_exts":                          "3fr,ari,arw,bay,braw,crw,cr2,cr3,cap,data,dcs,dcr,dng,drf,eip,erf,fff,gpr,iiq,k25,kdc,mdc,mef,mos,mrw,nef,nrw,obm,orf,pef,ptx,pxn,r3d,raf,raw,rwl,rw2,rwz,sr2,srf,srw,tif,x3f",
	"phone_required":                             "false",
	"phone_enabled":                              "false",
	"show_app_promotion":                         "1",
	"public_resource_maxage":                     "86400",
	"viewer_session_timeout":                     "36000",
	"hash_id_salt":                               util.RandStringRunesCrypto(64),
	"access_token_ttl":                           "3600",
	"refresh_token_ttl":                          "1209600", // 2 weeks
	"use_cursor_pagination":                      "1",
	"max_page_size":                              "2000",
	"max_recursive_searched_folder":              "65535",
	"max_batched_file":                           "3000",
	"queue_media_meta_worker_num":                "30",
	"queue_media_meta_max_execution":             "3600",
	"queue_media_meta_backoff_factor":            "2",
	"queue_media_meta_backoff_max_duration":      "60",
	"queue_media_meta_max_retry":                 "1",
	"queue_media_meta_retry_delay":               "0",
	"queue_thumb_worker_num":                     "15",
	"queue_thumb_max_execution":                  "300",
	"queue_thumb_backoff_factor":                 "2",
	"queue_thumb_backoff_max_duration":           "60",
	"queue_thumb_max_retry":                      "0",
	"queue_thumb_retry_delay":                    "0",
	"queue_recycle_worker_num":                   "5",
	"queue_recycle_max_execution":                "900",
	"queue_recycle_backoff_factor":               "2",
	"queue_recycle_backoff_max_duration":         "60",
	"queue_recycle_max_retry":                    "0",
	"queue_recycle_retry_delay":                  "0",
	"queue_io_intense_worker_num":                "30",
	"queue_io_intense_max_execution":             "2592000",
	"queue_io_intense_backoff_factor":            "2",
	"queue_io_intense_backoff_max_duration":      "600",
	"queue_io_intense_max_retry":                 "5",
	"queue_io_intense_retry_delay":               "0",
	"queue_remote_download_worker_num":           "5",
	"queue_remote_download_max_execution":        "864000",
	"queue_remote_download_backoff_factor":       "2",
	"queue_remote_download_backoff_max_duration": "600",
	"queue_remote_download_max_retry":            "5",
	"queue_remote_download_retry_delay":          "0",
	"entity_url_default_ttl":                     "3600",
	"entity_url_cache_margin":                    "600",
	"media_meta":                                 "1",
	"media_meta_exif":                            "1",
	"media_meta_exif_size_local":                 "1073741824",
	"media_meta_exif_size_remote":                "104857600",
	"media_meta_exif_brute_force":                "1",
	"media_meta_music":                           "1",
	"media_meta_music_size_local":                "1073741824",
	"media_exif_music_size_remote":               "1073741824",
	"media_meta_ffprobe":                         "0",
	"media_meta_ffprobe_path":                    "ffprobe",
	"media_meta_ffprobe_size_local":              "0",
	"media_meta_ffprobe_size_remote":             "0",
	"media_meta_geocoding":                       "0",
	"media_meta_geocoding_mapbox_ak":             "",
	"site_logo":                                  "/static/img/logo.svg",
	"site_logo_light":                            "/static/img/logo_light.svg",
	"tos_url":                                    "https://cloudreve.org/privacy-policy",
	"privacy_policy_url":                         "https://cloudreve.org/privacy-policy",
	// Per-topic help links. All blank: a blank override means "use upstream's
	// page for this topic", so a fresh install keeps pointing at
	// docs.cloudreve.org until the operator fills in their own guide.
	"help_docs_gateway":         "",
	"help_docs_mcp":             "",
	"help_docs_fulltext_search": "",
	"help_docs_file_encryption": "",
	"help_docs_master_key":      "",
	"help_docs_wopi":            "",
	"help_docs_remote_download": "",
	"help_docs_slave_node":      "",
	"help_docs_thumbnails":      "",
	"help_docs_media_meta":      "",
	"help_docs_oidc":            "",
	"help_docs_custom_payment":  "",
	"help_docs_storage_compare": "",

	// End-user facing description on the WebDAV gateway card. Blank keeps the
	// localized default shipped in the frontend locale files, which is why the
	// column starts empty instead of holding a Chinese sentence.
	"dav_gateway_hint":                 "",
	"explorer_category_image_query":    "type=file&case_folding&use_or&name=*.bmp&name=*.iff&name=*.png&name=*.gif&name=*.jpg&name=*.jpeg&name=*.psd&name=*.svg&name=*.webp&name=*.heif&name=*.heic&name=*.tiff&name=*.avif&name=*.3fr&name=*.ari&name=*.arw&name=*.bay&name=*.braw&name=*.crw&name=*.cr2&name=*.cr3&name=*.cap&name=*.dcs&name=*.dcr&name=*.dng&name=*.drf&name=*.eip&name=*.erf&name=*.fff&name=*.gpr&name=*.iiq&name=*.k25&name=*.kdc&name=*.mdc&name=*.mef&name=*.mos&name=*.mrw&name=*.nef&name=*.nrw&name=*.obm&name=*.orf&name=*.pef&name=*.ptx&name=*.pxn&name=*.r3d&name=*.raf&name=*.raw&name=*.rwl&name=*.rw2&name=*.rwz&name=*.sr2&name=*.srf&name=*.srw&name=*.tif&name=*.x3f",
	"explorer_category_video_query":    "type=file&case_folding&use_or&name=*.mp4&name=*.m3u8&name=*.flv&name=*.avi&name=*.wmv&name=*.mkv&name=*.rm&name=*.rmvb&name=*.mov&name=*.ogv",
	"explorer_category_audio_query":    "type=file&case_folding&use_or&name=*.mp3&name=*.flac&name=*.ape&name=*.wav&name=*.acc&name=*.ogg&name=*.m4a",
	"explorer_category_document_query": "type=file&case_folding&use_or&name=*.pdf&name=*.doc&name=*.docx&name=*.ppt&name=*.pptx&name=*.xls&name=*.xlsx&name=*.csv&name=*.txt&name=*.md&name=*.pub",
	"use_sse_for_search":               "0",
	"emojis":                           `{"😀":["😀","😃","😄","😁","😆","😅","🤣","😂","🙂","🙃","🫠","😉","😊","😇","🥰","😍","🤩","😘","😗","😚","😙","🥲","😋","😛","😜","🤪","😝","🤑","🤗","🤭","🫢","🫣","🤫","🤔","🫡","🤐","🤨","😐","😑","😶","😶‍🌫️","😏","😒","🙄","😬","😮‍💨","🤥","😌","😔","😪","🤤","😴","😷","🤒","🤕","🤢","🤮","🤧","🥵","🥶","🥴","😵","😵‍💫","🤯","🤠","🥳","🥸","😎","🤓","🧐","😕","🫤","😟","🙁","😮","😯","😲","😳","🥺","🥹","😦","😧","😨","😰","😥","😢","😭","😱","😖","😣","😞","😓","😩","😫","🥱","😤","😡","😠","🤬","😈","👿","💀","☠️","💩","🤡","👹","👺","👻","👽","👾","🤖","😺","😸","😹","😻","😼","😽","🙀","😿","😾","🙈","🙉","🙊","💋","💌","💘","💝","💖","💗","💓","💞","💕","💟","💔","❤️‍🔥","❤️‍🩹","❤️","🧡","💛","💚","💙","💜","🤎","🖤","🤍","💯","💢","💥","💫","💦","💨","🕳️","💣","💬","👁️‍🗨️","🗨️","🗯️","💭","💤"],"👋":["👋","🤚","🖐️","✋","🖖","🫱","🫲","🫳","🫴","👌","🤌","🤏","✌️","🤞","🫰","🤟","🤘","🤙","👈","👉","👆","🖕","👇","☝️","🫵","👍","👎","✊","👊","🤛","🤜","👏","🙌","🫶","👐","🤲","🤝","🙏","✍️","💅","🤳","💪","🦾","🦿","🦵","🦶","👂","🦻","👃","🧠","🫀","🫁","🦷","🦴","👀","👁️","👅","👄","🫦","👶","🧒","👦","👧","🧑","👱","👨","🧔","🧔‍♂️","🧔‍♀️","👨‍🦰","👨‍🦱","👨‍🦳","👨‍🦲","👩","👩‍🦰","🧑‍🦰","👩‍🦱","🧑‍🦱","👩‍🦳","🧑‍🦳","👩‍🦲","🧑‍🦲","👱‍♀️","👱‍♂️","🧓","👴","👵","🙍","🙍‍♂️","🙍‍♀️","🙎","🙎‍♂️","🙎‍♀️","🙅","🙅‍♂️","🙅‍♀️","🙆","🙆‍♂️","🙆‍♀️","💁","💁‍♂️","💁‍♀️","🙋","🙋‍♂️","🙋‍♀️","🧏","🧏‍♂️","🧏‍♀️","🙇","🙇‍♂️","🙇‍♀️","🤦","🤦‍♂️","🤦‍♀️","🤷","🤷‍♂️","🤷‍♀️","🧑‍⚕️","👨‍⚕️","👩‍⚕️","🧑‍🎓","👨‍🎓","👩‍🎓","🧑‍🏫","👨‍🏫","👩‍🏫","🧑‍⚖️","👨‍⚖️","👩‍⚖️","🧑‍🌾","👨‍🌾","👩‍🌾","🧑‍🍳","👨‍🍳","👩‍🍳","🧑‍🔧","👨‍🔧","👩‍🔧","🧑‍🏭","👨‍🏭","👩‍🏭","🧑‍💼","👨‍💼","👩‍💼","🧑‍🔬","👨‍🔬","👩‍🔬","🧑‍💻","👨‍💻","👩‍💻","🧑‍🎤","👨‍🎤","👩‍🎤","🧑‍🎨","👨‍🎨","👩‍🎨","🧑‍✈️","👨‍✈️","👩‍✈️","🧑‍🚀","👨‍🚀","👩‍🚀","🧑‍🚒","👨‍🚒","👩‍🚒","👮","👮‍♂️","👮‍♀️","🕵️","🕵️‍♂️","🕵️‍♀️","💂","💂‍♂️","💂‍♀️","🥷","👷","👷‍♂️","👷‍♀️","🫅","🤴","👸","👳","👳‍♂️","👳‍♀️","👲","🧕","🤵","🤵‍♂️","🤵‍♀️","👰","👰‍♂️","👰‍♀️","🤰","🫃","🫄","🤱","👩‍🍼","👨‍🍼","🧑‍🍼","👼","🎅","🤶","🧑‍🎄","🦸","🦸‍♂️","🦸‍♀️","🦹","🦹‍♂️","🦹‍♀️","🧙","🧙‍♂️","🧙‍♀️","🧚","🧚‍♂️","🧚‍♀️","🧛","🧛‍♂️","🧛‍♀️","🧜","🧜‍♂️","🧜‍♀️","🧝","🧝‍♂️","🧝‍♀️","🧞","🧞‍♂️","🧞‍♀️","🧟","🧟‍♂️","🧟‍♀️","🧌","💆","💆‍♂️","💆‍♀️","💇","💇‍♂️","💇‍♀️","🚶","🚶‍♂️","🚶‍♀️","🧍","🧍‍♂️","🧍‍♀️","🧎","🧎‍♂️","🧎‍♀️","🧑‍🦯","👨‍🦯","👩‍🦯","🧑‍🦼","👨‍🦼","👩‍🦼","🧑‍🦽","👨‍🦽","👩‍🦽","🏃","🏃‍♂️","🏃‍♀️","💃","🕺","🕴️","👯","👯‍♂️","👯‍♀️","🧖","🧖‍♂️","🧖‍♀️","🧗","🧗‍♂️","🧗‍♀️","🤺","🏇","⛷️","🏂","🏌️","🏌️‍♂️","🏌️‍♀️","🏄","🏄‍♂️","🏄‍♀️","🚣","🚣‍♂️","🚣‍♀️","🏊","🏊‍♂️","🏊‍♀️","⛹️","⛹️‍♂️","⛹️‍♀️","🏋️","🏋️‍♂️","🏋️‍♀️","🚴","🚴‍♂️","🚴‍♀️","🚵","🚵‍♂️","🚵‍♀️","🤸","🤸‍♂️","🤸‍♀️","🤼","🤼‍♂️","🤼‍♀️","🤽","🤽‍♂️","🤽‍♀️","🤾","🤾‍♂️","🤾‍♀️","🤹","🤹‍♂️","🤹‍♀️","🧘","🧘‍♂️","🧘‍♀️","🛀","🛌","🧑‍🤝‍🧑","👭","👫","👬","💏","👩‍❤️‍💋‍👨","👨‍❤️‍💋‍👨","👩‍❤️‍💋‍👩","💑","👩‍❤️‍👨","👨‍❤️‍👨","👩‍❤️‍👩","👪","👨‍👩‍👦","👨‍👩‍👧","👨‍👩‍👧‍👦","👨‍👩‍👦‍👦","👨‍👩‍👧‍👧","👨‍👨‍👦","👨‍👨‍👧","👨‍👨‍👧‍👦","👨‍👨‍👦‍👦","👨‍👨‍👧‍👧","👩‍👩‍👦","👩‍👩‍👧","👩‍👩‍👧‍👦","👩‍👩‍👦‍👦","👩‍👩‍👧‍👧","👨‍👦","👨‍👦‍👦","👨‍👧","👨‍👧‍👦","👨‍👧‍👧","👩‍👦","👩‍👦‍👦","👩‍👧","👩‍👧‍👦","👩‍👧‍👧","🗣️","👤","👥","🫂","👣","🦰","🦱","🦳","🦲"],"🐵":["🐵","🐒","🦍","🦧","🐶","🐕","🦮","🐕‍🦺","🐩","🐺","🦊","🦝","🐱","🐈","🐈‍⬛","🦁","🐯","🐅","🐆","🐴","🐎","🦄","🦓","🦌","🦬","🐮","🐂","🐃","🐄","🐷","🐖","🐗","🐽","🐏","🐑","🐐","🐪","🐫","🦙","🦒","🐘","🦣","🦏","🦛","🐭","🐁","🐀","🐹","🐰","🐇","🐿️","🦫","🦔","🦇","🐻","🐻‍❄️","🐨","🐼","🦥","🦦","🦨","🦘","🦡","🐾","🦃","🐔","🐓","🐣","🐤","🐥","🐦","🐧","🕊️","🦅","🦆","🦢","🦉","🦤","🪶","🦩","🦚","🦜","🐸","🐊","🐢","🦎","🐍","🐲","🐉","🦕","🦖","🐳","🐋","🐬","🦭","🐟","🐠","🐡","🦈","🐙","🐚","🪸","🐌","🦋","🐛","🐜","🐝","🪲","🐞","🦗","🪳","🕷️","🕸️","🦂","🦟","🪰","🪱","🦠","💐","🌸","💮","🪷","🏵️","🌹","🥀","🌺","🌻","🌼","🌷","🌱","🪴","🌲","🌳","🌴","🌵","🌾","🌿","☘️","🍀","🍁","🍂","🍃","🪹","🪺"],"🍇":["🍇","🍈","🍉","🍊","🍋","🍌","🍍","🥭","🍎","🍏","🍐","🍑","🍒","🍓","🫐","🥝","🍅","🫒","🥥","🥑","🍆","🥔","🥕","🌽","🌶️","🫑","🥒","🥬","🥦","🧄","🧅","🍄","🥜","🫘","🌰","🍞","🥐","🥖","🫓","🥨","🥯","🥞","🧇","🧀","🍖","🍗","🥩","🥓","🍔","🍟","🍕","🌭","🥪","🌮","🌯","🫔","🥙","🧆","🥚","🍳","🥘","🍲","🫕","🥣","🥗","🍿","🧈","🧂","🥫","🍱","🍘","🍙","🍚","🍛","🍜","🍝","🍠","🍢","🍣","🍤","🍥","🥮","🍡","🥟","🥠","🥡","🦀","🦞","🦐","🦑","🦪","🍦","🍧","🍨","🍩","🍪","🎂","🍰","🧁","🥧","🍫","🍬","🍭","🍮","🍯","🍼","🥛","☕","🫖","🍵","🍶","🍾","🍷","🍸","🍹","🍺","🍻","🥂","🥃","🫗","🥤","🧋","🧃","🧉","🧊","🥢","🍽️","🍴","🥄","🔪","🫙","🏺"],"🌍":["🌍","🌎","🌏","🌐","🗺️","🗾","🧭","🏔️","⛰️","🌋","🗻","🏕️","🏖️","🏜️","🏝️","🏞️","🏟️","🏛️","🏗️","🧱","🪨","🪵","🛖","🏘️","🏚️","🏠","🏡","🏢","🏣","🏤","🏥","🏦","🏨","🏩","🏪","🏫","🏬","🏭","🏯","🏰","💒","🗼","🗽","⛪","🕌","🛕","🕍","⛩️","🕋","⛲","⛺","🌁","🌃","🏙️","🌄","🌅","🌆","🌇","🌉","♨️","🎠","🛝","🎡","🎢","💈","🎪","🚂","🚃","🚄","🚅","🚆","🚇","🚈","🚉","🚊","🚝","🚞","🚋","🚌","🚍","🚎","🚐","🚑","🚒","🚓","🚔","🚕","🚖","🚗","🚘","🚙","🛻","🚚","🚛","🚜","🏎️","🏍️","🛵","🦽","🦼","🛺","🚲","🛴","🛹","🛼","🚏","🛣️","🛤️","🛢️","⛽","🛞","🚨","🚥","🚦","🛑","🚧","⚓","🛟","⛵","🛶","🚤","🛳️","⛴️","🛥️","🚢","✈️","🛩️","🛫","🛬","🪂","💺","🚁","🚟","🚠","🚡","🛰️","🚀","🛸","🛎️","🧳","⌛","⏳","⌚","⏰","⏱️","⏲️","🕰️","🕛","🕧","🕐","🕜","🕑","🕝","🕒","🕞","🕓","🕟","🕔","🕠","🕕","🕡","🕖","🕢","🕗","🕣","🕘","🕤","🕙","🕥","🕚","🕦","🌑","🌒","🌓","🌔","🌕","🌖","🌗","🌘","🌙","🌚","🌛","🌜","🌡️","☀️","🌝","🌞","🪐","⭐","🌟","🌠","🌌","☁️","⛅","⛈️","🌤️","🌥️","🌦️","🌧️","🌨️","🌩️","🌪️","🌫️","🌬️","🌀","🌈","🌂","☂️","☔","⛱️","⚡","❄️","☃️","⛄","☄️","🔥","💧","🌊"],"🎃":["🎃","🎄","🎆","🎇","🧨","✨","🎈","🎉","🎊","🎋","🎍","🎎","🎏","🎐","🎑","🧧","🎀","🎁","🎗️","🎟️","🎫","🎖️","🏆","🏅","🥇","🥈","🥉","⚽","⚾","🥎","🏀","🏐","🏈","🏉","🎾","🥏","🎳","🏏","🏑","🏒","🥍","🏓","🏸","🥊","🥋","🥅","⛳","⛸️","🎣","🤿","🎽","🎿","🛷","🥌","🎯","🪀","🪁","🎱","🔮","🪄","🧿","🪬","🎮","🕹️","🎰","🎲","🧩","🧸","🪅","🪩","🪆","♠️","♥️","♦️","♣️","♟️","🃏","🀄","🎴","🎭","🖼️","🎨","🧵","🪡","🧶","🪢"],"👓":["👓","🕶️","🥽","🥼","🦺","👔","👕","👖","🧣","🧤","🧥","🧦","👗","👘","🥻","🩱","🩲","🩳","👙","👚","👛","👜","👝","🛍️","🎒","🩴","👞","👟","🥾","🥿","👠","👡","🩰","👢","👑","👒","🎩","🎓","🧢","🪖","⛑️","📿","💄","💍","💎","🔇","🔈","🔉","🔊","📢","📣","📯","🔔","🔕","🎼","🎵","🎶","🎙️","🎚️","🎛️","🎤","🎧","📻","🎷","🪗","🎸","🎹","🎺","🎻","🪕","🥁","🪘","📱","📲","☎️","📞","📟","📠","🔋","🪫","🔌","💻","🖥️","🖨️","⌨️","🖱️","🖲️","💽","💾","💿","📀","🧮","🎥","🎞️","📽️","🎬","📺","📷","📸","📹","📼","🔍","🔎","🕯️","💡","🔦","🏮","🪔","📔","📕","📖","📗","📘","📙","📚","📓","📒","📃","📜","📄","📰","🗞️","📑","🔖","🏷️","💰","🪙","💴","💵","💶","💷","💸","💳","🧾","💹","✉️","📧","📨","📩","📤","📥","📦","📫","📪","📬","📭","📮","🗳️","✏️","✒️","🖋️","🖊️","🖌️","🖍️","📝","💼","📁","📂","🗂️","📅","📆","🗒️","🗓️","📇","📈","📉","📊","📋","📌","📍","📎","🖇️","📏","📐","✂️","🗃️","🗄️","🗑️","🔒","🔓","🔏","🔐","🔑","🗝️","🔨","🪓","⛏️","⚒️","🛠️","🗡️","⚔️","🔫","🪃","🏹","🛡️","🪚","🔧","🪛","🔩","⚙️","🗜️","⚖️","🦯","🔗","⛓️","🪝","🧰","🧲","🪜","⚗️","🧪","🧫","🧬","🔬","🔭","📡","💉","🩸","💊","🩹","🩼","🩺","🩻","🚪","🛗","🪞","🪟","🛏️","🛋️","🪑","🚽","🪠","🚿","🛁","🪤","🪒","🧴","🧷","🧹","🧺","🧻","🪣","🧼","🫧","🪥","🧽","🧯","🛒","🚬","⚰️","🪦","⚱️","🗿","🪧","🪪"],"🏧":["🏧","🚮","🚰","♿","🚹","🚺","🚻","🚼","🚾","🛂","🛃","🛄","🛅","⚠️","🚸","⛔","🚫","🚳","🚭","🚯","🚱","🚷","📵","🔞","☢️","☣️","⬆️","↗️","➡️","↘️","⬇️","↙️","⬅️","↖️","↕️","↔️","↩️","↪️","⤴️","⤵️","🔃","🔄","🔙","🔚","🔛","🔜","🔝","🛐","⚛️","🕉️","✡️","☸️","☯️","✝️","☦️","☪️","☮️","🕎","🔯","♈","♉","♊","♋","♌","♍","♎","♏","♐","♑","♒","♓","⛎","🔀","🔁","🔂","▶️","⏩","⏭️","⏯️","◀️","⏪","⏮️","🔼","⏫","🔽","⏬","⏸️","⏹️","⏺️","⏏️","🎦","🔅","🔆","📶","📳","📴","♀️","♂️","⚧️","✖️","➕","➖","➗","🟰","♾️","‼️","⁉️","❓","❔","❕","❗","〰️","💱","💲","⚕️","♻️","⚜️","🔱","📛","🔰","⭕","✅","☑️","✔️","❌","❎","➰","➿","〽️","✳️","✴️","❇️","©️","®️","™️","#️⃣","*️⃣","0️⃣","1️⃣","2️⃣","3️⃣","4️⃣","5️⃣","6️⃣","7️⃣","8️⃣","9️⃣","🔟","🔠","🔡","🔢","🔣","🔤","🅰️","🆎","🅱️","🆑","🆒","🆓","ℹ️","🆔","Ⓜ️","🆕","🆖","🅾️","🆗","🅿️","🆘","🆙","🆚","🈁","🈂️","🈷️","🈶","🈯","🉐","🈹","🈚","🈲","🉑","🈸","🈴","🈳","㊗️","㊙️","🈺","🈵","🔴","🟠","🟡","🟢","🔵","🟣","🟤","⚫","⚪","🟥","🟧","🟨","🟩","🟦","🟪","🟫","⬛","⬜","◼️","◻️","◾","◽","▪️","▫️","🔶","🔷","🔸","🔹","🔺","🔻","💠","🔘","🔳","🔲"],"🏁":["🏁","🚩","🎌","🏴","🏳️","🏳️‍🌈","🏳️‍⚧️","🏴‍☠️","🇦🇨","🇦🇩","🇦🇪","🇦🇫","🇦🇬","🇦🇮","🇦🇱","🇦🇲","🇦🇴","🇦🇶","🇦🇷","🇦🇸","🇦🇹","🇦🇺","🇦🇼","🇦🇽","🇦🇿","🇧🇦","🇧🇧","🇧🇩","🇧🇪","🇧🇫","🇧🇬","🇧🇭","🇧🇮","🇧🇯","🇧🇱","🇧🇲","🇧🇳","🇧🇴","🇧🇶","🇧🇷","🇧🇸","🇧🇹","🇧🇻","🇧🇼","🇧🇾","🇧🇿","🇨🇦","🇨🇨","🇨🇩","🇨🇫","🇨🇬","🇨🇭","🇨🇮","🇨🇰","🇨🇱","🇨🇲","🇨🇳","🇨🇴","🇨🇵","🇨🇷","🇨🇺","🇨🇻","🇨🇼","🇨🇽","🇨🇾","🇨🇿","🇩🇪","🇩🇬","🇩🇯","🇩🇰","🇩🇲","🇩🇴","🇩🇿","🇪🇦","🇪🇨","🇪🇪","🇪🇬","🇪🇭","🇪🇷","🇪🇸","🇪🇹","🇪🇺","🇫🇮","🇫🇯","🇫🇰","🇫🇲","🇫🇴","🇫🇷","🇬🇦","🇬🇧","🇬🇩","🇬🇪","🇬🇫","🇬🇬","🇬🇭","🇬🇮","🇬🇱","🇬🇲","🇬🇳","🇬🇵","🇬🇶","🇬🇷","🇬🇸","🇬🇹","🇬🇺","🇬🇼","🇬🇾","🇭🇰","🇭🇲","🇭🇳","🇭🇷","🇭🇹","🇭🇺","🇮🇨","🇮🇩","🇮🇪","🇮🇱","🇮🇲","🇮🇳","🇮🇴","🇮🇶","🇮🇷","🇮🇸","🇮🇹","🇯🇪","🇯🇲","🇯🇴","🇯🇵","🇰🇪","🇰🇬","🇰🇭","🇰🇮","🇰🇲","🇰🇳","🇰🇵","🇰🇷","🇰🇼","🇰🇾","🇰🇿","🇱🇦","🇱🇧","🇱🇨","🇱🇮","🇱🇰","🇱🇷","🇱🇸","🇱🇹","🇱🇺","🇱🇻","🇱🇾","🇲🇦","🇲🇨","🇲🇩","🇲🇪","🇲🇫","🇲🇬","🇲🇭","🇲🇰","🇲🇱","🇲🇲","🇲🇳","🇲🇴","🇲🇵","🇲🇶","🇲🇷","🇲🇸","🇲🇹","🇲🇺","🇲🇻","🇲🇼","🇲🇽","🇲🇾","🇲🇿","🇳🇦","🇳🇨","🇳🇪","🇳🇫","🇳🇬","🇳🇮","🇳🇱","🇳🇴","🇳🇵","🇳🇷","🇳🇺","🇳🇿","🇴🇲","🇵🇦","🇵🇪","🇵🇫","🇵🇬","🇵🇭","🇵🇰","🇵🇱","🇵🇲","🇵🇳","🇵🇷","🇵🇸","🇵🇹","🇵🇼","🇵🇾","🇶🇦","🇷🇪","🇷🇴","🇷🇸","🇷🇺","🇷🇼","🇸🇦","🇸🇧","🇸🇨","🇸🇩","🇸🇪","🇸🇬","🇸🇭","🇸🇮","🇸🇯","🇸🇰","🇸🇱","🇸🇲","🇸🇳","🇸🇴","🇸🇷","🇸🇸","🇸🇹","🇸🇻","🇸🇽","🇸🇾","🇸🇿","🇹🇦","🇹🇨","🇹🇩","🇹🇫","🇹🇬","🇹🇭","🇹🇯","🇹🇰","🇹🇱","🇹🇲","🇹🇳","🇹🇴","🇹🇷","🇹🇹","🇹🇻","🇹🇼","🇹🇿","🇺🇦","🇺🇬","🇺🇲","🇺🇳","🇺🇸","🇺🇾","🇺🇿","🇻🇦","🇻🇨","🇻🇪","🇻🇬","🇻🇮","🇻🇳","🇻🇺","🇼🇫","🇼🇸","🇽🇰","🇾🇪","🇾🇹","🇿🇦","🇿🇲","🇿🇼","🏴󠁧󠁢󠁥󠁮󠁧󠁿","🏴󠁧󠁢󠁳󠁣󠁴󠁿","🏴󠁧󠁢󠁷󠁬󠁳󠁿"]}`,
	"map_provider":                     "openstreetmap",
	"map_google_tile_type":             "regular",
	"map_mapbox_ak":                    "",
	"mime_mapping":                     `{".xlsx":"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",".xltx":"application/vnd.openxmlformats-officedocument.spreadsheetml.template",".potx":"application/vnd.openxmlformats-officedocument.presentationml.template",".ppsx":"application/vnd.openxmlformats-officedocument.presentationml.slideshow",".pptx":"application/vnd.openxmlformats-officedocument.presentationml.presentation",".sldx":"application/vnd.openxmlformats-officedocument.presentationml.slide",".docx":"application/vnd.openxmlformats-officedocument.wordprocessingml.document",".dotx":"application/vnd.openxmlformats-officedocument.wordprocessingml.template",".xlam":"application/vnd.ms-excel.addin.macroEnabled.12",".xlsb":"application/vnd.ms-excel.sheet.binary.macroEnabled.12",".apk":"application/vnd.android.package-archive",".hqx":"application/mac-binhex40",".cpt":"application/mac-compactpro",".doc":"application/msword",".ogg":"application/ogg",".pdf":"application/pdf",".rtf":"text/rtf",".mif":"application/vnd.mif",".xls":"application/vnd.ms-excel",".ppt":"application/vnd.ms-powerpoint",".odc":"application/vnd.oasis.opendocument.chart",".odb":"application/vnd.oasis.opendocument.database",".odf":"application/vnd.oasis.opendocument.formula",".odg":"application/vnd.oasis.opendocument.graphics",".otg":"application/vnd.oasis.opendocument.graphics-template",".odi":"application/vnd.oasis.opendocument.image",".odp":"application/vnd.oasis.opendocument.presentation",".otp":"application/vnd.oasis.opendocument.presentation-template",".ods":"application/vnd.oasis.opendocument.spreadsheet",".ots":"application/vnd.oasis.opendocument.spreadsheet-template",".odt":"application/vnd.oasis.opendocument.text",".odm":"application/vnd.oasis.opendocument.text-master",".ott":"application/vnd.oasis.opendocument.text-template",".oth":"application/vnd.oasis.opendocument.text-web",".sxw":"application/vnd.sun.xml.writer",".stw":"application/vnd.sun.xml.writer.template",".sxc":"application/vnd.sun.xml.calc",".stc":"application/vnd.sun.xml.calc.template",".sxd":"application/vnd.sun.xml.draw",".std":"application/vnd.sun.xml.draw.template",".sxi":"application/vnd.sun.xml.impress",".sti":"application/vnd.sun.xml.impress.template",".sxg":"application/vnd.sun.xml.writer.global",".sxm":"application/vnd.sun.xml.math",".sis":"application/vnd.symbian.install",".wbxml":"application/vnd.wap.wbxml",".wmlc":"application/vnd.wap.wmlc",".wmlsc":"application/vnd.wap.wmlscriptc",".bcpio":"application/x-bcpio",".torrent":"application/x-bittorrent",".bz2":"application/x-bzip2",".vcd":"application/x-cdlink",".pgn":"application/x-chess-pgn",".cpio":"application/x-cpio",".csh":"application/x-csh",".dvi":"application/x-dvi",".spl":"application/x-futuresplash",".gtar":"application/x-gtar",".hdf":"application/x-hdf",".jar":"application/x-java-archive",".jnlp":"application/x-java-jnlp-file",".js":"application/x-javascript",".ksp":"application/x-kspread",".chrt":"application/x-kchart",".kil":"application/x-killustrator",".latex":"application/x-latex",".rpm":"application/x-rpm",".sh":"application/x-sh",".shar":"application/x-shar",".swf":"application/x-shockwave-flash",".sit":"application/x-stuffit",".sv4cpio":"application/x-sv4cpio",".sv4crc":"application/x-sv4crc",".tar":"application/x-tar",".tcl":"application/x-tcl",".tex":"application/x-tex",".man":"application/x-troff-man",".me":"application/x-troff-me",".ms":"application/x-troff-ms",".ustar":"application/x-ustar",".src":"application/x-wais-source",".zip":"application/zip",".m3u":"audio/x-mpegurl",".ra":"audio/x-pn-realaudio",".wav":"audio/x-wav",".wma":"audio/x-ms-wma",".wax":"audio/x-ms-wax",".pdb":"chemical/x-pdb",".xyz":"chemical/x-xyz",".bmp":"image/bmp",".gif":"image/gif",".ief":"image/ief",".png":"image/png",".wbmp":"image/vnd.wap.wbmp",".ras":"image/x-cmu-raster",".pnm":"image/x-portable-anymap",".pbm":"image/x-portable-bitmap",".pgm":"image/x-portable-graymap",".ppm":"image/x-portable-pixmap",".rgb":"image/x-rgb",".xbm":"image/x-xbitmap",".xpm":"image/x-xpixmap",".xwd":"image/x-xwindowdump",".css":"text/css",".rtx":"text/richtext",".tsv":"text/tab-separated-values",".jad":"text/vnd.sun.j2me.app-descriptor",".wml":"text/vnd.wap.wml",".wmls":"text/vnd.wap.wmlscript",".etx":"text/x-setext",".mxu":"video/vnd.mpegurl",".flv":"video/x-flv",".wm":"video/x-ms-wm",".wmv":"video/x-ms-wmv",".wmx":"video/x-ms-wmx",".wvx":"video/x-ms-wvx",".avi":"video/x-msvideo",".movie":"video/x-sgi-movie",".ice":"x-conference/x-cooltalk",".3gp":"video/3gpp",".ai":"application/postscript",".aif":"audio/x-aiff",".aifc":"audio/x-aiff",".aiff":"audio/x-aiff",".asc":"text/plain",".atom":"application/atom+xml",".au":"audio/basic",".bin":"application/octet-stream",".cdf":"application/x-netcdf",".cgm":"image/cgm",".class":"application/octet-stream",".dcr":"application/x-director",".dif":"video/x-dv",".dir":"application/x-director",".djv":"image/vnd.djvu",".djvu":"image/vnd.djvu",".dll":"application/octet-stream",".dmg":"application/octet-stream",".dms":"application/octet-stream",".dtd":"application/xml-dtd",".dv":"video/x-dv",".dxr":"application/x-director",".eps":"application/postscript",".exe":"application/octet-stream",".ez":"application/andrew-inset",".gram":"application/srgs",".grxml":"application/srgs+xml",".gz":"application/x-gzip",".htm":"text/html",".html":"text/html",".ico":"image/x-icon",".ics":"text/calendar",".ifb":"text/calendar",".iges":"model/iges",".igs":"model/iges",".jp2":"image/jp2",".jpe":"image/jpeg",".jpeg":"image/jpeg",".jpg":"image/jpeg",".kar":"audio/midi",".lha":"application/octet-stream",".lzh":"application/octet-stream",".m4a":"audio/mp4a-latm",".m4p":"audio/mp4a-latm",".m4u":"video/vnd.mpegurl",".m4v":"video/x-m4v",".mac":"image/x-macpaint",".mathml":"application/mathml+xml",".mesh":"model/mesh",".mid":"audio/midi",".midi":"audio/midi",".mov":"video/quicktime",".mp2":"audio/mpeg",".mp3":"audio/mpeg",".mp4":"video/mp4",".mpe":"video/mpeg",".mpeg":"video/mpeg",".mpg":"video/mpeg",".mpga":"audio/mpeg",".msh":"model/mesh",".nc":"application/x-netcdf",".oda":"application/oda",".ogv":"video/ogv",".pct":"image/pict",".pic":"image/pict",".pict":"image/pict",".pnt":"image/x-macpaint",".pntg":"image/x-macpaint",".ps":"application/postscript",".qt":"video/quicktime",".qti":"image/x-quicktime",".qtif":"image/x-quicktime",".ram":"audio/x-pn-realaudio",".rdf":"application/rdf+xml",".rm":"application/vnd.rn-realmedia",".roff":"application/x-troff",".sgm":"text/sgml",".sgml":"text/sgml",".silo":"model/mesh",".skd":"application/x-koan",".skm":"application/x-koan",".skp":"application/x-koan",".skt":"application/x-koan",".smi":"application/smil",".smil":"application/smil",".snd":"audio/basic",".so":"application/octet-stream",".svg":"image/svg+xml",".t":"application/x-troff",".texi":"application/x-texinfo",".texinfo":"application/x-texinfo",".tif":"image/tiff",".tiff":"image/tiff",".tr":"application/x-troff",".txt":"text/plain; charset=utf-8",".vrml":"model/vrml",".vxml":"application/voicexml+xml",".webm":"video/webm",".wrl":"model/vrml",".xht":"application/xhtml+xml",".xhtml":"application/xhtml+xml",".xml":"application/xml",".xsl":"application/xml",".xslt":"application/xslt+xml",".xul":"application/vnd.mozilla.xul+xml",".webp":"image/webp",".323":"text/h323",".aab":"application/x-authoware-bin",".aam":"application/x-authoware-map",".aas":"application/x-authoware-seg",".acx":"application/internet-property-stream",".als":"audio/X-Alpha5",".amc":"application/x-mpeg",".ani":"application/octet-stream",".asd":"application/astound",".asf":"video/x-ms-asf",".asn":"application/astound",".asp":"application/x-asap",".asr":"video/x-ms-asf",".asx":"video/x-ms-asf",".avb":"application/octet-stream",".awb":"audio/amr-wb",".axs":"application/olescript",".bas":"text/plain",".bin ":"application/octet-stream",".bld":"application/bld",".bld2":"application/bld2",".bpk":"application/octet-stream",".c":"text/plain",".cal":"image/x-cals",".cat":"application/vnd.ms-pkiseccat",".ccn":"application/x-cnc",".cco":"application/x-cocoa",".cer":"application/x-x509-ca-cert",".cgi":"magnus-internal/cgi",".chat":"application/x-chat",".clp":"application/x-msclip",".cmx":"image/x-cmx",".co":"application/x-cult3d-object",".cod":"image/cis-cod",".conf":"text/plain",".cpp":"text/plain",".crd":"application/x-mscardfile",".crl":"application/pkix-crl",".crt":"application/x-x509-ca-cert",".csm":"chemical/x-csml",".csml":"chemical/x-csml",".cur":"application/octet-stream",".dcm":"x-lml/x-evm",".dcx":"image/x-dcx",".der":"application/x-x509-ca-cert",".dhtml":"text/html",".dot":"application/msword",".dwf":"drawing/x-dwf",".dwg":"application/x-autocad",".dxf":"application/x-autocad",".ebk":"application/x-expandedbook",".emb":"chemical/x-embl-dl-nucleotide",".embl":"chemical/x-embl-dl-nucleotide",".epub":"application/epub+zip",".eri":"image/x-eri",".es":"audio/echospeech",".esl":"audio/echospeech",".etc":"application/x-earthtime",".evm":"x-lml/x-evm",".evy":"application/envoy",".fh4":"image/x-freehand",".fh5":"image/x-freehand",".fhc":"image/x-freehand",".fif":"application/fractals",".flr":"x-world/x-vrml",".fm":"application/x-maker",".fpx":"image/x-fpx",".fvi":"video/isivideo",".gau":"chemical/x-gaussian-input",".gca":"application/x-gca-compressed",".gdb":"x-lml/x-gdb",".gps":"application/x-gps",".h":"text/plain",".hdm":"text/x-hdml",".hdml":"text/x-hdml",".hlp":"application/winhlp",".hta":"application/hta",".htc":"text/x-component",".hts":"text/html",".htt":"text/webviewhtml",".ifm":"image/gif",".ifs":"image/ifs",".iii":"application/x-iphone",".imy":"audio/melody",".ins":"application/x-internet-signup",".ips":"application/x-ipscript",".ipx":"application/x-ipix",".isp":"application/x-internet-signup",".it":"audio/x-mod",".itz":"audio/x-mod",".ivr":"i-world/i-vrml",".j2k":"image/j2k",".jam":"application/x-jam",".java":"text/plain",".jfif":"image/pipeg",".jpz":"image/jpeg",".jwc":"application/jwc",".kjx":"application/x-kjx",".lak":"x-lml/x-lak",".lcc":"application/fastman",".lcl":"application/x-digitalloca",".lcr":"application/x-digitalloca",".lgh":"application/lgh",".lml":"x-lml/x-lml",".lmlpack":"x-lml/x-lmlpack",".log":"text/plain",".lsf":"video/x-la-asf",".lsx":"video/x-la-asf",".m13":"application/x-msmediaview",".m14":"application/x-msmediaview",".m15":"audio/x-mod",".m3url":"audio/x-mpegurl",".m4b":"audio/mp4a-latm",".ma1":"audio/ma1",".ma2":"audio/ma2",".ma3":"audio/ma3",".ma5":"audio/ma5",".map":"magnus-internal/imagemap",".mbd":"application/mbedlet",".mct":"application/x-mascot",".mdb":"application/x-msaccess",".mdz":"audio/x-mod",".mel":"text/x-vmel",".mht":"message/rfc822",".mhtml":"message/rfc822",".mi":"application/x-mif",".mil":"image/x-cals",".mio":"audio/x-mio",".mmf":"application/x-skt-lbs",".mng":"video/x-mng",".mny":"application/x-msmoney",".moc":"application/x-mocha",".mocha":"application/x-mocha",".mod":"audio/x-mod",".mof":"application/x-yumekara",".mol":"chemical/x-mdl-molfile",".mop":"chemical/x-mopac-input",".mpa":"video/mpeg",".mpc":"application/vnd.mpohun.certificate",".mpg4":"video/mp4",".mpn":"application/vnd.mophun.application",".mpp":"application/vnd.ms-project",".mps":"application/x-mapserver",".mpv2":"video/mpeg",".mrl":"text/x-mrml",".mrm":"application/x-mrm",".msg":"application/vnd.ms-outlook",".mts":"application/metastream",".mtx":"application/metastream",".mtz":"application/metastream",".mvb":"application/x-msmediaview",".mzv":"application/metastream",".nar":"application/zip",".nbmp":"image/nbmp",".ndb":"x-lml/x-ndb",".ndwn":"application/ndwn",".nif":"application/x-nif",".nmz":"application/x-scream",".nokia-op-logo":"image/vnd.nok-oplogo-color",".npx":"application/x-netfpx",".nsnd":"audio/nsnd",".nva":"application/x-neva1",".nws":"message/rfc822",".oom":"application/x-AtlasMate-Plugin",".p10":"application/pkcs10",".p12":"application/x-pkcs12",".p7b":"application/x-pkcs7-certificates",".p7c":"application/x-pkcs7-mime",".p7m":"application/x-pkcs7-mime",".p7r":"application/x-pkcs7-certreqresp",".p7s":"application/x-pkcs7-signature",".pac":"audio/x-pac",".pae":"audio/x-epac",".pan":"application/x-pan",".pcx":"image/x-pcx",".pda":"image/x-pda",".pfr":"application/font-tdpfr",".pfx":"application/x-pkcs12",".pko":"application/ynd.ms-pkipko",".pm":"application/x-perl",".pma":"application/x-perfmon",".pmc":"application/x-perfmon",".pmd":"application/x-pmd",".pml":"application/x-perfmon",".pmr":"application/x-perfmon",".pmw":"application/x-perfmon",".pnz":"image/png",".pot,":"application/vnd.ms-powerpoint",".pps":"application/vnd.ms-powerpoint",".pqf":"application/x-cprplayer",".pqi":"application/cprplayer",".prc":"application/x-prc",".prf":"application/pics-rules",".prop":"text/plain",".proxy":"application/x-ns-proxy-autoconfig",".ptlk":"application/listenup",".pub":"application/x-mspublisher",".pvx":"video/x-pv-pvx",".qcp":"audio/vnd.qcelp",".r3t":"text/vnd.rn-realtext3d",".rar":"application/octet-stream",".rc":"text/plain",".rf":"image/vnd.rn-realflash",".rlf":"application/x-richlink",".rmf":"audio/x-rmf",".rmi":"audio/mid",".rmm":"audio/x-pn-realaudio",".rmvb":"audio/x-pn-realaudio",".rnx":"application/vnd.rn-realplayer",".rp":"image/vnd.rn-realpix",".rt":"text/vnd.rn-realtext",".rte":"x-lml/x-gps",".rtg":"application/metastream",".rv":"video/vnd.rn-realvideo",".rwc":"application/x-rogerwilco",".s3m":"audio/x-mod",".s3z":"audio/x-mod",".sca":"application/x-supercard",".scd":"application/x-msschedule",".sct":"text/scriptlet",".sdf":"application/e-score",".sea":"application/x-stuffit",".setpay":"application/set-payment_old-initiation",".setreg":"application/set-registration-initiation",".shtml":"text/html",".shtm":"text/html",".shw":"application/presentations",".si6":"image/si6",".si7":"image/vnd.stiwap.sis",".si9":"image/vnd.lgtwap.sis",".slc":"application/x-salsa",".smd":"audio/x-smd",".smp":"application/studiom",".smz":"audio/x-smd",".spc":"application/x-pkcs7-certificates",".spr":"application/x-sprite",".sprite":"application/x-sprite",".sdp":"application/sdp",".spt":"application/x-spt",".sst":"application/vnd.ms-pkicertstore",".stk":"application/hyperstudio",".stl":"application/vnd.ms-pkistl",".stm":"text/html",".svf":"image/vnd",".svh":"image/svh",".svr":"x-world/x-svr",".swfl":"application/x-shockwave-flash",".tad":"application/octet-stream",".talk":"text/x-speech",".taz":"application/x-tar",".tbp":"application/x-timbuktu",".tbt":"application/x-timbuktu",".tgz":"application/x-compressed",".thm":"application/vnd.eri.thm",".tki":"application/x-tkined",".tkined":"application/x-tkined",".toc":"application/toc",".toy":"image/toy",".trk":"x-lml/x-gps",".trm":"application/x-msterminal",".tsi":"audio/tsplayer",".tsp":"application/dsptype",".ttf":"application/octet-stream",".ttz":"application/t-time",".uls":"text/iuls",".ult":"audio/x-mod",".uu":"application/x-uuencode",".uue":"application/x-uuencode",".vcf":"text/x-vcard",".vdo":"video/vdo",".vib":"audio/vib",".viv":"video/vivo",".vivo":"video/vivo",".vmd":"application/vocaltec-media-desc",".vmf":"application/vocaltec-media-file",".vmi":"application/x-dreamcast-vms-info",".vms":"application/x-dreamcast-vms",".vox":"audio/voxware",".vqe":"audio/x-twinvq-plugin",".vqf":"audio/x-twinvq",".vql":"audio/x-twinvq",".vre":"x-world/x-vream",".vrt":"x-world/x-vrt",".vrw":"x-world/x-vream",".vts":"workbook/formulaone",".wcm":"application/vnd.ms-works",".wdb":"application/vnd.ms-works",".web":"application/vnd.xara",".wi":"image/wavelet",".wis":"application/x-InstallShield",".wks":"application/vnd.ms-works",".wmd":"application/x-ms-wmd",".wmf":"application/x-msmetafile",".wmlscript":"text/vnd.wap.wmlscript",".wmz":"application/x-ms-wmz",".wpng":"image/x-up-wpng",".wps":"application/vnd.ms-works",".wpt":"x-lml/x-gps",".wri":"application/x-mswrite",".wrz":"x-world/x-vrml",".ws":"text/vnd.wap.wmlscript",".wsc":"application/vnd.wap.wmlscriptc",".wv":"video/wavelet",".wxl":"application/x-wxl",".x-gzip":"application/x-gzip",".xaf":"x-world/x-vrml",".xar":"application/vnd.xara",".xdm":"application/x-xdma",".xdma":"application/x-xdma",".xdw":"application/vnd.fujixerox.docuworks",".xhtm":"application/xhtml+xml",".xla":"application/vnd.ms-excel",".xlc":"application/vnd.ms-excel",".xll":"application/x-excel",".xlm":"application/vnd.ms-excel",".xlt":"application/vnd.ms-excel",".xlw":"application/vnd.ms-excel",".xm":"audio/x-mod",".xmz":"audio/x-mod",".xof":"x-world/x-vrml",".xpi":"application/x-xpinstall",".xsit":"text/xml",".yz1":"application/x-yz1",".z":"application/x-compress",".zac":"application/x-zaurus-zac",".json":"application/json"}`,
	"logto_enabled":                    "0",
	"logto_config":                     `{"direct_sign_in":true,"display_name":"vas.sso"}`,
	"qq_login":                         `0`,
	"qq_login_config":                  `{"direct_sign_in":false}`,
	"license":                          "",
	"custom_nav_items":                 "[]",
	"headless_footer_html":             "",
	"headless_bottom_html":             "",
	"sidebar_bottom_html":              "",
	"guest_home_enabled":               "0",
	"guest_home_html":                  "",
	"encrypt_master_key":               "",
	"encrypt_master_key_vault":         "setting",
	"encrypt_master_key_file":          "",
	"show_encryption_status":           "1",
	"show_desktop_app_promotion":       "1",
	"fs_event_push_enabled":            "1",
	"fs_event_push_max_age":            "1209600",
	"fs_event_push_debounce":           "5",
	"fts_enabled":                      "0",
	"fts_index_type":                   "meilisearch",
	"fts_extractor_type":               "tika",
	"fts_meilisearch_endpoint":         "",
	"fts_meilisearch_api_key":          "",
	"fts_meilisearch_page_size":        "5",
	"fts_meilisearch_embed_enabled":    "0",
	"fts_meilisearch_embed_config":     "{}",
	"fts_tika_endpoint":                "",
	"fts_tika_exts":                    "pdf,doc,docx,xls,xlsx,ppt,pptx,odt,ods,odp,rtf,txt,md,html,htm,epub,csv",
	"fts_tika_max_file_size":           "26214400",
	"fts_chunk_size":                   "2000",
	"viewer_default_apps":              "{}",
	"expose_user_email":                "1",
	"realname_enabled":                 "0",
	"realname_enabled_at":              "",
	"realname_entry_visible":           "1",
	"realname_provider":                "ojwyun",
	"realname_ojwyun_endpoint":         "https://face.ojwyun.cn",
	"realname_ojwyun_key":              "",
	"realname_ojwyun_keycode":          "",
	"realname_notice":                  "",
	"realname_expiry_notify_days":      "30",
	"realname_expiry_notify_email":     "1",
	"realname_expiry_notify_login":     "1",
	"realname_legacy_file_policy":      "allow",
	"realname_legacy_file_grace_days":  "30",
	"realname_default_free_count":      "0",
	"realname_default_price_unit":      "credit",
	"realname_new_user_prompt":         "1",
	"realname_new_user_prompt_text":    "",
	"realname_providers":               "{}",
	"realname_submit_interval_seconds": "10",
	"realname_max_inflight":            "3",
	"realname_session_ttl_minutes":     "30",
	// Seeded so the value is visible from the first boot; Set now upserts as well,
	// but keeping the row here keeps the effective defaults in one place.
	"realname_log_retention_days":      "0",
	"shortlink_enabled":                "1",
	"shortlink_prefix":                 "l",
	"shortlink_allow_custom":           "1",
	"shortlink_length":                 "8",
	"shortlink_domain":                 "",
	"shortlink_force_download_default": "0",
	"shortlink_collect_visits":         "1",
	"shortlink_visit_retention_days":   "30",
	"shortlink_rate_limit":             "20",
	"shortlink_ip_rate_limit":          "120",
	"shortlink_reserved_words":         "",
	"shortlink_symbols":                "-_.",
	"cache_cleanup_enabled":            "0",
}

var RedactedSettings = map[string]struct{}{
	"encrypt_master_key":      {},
	"secret_key":              {},
	"oidc_client_secret":      {},
	"realname_ojwyun_key":     {},
	"realname_ojwyun_keycode": {},
}

type storedMailTemplate struct {
	Language string `json:"language"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

// ensureRefundMailTemplateLanguages repairs refund mail templates that are
// empty or missing the built-in Chinese/English entries. Existing non-empty
// titles and bodies are preserved verbatim: upgrades must never wipe an
// administrator's customization. Only missing languages and missing fields
// are filled from DefaultSettings.
func ensureRefundMailTemplateLanguages(ctx context.Context, client *ent.Client) (int, error) {
	return ensureMailTemplateLanguages(ctx, client,
		"mail_refund_approved_template", "mail_refund_rejected_template")
}

// ensureFileAuditMailTemplateLanguages does the same repair for the built-in
// file audit notification templates on upgraded installations.
func ensureFileAuditMailTemplateLanguages(ctx context.Context, client *ent.Client) (int, error) {
	return ensureMailTemplateLanguages(ctx, client,
		"mail_audit_violation_template",
		"mail_audit_appeal_approved_template",
		"mail_audit_appeal_rejected_template")
}

// ensurePromotionMailTemplateLanguages repairs the built-in referral program
// mail templates, preserving admin customizations.
func ensurePromotionMailTemplateLanguages(ctx context.Context, client *ent.Client) (int, error) {
	return ensureMailTemplateLanguages(ctx, client,
		"mail_promotion_apply_result_template",
		"mail_promotion_reward_template",
		"mail_promotion_withdrawal_result_template")
}

// ensureMailTemplateLanguages repairs the given mail template settings that
// are empty or missing the built-in Chinese/English entries. Existing
// non-empty titles and bodies are preserved verbatim: upgrades must never
// wipe an administrator's customization. Only missing languages and missing
// fields are filled from DefaultSettings.
func ensureMailTemplateLanguages(ctx context.Context, client *ent.Client, keys ...string) (int, error) {
	changed := 0
	for _, key := range keys {
		var defaults []storedMailTemplate
		if err := json.Unmarshal([]byte(DefaultSettings[key]), &defaults); err != nil {
			return changed, fmt.Errorf("failed to parse default %s: %w", key, err)
		}
		defaultsByLang := make(map[string]storedMailTemplate, len(defaults))
		for _, tpl := range defaults {
			defaultsByLang[strings.ToLower(strings.TrimSpace(tpl.Language))] = tpl
		}

		row, err := client.Setting.Query().Where(setting.NameEQ(key)).Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				// ensureSettingRows creates the row from DefaultSettings.
				continue
			}
			return changed, fmt.Errorf("failed to query %s: %w", key, err)
		}

		var current []storedMailTemplate
		if err := json.Unmarshal([]byte(row.Value), &current); err != nil || len(current) == 0 {
			if row.Value == DefaultSettings[key] {
				continue
			}
			if _, err := client.Setting.UpdateOne(row).SetValue(DefaultSettings[key]).Save(ctx); err != nil {
				return changed, fmt.Errorf("failed to restore %s: %w", key, err)
			}
			changed++
			continue
		}

		modified := false
		indexByLang := make(map[string]int, len(current))
		for i, tpl := range current {
			indexByLang[strings.ToLower(strings.TrimSpace(tpl.Language))] = i
		}
		for _, lang := range []string{"zh-cn", "en-us"} {
			def, ok := defaultsByLang[lang]
			if !ok {
				continue
			}
			idx, exists := indexByLang[lang]
			if !exists {
				current = append(current, def)
				modified = true
				continue
			}
			if current[idx].Title == "" {
				current[idx].Title = def.Title
				modified = true
			}
			if current[idx].Body == "" {
				current[idx].Body = def.Body
				modified = true
			}
		}
		if !modified {
			continue
		}

		data, err := json.Marshal(current)
		if err != nil {
			return changed, fmt.Errorf("failed to marshal %s: %w", key, err)
		}
		if string(data) == row.Value {
			continue
		}
		if _, err := client.Setting.UpdateOne(row).SetValue(string(data)).Save(ctx); err != nil {
			return changed, fmt.Errorf("failed to repair %s: %w", key, err)
		}
		changed++
	}

	return changed, nil
}

func init() {
	explorerIcons, err := json.Marshal(defaultIcons)
	if err != nil {
		panic(err)
	}
	DefaultSettings["explorer_icons"] = string(explorerIcons)

	viewers, err := json.Marshal(defaultFileViewers)
	if err != nil {
		panic(err)
	}
	DefaultSettings["file_viewers"] = string(viewers)

	customProps, err := json.Marshal(defaultFileProps)
	if err != nil {
		panic(err)
	}
	DefaultSettings["custom_props"] = string(customProps)

	activeMails := []map[string]string{}
	for _, langContents := range mailTemplateContents {
		activeMails = append(activeMails, map[string]string{
			"language": langContents.Language,
			"title":    "[{{ .CommonContext.SiteBasic.Name }}] " + langContents.ActiveTitle,
			"body": util.Replace(map[string]string{
				"[[ .Language ]]":        langContents.Language,
				"[[ .ActiveTitle ]]":     langContents.ActiveTitle,
				"[[ .ActiveDes ]]":       langContents.ActiveDes,
				"[[ .ActiveButton ]]":    langContents.ActiveButton,
				"[[ .EmailIsAutoSend ]]": langContents.EmailIsAutoSend,
			}, defaultActiveMailBody),
		})
	}
	mailActivationTemplates, err := json.Marshal(activeMails)
	if err != nil {
		panic(err)
	}
	DefaultSettings["mail_activation_template"] = string(mailActivationTemplates)

	resetMails := []map[string]string{}
	for _, langContents := range mailTemplateContents {
		resetMails = append(resetMails, map[string]string{
			"language": langContents.Language,
			"title":    "[{{ .CommonContext.SiteBasic.Name }}] " + langContents.ResetTitle,
			"body": util.Replace(map[string]string{
				"[[ .Language ]]":        langContents.Language,
				"[[ .ResetTitle ]]":      langContents.ResetTitle,
				"[[ .ResetDes ]]":        langContents.ResetDes,
				"[[ .ResetButton ]]":     langContents.ResetButton,
				"[[ .EmailIsAutoSend ]]": langContents.EmailIsAutoSend,
			}, defaultResetMailBody),
		})
	}
	mailResetTemplates, err := json.Marshal(resetMails)
	if err != nil {
		panic(err)
	}
	DefaultSettings["mail_reset_template"] = string(mailResetTemplates)

	// Built-in refund notification templates reuse the receipt-style mail
	// shell; language entries without a translation fall back to English so
	// no user ever receives an empty mail body.
	buildRefundMails := func(approved bool) string {
		var enFallback MailTemplateContent
		for _, lc := range mailTemplateContents {
			if lc.Language == "en-US" {
				enFallback = lc
				break
			}
		}
		mails := []map[string]string{}
		for _, langContents := range mailTemplateContents {
			var title, itemRight, totalLeft, tradeNoLabel, noteLabel, noteValue, tail, button string
			if approved {
				title = langContents.RefundApprovedTitle
				itemRight = langContents.RefundItemRight
				totalLeft = langContents.RefundTotalLeft
				tradeNoLabel = langContents.RefundTradeNoLabel
				noteLabel = langContents.RefundNoteApproved
				tail = langContents.RefundTailApproved
				// The big total shows the formatted refund amount at runtime.
				noteValue = `{{ .Refund.Reason }}`
				if title == "" {
					title = enFallback.RefundApprovedTitle
				}
				if itemRight == "" {
					itemRight = enFallback.RefundItemRight
				}
				if totalLeft == "" {
					totalLeft = enFallback.RefundTotalLeft
				}
				if tradeNoLabel == "" {
					tradeNoLabel = enFallback.RefundTradeNoLabel
				}
				if noteLabel == "" {
					noteLabel = enFallback.RefundNoteApproved
				}
				if tail == "" {
					tail = enFallback.RefundTailApproved
				}
			} else {
				title = langContents.RefundRejectedTitle
				itemRight = langContents.RefundItemRight
				tradeNoLabel = langContents.RefundTradeNoLabel
				noteLabel = langContents.RefundNoteRejected
				noteValue = `{{ .Refund.Reason }}`
				tail = langContents.RefundTailRejected
				button = langContents.RefundRejectedButton
				if title == "" {
					title = enFallback.RefundRejectedTitle
				}
				if itemRight == "" {
					itemRight = enFallback.RefundItemRight
				}
				if tradeNoLabel == "" {
					tradeNoLabel = enFallback.RefundTradeNoLabel
				}
				if noteLabel == "" {
					noteLabel = enFallback.RefundNoteRejected
				}
				if tail == "" {
					tail = enFallback.RefundTailRejected
				}
				if button == "" {
					button = enFallback.RefundRejectedButton
				}
			}
			totalRight := button
			if approved {
				// The big total shows the formatted refund amount at runtime.
				totalRight = `{{ .Refund.AmountFormatted }}`
				button = `{{ .CommonContext.SiteUrl }}`
			}
			sig := langContents.EmailIsAutoSend
			if sig == "" {
				sig = enFallback.EmailIsAutoSend
			}
			body := util.Replace(map[string]string{
				"[[ .Lang ]]":         langContents.Language,
				"[[ .Title ]]":        title,
				"[[ .ItemRight ]]":    itemRight,
				"[[ .TotalLeft ]]":    totalLeft,
				"[[ .TotalRight ]]":   totalRight,
				"[[ .TradeNoLabel ]]": tradeNoLabel,
				// Refund mails have no file location row; drop the slot
				// entirely so the receipt-style shell stays unchanged.
				"[[ .PathRow ]]":   "",
				"[[ .NoteLabel ]]": noteLabel,
				"[[ .NoteValue ]]": noteValue,
				"[[ .Tail ]]":      tail,
				"[[ .Sig ]]":       sig,
			}, defaultRefundMailShell)
			mails = append(mails, map[string]string{
				"language": langContents.Language,
				"title":    "[{{ .CommonContext.SiteBasic.Name }}] " + title,
				"body":     body,
			})
		}
		data, err := json.Marshal(mails)
		if err != nil {
			panic(err)
		}
		return string(data)
	}
	DefaultSettings["mail_refund_approved_template"] = buildRefundMails(true)
	DefaultSettings["mail_refund_rejected_template"] = buildRefundMails(false)

	// Built-in file audit notification mails reuse the same receipt-style
	// shell: the order-number slot renders the file name, and the status word
	// is baked into the template per variant so admins can edit it. Missing
	// translations fall back to English.
	buildAuditMail := func(violation, approved bool) string {
		var enFallback MailTemplateContent
		for _, lc := range mailTemplateContents {
			if lc.Language == "en-US" {
				enFallback = lc
				break
			}
		}
		pick := func(v, fb string) string {
			if v == "" {
				return fb
			}
			return v
		}
		// buildPathRow duplicates the file-name row block from the shared
		// receipt-style shell as the file location row, with the label slot
		// replaced by the localized caption and the value slot by the runtime
		// {{ .FilePath }} variable. An empty result simply omits the row.
		buildPathRow := func(pathLabel string) string {
			tradeIdx := strings.Index(defaultRefundMailShell, "{{ .Payment.TradeNo }}")
			if tradeIdx < 0 {
				return ""
			}
			rowStartAnchor := "<tr><td align=center><table cellpadding=0 cellspacing=0 role=presentation class=t77"
			rowStart := strings.LastIndex(defaultRefundMailShell[:tradeIdx], rowStartAnchor)
			rowEndAnchor := "{{ .Payment.TradeNo }}</table><td></table></div></div></table></table>"
			rowEnd := strings.Index(defaultRefundMailShell, rowEndAnchor)
			if rowStart < 0 || rowEnd <= rowStart {
				return ""
			}
			row := defaultRefundMailShell[rowStart : rowEnd+len(rowEndAnchor)]
			row = strings.Replace(row, "[[ .TradeNoLabel ]]", pathLabel, 1)
			return strings.Replace(row, "{{ .Payment.TradeNo }}", "{{ .FilePath }}", 1)
		}
		mails := []map[string]string{}
		for _, langContents := range mailTemplateContents {
			var title, status, noteLabel, noteValue, tail string
			itemRight := pick(langContents.AuditItemRight, enFallback.AuditItemRight)
			fileLabel := pick(langContents.AuditFileLabel, enFallback.AuditFileLabel)
			pathLabel := pick(langContents.AuditPathLabel, enFallback.AuditPathLabel)
			pathRow := buildPathRow(pathLabel)
			statusLeft := pick(langContents.AuditStatusLeft, enFallback.AuditStatusLeft)
			sig := langContents.EmailIsAutoSend
			if sig == "" {
				sig = enFallback.EmailIsAutoSend
			}
			switch {
			case violation:
				title = pick(langContents.AuditViolationTitle, enFallback.AuditViolationTitle)
				status = pick(langContents.AuditStatusViolated, enFallback.AuditStatusViolated)
				noteLabel = pick(langContents.AuditReasonLabel, enFallback.AuditReasonLabel)
				noteValue = `{{ .Reason }}`
				tail = pick(langContents.AuditTailViolation, enFallback.AuditTailViolation)
			case approved:
				title = pick(langContents.AuditApprovedTitle, enFallback.AuditApprovedTitle)
				status = pick(langContents.AuditStatusRestored, enFallback.AuditStatusRestored)
				noteLabel = pick(langContents.AuditNoteLabel, enFallback.AuditNoteLabel)
				noteValue = `{{ .Note }}`
				tail = pick(langContents.AuditTailApproved, enFallback.AuditTailApproved)
			default:
				title = pick(langContents.AuditRejectedTitle, enFallback.AuditRejectedTitle)
				status = pick(langContents.AuditStatusKept, enFallback.AuditStatusKept)
				noteLabel = pick(langContents.AuditNoteLabel, enFallback.AuditNoteLabel)
				noteValue = `{{ .Note }}`
				tail = pick(langContents.AuditTailRejected, enFallback.AuditTailRejected)
			}
			body := util.Replace(map[string]string{
				"[[ .Lang ]]":            langContents.Language,
				"[[ .Title ]]":           title,
				"[[ .ItemRight ]]":       itemRight,
				"[[ .TotalLeft ]]":       statusLeft,
				"[[ .TotalRight ]]":      status,
				"[[ .TradeNoLabel ]]":    fileLabel,
				"{{ .Payment.TradeNo }}": "{{ .FileName }}",
				"[[ .PathRow ]]":         pathRow,
				"[[ .NoteLabel ]]":       noteLabel,
				"[[ .NoteValue ]]":       noteValue,
				"[[ .Tail ]]":            tail,
				"[[ .Sig ]]":             sig,
			}, defaultRefundMailShell)
			mails = append(mails, map[string]string{
				"language": langContents.Language,
				"title":    "[{{ .CommonContext.SiteBasic.Name }}] " + title,
				"body":     body,
			})
		}
		data, err := json.Marshal(mails)
		if err != nil {
			panic(err)
		}
		return string(data)
	}
	DefaultSettings["mail_audit_violation_template"] = buildAuditMail(true, false)
	DefaultSettings["mail_audit_appeal_approved_template"] = buildAuditMail(false, true)
	DefaultSettings["mail_audit_appeal_rejected_template"] = buildAuditMail(false, false)

	// Built-in referral program mails reuse the same receipt-style shell. The
	// order-number slot renders the detail line, and the status word is baked
	// into each variant so admins can edit it. Missing translations fall back
	// to English.
	buildPromotionMail := func(kind string) string {
		var enFallback MailTemplateContent
		for _, lc := range mailTemplateContents {
			if lc.Language == "en-US" {
				enFallback = lc
				break
			}
		}
		pick := func(v, fb string) string {
			if v == "" {
				return fb
			}
			return v
		}
		mails := []map[string]string{}
		for _, langContents := range mailTemplateContents {
			var title, status, tail string
			switch kind {
			case "apply":
				title = pick(langContents.PromotionApplyTitle, enFallback.PromotionApplyTitle)
				// The review outcome is dynamic; bake the runtime variable so
				// one template covers both approved and rejected results.
				status = "{{ .Result }}"
				tail = pick(langContents.PromotionTailApply, enFallback.PromotionTailApply)
			case "reward":
				title = pick(langContents.PromotionRewardTitle, enFallback.PromotionRewardTitle)
				status = pick(langContents.PromotionResultGranted, enFallback.PromotionResultGranted)
				tail = pick(langContents.PromotionTailReward, enFallback.PromotionTailReward)
			default: // withdrawal
				title = pick(langContents.PromotionWithdrawalTitle, enFallback.PromotionWithdrawalTitle)
				status = "{{ .Result }}"
				tail = pick(langContents.PromotionTailWithdrawal, enFallback.PromotionTailWithdrawal)
			}
			sig := langContents.EmailIsAutoSend
			if sig == "" {
				sig = enFallback.EmailIsAutoSend
			}
			body := util.Replace(map[string]string{
				"[[ .Lang ]]":         langContents.Language,
				"[[ .Title ]]":        title,
				"[[ .ItemRight ]]":    pick(langContents.PromotionItemRight, enFallback.PromotionItemRight),
				"[[ .TotalLeft ]]":    pick(langContents.PromotionStatusLeft, enFallback.PromotionStatusLeft),
				"[[ .TotalRight ]]":   status,
				"[[ .TradeNoLabel ]]": pick(langContents.PromotionDetailLabel, enFallback.PromotionDetailLabel),
				// The shared shell has a product-name row; promotion mails have
				// no payment product, so render the site name instead of leaving
				// the Go template token to become "<no value>" at send time.
				"{{ .Payment.Name }}":    "{{ .CommonContext.SiteBasic.Name }}",
				"{{ .Payment.TradeNo }}": "{{ .Detail }}",
				"[[ .PathRow ]]":         "",
				"[[ .NoteLabel ]]":       pick(langContents.PromotionNoteLabel, enFallback.PromotionNoteLabel),
				"[[ .NoteValue ]]":       "{{ .Note }}",
				"[[ .Tail ]]":            tail,
				"[[ .Sig ]]":             sig,
			}, defaultRefundMailShell)
			mails = append(mails, map[string]string{
				"language": langContents.Language,
				"title":    "[{{ .CommonContext.SiteBasic.Name }}] " + title,
				"body":     body,
			})
		}
		data, err := json.Marshal(mails)
		if err != nil {
			panic(err)
		}
		return string(data)
	}
	DefaultSettings["mail_promotion_apply_result_template"] = buildPromotionMail("apply")
	DefaultSettings["mail_promotion_reward_template"] = buildPromotionMail("reward")
	DefaultSettings["mail_promotion_withdrawal_result_template"] = buildPromotionMail("withdrawal")

	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		panic(err)
	}
	DefaultSettings["encrypt_master_key"] = base64.StdEncoding.EncodeToString(key)
}
