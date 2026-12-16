package classify

import (
	"os"
	"strings"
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

func newTestEvaluator(t *testing.T, mutate func(*config.Config)) *Evaluator {
	t.Helper()
	cfg := testConfig(t)
	if mutate != nil {
		mutate(&cfg)
	}
	evaluator, err := NewEvaluator(cfg.Classify, cfg.Hydrator)
	require.NoError(t, err)
	return evaluator
}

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

func TestNewEvaluator(t *testing.T) {
	t.Run("builds an evaluator from the config", func(t *testing.T) {
		cfg := testConfig(t)

		got, err := NewEvaluator(cfg.Classify, cfg.Hydrator)

		require.NoError(t, err)
		assert.Equal(t, cfg.Classify, got.classify)
		assert.Equal(t, cfg.Hydrator, got.hydrator)
	})

	t.Run("fails on an invalid version pattern", func(t *testing.T) {
		cfg := testConfig(t)
		cfg.Classify.VersionPattern = "("

		got, err := NewEvaluator(cfg.Classify, cfg.Hydrator)

		assert.ErrorContains(t, err, "compile version pattern")
		assert.Nil(t, got)
	})
}

func TestEvaluate(t *testing.T) {
	t.Run("label only chart bump is auto", func(t *testing.T) {
		got := newTestEvaluator(t, nil).Evaluate(bump(t))

		want := Result{Auto: true, Reason: "only helm.sh/chart label values changed (6)"}
		assert.Equal(t, want, got)
	})

	t.Run("honours a custom chart label", func(t *testing.T) {
		in := bump(t)
		in.Base = fixture(t, "blog-dev-0.3.2-custom-label.yaml")
		in.Head = fixture(t, "blog-dev-0.3.3-custom-label.yaml")
		evaluator := newTestEvaluator(t, func(c *config.Config) { c.Classify.ChartLabel = "chart.example/name" })

		got := evaluator.Evaluate(in)

		want := Result{Auto: true, Reason: "only chart.example/name label values changed (6)"}
		assert.Equal(t, want, got)
	})

	t.Run("the default label is a difference under a custom chart label", func(t *testing.T) {
		evaluator := newTestEvaluator(t, func(c *config.Config) { c.Classify.ChartLabel = "chart.example/name" })

		got := evaluator.Evaluate(bump(t))

		assert.False(t, got.Auto)
	})

	t.Run("honours custom label paths", func(t *testing.T) {
		evaluator := newTestEvaluator(t, func(c *config.Config) { c.Classify.LabelPaths = [][]string{{"metadata", "labels"}} })

		got := evaluator.Evaluate(bump(t))

		assert.False(t, got.Auto)
		assert.Contains(t, got.Reason, "differs beyond the helm.sh/chart label")
	})

	t.Run("honours a custom version pattern", func(t *testing.T) {
		in := bump(t)
		in.Head = fixture(t, "blog-dev-0.3.3-non-semver-label.yaml")
		evaluator := newTestEvaluator(t, func(c *config.Config) { c.Classify.VersionPattern = `latest|\d+\.\d+\.\d+` })

		got := evaluator.Evaluate(in)

		assert.True(t, got.Auto)
	})

	t.Run("honours custom hydrator file names", func(t *testing.T) {
		in := bump(t)
		in.ChangedFiles = []string{".attrs", "meta.json", "blog-dev/README.txt", "blog-dev/meta.json", "blog-dev/out.yaml"}
		evaluator := newTestEvaluator(t, func(c *config.Config) {
			c.Hydrator.AttributesFile = ".attrs"
			c.Hydrator.MetadataFile = "meta.json"
			c.Hydrator.ReadmeFile = "README.txt"
			c.Hydrator.ManifestFile = "out.yaml"
		})

		got := evaluator.Evaluate(in)

		assert.True(t, got.Auto)
	})

	t.Run("identical manifests are reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = in.Base

		got := newTestEvaluator(t, nil).Evaluate(in)

		want := Result{Reason: "no helm.sh/chart label change (nothing to auto-merge)"}
		assert.Equal(t, want, got)
	})

	t.Run("label bump plus image change is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = fixture(t, "blog-dev-0.3.3-image-change.yaml")

		got := newTestEvaluator(t, nil).Evaluate(in)

		want := Result{Reason: "apps/v1/Deployment//blog-dev differs beyond the helm.sh/chart label"}
		assert.Equal(t, want, got)
	})

	t.Run("selector change is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = fixture(t, "blog-dev-0.3.3-selector-change.yaml")

		got := newTestEvaluator(t, nil).Evaluate(in)

		assert.False(t, got.Auto)
		assert.Contains(t, got.Reason, "differs beyond the helm.sh/chart label")
	})

	t.Run("added object is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = fixture(t, "blog-dev-0.3.3-extra-object.yaml")

		got := newTestEvaluator(t, nil).Evaluate(in)

		want := Result{Reason: "object set changed (added [v1/ConfigMap/blog/extra], removed [])"}
		assert.Equal(t, want, got)
	})

	t.Run("removed object is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Base = fixture(t, "blog-dev-0.3.2-extra-object.yaml")

		got := newTestEvaluator(t, nil).Evaluate(in)

		want := Result{Reason: "object set changed (added [], removed [v1/ConfigMap/blog/extra])"}
		assert.Equal(t, want, got)
	})

	t.Run("malformed head yaml is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = fixture(t, "malformed.yaml")

		got := newTestEvaluator(t, nil).Evaluate(in)

		assert.False(t, got.Auto)
		assert.True(t, strings.HasPrefix(got.Reason, "head manifest: "), got.Reason)
	})

	t.Run("malformed base yaml is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Base = fixture(t, "malformed.yaml")

		got := newTestEvaluator(t, nil).Evaluate(in)

		assert.False(t, got.Auto)
		assert.True(t, strings.HasPrefix(got.Reason, "base manifest: "), got.Reason)
	})

	t.Run("object without a name is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = fixture(t, "object-without-name.yaml")

		got := newTestEvaluator(t, nil).Evaluate(in)

		want := Result{Reason: "head manifest: document 0: object is missing apiVersion, kind or metadata.name"}
		assert.Equal(t, want, got)
	})

	t.Run("non pattern A app is reviewed", func(t *testing.T) {
		in := bump(t)
		in.PatternA = false

		got := newTestEvaluator(t, nil).Evaluate(in)

		want := Result{Reason: "not a consolidated chart app"}
		assert.Equal(t, want, got)
	})

	t.Run("unknown alias is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Alias = ""

		got := newTestEvaluator(t, nil).Evaluate(in)

		want := Result{Reason: `chart alias unknown or invalid ("")`}
		assert.Equal(t, want, got)
	})

	t.Run("label with a different alias is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Alias = "bluesky"

		got := newTestEvaluator(t, nil).Evaluate(in)

		assert.False(t, got.Auto)
		assert.Contains(t, got.Reason, "is not <alias>-<semver>")
	})

	t.Run("label that is not a semver is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = fixture(t, "blog-dev-0.3.3-non-semver-label.yaml")

		got := newTestEvaluator(t, nil).Evaluate(in)

		assert.False(t, got.Auto)
		assert.Contains(t, got.Reason, "is not <alias>-<semver>")
	})

	t.Run("label present on one side only is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Head = fixture(t, "blog-dev-0.3.3-label-missing.yaml")

		got := newTestEvaluator(t, nil).Evaluate(in)

		assert.False(t, got.Auto)
		assert.Contains(t, got.Reason, "exists on one side only")
	})

	t.Run("missing base manifest is a first PR and is reviewed", func(t *testing.T) {
		in := bump(t)
		in.Base = nil

		got := newTestEvaluator(t, nil).Evaluate(in)

		want := Result{Reason: "base has no manifest (first PR for this app)"}
		assert.Equal(t, want, got)
	})

	t.Run("unexpected changed file is reviewed", func(t *testing.T) {
		in := bump(t)
		in.ChangedFiles = append(in.ChangedFiles, "other/file.yaml")

		got := newTestEvaluator(t, nil).Evaluate(in)

		want := Result{Reason: `unexpected changed file "other/file.yaml"`}
		assert.Equal(t, want, got)
	})

	t.Run("diff without the manifest is reviewed", func(t *testing.T) {
		in := bump(t)
		in.ChangedFiles = []string{"blog-dev/README.md"}

		got := newTestEvaluator(t, nil).Evaluate(in)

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
