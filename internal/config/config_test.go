package config

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fixturePath(name string) string {
	return filepath.Join("testdata", name)
}

func defaults() Config {
	return Config{
		Root: ".",
		Apps: Apps{
			ConsolidatedChart: "charts/homelab",
			ChartName:         "homelab-chart",
			ApplicationsDir:   "applications",
			FileSuffix:        ".yaml",
			SkipDirs:          []string{".git", "node_modules", "charts", "docs"},
		},
		Hydrator: Hydrator{
			BranchPrefix:   "environments/",
			ManifestFile:   "manifest.yaml",
			MetadataFile:   "hydrator.metadata",
			ReadmeFile:     "README.md",
			AttributesFile: ".gitattributes",
		},
		Classify: Classify{
			ChartLabel:     "helm.sh/chart",
			LabelPaths:     [][]string{{"metadata", "labels"}, {"spec", "template", "metadata", "labels"}},
			VersionPattern: `\d+\.\d+\.\d+`,
		},
		Reconcile: Reconcile{
			DryRun:        false,
			MergeInterval: 30 * time.Second,
			Passes:        []time.Duration{30 * time.Second, 60 * time.Second, 90 * time.Second},
			MergeMethod:   "squash",
			PullRequest:   realPullRequest(),
		},
	}
}

func realPullRequest() PullRequest {
	return PullRequest{
		TitleMaxLength: 100,
		ShortSHALength: 7,
		Unknown:        "unknown",
		TitleTemplate:  "hydrate {{.App}}: {{.ShortSHA}} {{.Subject}}",
		MarkerTemplate: "<!-- homelabctl head={{.Head}} classification={{.Classification}} -->",
		AutoSentence: "Only the `{{.ChartLabel}}` label changed. This PR is merged automatically ({{.MergeMethod}}, pinned to the head above).\n" +
			"A chart bump changes the pod template label, so every pod of this app restarts.",
		ReviewSentence: "This PR needs review and is not merged automatically.",
		Footer:         "Maintained by `.github/workflows/hydrated-prs.yaml`; the classification is recomputed on every run.",
		BodyTemplate: "Hydrated manifests for `{{.App}}`.\n\n" +
			"- Dry commit: [`{{.ShortSHA}}`](https://github.com/{{.Repository}}/commit/{{.DrySHA}}) {{.Subject}}\n" +
			"- Classification: `{{.Classification}}`\n" +
			"- Head: `{{.Head}}`\n" +
			"- Base: `{{.Base}}`\n\n" +
			"{{.Sentence}}\n\n" +
			"{{.Footer}}\n" +
			"{{.Marker}}\n",
	}
}

func customPullRequest() PullRequest {
	return PullRequest{
		TitleMaxLength: 50,
		ShortSHALength: 9,
		Unknown:        "n/a",
		TitleTemplate:  "t {{.App}}",
		BodyTemplate:   "b {{.Marker}}",
		AutoSentence:   "auto",
		ReviewSentence: "review",
		Footer:         "foot",
		MarkerTemplate: "m {{.Head}}",
	}
}

const realConfigPath = "../../homelabctl.yaml"

func clearGitHubEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GITHUB_REPOSITORY", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GITHUB_STEP_SUMMARY", "")
}

func TestNew(t *testing.T) {
	t.Run("loads the repository config file", func(t *testing.T) {
		clearGitHubEnv(t)

		got, err := New(GetViper(realConfigPath))

		require.NoError(t, err)
		assert.Equal(t, defaults(), got)
	})

	t.Run("fails without a viper", func(t *testing.T) {
		_, err := New(nil)

		assert.EqualError(t, err, "viper not initialized")
	})

	t.Run("fails without a config file path", func(t *testing.T) {
		_, err := New(GetViper(""))

		assert.EqualError(t, err, "config file is required")
	})

	t.Run("fails when the config file is missing", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing.yaml")

		_, err := New(GetViper(missing))

		assert.ErrorContains(t, err, "read config file "+missing)
	})

	t.Run("fails when the config file cannot be parsed", func(t *testing.T) {
		file := fixturePath("config-malformed.yaml")

		_, err := New(GetViper(file))

		assert.ErrorContains(t, err, "read config file "+file)
	})

	t.Run("fails when the root is missing", func(t *testing.T) {
		file := fixturePath("config-no-root.yaml")

		_, err := New(GetViper(file))

		assert.ErrorContains(t, err, "root is required")
	})

	t.Run("fails when the apps section is missing", func(t *testing.T) {
		file := fixturePath("config-no-apps.yaml")

		_, err := New(GetViper(file))

		assert.ErrorContains(t, err, "apps.consolidatedChart is required")
	})

	t.Run("fails when the hydrator section is missing", func(t *testing.T) {
		file := fixturePath("config-no-hydrator.yaml")

		_, err := New(GetViper(file))

		assert.ErrorContains(t, err, "hydrator.manifestFile is required")
	})

	t.Run("fails when the classify section is missing", func(t *testing.T) {
		file := fixturePath("config-no-classify.yaml")

		_, err := New(GetViper(file))

		assert.ErrorContains(t, err, "classify.chartLabel is required")
		assert.ErrorContains(t, err, "classify.labelPaths must not be empty")
	})

	t.Run("fails when the reconcile section is missing", func(t *testing.T) {
		file := fixturePath("config-no-reconcile.yaml")

		_, err := New(GetViper(file))

		assert.ErrorContains(t, err, "reconcile.mergeMethod")
		assert.ErrorContains(t, err, "reconcile.pullRequest.titleMaxLength must be positive")
	})

	t.Run("a custom config file is read in full", func(t *testing.T) {
		file := fixturePath("config-custom.yaml")
		clearGitHubEnv(t)

		got, err := New(GetViper(file))

		require.NoError(t, err)
		want := Config{
			Root:      "/repo",
			Apps:      Apps{ConsolidatedChart: "charts/all", ChartName: "shared-chart", ApplicationsDir: "argo", FileSuffix: ".yml", SkipDirs: []string{".git", "vendor"}},
			Hydrator:  Hydrator{BranchPrefix: "hydrated/", ManifestFile: "out.yaml", MetadataFile: "meta.json", ReadmeFile: "README.txt", AttributesFile: ".attrs"},
			Classify:  Classify{ChartLabel: "chart.example/name", LabelPaths: [][]string{{"metadata", "labels"}, {"spec", "selector", "matchLabels"}}, VersionPattern: `v\d+`},
			Reconcile: Reconcile{DryRun: true, MergeInterval: 5 * time.Second, Passes: []time.Duration{time.Second, 2 * time.Minute}, MergeMethod: "rebase", PullRequest: customPullRequest()},
		}
		assert.Equal(t, want, got)
	})

	t.Run("parses label paths from the file", func(t *testing.T) {
		got, err := New(GetViper(realConfigPath))

		require.NoError(t, err)
		want := [][]string{{"metadata", "labels"}, {"spec", "template", "metadata", "labels"}}
		assert.Equal(t, want, got.Classify.LabelPaths)
	})

	t.Run("parses passes from the file", func(t *testing.T) {
		got, err := New(GetViper(realConfigPath))

		require.NoError(t, err)
		want := []time.Duration{30 * time.Second, 60 * time.Second, 90 * time.Second}
		assert.Equal(t, want, got.Reconcile.Passes)
	})

	t.Run("environment variables override the file", func(t *testing.T) {
		t.Setenv("HOMELABCTL_RECONCILE_MERGEMETHOD", "rebase")
		t.Setenv("HOMELABCTL_RECONCILE_DRYRUN", "true")
		t.Setenv("HOMELABCTL_APPS_CONSOLIDATEDCHART", "charts/env")
		t.Setenv("HOMELABCTL_RECONCILE_PASSES", "1s,2s")
		t.Setenv("HOMELABCTL_APPS_SKIPDIRS", "a,b")

		got, err := New(GetViper(realConfigPath))

		require.NoError(t, err)
		assert.Equal(t, "rebase", got.Reconcile.MergeMethod)
		assert.Equal(t, 30*time.Second, got.Reconcile.MergeInterval)
		assert.True(t, got.Reconcile.DryRun)
		assert.Equal(t, "charts/env", got.Apps.ConsolidatedChart)
		assert.Equal(t, []time.Duration{time.Second, 2 * time.Second}, got.Reconcile.Passes)
		assert.Equal(t, []string{"a", "b"}, got.Apps.SkipDirs)
	})

	t.Run("reads the github settings from the standard environment variables", func(t *testing.T) {
		t.Setenv("GITHUB_REPOSITORY", "kdwils/homelab")
		t.Setenv("GITHUB_TOKEN", "secret")
		t.Setenv("GITHUB_STEP_SUMMARY", "/tmp/summary.md")

		got, err := New(GetViper(realConfigPath))

		require.NoError(t, err)
		want := GitHub{Repository: "kdwils/homelab", Token: "secret", StepSummary: "/tmp/summary.md"}
		assert.Equal(t, want, got.GitHub)
	})

	t.Run("fails on a bad duration", func(t *testing.T) {
		t.Setenv("HOMELABCTL_RECONCILE_MERGEINTERVAL", "soon")

		_, err := New(GetViper(realConfigPath))

		assert.Error(t, err)
	})

	t.Run("fails on a bad pass duration", func(t *testing.T) {
		t.Setenv("HOMELABCTL_RECONCILE_PASSES", "1s,later")

		_, err := New(GetViper(realConfigPath))

		assert.Error(t, err)
	})

	t.Run("fails on an unknown merge method", func(t *testing.T) {
		t.Setenv("HOMELABCTL_RECONCILE_MERGEMETHOD", "fast-forward")

		_, err := New(GetViper(realConfigPath))

		assert.ErrorContains(t, err, `reconcile.mergeMethod "fast-forward" must be one of squash, merge, rebase`)
	})

	t.Run("fails on an invalid version pattern", func(t *testing.T) {
		t.Setenv("HOMELABCTL_CLASSIFY_VERSIONPATTERN", "(")

		_, err := New(GetViper(realConfigPath))

		assert.ErrorContains(t, err, "classify.versionPattern")
	})

	t.Run("fails on empty label paths", func(t *testing.T) {
		file := fixturePath("config-empty-label-paths.yaml")

		_, err := New(GetViper(file))

		assert.ErrorContains(t, err, "classify.labelPaths must not be empty")
	})

	t.Run("fails on an empty label path", func(t *testing.T) {
		file := fixturePath("config-empty-label-path.yaml")

		_, err := New(GetViper(file))

		assert.ErrorContains(t, err, "classify.labelPaths[0]")
	})

	t.Run("fails on an empty required value", func(t *testing.T) {
		t.Setenv("HOMELABCTL_HYDRATOR_MANIFESTFILE", " ")

		_, err := New(GetViper(realConfigPath))

		assert.ErrorContains(t, err, "hydrator.manifestFile is required")
	})
}

func TestConfig_Validate(t *testing.T) {
	t.Run("accepts the defaults", func(t *testing.T) {
		assert.NoError(t, defaults().Validate())
	})

	t.Run("reports every missing required value", func(t *testing.T) {
		got := Config{}.Validate()

		assert.ErrorContains(t, got, "root is required")
		assert.ErrorContains(t, got, "apps.consolidatedChart is required")
		assert.ErrorContains(t, got, "apps.chartName is required")
		assert.ErrorContains(t, got, "apps.applicationsDir is required")
		assert.ErrorContains(t, got, "apps.fileSuffix is required")
		assert.ErrorContains(t, got, "hydrator.branchPrefix is required")
		assert.ErrorContains(t, got, "hydrator.metadataFile is required")
		assert.ErrorContains(t, got, "hydrator.readmeFile is required")
		assert.ErrorContains(t, got, "hydrator.attributesFile is required")
		assert.ErrorContains(t, got, "classify.chartLabel is required")
		assert.ErrorContains(t, got, "classify.versionPattern is required")
		assert.ErrorContains(t, got, "reconcile.pullRequest.titleMaxLength must be positive")
		assert.ErrorContains(t, got, "reconcile.pullRequest.shortShaLength must be positive")
		assert.ErrorContains(t, got, "reconcile.pullRequest.unknown is required")
		assert.ErrorContains(t, got, "reconcile.pullRequest.titleTemplate is required")
	})

	t.Run("rejects empty skip dirs", func(t *testing.T) {
		cfg := defaults()
		cfg.Apps.SkipDirs = []string{".git", ""}

		assert.ErrorContains(t, cfg.Validate(), "apps.skipDirs must not contain empty entries")
	})

	t.Run("rejects negative durations", func(t *testing.T) {
		cfg := defaults()
		cfg.Reconcile.MergeInterval = -time.Second
		cfg.Reconcile.Passes = []time.Duration{time.Second, -time.Second}

		got := cfg.Validate()

		assert.ErrorContains(t, got, "reconcile.mergeInterval must not be negative")
		assert.ErrorContains(t, got, "reconcile.passes[1] must not be negative")
	})

	t.Run("rejects empty label path segments", func(t *testing.T) {
		cfg := defaults()
		cfg.Classify.LabelPaths = [][]string{{"metadata", ""}}

		assert.ErrorContains(t, cfg.Validate(), "classify.labelPaths[0]")
	})
}

func TestPullRequest_Validate(t *testing.T) {
	t.Run("accepts the real section", func(t *testing.T) {
		assert.NoError(t, realPullRequest().Validate())
	})

	t.Run("rejects a non-positive title length", func(t *testing.T) {
		pr := realPullRequest()
		pr.TitleMaxLength = 0

		assert.ErrorContains(t, pr.Validate(), "reconcile.pullRequest.titleMaxLength must be positive")
	})

	t.Run("rejects a non-positive short sha length", func(t *testing.T) {
		pr := realPullRequest()
		pr.ShortSHALength = -1

		assert.ErrorContains(t, pr.Validate(), "reconcile.pullRequest.shortShaLength must be positive")
	})

	t.Run("rejects an empty unknown placeholder", func(t *testing.T) {
		pr := realPullRequest()
		pr.Unknown = " "

		assert.ErrorContains(t, pr.Validate(), "reconcile.pullRequest.unknown is required")
	})

	t.Run("rejects each empty string", func(t *testing.T) {
		pr := PullRequest{TitleMaxLength: 1, ShortSHALength: 1, Unknown: "u"}

		got := pr.Validate()

		assert.ErrorContains(t, got, "reconcile.pullRequest.titleTemplate is required")
		assert.ErrorContains(t, got, "reconcile.pullRequest.bodyTemplate is required")
		assert.ErrorContains(t, got, "reconcile.pullRequest.autoSentence is required")
		assert.ErrorContains(t, got, "reconcile.pullRequest.reviewSentence is required")
		assert.ErrorContains(t, got, "reconcile.pullRequest.footer is required")
		assert.ErrorContains(t, got, "reconcile.pullRequest.markerTemplate is required")
	})

	t.Run("rejects a title template that does not parse", func(t *testing.T) {
		pr := realPullRequest()
		pr.TitleTemplate = "{{.App"

		assert.ErrorContains(t, pr.Validate(), "reconcile.pullRequest.titleTemplate:")
	})

	t.Run("rejects a body template that does not parse", func(t *testing.T) {
		pr := realPullRequest()
		pr.BodyTemplate = "{{if}}"

		assert.ErrorContains(t, pr.Validate(), "reconcile.pullRequest.bodyTemplate:")
	})

	t.Run("rejects an auto sentence that does not parse", func(t *testing.T) {
		pr := realPullRequest()
		pr.AutoSentence = "{{.X"

		assert.ErrorContains(t, pr.Validate(), "reconcile.pullRequest.autoSentence:")
	})

	t.Run("rejects a review sentence that does not parse", func(t *testing.T) {
		pr := realPullRequest()
		pr.ReviewSentence = "{{.X"

		assert.ErrorContains(t, pr.Validate(), "reconcile.pullRequest.reviewSentence:")
	})

	t.Run("rejects a footer that does not parse", func(t *testing.T) {
		pr := realPullRequest()
		pr.Footer = "{{.X"

		assert.ErrorContains(t, pr.Validate(), "reconcile.pullRequest.footer:")
	})

	t.Run("rejects a marker template that does not parse", func(t *testing.T) {
		pr := realPullRequest()
		pr.MarkerTemplate = "{{.X"

		assert.ErrorContains(t, pr.Validate(), "reconcile.pullRequest.markerTemplate:")
	})

	t.Run("rejects a body template that does not reference the marker", func(t *testing.T) {
		pr := realPullRequest()
		pr.BodyTemplate = "{{.App}} {{.Footer}}"

		assert.ErrorContains(t, pr.Validate(), "reconcile.pullRequest.bodyTemplate must reference .Marker")
	})

	t.Run("accepts a marker referenced inside a conditional", func(t *testing.T) {
		pr := realPullRequest()
		pr.BodyTemplate = "{{if .Auto}}x{{else}}{{.Marker}}{{end}}"

		assert.NoError(t, pr.Validate())
	})
}

func TestParseTemplate(t *testing.T) {
	t.Run("parses a valid template", func(t *testing.T) {
		got, err := ParseTemplate("x", "{{.A}}")

		require.NoError(t, err)
		assert.Equal(t, "x", got.Name())
	})

	t.Run("fails on an invalid template", func(t *testing.T) {
		_, err := ParseTemplate("x", "{{")

		assert.Error(t, err)
	})
}

func TestConfig_ValidateReconcile(t *testing.T) {
	t.Run("requires the repository and token", func(t *testing.T) {
		got := Config{}.ValidateReconcile()

		assert.ErrorContains(t, got, "github.repository is required")
		assert.ErrorContains(t, got, "github.token is required")
	})

	t.Run("accepts both", func(t *testing.T) {
		cfg := Config{GitHub: GitHub{Repository: "kdwils/homelab", Token: "t"}}

		assert.NoError(t, cfg.ValidateReconcile())
	})
}

func flagSet() *pflag.FlagSet {
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	fs.String("root", "", "")
	fs.Bool("dry-run", false, "")
	fs.Duration("merge-interval", 0, "")
	fs.DurationSlice("passes", nil, "")
	return fs
}

func TestBindFlags(t *testing.T) {
	t.Run("keeps the config default when a flag is not set", func(t *testing.T) {
		v := GetViper(realConfigPath)
		fs := flagSet()
		require.NoError(t, BindFlags(v, fs))
		require.NoError(t, fs.Parse(nil))

		got, err := New(v)

		require.NoError(t, err)
		assert.Equal(t, defaults().Root, got.Root)
		assert.Equal(t, defaults().Reconcile, got.Reconcile)
	})

	t.Run("flags override env and file", func(t *testing.T) {
		file := fixturePath("config-root-file.yaml")
		t.Setenv("HOMELABCTL_ROOT", "/env")
		t.Setenv("HOMELABCTL_RECONCILE_MERGEINTERVAL", "6s")
		v := GetViper(file)
		fs := flagSet()
		require.NoError(t, BindFlags(v, fs))
		require.NoError(t, fs.Parse([]string{"--root", "/flag", "--dry-run", "--merge-interval", "7s", "--passes", "1s,2s"}))

		got, err := New(v)

		require.NoError(t, err)
		assert.Equal(t, "/flag", got.Root)
		assert.True(t, got.Reconcile.DryRun)
		assert.Equal(t, 7*time.Second, got.Reconcile.MergeInterval)
		assert.Equal(t, []time.Duration{time.Second, 2 * time.Second}, got.Reconcile.Passes)
	})

	t.Run("env overrides the file when a flag is not set", func(t *testing.T) {
		file := fixturePath("config-root-file.yaml")
		t.Setenv("HOMELABCTL_ROOT", "/env")
		v := GetViper(file)
		fs := flagSet()
		require.NoError(t, BindFlags(v, fs))
		require.NoError(t, fs.Parse(nil))

		got, err := New(v)

		require.NoError(t, err)
		assert.Equal(t, "/env", got.Root)
	})

	t.Run("works with a cobra command", func(t *testing.T) {
		var got Config
		cmd := &cobra.Command{
			Use: "x",
			RunE: func(cmd *cobra.Command, _ []string) error {
				v := GetViper(realConfigPath)
				if err := BindFlags(v, cmd.Flags()); err != nil {
					return err
				}
				cfg, err := New(v)
				got = cfg
				return err
			},
		}
		cmd.Flags().String("root", "", "")
		cmd.SetArgs([]string{"--root", "/cobra"})

		err := cmd.ExecuteContext(t.Context())

		require.NoError(t, err)
		assert.Equal(t, "/cobra", got.Root)
	})

	t.Run("ignores flags the command does not define", func(t *testing.T) {
		fs := pflag.NewFlagSet("empty", pflag.ContinueOnError)

		assert.NoError(t, BindFlags(viper.New(), fs))
	})
}

func TestGetViper(t *testing.T) {
	t.Run("uses the config file when given", func(t *testing.T) {
		file := fixturePath("config-root-only.yaml")

		got := GetViper(file)

		assert.Equal(t, file, got.ConfigFileUsed())
	})

	t.Run("uses no config file by default", func(t *testing.T) {
		got := GetViper("")

		assert.Equal(t, "", got.ConfigFileUsed())
	})

	t.Run("sets no defaults", func(t *testing.T) {
		got := GetViper("")

		assert.Empty(t, got.AllSettings())
	})
}
