package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return data
}

func place(t *testing.T, dir, rel, name string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	require.NoError(t, os.WriteFile(p, fixture(t, name), 0o644))
}

func realConfig(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../homelabctl.yaml")
	require.NoError(t, err)
	return p
}

func TestNewRootCmd(t *testing.T) {
	t.Run("registers the three subcommands", func(t *testing.T) {
		root := NewRootCmd()

		var got []string
		for _, c := range root.Commands() {
			got = append(got, c.Name())
		}

		assert.ElementsMatch(t, []string{"apps", "classify", "reconcile"}, got)
	})

	t.Run("exposes the persistent flags", func(t *testing.T) {
		root := NewRootCmd()

		assert.NotNil(t, root.PersistentFlags().Lookup("config"))
		assert.NotNil(t, root.PersistentFlags().Lookup("root"))
	})

	t.Run("reconcile exposes its flags", func(t *testing.T) {
		root := NewRootCmd()

		cmd, _, err := root.Find([]string{"reconcile"})

		assert.NoError(t, err)
		assert.NotNil(t, cmd.Flags().Lookup("passes"))
		assert.NotNil(t, cmd.Flags().Lookup("dry-run"))
		assert.NotNil(t, cmd.Flags().Lookup("merge-interval"))
	})

	t.Run("the root flag selects the repository to scan", func(t *testing.T) {
		repo := t.TempDir()
		place(t, repo, "infra/applications/cert-manager.yaml", "application-cert-manager.yaml")
		root := NewRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetArgs([]string{"apps", "--root", repo, "--config", realConfig(t)})

		err := root.ExecuteContext(t.Context())

		require.NoError(t, err)
		want := string(fixture(t, "apps-cert-manager.json"))
		assert.Equal(t, want, out.String())
	})

	t.Run("the config file changes how applications are discovered", func(t *testing.T) {
		repo := t.TempDir()
		place(t, repo, "infra/argo/cert-manager.yaml", "application-cert-manager.yaml")
		cfgFile := filepath.Join(t.TempDir(), "homelabctl.yaml")
		place(t, filepath.Dir(cfgFile), filepath.Base(cfgFile), "config-argo.yaml")
		root := NewRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetArgs([]string{"apps", "--root", repo, "--config", cfgFile})

		err := root.ExecuteContext(t.Context())

		require.NoError(t, err)
		assert.Contains(t, out.String(), `"name":"cert-manager"`)
	})

	t.Run("an invalid config fails before running", func(t *testing.T) {
		t.Setenv("HOMELABCTL_RECONCILE_MERGEMETHOD", "nope")
		root := NewRootCmd()
		root.SetArgs([]string{"apps", "--config", realConfig(t)})

		err := root.ExecuteContext(t.Context())

		assert.ErrorContains(t, err, "reconcile.mergeMethod")
	})

	t.Run("fails without a config file in the working directory", func(t *testing.T) {
		t.Chdir(t.TempDir())
		root := NewRootCmd()
		root.SetArgs([]string{"apps"})

		err := root.ExecuteContext(t.Context())

		assert.ErrorContains(t, err, "read config file homelabctl.yaml")
	})

	t.Run("reconcile requires the github settings", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		t.Setenv("GITHUB_REPOSITORY", "")
		root := NewRootCmd()
		root.SetArgs([]string{"reconcile", "--config", realConfig(t)})

		err := root.ExecuteContext(t.Context())

		assert.ErrorContains(t, err, "github.token is required")
	})
}
