package reconcile

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/kdwils/homelab/internal/classify"
)

const (
	testDry  = "0123456789abcdef0123456789abcdef01234567"
	testHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testBase = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func TestDescribe(t *testing.T) {
	t.Run("review result needs manual merge", func(t *testing.T) {
		got := Describe(Description{
			App:        "blog-dev",
			Repository: "kdwils/homelab",
			DrySHA:     testDry,
			Subject:    "bump blog",
			Head:       testHead,
			Base:       testBase,
			Result:     classify.Result{Reason: "object set changed"},
		})

		want := PullRequestText{
			Title: "hydrate blog-dev: 0123456 bump blog",
			Body: "Hydrated manifests for `blog-dev`.\n\n" +
				"- Dry commit: [`0123456`](https://github.com/kdwils/homelab/commit/" + testDry + ") bump blog\n" +
				"- Classification: `review: object set changed`\n" +
				"- Head: `" + testHead + "`\n" +
				"- Base: `" + testBase + "`\n\n" +
				"This PR needs review and is not merged automatically.\n\n" +
				"Maintained by `.github/workflows/hydrated-prs.yaml`; the classification is recomputed on every run.\n",
		}
		assert.Equal(t, want, got)
	})

	t.Run("auto result states automatic merge and pod restarts", func(t *testing.T) {
		got := Describe(Description{
			App:        "blog-dev",
			Repository: "kdwils/homelab",
			DrySHA:     testDry,
			Subject:    "bump blog",
			Head:       testHead,
			Base:       testBase,
			Result:     classify.Result{Auto: true, Reason: "only labels"},
		})

		want := PullRequestText{
			Title: "hydrate blog-dev: 0123456 bump blog",
			Body: "Hydrated manifests for `blog-dev`.\n\n" +
				"- Dry commit: [`0123456`](https://github.com/kdwils/homelab/commit/" + testDry + ") bump blog\n" +
				"- Classification: `auto`\n" +
				"- Head: `" + testHead + "`\n" +
				"- Base: `" + testBase + "`\n\n" +
				"Only the `helm.sh/chart` label changed. This PR is merged automatically (squash, pinned to the head above).\n" +
				"A homelab-chart bump changes the pod template label, so every pod of this app restarts.\n\n" +
				"Maintained by `.github/workflows/hydrated-prs.yaml`; the classification is recomputed on every run.\n",
		}
		assert.Equal(t, want, got)
	})

	t.Run("long subject is truncated in the title only", func(t *testing.T) {
		subject := strings.Repeat("x", 150)

		got := Describe(Description{App: "a", Repository: "o/r", DrySHA: testDry, Subject: subject, Head: testHead, Base: testBase})

		assert.Equal(t, "hydrate a: 0123456 "+strings.Repeat("x", 100), got.Title)
		assert.Contains(t, got.Body, ") "+subject+"\n")
	})

	t.Run("unknown metadata is tolerated", func(t *testing.T) {
		got := Describe(Description{App: "a", Repository: "o/r", DrySHA: unknown, Subject: unknown, Head: testHead, Base: testBase})

		assert.Equal(t, "hydrate a: unknown unknown", got.Title)
	})
}

func TestUpToDate(t *testing.T) {
	text := Describe(Description{App: "a", Repository: "o/r", DrySHA: testDry, Subject: "s", Head: testHead, Base: testBase, Result: classify.Result{Auto: true}})

	t.Run("same head and classification", func(t *testing.T) {
		assert.True(t, upToDate(text.Body, testHead, classify.Result{Auto: true}))
	})

	t.Run("different head", func(t *testing.T) {
		assert.False(t, upToDate(text.Body, testBase, classify.Result{Auto: true}))
	})

	t.Run("different classification", func(t *testing.T) {
		assert.False(t, upToDate(text.Body, testHead, classify.Result{Reason: "x"}))
	})
}

func TestShortSHA(t *testing.T) {
	t.Run("truncates long shas", func(t *testing.T) {
		assert.Equal(t, "0123456", shortSHA(testDry))
	})

	t.Run("keeps short values", func(t *testing.T) {
		assert.Equal(t, "abc", shortSHA("abc"))
	})
}
