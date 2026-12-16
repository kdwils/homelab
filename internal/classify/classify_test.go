package classify

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	return data
}

func bump(t *testing.T) Input {
	t.Helper()
	return Input{
		PatternA: true,
		Alias:    "blog",
		Path:     "blog-dev",
		ChangedFiles: []string{
			"hydrator.metadata",
			"blog-dev/README.md",
			"blog-dev/hydrator.metadata",
			"blog-dev/manifest.yaml",
		},
		Base: fixture(t, "blog-dev-0.3.2.yaml"),
		Head: fixture(t, "blog-dev-0.3.3-labels-only.yaml"),
	}
}

func TestEvaluate(t *testing.T) {
	t.Run("label only chart bump is auto", func(t *testing.T) {
		got := Evaluate(bump(t))

		want := Result{Auto: true, Reason: "only helm.sh/chart label values changed (6)"}
		assert.Equal(t, want, got)
	})

	t.Run("identical manifests are reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = in.Base

		got := Evaluate(in)

		want := Result{Reason: "no helm.sh/chart label change (nothing to auto-merge)"}
		assert.Equal(t, want, got)
	})

	t.Run("label bump plus image change is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = []byte(strings.Replace(string(in.Head), "blog:1.0.11", "blog:1.0.12", 1))

		got := Evaluate(in)

		want := Result{Reason: "apps/v1/Deployment//blog-dev differs beyond the helm.sh/chart label"}
		assert.Equal(t, want, got)
	})

	t.Run("selector change is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = []byte(strings.Replace(string(in.Head), "app.kubernetes.io/instance: blog", "app.kubernetes.io/instance: blog2", 1))

		got := Evaluate(in)

		assert.False(t, got.Auto)
		assert.Contains(t, got.Reason, "differs beyond the helm.sh/chart label")
	})

	t.Run("added object is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = append(in.Head, []byte("---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: extra\n  namespace: blog\n")...)

		got := Evaluate(in)

		want := Result{Reason: "object set changed (added [v1/ConfigMap/blog/extra], removed [])"}
		assert.Equal(t, want, got)
	})

	t.Run("removed object is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Base = append(in.Base, []byte("---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: extra\n  namespace: blog\n")...)

		got := Evaluate(in)

		want := Result{Reason: "object set changed (added [], removed [v1/ConfigMap/blog/extra])"}
		assert.Equal(t, want, got)
	})

	t.Run("malformed head yaml is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = []byte("kind: [unterminated\n  - : :")

		got := Evaluate(in)

		assert.False(t, got.Auto)
		assert.True(t, strings.HasPrefix(got.Reason, "head manifest: "), got.Reason)
	})

	t.Run("malformed base yaml is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Base = []byte("kind: [unterminated\n  - : :")

		got := Evaluate(in)

		assert.False(t, got.Auto)
		assert.True(t, strings.HasPrefix(got.Reason, "base manifest: "), got.Reason)
	})

	t.Run("object without a name is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = []byte("apiVersion: v1\nkind: ConfigMap\nmetadata: {}\n")

		got := Evaluate(in)

		want := Result{Reason: "head manifest: document 0: object is missing apiVersion, kind or metadata.name"}
		assert.Equal(t, want, got)
	})

	t.Run("non pattern A app is reviewed", func(t *testing.T) {
		in := bump(t)
		in.PatternA = false

		got := Evaluate(in)

		want := Result{Reason: "not a Pattern A (charts/homelab) app"}
		assert.Equal(t, want, got)
	})

	t.Run("unknown alias is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Alias = ""

		got := Evaluate(in)

		want := Result{Reason: `chart alias unknown or invalid ("")`}
		assert.Equal(t, want, got)
	})

	t.Run("label with a different alias is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Alias = "bluesky"

		got := Evaluate(in)

		assert.False(t, got.Auto)
		assert.Contains(t, got.Reason, "is not <alias>-<semver>")
	})

	t.Run("label that is not a semver is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = []byte(strings.ReplaceAll(string(in.Head), "blog-0.3.3", "blog-latest"))

		got := Evaluate(in)

		assert.False(t, got.Auto)
		assert.Contains(t, got.Reason, "is not <alias>-<semver>")
	})

	t.Run("label present on one side only is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = []byte(strings.Replace(string(in.Head), "    helm.sh/chart: blog-0.3.3\n", "", 1))

		got := Evaluate(in)

		assert.False(t, got.Auto)
		assert.Contains(t, got.Reason, "exists on one side only")
	})

	t.Run("missing base manifest is a first PR and is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Base = nil

		got := Evaluate(in)

		want := Result{Reason: "base has no manifest (first PR for this app)"}
		assert.Equal(t, want, got)
	})

	t.Run("unexpected changed file is reviewed", func(t *testing.T) {
		in := bump(t)
		in.ChangedFiles = append(in.ChangedFiles, "other/file.yaml")

		got := Evaluate(in)

		want := Result{Reason: `unexpected changed file "other/file.yaml"`}
		assert.Equal(t, want, got)
	})

	t.Run("diff without the manifest is reviewed", func(t *testing.T) {
		in := bump(t)
		in.ChangedFiles = []string{"blog-dev/README.md"}

		got := Evaluate(in)

		want := Result{Reason: "manifest.yaml is not part of the diff"}
		assert.Equal(t, want, got)
	})
}

func TestResult_String(t *testing.T) {
	t.Run("auto prints auto", func(t *testing.T) {
		got := Result{Auto: true, Reason: "ignored"}.String()

		assert.Equal(t, "auto", got)
	})

	t.Run("review prints the reason", func(t *testing.T) {
		got := Result{Reason: "because"}.String()

		assert.Equal(t, "review: because", got)
	})
}
