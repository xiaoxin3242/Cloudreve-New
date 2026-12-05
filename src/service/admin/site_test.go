package admin

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/stretchr/testify/require"
)

func runStaticCDNPreProcessor(t *testing.T, siteURL string, domains []setting.StaticCDNDomain) error {
	t.Helper()

	raw, err := json.Marshal(domains)
	require.NoError(t, err)

	settings := map[string]string{"static_cdn_domains": string(raw)}
	if siteURL != "" {
		settings["siteURL"] = siteURL
	}
	// A bare context is enough: the siteURL submitted in the same request is
	// always used, so the dependency probe is never reached here.
	return staticCDNDomainsPreProcessor(context.Background(), settings)
}

// An acceleration host that is also a site URL captures every non-static
// request of that host into the fail-closed 302, which usually points back at
// the same host and loops forever. It must be rejected at save time.
func TestStaticCDNRejectsSiteURLAsAccelerationDomain(t *testing.T) {
	err := runStaticCDNPreProcessor(t, "https://pan.example.com", []setting.StaticCDNDomain{
		{Domain: "pan.example.com", Enabled: true, Fallback: "https://www.example.com"},
	})
	require.Error(t, err)
}

func TestStaticCDNRejectsSiteURLWithPortAndMixedCase(t *testing.T) {
	err := runStaticCDNPreProcessor(t, "https://PAN.Example.com:8443", []setting.StaticCDNDomain{
		{Domain: "pan.example.com", Enabled: true, Fallback: "https://www.example.com"},
	})
	require.Error(t, err)
}

func TestStaticCDNRejectsOneOfMultipleSiteURLs(t *testing.T) {
	err := runStaticCDNPreProcessor(t,
		"https://pan.example.com,https://mirror.example.com",
		[]setting.StaticCDNDomain{
			{Domain: "cdn.example.com", Enabled: true, Fallback: "https://www.example.com"},
			{Domain: "mirror.example.com", Enabled: false, Fallback: "https://www.example.com"},
		})
	require.Error(t, err)
}

// A fallback pointing back at any acceleration host sends a non-static request
// to another host that redirects it again, which is the same loop.
func TestStaticCDNRejectsFallbackPointingAtAccelerationDomain(t *testing.T) {
	err := runStaticCDNPreProcessor(t, "https://pan.example.com", []setting.StaticCDNDomain{
		{Domain: "cdn.example.com", Enabled: true, Fallback: "https://cdn.example.com/"},
	})
	require.Error(t, err)
}

func TestStaticCDNRejectsFallbackPointingAtAnotherAccelerationDomain(t *testing.T) {
	err := runStaticCDNPreProcessor(t, "https://pan.example.com", []setting.StaticCDNDomain{
		{Domain: "cdn-a.example.com", Enabled: true, Fallback: "https://cdn-b.example.com"},
		{Domain: "cdn-b.example.com", Enabled: true, Fallback: "https://www.example.com"},
	})
	require.Error(t, err)
}

func TestStaticCDNAcceptsDistinctDomains(t *testing.T) {
	err := runStaticCDNPreProcessor(t, "https://pan.example.com", []setting.StaticCDNDomain{
		{Domain: "cdn-a.example.com", Enabled: true, Fallback: "https://www.example.com"},
		{Domain: "cdn-b.example.com", Enabled: false, Fallback: "https://www.example.com"},
	})
	require.NoError(t, err)
}

func TestStaticCDNNormalizesDomainToLowercase(t *testing.T) {
	raw, err := json.Marshal([]setting.StaticCDNDomain{
		{Domain: "  CDN.Example.COM  ", Enabled: true, Fallback: "https://www.example.com"},
	})
	require.NoError(t, err)

	settings := map[string]string{
		"static_cdn_domains": string(raw),
		"siteURL":            "https://pan.example.com",
	}
	require.NoError(t, staticCDNDomainsPreProcessor(context.Background(), settings))

	var stored []setting.StaticCDNDomain
	require.NoError(t, json.Unmarshal([]byte(settings["static_cdn_domains"]), &stored))
	require.Len(t, stored, 1)
	require.Equal(t, "cdn.example.com", stored[0].Domain)
}

func TestStaticCDNRejectsDomainWithSchemeOrPort(t *testing.T) {
	for _, bad := range []string{"https://cdn.example.com", "cdn.example.com:443", "cdn.example.com/path"} {
		err := runStaticCDNPreProcessor(t, "https://pan.example.com", []setting.StaticCDNDomain{
			{Domain: bad, Enabled: true, Fallback: "https://www.example.com"},
		})
		require.Error(t, err, "expected %q to be rejected", bad)
	}
}

func TestStaticCDNRejectsDuplicateDomain(t *testing.T) {
	err := runStaticCDNPreProcessor(t, "https://pan.example.com", []setting.StaticCDNDomain{
		{Domain: "cdn.example.com", Enabled: true, Fallback: "https://www.example.com"},
		{Domain: "CDN.example.com", Enabled: false, Fallback: "https://www.example.com"},
	})
	require.Error(t, err)
}

// A domain may be disabled at save time and switched on later, so an empty
// fallback must never be accepted: it would fail open and let the acceleration
// host serve the whole SPA.
func TestStaticCDNRequiresFallbackEvenWhenDisabled(t *testing.T) {
	err := runStaticCDNPreProcessor(t, "https://pan.example.com", []setting.StaticCDNDomain{
		{Domain: "cdn.example.com", Enabled: false, Fallback: ""},
	})
	require.Error(t, err)
}

func TestStaticCDNRejectsRelativeFallback(t *testing.T) {
	err := runStaticCDNPreProcessor(t, "https://pan.example.com", []setting.StaticCDNDomain{
		{Domain: "cdn.example.com", Enabled: true, Fallback: "/login"},
	})
	require.Error(t, err)
}
