package apps

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kdwils/homelab/internal/config"
)

const realConfigPath = "../../homelabctl.yaml"

func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.New(config.GetViper(realConfigPath))
	require.NoError(t, err)
	return cfg
}

func newTestDiscoverer(t *testing.T) *Discoverer {
	t.Helper()
	cfg := testConfig(t)
	return NewDiscoverer(cfg.Apps, cfg.Hydrator)
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return data
}

func place(t *testing.T, root, rel, name string) {
	t.Helper()
	p := filepath.Join(root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, fixture(t, name), 0o644))
}

func TestDiscover(t *testing.T) {
	t.Run("finds hydrator apps and derives the alias", func(t *testing.T) {
		root := t.TempDir()
		place(t, root, "charts/homelab/Chart.yaml", "chart.yaml")
		place(t, root, "apps/applications/blog.yaml", "application-blog.yaml")
		place(t, root, "apps/blog/environments/dev/homelab.yaml", "values-blog-policies.yaml")

		got, err := newTestDiscoverer(t).Discover(root)

		require.NoError(t, err)
		want := []App{{
			Name:       "blog-dev",
			SyncBranch: "environments/blog-dev",
			NextBranch: "environments/blog-dev-next",
			Path:       "blog-dev",
			DryPath:    "charts/homelab",
			PatternA:   true,
			Alias:      "blog",
		}}
		assert.Equal(t, want, got)
	})

	t.Run("follows a custom consolidated chart, chart name, applications dir, suffix and skip dirs", func(t *testing.T) {
		root := t.TempDir()
		cfg := testConfig(t)
		cfg.Apps = config.Apps{ConsolidatedChart: "charts/all", ChartName: "shared", ApplicationsDir: "argo", FileSuffix: ".yml", SkipDirs: []string{".git", "skipped"}}
		place(t, root, "charts/all/Chart.yaml", "chart-shared.yaml")
		place(t, root, "apps/argo/blog.yml", "application-blog-custom.yaml")
		place(t, root, "apps/argo/ignored.yaml", "application-ignored-custom.yaml")
		place(t, root, "apps/applications/ignored.yml", "application-ignored-dir-custom.yaml")
		place(t, root, "skipped/argo/skipped.yml", "application-skipped-custom.yaml")
		place(t, root, "apps/blog/environments/dev/homelab.yaml", "values-blog-empty.yaml")

		got, err := NewDiscoverer(cfg.Apps, cfg.Hydrator).Discover(root)

		require.NoError(t, err)
		want := []App{{
			Name:       "blog-dev",
			SyncBranch: "environments/blog-dev",
			NextBranch: "environments/blog-dev-next",
			Path:       "blog-dev",
			DryPath:    "charts/all",
			PatternA:   true,
			Alias:      "blog",
		}}
		assert.Equal(t, want, got)
	})

	t.Run("the default consolidated chart is not Pattern A under a custom one", func(t *testing.T) {
		root := t.TempDir()
		cfg := testConfig(t)
		cfg.Apps.ConsolidatedChart = "charts/all"
		place(t, root, "apps/applications/blog.yaml", "application-blog.yaml")

		got, err := NewDiscoverer(cfg.Apps, cfg.Hydrator).Discover(root)

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.False(t, got[0].PatternA)
		assert.Equal(t, "", got[0].Alias)
	})

	t.Run("leaves the alias empty when the values file matches two aliases", func(t *testing.T) {
		root := t.TempDir()
		place(t, root, "charts/homelab/Chart.yaml", "chart.yaml")
		place(t, root, "apps/applications/blog.yaml", "application-blog.yaml")
		place(t, root, "apps/blog/environments/dev/homelab.yaml", "values-two-aliases.yaml")

		got, err := newTestDiscoverer(t).Discover(root)

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "", got[0].Alias)
	})

	t.Run("leaves the alias empty when the key is not a homelab-chart alias", func(t *testing.T) {
		root := t.TempDir()
		place(t, root, "charts/homelab/Chart.yaml", "chart.yaml")
		place(t, root, "apps/applications/blog.yaml", "application-blog.yaml")
		place(t, root, "apps/blog/environments/dev/homelab.yaml", "values-notmine.yaml")

		got, err := newTestDiscoverer(t).Discover(root)

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "", got[0].Alias)
	})

	t.Run("a wrapper chart is not Pattern A and has no alias", func(t *testing.T) {
		root := t.TempDir()
		place(t, root, "charts/homelab/Chart.yaml", "chart.yaml")
		place(t, root, "infra/applications/cert-manager.yaml", "application-cert-manager.yaml")

		got, err := newTestDiscoverer(t).Discover(root)

		require.NoError(t, err)
		want := []App{{
			Name:       "cert-manager",
			SyncBranch: "environments/cert-manager",
			NextBranch: "environments/cert-manager-next",
			Path:       "cert-manager",
			DryPath:    "charts/cert-manager",
		}}
		assert.Equal(t, want, got)
	})

	t.Run("a hydrator app without branches is an error", func(t *testing.T) {
		root := t.TempDir()
		place(t, root, "charts/homelab/Chart.yaml", "chart.yaml")
		place(t, root, "apps/applications/bad.yaml", "application-no-branches.yaml")

		got, err := newTestDiscoverer(t).Discover(root)

		assert.Error(t, err)
		assert.Nil(t, got)
	})

	t.Run("malformed yaml is an error", func(t *testing.T) {
		root := t.TempDir()
		place(t, root, "charts/homelab/Chart.yaml", "chart.yaml")
		place(t, root, "apps/applications/bad.yaml", "malformed.yaml")

		got, err := newTestDiscoverer(t).Discover(root)

		assert.Error(t, err)
		assert.Nil(t, got)
	})
}

func TestNewDiscoverer(t *testing.T) {
	t.Run("keeps the apps and hydrator config", func(t *testing.T) {
		cfg := testConfig(t)

		got := NewDiscoverer(cfg.Apps, cfg.Hydrator)

		assert.Equal(t, &Discoverer{apps: cfg.Apps, hydrator: cfg.Hydrator}, got)
	})
}

func TestFind(t *testing.T) {
	list := []App{{Name: "a"}, {Name: "b"}}

	t.Run("returns the named app", func(t *testing.T) {
		got, ok := Find(list, "b")

		assert.True(t, ok)
		assert.Equal(t, App{Name: "b"}, got)
	})

	t.Run("reports a missing app", func(t *testing.T) {
		got, ok := Find(list, "c")

		assert.False(t, ok)
		assert.Equal(t, App{}, got)
	})
}

func TestStale(t *testing.T) {
	list := []App{{SyncBranch: "environments/a", NextBranch: "environments/a-next"}}

	t.Run("returns environment branches no app owns", func(t *testing.T) {
		got := newTestDiscoverer(t).Stale(list, []string{"environments/a", "environments/a-next", "environments/gone", "environments/gone-next", "main", ""})

		assert.Equal(t, []string{"environments/gone", "environments/gone-next"}, got)
	})

	t.Run("uses the configured branch prefix", func(t *testing.T) {
		cfg := testConfig(t)
		cfg.Hydrator.BranchPrefix = "hydrated/"
		discoverer := NewDiscoverer(cfg.Apps, cfg.Hydrator)

		got := discoverer.Stale(list, []string{"environments/gone", "hydrated/gone"})

		assert.Equal(t, []string{"hydrated/gone"}, got)
	})

	t.Run("returns nothing when every branch is owned", func(t *testing.T) {
		got := newTestDiscoverer(t).Stale(list, []string{"environments/a", "environments/a-next"})

		assert.Nil(t, got)
	})
}

func TestLookup(t *testing.T) {
	t.Run("returns the named hydrator app", func(t *testing.T) {
		root := t.TempDir()
		place(t, root, "charts/homelab/Chart.yaml", "chart.yaml")
		place(t, root, "apps/applications/blog.yaml", "application-blog.yaml")
		place(t, root, "apps/blog/environments/dev/homelab.yaml", "values-blog.yaml")

		got, err := newTestDiscoverer(t).Lookup(root, "blog-dev")

		require.NoError(t, err)
		want := App{
			Name:       "blog-dev",
			SyncBranch: "environments/blog-dev",
			NextBranch: "environments/blog-dev-next",
			Path:       "blog-dev",
			DryPath:    "charts/homelab",
			PatternA:   true,
			Alias:      "blog",
		}
		assert.Equal(t, want, got)
	})

	t.Run("fails for an unknown app", func(t *testing.T) {
		root := t.TempDir()
		place(t, root, "charts/homelab/Chart.yaml", "chart.yaml")
		place(t, root, "apps/applications/blog.yaml", "application-blog.yaml")

		got, err := newTestDiscoverer(t).Lookup(root, "nope")

		assert.ErrorContains(t, err, `application "nope" is not a hydrator app`)
		assert.Equal(t, App{}, got)
	})

	t.Run("fails when discovery fails", func(t *testing.T) {
		root := t.TempDir()
		place(t, root, "apps/applications/bad.yaml", "malformed-short.yaml")

		got, err := newTestDiscoverer(t).Lookup(root, "blog-dev")

		assert.Error(t, err)
		assert.Equal(t, App{}, got)
	})
}

func TestWriteJSON(t *testing.T) {
	t.Run("encodes apps as a json array", func(t *testing.T) {
		var buf bytes.Buffer

		err := WriteJSON(&buf, []App{{Name: "a", SyncBranch: "s", NextBranch: "n", Path: "p", DryPath: "d", PatternA: true, Alias: "x"}})

		require.NoError(t, err)
		assert.Equal(t, string(fixture(t, "apps.json")), buf.String())
	})

	t.Run("encodes no apps as an empty array", func(t *testing.T) {
		var buf bytes.Buffer

		err := WriteJSON(&buf, nil)

		require.NoError(t, err)
		assert.Equal(t, string(fixture(t, "apps-empty.json")), buf.String())
	})
}
