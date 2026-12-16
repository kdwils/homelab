package reconcile

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/kdwils/homelab/internal/apps"
	"github.com/kdwils/homelab/internal/classify"
	"github.com/kdwils/homelab/internal/github"
	"github.com/kdwils/homelab/internal/reconcile/mocks"
)

const testRepo = "kdwils/homelab"

var (
	autoResult   = classify.Result{Auto: true, Reason: "only helm.sh/chart label values changed (6)"}
	reviewResult = classify.Result{Reason: "object set changed"}
	movedSHA     = "cccccccccccccccccccccccccccccccccccccccc"
)

func appNamed(name string) apps.App {
	return apps.App{
		Name:       name,
		SyncBranch: "environments/" + name,
		NextBranch: "environments/" + name + "-next",
		Path:       name,
		DryPath:    "charts/homelab",
		PatternA:   true,
		Alias:      name,
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func expectBranches(git *mocks.MockGit, branches ...string) {
	git.EXPECT().ListRemoteBranches(gomock.Any(), "environments/").Return(branches, nil).AnyTimes()
}

func expectResolved(git *mocks.MockGit, app apps.App, times int) {
	git.EXPECT().Fetch(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil).Times(times)
	git.EXPECT().ResolveRemote(gomock.Any(), app.NextBranch).Return(testHead, nil).Times(times)
	git.EXPECT().ResolveRemote(gomock.Any(), app.SyncBranch).Return(testBase, nil).Times(times)
}

func expectDiverged(git *mocks.MockGit) {
	git.EXPECT().SameTree(gomock.Any(), testBase, testHead).Return(false, nil)
	git.EXPECT().IsAncestor(gomock.Any(), testHead, testBase).Return(false, nil)
}

func expectMetadata(git *mocks.MockGit, app apps.App) {
	git.EXPECT().Show(gomock.Any(), testHead, app.Path+"/hydrator.metadata").Return([]byte(`{"drySha":"`+testDry+`"}`), nil)
	git.EXPECT().Show(gomock.Any(), testHead, "hydrator.metadata").Return([]byte(`{"subject":"bump blog"}`), nil)
}

func expectedText(app apps.App, result classify.Result) PullRequestText {
	return Describe(Description{
		App:        app.Name,
		Repository: testRepo,
		DrySHA:     testDry,
		Subject:    "bump blog",
		Head:       testHead,
		Base:       testBase,
		Result:     result,
	})
}

func TestNewReconciler(t *testing.T) {
	t.Run("wires the dependencies", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		logger := discardLogger()
		config := Config{Repository: testRepo, MergeInterval: time.Second, Passes: []time.Duration{0}}

		got := NewReconciler(config, logger, git, forge, classifier, sleeper)

		want := &Reconciler{config: config, logger: logger, git: git, forge: forge, classifier: classifier, sleeper: sleeper}
		assert.Equal(t, want, got)
	})
}

func TestReconciler_Run(t *testing.T) {
	config := Config{Repository: testRepo, MergeInterval: 30 * time.Second, Passes: []time.Duration{0}}

	t.Run("skips an app without a next branch", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.SyncBranch)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("skips an app whose sync branch does not exist yet", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.NextBranch)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("skips an app whose trees are identical", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		git.EXPECT().SameTree(gomock.Any(), testBase, testHead).Return(true, nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("skips an app whose head is an ancestor of base", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		git.EXPECT().SameTree(gomock.Any(), testBase, testHead).Return(false, nil)
		git.EXPECT().IsAncestor(gomock.Any(), testHead, testBase).Return(true, nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("fails when resolved revisions are not shas", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.SyncBranch, app.NextBranch)
		git.EXPECT().Fetch(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil)
		git.EXPECT().ResolveRemote(gomock.Any(), app.NextBranch).Return("main", nil)
		git.EXPECT().ResolveRemote(gomock.Any(), app.SyncBranch).Return(testBase, nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.Error(t, err)
	})

	t.Run("review result creates a PR and never merges", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, reviewResult)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		expectMetadata(git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(reviewResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: app.NextBranch, Base: app.SyncBranch}).
			Return(github.PullRequest{Number: 1, Title: text.Title, Body: text.Body, HeadSHA: testHead}, nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("classifier failure reason is reviewed and never merged", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		failed := classify.Result{Reason: "list changed files: boom"}
		text := expectedText(app, failed)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		expectMetadata(git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(failed)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: app.NextBranch, Base: app.SyncBranch}).
			Return(github.PullRequest{Number: 1, HeadSHA: testHead}, nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("tolerates missing hydrator metadata", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := Describe(Description{App: app.Name, Repository: testRepo, DrySHA: "unknown", Subject: "unknown", Head: testHead, Base: testBase, Result: reviewResult})
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		git.EXPECT().Show(gomock.Any(), testHead, app.Path+"/hydrator.metadata").Return(nil, errors.New("missing"))
		git.EXPECT().Show(gomock.Any(), testHead, "hydrator.metadata").Return([]byte("not json"), nil)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(reviewResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: app.NextBranch, Base: app.SyncBranch}).
			Return(github.PullRequest{Number: 1, HeadSHA: testHead}, nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("existing PR with the same head and classification is not edited", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, reviewResult)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		expectMetadata(git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(reviewResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).
			Return(&github.PullRequest{Number: 4, Title: text.Title, Body: text.Body, HeadSHA: testHead}, nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("existing PR with a different head is edited", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, reviewResult)
		stale := Describe(Description{App: app.Name, Repository: testRepo, DrySHA: testDry, Subject: "old", Head: movedSHA, Base: testBase, Result: reviewResult})
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		expectMetadata(git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(reviewResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).
			Return(&github.PullRequest{Number: 4, Title: stale.Title, Body: stale.Body, HeadSHA: movedSHA}, nil)
		forge.EXPECT().UpdatePR(gomock.Any(), 4, text.Title, text.Body).Return(nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("auto result merges pinned to the head and sleeps the merge interval", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, autoResult)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 2)
		expectDiverged(git)
		expectMetadata(git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(autoResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: app.NextBranch, Base: app.SyncBranch}).
			Return(github.PullRequest{Number: 8, Title: text.Title, Body: text.Body, HeadSHA: testHead}, nil)
		forge.EXPECT().GetPR(gomock.Any(), 8).Return(github.PullRequest{Number: 8, HeadSHA: testHead}, nil)
		forge.EXPECT().MergePR(gomock.Any(), 8, testHead).Return(nil)
		sleeper.EXPECT().Sleep(gomock.Any(), 30*time.Second).Return(nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("auto result does not merge when the PR head moved", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, autoResult)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 2)
		expectDiverged(git)
		expectMetadata(git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(autoResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).
			Return(&github.PullRequest{Number: 8, Title: text.Title, Body: text.Body, HeadSHA: testHead}, nil)
		forge.EXPECT().GetPR(gomock.Any(), 8).Return(github.PullRequest{Number: 8, HeadSHA: movedSHA}, nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("auto result does not merge when the sync branch moved", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, autoResult)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		git.EXPECT().Fetch(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil).Times(2)
		git.EXPECT().ResolveRemote(gomock.Any(), app.NextBranch).Return(testHead, nil).Times(2)
		git.EXPECT().ResolveRemote(gomock.Any(), app.SyncBranch).Return(testBase, nil)
		git.EXPECT().ResolveRemote(gomock.Any(), app.SyncBranch).Return(movedSHA, nil)
		expectDiverged(git)
		expectMetadata(git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(autoResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).
			Return(&github.PullRequest{Number: 8, Title: text.Title, Body: text.Body, HeadSHA: testHead}, nil)
		forge.EXPECT().GetPR(gomock.Any(), 8).Return(github.PullRequest{Number: 8, HeadSHA: testHead}, nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("dry run changes nothing", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(autoResult)
		dry := config
		dry.DryRun = true
		r := NewReconciler(dry, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("one failing app does not stop the others and Run returns an error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		broken := appNamed("broken")
		healthy := appNamed("blog-dev")
		text := expectedText(healthy, reviewResult)
		expectBranches(git, broken.SyncBranch, broken.NextBranch, healthy.SyncBranch, healthy.NextBranch)
		git.EXPECT().Fetch(gomock.Any(), broken.NextBranch, broken.SyncBranch).Return(errors.New("network"))
		expectResolved(git, healthy, 1)
		expectDiverged(git)
		expectMetadata(git, healthy)
		classifier.EXPECT().Classify(gomock.Any(), healthy, testBase, testHead).Return(reviewResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), healthy.NextBranch, healthy.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: healthy.NextBranch, Base: healthy.SyncBranch}).
			Return(github.PullRequest{Number: 1, HeadSHA: testHead}, nil)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{broken, healthy})

		assert.ErrorContains(t, err, "broken: fetch branches: network")
	})

	t.Run("fails when remote branches cannot be listed", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		git.EXPECT().ListRemoteBranches(gomock.Any(), "environments/").Return(nil, errors.New("offline")).Times(2)
		r := NewReconciler(config, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{appNamed("blog-dev")})

		assert.ErrorContains(t, err, "list remote branches: offline")
	})

	t.Run("waits before each pass with a non zero delay", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		expectBranches(git)
		gomock.InOrder(
			sleeper.EXPECT().Sleep(gomock.Any(), 30*time.Second).Return(nil),
			sleeper.EXPECT().Sleep(gomock.Any(), 60*time.Second).Return(nil),
		)
		passes := config
		passes.Passes = []time.Duration{30 * time.Second, 0, 60 * time.Second}
		r := NewReconciler(passes, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), nil)

		assert.NoError(t, err)
	})

	t.Run("stops when waiting for a pass fails", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		sleeper.EXPECT().Sleep(gomock.Any(), 30*time.Second).Return(errors.New("canceled"))
		passes := config
		passes.Passes = []time.Duration{30 * time.Second}
		r := NewReconciler(passes, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), nil)

		assert.ErrorContains(t, err, "canceled")
	})

	t.Run("reports stale branches to the step summary and never deletes", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		summary := filepath.Join(t.TempDir(), "summary.md")
		expectBranches(git, app.SyncBranch, "environments/gone", "environments/gone-next")
		withSummary := config
		withSummary.SummaryPath = summary
		r := NewReconciler(withSummary, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		require.NoError(t, err)
		got, err := os.ReadFile(summary)
		require.NoError(t, err)
		want := "### Stale environments/ branches\n\n- `environments/gone`\n- `environments/gone-next`\n"
		assert.Equal(t, want, string(got))
	})

	t.Run("does not write a summary when nothing is stale", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		summary := filepath.Join(t.TempDir(), "summary.md")
		expectBranches(git, app.SyncBranch)
		withSummary := config
		withSummary.SummaryPath = summary
		r := NewReconciler(withSummary, discardLogger(), git, forge, classifier, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		require.NoError(t, err)
		_, statErr := os.Stat(summary)
		assert.True(t, os.IsNotExist(statErr))
	})
}
