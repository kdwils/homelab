package reconcile

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kdwils/homelab/internal/classify"
	"github.com/kdwils/homelab/internal/config"
	"github.com/kdwils/homelab/internal/pullrequest"
)

const (
	testDry  = "0123456789abcdef0123456789abcdef01234567"
	testHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testBase = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func realPullRequest(t *testing.T, mutate func(*config.PullRequest)) config.PullRequest {
	t.Helper()
	pr := testConfig(t, nil).Reconcile.PullRequest
	if mutate != nil {
		mutate(&pr)
	}
	return pr
}

func newRealDescriber(t *testing.T, mutate func(*config.PullRequest)) *Describer {
	t.Helper()
	d, err := NewDescriber(realPullRequest(t, mutate))
	require.NoError(t, err)
	return d
}

func blogDescription(result classify.Result) pullrequest.Description {
	return pullrequest.Description{
		App:         "blog-dev",
		Repository:  "kdwils/homelab",
		ChartLabel:  "helm.sh/chart",
		MergeMethod: "squash",
		DrySHA:      testDry,
		Subject:     "bump blog",
		Head:        testHead,
		Base:        testBase,
		Result:      result,
	}
}

func TestNewDescriber(t *testing.T) {
	t.Run("builds from the real config section", func(t *testing.T) {
		pr := realPullRequest(t, nil)

		got, err := NewDescriber(pr)

		require.NoError(t, err)
		assert.Equal(t, pr, got.settings)
	})

	t.Run("rejects an invalid title template", func(t *testing.T) {
		_, err := NewDescriber(realPullRequest(t, func(p *config.PullRequest) { p.TitleTemplate = "{{.App" }))

		assert.ErrorContains(t, err, "parse titleTemplate")
	})

	t.Run("rejects an invalid body template", func(t *testing.T) {
		_, err := NewDescriber(realPullRequest(t, func(p *config.PullRequest) { p.BodyTemplate = "{{if}}" }))

		assert.ErrorContains(t, err, "parse bodyTemplate")
	})

	t.Run("rejects an invalid auto sentence", func(t *testing.T) {
		_, err := NewDescriber(realPullRequest(t, func(p *config.PullRequest) { p.AutoSentence = "{{.X" }))

		assert.ErrorContains(t, err, "parse autoSentence")
	})

	t.Run("rejects an invalid review sentence", func(t *testing.T) {
		_, err := NewDescriber(realPullRequest(t, func(p *config.PullRequest) { p.ReviewSentence = "{{.X" }))

		assert.ErrorContains(t, err, "parse reviewSentence")
	})

	t.Run("rejects an invalid footer", func(t *testing.T) {
		_, err := NewDescriber(realPullRequest(t, func(p *config.PullRequest) { p.Footer = "{{.X" }))

		assert.ErrorContains(t, err, "parse footer")
	})

	t.Run("rejects an invalid marker template", func(t *testing.T) {
		_, err := NewDescriber(realPullRequest(t, func(p *config.PullRequest) { p.MarkerTemplate = "{{.X" }))

		assert.ErrorContains(t, err, "parse markerTemplate")
	})
}

func TestDescriber_Describe(t *testing.T) {
	t.Run("review result needs manual merge", func(t *testing.T) {
		d := newRealDescriber(t, nil)

		got, err := d.Describe(blogDescription(classify.Result{Reason: "object set changed"}))

		require.NoError(t, err)
		want := pullrequest.Text{
			Title: "hydrate blog-dev: 0123456 bump blog",
			Body: "Hydrated manifests for `blog-dev`.\n\n" +
				"- Dry commit: [`0123456`](https://github.com/kdwils/homelab/commit/" + testDry + ") bump blog\n" +
				"- Classification: `review: object set changed`\n" +
				"- Head: `" + testHead + "`\n" +
				"- Base: `" + testBase + "`\n\n" +
				"This PR needs review and is not merged automatically.\n\n" +
				"Maintained by `.github/workflows/hydrated-prs.yaml`; the classification is recomputed on every run.\n" +
				"<!-- homelabctl head=" + testHead + " classification=review: object set changed -->\n",
		}
		assert.Equal(t, want, got)
	})

	t.Run("auto result states automatic merge and pod restarts", func(t *testing.T) {
		d := newRealDescriber(t, nil)

		got, err := d.Describe(blogDescription(classify.Result{Auto: true, Reason: "only labels"}))

		require.NoError(t, err)
		want := pullrequest.Text{
			Title: "hydrate blog-dev: 0123456 bump blog",
			Body: "Hydrated manifests for `blog-dev`.\n\n" +
				"- Dry commit: [`0123456`](https://github.com/kdwils/homelab/commit/" + testDry + ") bump blog\n" +
				"- Classification: `auto`\n" +
				"- Head: `" + testHead + "`\n" +
				"- Base: `" + testBase + "`\n\n" +
				"Only the `helm.sh/chart` label changed. This PR is merged automatically (squash, pinned to the head above).\n" +
				"A chart bump changes the pod template label, so every pod of this app restarts.\n\n" +
				"Maintained by `.github/workflows/hydrated-prs.yaml`; the classification is recomputed on every run.\n" +
				"<!-- homelabctl head=" + testHead + " classification=auto -->\n",
		}
		assert.Equal(t, want, got)
	})

	t.Run("long subject is truncated in the title only", func(t *testing.T) {
		d := newRealDescriber(t, nil)
		in := blogDescription(classify.Result{})
		in.Subject = strings.Repeat("x", 150)

		got, err := d.Describe(in)

		require.NoError(t, err)
		assert.Equal(t, "hydrate blog-dev: 0123456 "+strings.Repeat("x", 100), got.Title)
		assert.Contains(t, got.Body, ") "+in.Subject+"\n")
	})

	t.Run("title length follows the config value", func(t *testing.T) {
		d := newRealDescriber(t, func(p *config.PullRequest) { p.TitleMaxLength = 5 })
		in := blogDescription(classify.Result{})
		in.Subject = "abcdefgh"

		got, err := d.Describe(in)

		require.NoError(t, err)
		assert.Equal(t, "hydrate blog-dev: 0123456 abcde", got.Title)
	})

	t.Run("short sha length follows the config value", func(t *testing.T) {
		d := newRealDescriber(t, func(p *config.PullRequest) { p.ShortSHALength = 10 })

		got, err := d.Describe(blogDescription(classify.Result{}))

		require.NoError(t, err)
		assert.Equal(t, "hydrate blog-dev: 0123456789 bump blog", got.Title)
	})

	t.Run("chart label and merge method come from the description", func(t *testing.T) {
		d := newRealDescriber(t, nil)
		in := blogDescription(classify.Result{Auto: true})
		in.ChartLabel = "chart.example/name"
		in.MergeMethod = "rebase"

		got, err := d.Describe(in)

		require.NoError(t, err)
		assert.Contains(t, got.Body, "Only the `chart.example/name` label changed. This PR is merged automatically (rebase, pinned")
	})

	t.Run("missing dry sha and subject render the unknown placeholder", func(t *testing.T) {
		d := newRealDescriber(t, nil)
		in := blogDescription(classify.Result{})
		in.DrySHA = ""
		in.Subject = ""

		got, err := d.Describe(in)

		require.NoError(t, err)
		assert.Equal(t, "hydrate blog-dev: unknown unknown", got.Title)
		assert.Contains(t, got.Body, "- Dry commit: [`unknown`](https://github.com/kdwils/homelab/commit/unknown) unknown\n")
	})

	t.Run("the unknown placeholder follows the config value", func(t *testing.T) {
		d := newRealDescriber(t, func(p *config.PullRequest) { p.Unknown = "n/a" })
		in := blogDescription(classify.Result{})
		in.DrySHA = ""
		in.Subject = ""

		got, err := d.Describe(in)

		require.NoError(t, err)
		assert.Equal(t, "hydrate blog-dev: n/a n/a", got.Title)
	})

	t.Run("custom templates loaded from a YAML file are used", func(t *testing.T) {
		file := filepath.Join("testdata", "config-custom-pull-request.yaml")
		cfg, err := config.New(config.GetViper(file))
		require.NoError(t, err)
		d, err := NewDescriber(cfg.Reconcile.PullRequest)
		require.NoError(t, err)

		got, err := d.Describe(blogDescription(classify.Result{Auto: true}))

		require.NoError(t, err)
		want := pullrequest.Text{Title: "[blog-dev] 012 bump", Body: "auto helm.sh/chart squash|bye|auto|true|id=" + testHead}
		assert.Equal(t, want, got)
	})

	t.Run("an unknown placeholder is an error", func(t *testing.T) {
		d := newRealDescriber(t, func(p *config.PullRequest) { p.TitleTemplate = "{{.Nope}}" })

		_, err := d.Describe(blogDescription(classify.Result{}))

		assert.ErrorContains(t, err, "render titleTemplate")
	})

	t.Run("a failing sentence template is an error", func(t *testing.T) {
		d := newRealDescriber(t, func(p *config.PullRequest) { p.ReviewSentence = "{{.Nope}}" })

		_, err := d.Describe(blogDescription(classify.Result{}))

		assert.ErrorContains(t, err, "render reviewSentence")
	})

	t.Run("a failing footer template is an error", func(t *testing.T) {
		d := newRealDescriber(t, func(p *config.PullRequest) { p.Footer = "{{.Nope}}" })

		_, err := d.Describe(blogDescription(classify.Result{}))

		assert.ErrorContains(t, err, "render footer")
	})

	t.Run("a failing marker template is an error", func(t *testing.T) {
		d := newRealDescriber(t, func(p *config.PullRequest) { p.MarkerTemplate = "{{.Nope}}" })

		_, err := d.Describe(blogDescription(classify.Result{}))

		assert.ErrorContains(t, err, "render markerTemplate")
	})

	t.Run("a failing body template is an error", func(t *testing.T) {
		d := newRealDescriber(t, func(p *config.PullRequest) { p.BodyTemplate = "{{.Nope}}{{.Marker}}" })

		_, err := d.Describe(blogDescription(classify.Result{}))

		assert.ErrorContains(t, err, "render bodyTemplate")
	})
}

func TestDescriber_UpToDate(t *testing.T) {
	t.Run("same head and classification", func(t *testing.T) {
		d := newRealDescriber(t, nil)
		in := blogDescription(classify.Result{Auto: true})
		text, err := d.Describe(in)
		require.NoError(t, err)

		got, err := d.UpToDate(text.Body, in)

		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("different head", func(t *testing.T) {
		d := newRealDescriber(t, nil)
		in := blogDescription(classify.Result{Auto: true})
		text, err := d.Describe(in)
		require.NoError(t, err)
		in.Head = testBase

		got, err := d.UpToDate(text.Body, in)

		require.NoError(t, err)
		assert.False(t, got)
	})

	t.Run("different classification", func(t *testing.T) {
		d := newRealDescriber(t, nil)
		in := blogDescription(classify.Result{Auto: true})
		text, err := d.Describe(in)
		require.NoError(t, err)

		got, err := d.UpToDate(text.Body, blogDescription(classify.Result{Reason: "x"}))

		require.NoError(t, err)
		assert.False(t, got)
	})

	t.Run("does not depend on the surrounding wording", func(t *testing.T) {
		d := newRealDescriber(t, func(p *config.PullRequest) { p.BodyTemplate = "reworded {{.Marker}} text" })
		in := blogDescription(classify.Result{})
		text, err := d.Describe(in)
		require.NoError(t, err)

		got, err := d.UpToDate(text.Body, in)

		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("a body without the marker is stale", func(t *testing.T) {
		d := newRealDescriber(t, nil)

		got, err := d.UpToDate("Head: `"+testHead+"`", blogDescription(classify.Result{}))

		require.NoError(t, err)
		assert.False(t, got)
	})

	t.Run("a failing marker template is an error", func(t *testing.T) {
		d := newRealDescriber(t, func(p *config.PullRequest) { p.MarkerTemplate = "{{.Nope}}" })

		_, err := d.UpToDate("body", blogDescription(classify.Result{}))

		assert.ErrorContains(t, err, "render markerTemplate")
	})
}

func TestDescriber_data(t *testing.T) {
	t.Run("copies the description and derives the short sha and classification", func(t *testing.T) {
		d := newRealDescriber(t, nil)

		got := d.data(blogDescription(classify.Result{Auto: true}))

		want := templateData{
			App:            "blog-dev",
			Repository:     "kdwils/homelab",
			DrySHA:         testDry,
			ShortSHA:       "0123456",
			Subject:        "bump blog",
			Head:           testHead,
			Base:           testBase,
			Classification: "auto",
			Auto:           true,
			ChartLabel:     "helm.sh/chart",
			MergeMethod:    "squash",
		}
		assert.Equal(t, want, got)
	})
}

func TestDescriber_orUnknown(t *testing.T) {
	t.Run("replaces an empty value", func(t *testing.T) {
		d := newRealDescriber(t, nil)

		assert.Equal(t, "unknown", d.orUnknown(""))
	})

	t.Run("keeps a value", func(t *testing.T) {
		d := newRealDescriber(t, nil)

		assert.Equal(t, "x", d.orUnknown("x"))
	})
}

func TestShortSHA(t *testing.T) {
	t.Run("truncates long shas", func(t *testing.T) {
		assert.Equal(t, "0123456", shortSHA(testDry, 7))
	})

	t.Run("keeps short values", func(t *testing.T) {
		assert.Equal(t, "abc", shortSHA("abc", 7))
	})

	t.Run("uses the given length", func(t *testing.T) {
		assert.Equal(t, "01", shortSHA(testDry, 2))
	})
}

func TestTruncate(t *testing.T) {
	t.Run("cuts to the maximum", func(t *testing.T) {
		assert.Equal(t, "abc", truncate("abcdef", 3))
	})

	t.Run("keeps short values", func(t *testing.T) {
		assert.Equal(t, "ab", truncate("ab", 3))
	})

	t.Run("counts runes", func(t *testing.T) {
		assert.Equal(t, "éé", truncate("ééé", 2))
	})
}

func TestRender(t *testing.T) {
	t.Run("executes the template", func(t *testing.T) {
		tmpl, err := config.ParseTemplate("x", "{{.App}}")
		require.NoError(t, err)

		got, err := render(tmpl, templateData{App: "a"})

		require.NoError(t, err)
		assert.Equal(t, "a", got)
	})

	t.Run("fails on an unknown field", func(t *testing.T) {
		tmpl, err := config.ParseTemplate("x", "{{.Nope}}")
		require.NoError(t, err)

		_, err = render(tmpl, templateData{})

		assert.ErrorContains(t, err, "render x")
	})
}
