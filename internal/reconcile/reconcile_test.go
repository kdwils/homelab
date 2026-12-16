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
	"github.com/kdwils/homelab/internal/config"
	"github.com/kdwils/homelab/internal/github"
	"github.com/kdwils/homelab/internal/pullrequest"
	"github.com/kdwils/homelab/internal/reconcile/mocks"
)

const testRepo = "kdwils/homelab"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return data
}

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

const realConfigPath = "../../homelabctl.yaml"

func testConfig(t *testing.T, mutate func(*config.Config)) config.Config {
	t.Helper()
	cfg, err := config.New(config.GetViper(realConfigPath))
	require.NoError(t, err)
	cfg.GitHub.Repository = testRepo
	if mutate != nil {
		mutate(&cfg)
	}
	return cfg
}

func newTestStale(t *testing.T) *apps.Discoverer {
	t.Helper()
	cfg := testConfig(t, nil)
	return apps.NewDiscoverer(cfg.Apps, cfg.Hydrator)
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

func expectMetadata(t *testing.T, git *mocks.MockGit, app apps.App) {
	git.EXPECT().Show(gomock.Any(), testHead, app.Path+"/hydrator.metadata").Return(fixture(t, "hydrator-metadata-dry-sha.json"), nil)
	git.EXPECT().Show(gomock.Any(), testHead, "hydrator.metadata").Return(fixture(t, "hydrator-metadata-subject.json"), nil)
}

func expectedDescription(app apps.App, result classify.Result) pullrequest.Description {
	return pullrequest.Description{
		App:         app.Name,
		Repository:  testRepo,
		ChartLabel:  "helm.sh/chart",
		MergeMethod: "squash",
		DrySHA:      testDry,
		Subject:     "bump blog",
		Head:        testHead,
		Base:        testBase,
		Result:      result,
	}
}

func expectedText(app apps.App, result classify.Result) pullrequest.Text {
	return pullrequest.Text{Title: "title " + app.Name + " " + result.String(), Body: "body " + app.Name + " " + result.String()}
}

func TestNewReconciler(t *testing.T) {
	t.Run("wires the dependencies", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		logger := discardLogger()
		stale := mocks.NewMockStaleFinder(ctrl)
		cfg := testConfig(t, nil)

		got := NewReconciler(cfg, logger, git, forge, classifier, describer, stale, sleeper)

		want := &Reconciler{config: cfg, logger: logger, git: git, forge: forge, classifier: classifier, describer: describer, stale: stale, sleeper: sleeper}
		assert.Equal(t, want, got)
	})
}

func TestReconciler_Run(t *testing.T) {
	cfg := testConfig(t, func(c *config.Config) { c.Reconcile.Passes = []time.Duration{0} })

	t.Run("skips an app without a next branch", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.SyncBranch)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("skips an app whose sync branch does not exist yet", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.NextBranch)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("skips an app whose trees are identical", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		git.EXPECT().SameTree(gomock.Any(), testBase, testHead).Return(true, nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("skips an app whose head is an ancestor of base", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		git.EXPECT().SameTree(gomock.Any(), testBase, testHead).Return(false, nil)
		git.EXPECT().IsAncestor(gomock.Any(), testHead, testBase).Return(true, nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("fails when resolved revisions are not shas", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.SyncBranch, app.NextBranch)
		git.EXPECT().Fetch(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil)
		git.EXPECT().ResolveRemote(gomock.Any(), app.NextBranch).Return("main", nil)
		git.EXPECT().ResolveRemote(gomock.Any(), app.SyncBranch).Return(testBase, nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.Error(t, err)
	})

	t.Run("review result creates a PR and never merges", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, reviewResult)
		describer.EXPECT().Describe(expectedDescription(app, reviewResult)).Return(text, nil)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		expectMetadata(t, git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(reviewResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: app.NextBranch, Base: app.SyncBranch}).
			Return(github.PullRequest{Number: 1, Title: text.Title, Body: text.Body, HeadSHA: testHead}, nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("classifier failure reason is reviewed and never merged", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		failed := classify.Result{Reason: "list changed files: boom"}
		text := expectedText(app, failed)
		describer.EXPECT().Describe(expectedDescription(app, failed)).Return(text, nil)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		expectMetadata(t, git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(failed)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: app.NextBranch, Base: app.SyncBranch}).
			Return(github.PullRequest{Number: 1, HeadSHA: testHead}, nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("tolerates missing hydrator metadata", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		missing := expectedDescription(app, reviewResult)
		missing.DrySHA = ""
		missing.Subject = ""
		text := expectedText(app, reviewResult)
		describer.EXPECT().Describe(missing).Return(text, nil)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		git.EXPECT().Show(gomock.Any(), testHead, app.Path+"/hydrator.metadata").Return(nil, errors.New("missing"))
		git.EXPECT().Show(gomock.Any(), testHead, "hydrator.metadata").Return(fixture(t, "hydrator-metadata-not-json.txt"), nil)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(reviewResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: app.NextBranch, Base: app.SyncBranch}).
			Return(github.PullRequest{Number: 1, HeadSHA: testHead}, nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("existing PR with the same head and classification is not edited", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, reviewResult)
		describer.EXPECT().Describe(expectedDescription(app, reviewResult)).Return(text, nil)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		expectMetadata(t, git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(reviewResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).
			Return(&github.PullRequest{Number: 4, Title: text.Title, Body: text.Body, HeadSHA: testHead}, nil)
		describer.EXPECT().UpToDate(text.Body, expectedDescription(app, reviewResult)).Return(true, nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("existing PR with a different head is edited", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, reviewResult)
		describer.EXPECT().Describe(expectedDescription(app, reviewResult)).Return(text, nil)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		expectMetadata(t, git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(reviewResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).
			Return(&github.PullRequest{Number: 4, Title: "old title", Body: "old body", HeadSHA: movedSHA}, nil)
		describer.EXPECT().UpToDate("old body", expectedDescription(app, reviewResult)).Return(false, nil)
		forge.EXPECT().UpdatePR(gomock.Any(), 4, text.Title, text.Body).Return(nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("auto result merges pinned to the head and sleeps the merge interval", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, autoResult)
		describer.EXPECT().Describe(expectedDescription(app, autoResult)).Return(text, nil)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 2)
		expectDiverged(git)
		expectMetadata(t, git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(autoResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: app.NextBranch, Base: app.SyncBranch}).
			Return(github.PullRequest{Number: 8, Title: text.Title, Body: text.Body, HeadSHA: testHead}, nil)
		forge.EXPECT().GetPR(gomock.Any(), 8).Return(github.PullRequest{Number: 8, HeadSHA: testHead}, nil)
		forge.EXPECT().MergePR(gomock.Any(), 8, testHead).Return(nil)
		sleeper.EXPECT().Sleep(gomock.Any(), 30*time.Second).Return(nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("auto result does not merge when the PR head moved", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, autoResult)
		describer.EXPECT().Describe(expectedDescription(app, autoResult)).Return(text, nil)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 2)
		expectDiverged(git)
		expectMetadata(t, git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(autoResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).
			Return(&github.PullRequest{Number: 8, Title: text.Title, Body: text.Body, HeadSHA: testHead}, nil)
		describer.EXPECT().UpToDate(text.Body, expectedDescription(app, autoResult)).Return(true, nil)
		forge.EXPECT().GetPR(gomock.Any(), 8).Return(github.PullRequest{Number: 8, HeadSHA: movedSHA}, nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("auto result does not merge when the sync branch moved", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		text := expectedText(app, autoResult)
		describer.EXPECT().Describe(expectedDescription(app, autoResult)).Return(text, nil)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		git.EXPECT().Fetch(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil).Times(2)
		git.EXPECT().ResolveRemote(gomock.Any(), app.NextBranch).Return(testHead, nil).Times(2)
		git.EXPECT().ResolveRemote(gomock.Any(), app.SyncBranch).Return(testBase, nil)
		git.EXPECT().ResolveRemote(gomock.Any(), app.SyncBranch).Return(movedSHA, nil)
		expectDiverged(git)
		expectMetadata(t, git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(autoResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).
			Return(&github.PullRequest{Number: 8, Title: text.Title, Body: text.Body, HeadSHA: testHead}, nil)
		describer.EXPECT().UpToDate(text.Body, expectedDescription(app, autoResult)).Return(true, nil)
		forge.EXPECT().GetPR(gomock.Any(), 8).Return(github.PullRequest{Number: 8, HeadSHA: testHead}, nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("dry run changes nothing", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(autoResult)
		dry := cfg
		dry.Reconcile.DryRun = true
		r := NewReconciler(dry, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("one failing app does not stop the others and Run returns an error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		broken := appNamed("broken")
		healthy := appNamed("blog-dev")
		text := expectedText(healthy, reviewResult)
		describer.EXPECT().Describe(expectedDescription(healthy, reviewResult)).Return(text, nil)
		expectBranches(git, broken.SyncBranch, broken.NextBranch, healthy.SyncBranch, healthy.NextBranch)
		git.EXPECT().Fetch(gomock.Any(), broken.NextBranch, broken.SyncBranch).Return(errors.New("network"))
		expectResolved(git, healthy, 1)
		expectDiverged(git)
		expectMetadata(t, git, healthy)
		classifier.EXPECT().Classify(gomock.Any(), healthy, testBase, testHead).Return(reviewResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), healthy.NextBranch, healthy.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: healthy.NextBranch, Base: healthy.SyncBranch}).
			Return(github.PullRequest{Number: 1, HeadSHA: testHead}, nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{broken, healthy})

		assert.ErrorContains(t, err, "broken: fetch branches: network")
	})

	t.Run("fails when remote branches cannot be listed", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		git.EXPECT().ListRemoteBranches(gomock.Any(), "environments/").Return(nil, errors.New("offline")).Times(2)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{appNamed("blog-dev")})

		assert.ErrorContains(t, err, "list remote branches: offline")
	})

	t.Run("waits before each pass with a non zero delay", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		expectBranches(git)
		gomock.InOrder(
			sleeper.EXPECT().Sleep(gomock.Any(), 30*time.Second).Return(nil),
			sleeper.EXPECT().Sleep(gomock.Any(), 60*time.Second).Return(nil),
		)
		passes := cfg
		passes.Reconcile.Passes = []time.Duration{30 * time.Second, 0, 60 * time.Second}
		r := NewReconciler(passes, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), nil)

		assert.NoError(t, err)
	})

	t.Run("stops when waiting for a pass fails", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		sleeper.EXPECT().Sleep(gomock.Any(), 30*time.Second).Return(errors.New("canceled"))
		passes := cfg
		passes.Reconcile.Passes = []time.Duration{30 * time.Second}
		r := NewReconciler(passes, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), nil)

		assert.ErrorContains(t, err, "canceled")
	})

	t.Run("reports stale branches to the step summary and never deletes", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		summary := filepath.Join(t.TempDir(), "summary.md")
		expectBranches(git, app.SyncBranch, "environments/gone", "environments/gone-next")
		withSummary := cfg
		withSummary.GitHub.StepSummary = summary
		r := NewReconciler(withSummary, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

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
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		app := appNamed("blog-dev")
		summary := filepath.Join(t.TempDir(), "summary.md")
		expectBranches(git, app.SyncBranch)
		withSummary := cfg
		withSummary.GitHub.StepSummary = summary
		r := NewReconciler(withSummary, discardLogger(), git, forge, classifier, describer, newTestStale(t), sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		require.NoError(t, err)
		_, statErr := os.Stat(summary)
		assert.True(t, os.IsNotExist(statErr))
	})
}

func TestReconciler_Run_describer(t *testing.T) {
	t.Run("a describe error fails the app and changes no PR", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		app := appNamed("blog-dev")
		cfg := testConfig(t, func(c *config.Config) { c.Reconcile.Passes = []time.Duration{0} })
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		expectMetadata(t, git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(reviewResult)
		describer.EXPECT().Describe(expectedDescription(app, reviewResult)).Return(pullrequest.Text{}, errors.New("bad template"))
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), mocks.NewMockSleeper(ctrl))

		err := r.Run(t.Context(), []apps.App{app})

		assert.ErrorContains(t, err, "blog-dev: describe PR: bad template")
	})

	t.Run("an up-to-date check error fails the app and changes no PR", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		app := appNamed("blog-dev")
		cfg := testConfig(t, func(c *config.Config) { c.Reconcile.Passes = []time.Duration{0} })
		text := expectedText(app, reviewResult)
		expectBranches(git, app.SyncBranch, app.NextBranch)
		expectResolved(git, app, 1)
		expectDiverged(git)
		expectMetadata(t, git, app)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(reviewResult)
		describer.EXPECT().Describe(expectedDescription(app, reviewResult)).Return(text, nil)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).Return(&github.PullRequest{Number: 4, Body: "b"}, nil)
		describer.EXPECT().UpToDate("b", expectedDescription(app, reviewResult)).Return(false, errors.New("bad marker"))
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, newTestStale(t), mocks.NewMockSleeper(ctrl))

		err := r.Run(t.Context(), []apps.App{app})

		assert.ErrorContains(t, err, "blog-dev: check PR body: bad marker")
	})
}

func TestReconciler_Run_config(t *testing.T) {
	t.Run("lists branches with the configured prefix and describes the PR with the configured label and merge method", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		forge := mocks.NewMockForge(ctrl)
		classifier := mocks.NewMockClassifier(ctrl)
		describer := mocks.NewMockPullRequestDescriber(ctrl)
		sleeper := mocks.NewMockSleeper(ctrl)
		stale := mocks.NewMockStaleFinder(ctrl)
		cfg := testConfig(t, func(c *config.Config) {
			c.Reconcile.Passes = []time.Duration{0}
			c.Reconcile.MergeInterval = 5 * time.Second
			c.Reconcile.MergeMethod = "rebase"
			c.Classify.ChartLabel = "chart.example/name"
			c.Hydrator.BranchPrefix = "hydrated/"
			c.Hydrator.MetadataFile = "meta.json"
		})
		app := apps.App{Name: "blog-dev", SyncBranch: "hydrated/blog-dev", NextBranch: "hydrated/blog-dev-next", Path: "blog-dev", PatternA: true, Alias: "blog"}
		want := expectedDescription(app, autoResult)
		want.ChartLabel = "chart.example/name"
		want.MergeMethod = "rebase"
		text := expectedText(app, autoResult)
		describer.EXPECT().Describe(want).Return(text, nil)
		git.EXPECT().ListRemoteBranches(gomock.Any(), "hydrated/").Return([]string{app.SyncBranch, app.NextBranch}, nil).Times(2)
		expectResolved(git, app, 2)
		expectDiverged(git)
		git.EXPECT().Show(gomock.Any(), testHead, "blog-dev/meta.json").Return(fixture(t, "hydrator-metadata-dry-sha.json"), nil)
		git.EXPECT().Show(gomock.Any(), testHead, "meta.json").Return(fixture(t, "hydrator-metadata-subject.json"), nil)
		classifier.EXPECT().Classify(gomock.Any(), app, testBase, testHead).Return(autoResult)
		forge.EXPECT().FindOpenPR(gomock.Any(), app.NextBranch, app.SyncBranch).Return(nil, nil)
		forge.EXPECT().CreatePR(gomock.Any(), github.NewPullRequest{Title: text.Title, Body: text.Body, Head: app.NextBranch, Base: app.SyncBranch}).
			Return(github.PullRequest{Number: 8, HeadSHA: testHead}, nil)
		forge.EXPECT().GetPR(gomock.Any(), 8).Return(github.PullRequest{Number: 8, HeadSHA: testHead}, nil)
		forge.EXPECT().MergePR(gomock.Any(), 8, testHead).Return(nil)
		sleeper.EXPECT().Sleep(gomock.Any(), 5*time.Second).Return(nil)
		stale.EXPECT().Stale([]apps.App{app}, []string{app.SyncBranch, app.NextBranch}).Return(nil)
		r := NewReconciler(cfg, discardLogger(), git, forge, classifier, describer, stale, sleeper)

		err := r.Run(t.Context(), []apps.App{app})

		assert.NoError(t, err)
	})

	t.Run("names the configured prefix in the stale summary", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		stale := mocks.NewMockStaleFinder(ctrl)
		summary := filepath.Join(t.TempDir(), "summary.md")
		cfg := testConfig(t, func(c *config.Config) {
			c.Reconcile.Passes = nil
			c.Hydrator.BranchPrefix = "hydrated/"
			c.GitHub.StepSummary = summary
		})
		git.EXPECT().ListRemoteBranches(gomock.Any(), "hydrated/").Return([]string{"hydrated/gone"}, nil)
		stale.EXPECT().Stale(gomock.Any(), []string{"hydrated/gone"}).Return([]string{"hydrated/gone"})
		r := NewReconciler(cfg, discardLogger(), git, mocks.NewMockForge(ctrl), mocks.NewMockClassifier(ctrl), mocks.NewMockPullRequestDescriber(ctrl), stale, mocks.NewMockSleeper(ctrl))

		err := r.Run(t.Context(), nil)

		require.NoError(t, err)
		got, err := os.ReadFile(summary)
		require.NoError(t, err)
		assert.Equal(t, "### Stale hydrated/ branches\n\n- `hydrated/gone`\n", string(got))
	})
}
