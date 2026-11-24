package guesthome

import (
	"strings"
	"testing"
)

func TestRenderTemplateVariables(t *testing.T) {
	vars := map[string]string{
		"SiteName":        "轻麦云盘",
		"SiteDescription": "免费直链网盘",
		"RegisterEnabled": "0",
	}
	out := renderTemplate("<h1>{SiteName}</h1><p>{SiteDescription}</p><a href=\"{LoginURL}\">{Unknown}</a>", vars)
	if out != "<h1>轻麦云盘</h1><p>免费直链网盘</p><a href=\"\"></a>" {
		t.Errorf("unexpected render: %s", out)
	}
}

func TestRenderTemplateConditionBlocks(t *testing.T) {
	tpl := "{if RegisterEnabled}<a href=\"{RegisterURL}\">注册</a>{else}<span>关闭</span>{/if}"

	// Registration open: the "then" branch with variables resolved.
	out := renderTemplate(tpl, map[string]string{"RegisterEnabled": "1", "RegisterURL": "https://x.example/reg"})
	if !strings_Contains(out, "https://x.example/reg") || strings_Contains(out, "关闭") {
		t.Errorf("then branch expected, got: %s", out)
	}

	// Registration closed: the else branch.
	out = renderTemplate(tpl, map[string]string{"RegisterEnabled": "0"})
	if !strings_Contains(out, "关闭") || strings_Contains(out, "RegisterURL") {
		t.Errorf("else branch expected, got: %s", out)
	}
}

func TestRenderTemplateDefaultTemplateRenders(t *testing.T) {
	vars := map[string]string{
		"SiteName":          "X",
		"SiteTitle":         "X",
		"SiteDescription":   "D",
		"SiteNotice":        "",
		"SiteScript":        "",
		"SiteURL":           "https://x.example",
		"HomeURL":           "/",
		"LoginURL":          "https://x.example/login",
		"RegisterURL":       "https://x.example/register",
		"RegisterEnabled":   "1",
		"PwaSmallIcon":      "/s.png",
		"PwaMediumIcon":     "/m.png",
		"DefaultThemeColor": "#2563eb",
		"Year":              "2026",
		"Version":           "test",
		"UserCount":         "7",
	}
	out := renderTemplate(DefaultTemplate, vars)
	for _, want := range []string{"https://x.example/login", "2026", "#2563eb", "/m.png"} {
		if !strings_Contains(out, want) {
			t.Errorf("default template must contain %q", want)
		}
	}
	if strings_Contains(out, "{SiteName}") || strings_Contains(out, "{if ") {
		t.Error("no raw placeholders or condition blocks may remain")
	}
}

func strings_Contains(s, sub string) bool {
	return strings.Contains(s, sub)
}
