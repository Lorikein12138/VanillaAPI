//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestSEOSettingsPublicDefaults(t *testing.T) {
	repo := &settingPublicRepoStub{values: map[string]string{
		SettingKeySiteName:              "Example",
		SettingKeySiteSubtitle:          "Description",
		SettingKeyFrontendURL:           "https://example.com/",
		SettingKeySiteLogo:              "/logo.png",
		SettingKeyModelPlazaEnabled:     "true",
		SettingKeyModelPlazaDescription: "Models",
	}}
	svc := NewSettingService(repo, &config.Config{})
	public, err := svc.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, SEOSettings{IndexEnabled: true, HomeTitle: "Example", HomeDescription: "Description", CanonicalOrigin: "https://example.com", SocialImageURL: "https://example.com/logo.png"}, public.SEO)
	require.Equal(t, "Models", public.ModelPlazaDescription)
	payload, err := svc.GetPublicSettingsForInjection(context.Background())
	require.NoError(t, err)
	require.Equal(t, public.SEO, payload.(*PublicSettingsInjectionPayload).SEO)
	repo.values[SettingKeyModelPlazaRequireAuth] = "true"
	public, err = svc.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Empty(t, public.ModelPlazaDescription)
}

func TestSEOSettingsURLValidation(t *testing.T) {
	for _, address := range []string{"javascript:alert(1)", "//evil.example", "https://user:pass@example.com", "https://example.com/a", "https://example.com/?q=x", "https://example.com/#x", "https://example.com:99999", "https://*.example.com", "https://999.999.999.999", "https://a..com", "https://127.1", "https://[example.com]", "https://-a.example", "https://a-.example", "https://example.com\\evil", "https://example.com\n"} {
		t.Run(address, func(t *testing.T) {
			_, err := normalizeSEOSettings(SEOSettings{CanonicalOrigin: address})
			require.Error(t, err)
		})
	}
	for _, address := range []string{"javascript:alert(1)", "//evil.example", "https://user:pass@example.com/a", "https://example.com/a#x", "/\\evil.example", "relative.png", "/%0a.png"} {
		t.Run(address, func(t *testing.T) {
			_, err := normalizeSEOSettings(SEOSettings{SocialImageURL: address})
			require.Error(t, err)
		})
	}
	got, err := normalizeSEOSettings(SEOSettings{CanonicalOrigin: "https://Example.com/", SocialImageURL: "/assets/logo.png?rev=2"})
	require.NoError(t, err)
	require.Equal(t, "https://example.com", got.CanonicalOrigin)
	for _, tc := range []struct{ input, want string }{
		{"https://bücher.example:443/", "https://xn--bcher-kva.example"},
		{"http://localhost:80/", "http://localhost"},
		{"http://127.0.0.1:8080", "http://127.0.0.1:8080"},
		{"https://[2001:0db8::1]:443", "https://[2001:db8::1]"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := normalizeSEOSettings(SEOSettings{CanonicalOrigin: tc.input})
			require.NoError(t, err)
			require.Equal(t, tc.want, got.CanonicalOrigin)
		})
	}
}

type seoSettingRepo struct {
	settingPublicRepoStub
	writes  int
	saveErr error
}

func (r *seoSettingRepo) Set(_ context.Context, key, value string) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.writes++
	r.values[key] = value
	return nil
}

func TestSEOSettingsIndependentRoundTripAndInvalidation(t *testing.T) {
	ctx := context.Background()
	repo := &seoSettingRepo{settingPublicRepoStub: settingPublicRepoStub{values: map[string]string{SettingKeySiteName: "Brand", SettingKeyFrontendURL: "https://brand.example"}}}
	svc := NewSettingService(repo, &config.Config{})
	initial, err := svc.GetSEOSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, SEOSettings{IndexEnabled: true}, initial)
	invalidations := 0
	svc.SetOnUpdateCallback(func() { invalidations++ })
	settings := SEOSettings{HomeTitle: " Custom ", CanonicalOrigin: "https://seo.example/", SocialImageURL: "/card.png"}
	updated, err := svc.SetSEOSettings(ctx, settings)
	require.NoError(t, err)
	require.Equal(t, 1, invalidations)
	require.Equal(t, 1, repo.writes)
	require.Equal(t, "Brand", repo.values[SettingKeySiteName])
	require.Equal(t, "https://brand.example", repo.values[SettingKeyFrontendURL])
	actual, err := svc.GetSEOSettings(ctx)
	require.NoError(t, err)
	require.Equal(t, updated, actual)
	require.Equal(t, "Custom", actual.HomeTitle)
	require.Equal(t, "/card.png", actual.SocialImageURL)
	public, err := svc.GetPublicSettings(ctx)
	require.NoError(t, err)
	require.False(t, public.SEO.IndexEnabled)
	require.Equal(t, "https://seo.example/card.png", public.SEO.SocialImageURL)
	_, err = svc.SetSEOSettings(ctx, SEOSettings{CanonicalOrigin: "https://bad.example/path"})
	require.Error(t, err)
	require.Equal(t, 1, invalidations)
	require.Equal(t, 1, repo.writes)
	repo.values[SettingKeySEO] = "invalid json"
	public, err = svc.GetPublicSettings(ctx)
	require.NoError(t, err)
	require.False(t, public.SEO.IndexEnabled)
}

func TestSEOSettingsMalformedStoredIndexFailsClosed(t *testing.T) {
	ctx := context.Background()
	repo := &settingPublicRepoStub{values: map[string]string{SettingKeyFrontendURL: "https://example.com"}}
	svc := NewSettingService(repo, &config.Config{})
	for _, raw := range []string{"", `{}`, `null`, `{"index_enabled":null}`, `{"home_title":"Missing flag"}`, `{"index_enabled":"true"}`} {
		t.Run(raw, func(t *testing.T) {
			repo.values[SettingKeySEO] = raw
			settings, err := svc.GetSEOSettings(ctx)
			require.NoError(t, err)
			require.False(t, settings.IndexEnabled)
			public, err := svc.GetPublicSettings(ctx)
			require.NoError(t, err)
			require.False(t, public.SEO.IndexEnabled)
		})
	}
	delete(repo.values, SettingKeySEO)
	settings, err := svc.GetSEOSettings(ctx)
	require.NoError(t, err)
	require.True(t, settings.IndexEnabled)
}
