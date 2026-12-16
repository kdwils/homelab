package reconcile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/kdwils/homelab/internal/apps"
	"github.com/kdwils/homelab/internal/classify"
	"github.com/kdwils/homelab/internal/github"
)

const environmentsPrefix = "environments/"

var shaRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

//go:generate mockgen -destination=mocks/mock_git.go -package=mocks github.com/kdwils/homelab/internal/reconcile Git
type Git interface {
	Fetch(ctx context.Context, branches ...string) error
	ResolveRemote(ctx context.Context, branch string) (string, error)
	SameTree(ctx context.Context, a, b string) (bool, error)
	IsAncestor(ctx context.Context, ancestor, descendant string) (bool, error)
	Show(ctx context.Context, rev, path string) ([]byte, error)
	ListRemoteBranches(ctx context.Context, prefix string) ([]string, error)
}

//go:generate mockgen -destination=mocks/mock_forge.go -package=mocks github.com/kdwils/homelab/internal/reconcile Forge
type Forge interface {
	FindOpenPR(ctx context.Context, head, base string) (*github.PullRequest, error)
	CreatePR(ctx context.Context, in github.NewPullRequest) (github.PullRequest, error)
	UpdatePR(ctx context.Context, number int, title, body string) error
	GetPR(ctx context.Context, number int) (github.PullRequest, error)
	MergePR(ctx context.Context, number int, sha string) error
}

//go:generate mockgen -destination=mocks/mock_classifier.go -package=mocks github.com/kdwils/homelab/internal/reconcile Classifier
type Classifier interface {
	Classify(ctx context.Context, app apps.App, base, head string) classify.Result
}

//go:generate mockgen -destination=mocks/mock_sleeper.go -package=mocks github.com/kdwils/homelab/internal/reconcile Sleeper
type Sleeper interface {
	Sleep(ctx context.Context, d time.Duration) error
}

type Config struct {
	Repository    string
	DryRun        bool
	MergeInterval time.Duration
	Passes        []time.Duration
	SummaryPath   string
}

type Reconciler struct {
	config     Config
	logger     *slog.Logger
	git        Git
	forge      Forge
	classifier Classifier
	sleeper    Sleeper
}

type revisions struct {
	head string
	base string
}

func NewReconciler(config Config, logger *slog.Logger, git Git, forge Forge, classifier Classifier, sleeper Sleeper) *Reconciler {
	return &Reconciler{
		config:     config,
		logger:     logger,
		git:        git,
		forge:      forge,
		classifier: classifier,
		sleeper:    sleeper,
	}
}

func (r *Reconciler) Run(ctx context.Context, list []apps.App) error {
	var errs []error
	for _, delay := range r.config.Passes {
		if err := r.wait(ctx, delay); err != nil {
			return errors.Join(append(errs, err)...)
		}
		errs = append(errs, r.pass(ctx, list)...)
	}
	if err := r.reportStale(ctx, list); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (r *Reconciler) wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	return r.sleeper.Sleep(ctx, d)
}

func (r *Reconciler) pass(ctx context.Context, list []apps.App) []error {
	branches, err := r.git.ListRemoteBranches(ctx, environmentsPrefix)
	if err != nil {
		r.logger.Error("cannot list remote branches", "error", err)
		return []error{fmt.Errorf("list remote branches: %w", err)}
	}
	exists := make(map[string]bool, len(branches))
	for _, b := range branches {
		exists[b] = true
	}
	var errs []error
	for _, app := range list {
		if err := r.reconcileApp(ctx, app, exists); err != nil {
			r.logger.Error("application failed", "app", app.Name, "error", err)
			errs = append(errs, fmt.Errorf("%s: %w", app.Name, err))
		}
	}
	return errs
}

func (r *Reconciler) reconcileApp(ctx context.Context, app apps.App, exists map[string]bool) error {
	if !exists[app.NextBranch] {
		return nil
	}
	if !exists[app.SyncBranch] {
		r.logger.Info("sync branch does not exist yet", "app", app.Name, "branch", app.SyncBranch)
		return nil
	}
	revs, err := r.resolve(ctx, app)
	if err != nil {
		return err
	}
	skip, err := r.nothingToDo(ctx, app, revs)
	if err != nil || skip {
		return err
	}
	result := r.classifier.Classify(ctx, app, revs.base, revs.head)
	r.logger.Info("classified", "app", app.Name, "result", result.String())
	if r.config.DryRun {
		r.logger.Info("dry run, no PR changes", "app", app.Name)
		return nil
	}
	pr, err := r.ensurePR(ctx, app, revs, result)
	if err != nil || !result.Auto {
		return err
	}
	return r.autoMerge(ctx, app, pr, revs)
}

func (r *Reconciler) resolve(ctx context.Context, app apps.App) (revisions, error) {
	if err := r.git.Fetch(ctx, app.NextBranch, app.SyncBranch); err != nil {
		return revisions{}, fmt.Errorf("fetch branches: %w", err)
	}
	head, err := r.git.ResolveRemote(ctx, app.NextBranch)
	if err != nil {
		return revisions{}, fmt.Errorf("resolve %s: %w", app.NextBranch, err)
	}
	base, err := r.git.ResolveRemote(ctx, app.SyncBranch)
	if err != nil {
		return revisions{}, fmt.Errorf("resolve %s: %w", app.SyncBranch, err)
	}
	if !shaRE.MatchString(head) || !shaRE.MatchString(base) {
		return revisions{}, fmt.Errorf("resolved revisions are not commit shas (head %q, base %q)", head, base)
	}
	return revisions{head: head, base: base}, nil
}

func (r *Reconciler) nothingToDo(ctx context.Context, app apps.App, revs revisions) (bool, error) {
	same, err := r.git.SameTree(ctx, revs.base, revs.head)
	if err != nil {
		return false, fmt.Errorf("compare trees: %w", err)
	}
	if same {
		r.logger.Info("no difference between branches", "app", app.Name, "next", app.NextBranch, "sync", app.SyncBranch)
		return true, nil
	}
	contained, err := r.git.IsAncestor(ctx, revs.head, revs.base)
	if err != nil {
		return false, fmt.Errorf("check ancestry: %w", err)
	}
	if contained {
		r.logger.Info("next branch already contained in sync branch", "app", app.Name)
	}
	return contained, nil
}

func (r *Reconciler) ensurePR(ctx context.Context, app apps.App, revs revisions, result classify.Result) (github.PullRequest, error) {
	text := r.describe(ctx, app, revs, result)
	existing, err := r.forge.FindOpenPR(ctx, app.NextBranch, app.SyncBranch)
	if err != nil {
		return github.PullRequest{}, err
	}
	if existing == nil {
		return r.createPR(ctx, app, text)
	}
	if upToDate(existing.Body, revs.head, result) {
		return *existing, nil
	}
	if err := r.forge.UpdatePR(ctx, existing.Number, text.Title, text.Body); err != nil {
		return github.PullRequest{}, err
	}
	r.logger.Info("updated PR", "app", app.Name, "number", existing.Number)
	return *existing, nil
}

func (r *Reconciler) createPR(ctx context.Context, app apps.App, text PullRequestText) (github.PullRequest, error) {
	pr, err := r.forge.CreatePR(ctx, github.NewPullRequest{
		Title: text.Title,
		Body:  text.Body,
		Head:  app.NextBranch,
		Base:  app.SyncBranch,
	})
	if err != nil {
		return github.PullRequest{}, err
	}
	r.logger.Info("created PR", "app", app.Name, "number", pr.Number)
	return pr, nil
}

func (r *Reconciler) describe(ctx context.Context, app apps.App, revs revisions, result classify.Result) PullRequestText {
	drySHA, subject := r.metadata(ctx, app, revs.head)
	return Describe(Description{
		App:        app.Name,
		Repository: r.config.Repository,
		DrySHA:     drySHA,
		Subject:    subject,
		Head:       revs.head,
		Base:       revs.base,
		Result:     result,
	})
}

func (r *Reconciler) autoMerge(ctx context.Context, app apps.App, pr github.PullRequest, revs revisions) error {
	current, err := r.resolve(ctx, app)
	if err != nil {
		return err
	}
	live, err := r.forge.GetPR(ctx, pr.Number)
	if err != nil {
		return err
	}
	if live.HeadSHA != revs.head || current.base != revs.base {
		r.logger.Info("PR moved since classification; leaving it for the next pass", "app", app.Name, "number", pr.Number)
		return nil
	}
	if err := r.forge.MergePR(ctx, pr.Number, revs.head); err != nil {
		return err
	}
	r.logger.Info("merged PR", "app", app.Name, "number", pr.Number)
	return r.wait(ctx, r.config.MergeInterval)
}

func (r *Reconciler) reportStale(ctx context.Context, list []apps.App) error {
	branches, err := r.git.ListRemoteBranches(ctx, environmentsPrefix)
	if err != nil {
		return fmt.Errorf("list remote branches: %w", err)
	}
	stale := apps.Stale(list, branches)
	if len(stale) == 0 {
		return nil
	}
	r.logger.Info("environments/ branches no Application owns (delete manually if the app is gone)", "branches", stale)
	return r.writeSummary(stale)
}

func (r *Reconciler) writeSummary(stale []string) error {
	if r.config.SummaryPath == "" {
		return nil
	}
	var b strings.Builder
	b.WriteString("### Stale environments/ branches\n\n")
	for _, s := range stale {
		fmt.Fprintf(&b, "- `%s`\n", s)
	}
	f, err := os.OpenFile(r.config.SummaryPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open summary: %w", err)
	}
	defer f.Close()
	if _, err := f.WriteString(b.String()); err != nil {
		return fmt.Errorf("write summary: %w", err)
	}
	return nil
}
