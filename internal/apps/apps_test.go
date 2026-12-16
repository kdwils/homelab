package apps

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
}

const chartYAML = `apiVersion: v2
name: homelab
dependencies:
  - name: homelab-chart
    version: ^0.3.0
    alias: blog
  - name: homelab-chart
    version: ^0.3.0
    alias: bluesky
  - name: other
    alias: notmine
`

const blogApp = `apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: blog-dev
spec:
  sourceHydrator:
    drySource:
      path: charts/homelab
      helm:
        valueFiles:
          - ../../apps/blog/environments/dev/homelab.yaml
    syncSource:
      targetBranch: environments/blog-dev
      path: blog-dev
    hydrateTo:
      targetBranch: environments/blog-dev-next
---
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: blog-prod
spec:
  source:
    path: apps/blog/environments/prod
    targetRevision: homelab
`

func TestDiscover(t *testing.T) {
	t.Run("finds hydrator apps and derives the alias", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "charts/homelab/Chart.yaml", chartYAML)
		write(t, root, "apps/applications/blog.yaml", blogApp)
		write(t, root, "apps/blog/environments/dev/homelab.yaml", "blog:\n  fullnameOverride: blog-dev\nbackendTrafficPolicies: []\n")

		got, err := Discover(root)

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

	t.Run("leaves the alias empty when the values file matches two aliases", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "charts/homelab/Chart.yaml", chartYAML)
		write(t, root, "apps/applications/blog.yaml", blogApp)
		write(t, root, "apps/blog/environments/dev/homelab.yaml", "blog: {}\nbluesky: {}\n")

		got, err := Discover(root)

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "", got[0].Alias)
	})

	t.Run("leaves the alias empty when the key is not a homelab-chart alias", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "charts/homelab/Chart.yaml", chartYAML)
		write(t, root, "apps/applications/blog.yaml", blogApp)
		write(t, root, "apps/blog/environments/dev/homelab.yaml", "notmine: {}\n")

		got, err := Discover(root)

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "", got[0].Alias)
	})

	t.Run("a wrapper chart is not Pattern A and has no alias", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "charts/homelab/Chart.yaml", chartYAML)
		app := `apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: cert-manager
spec:
  sourceHydrator:
    drySource:
      path: charts/cert-manager
    syncSource:
      targetBranch: environments/cert-manager
      path: cert-manager
    hydrateTo:
      targetBranch: environments/cert-manager-next
`
		write(t, root, "infra/applications/cert-manager.yaml", app)

		got, err := Discover(root)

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
		write(t, root, "charts/homelab/Chart.yaml", chartYAML)
		write(t, root, "apps/applications/bad.yaml", "kind: Application\nmetadata:\n  name: bad\nspec:\n  sourceHydrator:\n    drySource:\n      path: charts/homelab\n")

		got, err := Discover(root)

		assert.Error(t, err)
		assert.Nil(t, got)
	})

	t.Run("malformed yaml is an error", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "charts/homelab/Chart.yaml", chartYAML)
		write(t, root, "apps/applications/bad.yaml", "kind: [unterminated\n")

		got, err := Discover(root)

		assert.Error(t, err)
		assert.Nil(t, got)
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
		got := Stale(list, []string{"environments/a", "environments/a-next", "environments/gone", "environments/gone-next", "main", ""})

		assert.Equal(t, []string{"environments/gone", "environments/gone-next"}, got)
	})

	t.Run("returns nothing when every branch is owned", func(t *testing.T) {
		got := Stale(list, []string{"environments/a", "environments/a-next"})

		assert.Nil(t, got)
	})
}

func TestLookup(t *testing.T) {
	t.Run("returns the named hydrator app", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "charts/homelab/Chart.yaml", chartYAML)
		write(t, root, "apps/applications/blog.yaml", blogApp)
		write(t, root, "apps/blog/environments/dev/homelab.yaml", "blog:\n  fullnameOverride: blog-dev\n")

		got, err := Lookup(root, "blog-dev")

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
		write(t, root, "charts/homelab/Chart.yaml", chartYAML)
		write(t, root, "apps/applications/blog.yaml", blogApp)

		got, err := Lookup(root, "nope")

		assert.ErrorContains(t, err, `application "nope" is not a hydrator app`)
		assert.Equal(t, App{}, got)
	})

	t.Run("fails when discovery fails", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "apps/applications/bad.yaml", "kind: [")

		got, err := Lookup(root, "blog-dev")

		assert.Error(t, err)
		assert.Equal(t, App{}, got)
	})
}

func TestWriteJSON(t *testing.T) {
	t.Run("encodes apps as a json array", func(t *testing.T) {
		var buf bytes.Buffer

		err := WriteJSON(&buf, []App{{Name: "a", SyncBranch: "s", NextBranch: "n", Path: "p", DryPath: "d", PatternA: true, Alias: "x"}})

		require.NoError(t, err)
		want := `[{"name":"a","syncBranch":"s","nextBranch":"n","path":"p","dryPath":"d","patternA":true,"alias":"x"}]` + "\n"
		assert.Equal(t, want, buf.String())
	})

	t.Run("encodes no apps as an empty array", func(t *testing.T) {
		var buf bytes.Buffer

		err := WriteJSON(&buf, nil)

		require.NoError(t, err)
		assert.Equal(t, "[]\n", buf.String())
	})
}
