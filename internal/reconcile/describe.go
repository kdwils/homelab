package reconcile

import (
	"fmt"
	"strings"

	"github.com/kdwils/homelab/internal/classify"
)

const (
	maxSubjectLength = 100
	shortSHALength   = 7
	unknown          = "unknown"
	footer           = "Maintained by `.github/workflows/hydrated-prs.yaml`; the classification is recomputed on every run."
	autoSentence     = "Only the `helm.sh/chart` label changed. This PR is merged automatically (squash, pinned to the head above).\n" +
		"A homelab-chart bump changes the pod template label, so every pod of this app restarts."
	reviewSentence = "This PR needs review and is not merged automatically."
)

type Description struct {
	App        string
	Repository string
	DrySHA     string
	Subject    string
	Head       string
	Base       string
	Result     classify.Result
}

type PullRequestText struct {
	Title string
	Body  string
}

func Describe(in Description) PullRequestText {
	return PullRequestText{Title: title(in), Body: body(in)}
}

func title(in Description) string {
	return fmt.Sprintf("hydrate %s: %s %s", in.App, shortSHA(in.DrySHA), truncate(in.Subject, maxSubjectLength))
}

func body(in Description) string {
	sentence := reviewSentence
	if in.Result.Auto {
		sentence = autoSentence
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Hydrated manifests for `%s`.\n\n", in.App)
	fmt.Fprintf(&b, "- Dry commit: [`%s`](https://github.com/%s/commit/%s) %s\n", shortSHA(in.DrySHA), in.Repository, in.DrySHA, in.Subject)
	fmt.Fprintf(&b, "- %s\n", classificationLine(in.Result))
	fmt.Fprintf(&b, "- %s\n", headLine(in.Head))
	fmt.Fprintf(&b, "- Base: `%s`\n\n", in.Base)
	fmt.Fprintf(&b, "%s\n\n", sentence)
	b.WriteString(footer)
	b.WriteString("\n")
	return b.String()
}

func classificationLine(result classify.Result) string {
	return fmt.Sprintf("Classification: `%s`", result.String())
}

func headLine(head string) string {
	return fmt.Sprintf("Head: `%s`", head)
}

func shortSHA(sha string) string {
	runes := []rune(sha)
	if len(runes) <= shortSHALength {
		return sha
	}
	return string(runes[:shortSHALength])
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func upToDate(existingBody, head string, result classify.Result) bool {
	return strings.Contains(existingBody, headLine(head)) && strings.Contains(existingBody, classificationLine(result))
}
