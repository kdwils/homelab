package cli

import (
	"log/slog"

	gogithub "github.com/google/go-github/v85/github"
	"github.com/spf13/cobra"

	"github.com/kdwils/homelab/internal/apps"
	"github.com/kdwils/homelab/internal/classify"
	"github.com/kdwils/homelab/internal/config"
	"github.com/kdwils/homelab/internal/git"
	"github.com/kdwils/homelab/internal/github"
	"github.com/kdwils/homelab/internal/reconcile"
)

func newReconcileCmd(cfg *config.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reconcile",
		Short: "Create, update and auto-merge the pull requests of hydrated environment branches",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cfg.ValidateReconcile(); err != nil {
				return err
			}
			forge, err := github.NewClient(gogithub.NewClient(nil).WithAuthToken(cfg.GitHub.Token), cfg.GitHub.Repository, cfg.Reconcile.MergeMethod)
			if err != nil {
				return err
			}
			discoverer := apps.NewDiscoverer(cfg.Apps, cfg.Hydrator)
			list, err := discoverer.Discover(cfg.Root)
			if err != nil {
				return err
			}
			gitClient := git.NewClient(cfg.Root)
			classifier, err := classify.NewClassifier(gitClient, cfg.Classify, cfg.Hydrator)
			if err != nil {
				return err
			}
			describer, err := reconcile.NewDescriber(cfg.Reconcile.PullRequest)
			if err != nil {
				return err
			}
			logger := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil))
			reconciler := reconcile.NewReconciler(*cfg, logger, gitClient, forge, classifier, describer, discoverer, reconcile.NewTimerSleeper())
			return reconciler.Run(cmd.Context(), list)
		},
	}
	cmd.Flags().Bool("dry-run", false, "classify only; do not create, edit or merge pull requests")
	cmd.Flags().Duration("merge-interval", 0, "time to wait after each auto-merge")
	cmd.Flags().DurationSlice("passes", nil, "delays before each reconcile pass")
	return cmd
}
