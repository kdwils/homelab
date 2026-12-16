package cli

import (
	"errors"
	"log/slog"
	"os"
	"time"

	gogithub "github.com/google/go-github/v85/github"
	"github.com/spf13/cobra"

	"github.com/kdwils/homelab/internal/apps"
	"github.com/kdwils/homelab/internal/classify"
	"github.com/kdwils/homelab/internal/git"
	"github.com/kdwils/homelab/internal/github"
	"github.com/kdwils/homelab/internal/reconcile"
)

func newReconcileCmd() *cobra.Command {
	var dryRun bool
	var mergeInterval time.Duration
	var passes []time.Duration
	cmd := &cobra.Command{
		Use:   "reconcile",
		Short: "Create, update and auto-merge the pull requests of hydrated environment branches",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := cmd.Flags().GetString("root")
			if err != nil {
				return err
			}
			token := os.Getenv("GITHUB_TOKEN")
			if token == "" {
				return errors.New("GITHUB_TOKEN is required")
			}
			repository := os.Getenv("GITHUB_REPOSITORY")
			forge, err := github.NewClient(gogithub.NewClient(nil).WithAuthToken(token), repository)
			if err != nil {
				return err
			}
			list, err := apps.Discover(root)
			if err != nil {
				return err
			}
			gitClient := git.NewClient(root)
			config := reconcile.Config{
				Repository:    repository,
				DryRun:        dryRun,
				MergeInterval: mergeInterval,
				Passes:        passes,
				SummaryPath:   os.Getenv("GITHUB_STEP_SUMMARY"),
			}
			logger := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil))
			reconciler := reconcile.NewReconciler(config, logger, gitClient, forge, classify.NewClassifier(gitClient), reconcile.NewTimerSleeper())
			return reconciler.Run(cmd.Context(), list)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "classify only; do not create, edit or merge pull requests")
	cmd.Flags().DurationVar(&mergeInterval, "merge-interval", 30*time.Second, "time to wait after each auto-merge")
	cmd.Flags().DurationSliceVar(&passes, "passes", []time.Duration{30 * time.Second, 60 * time.Second, 90 * time.Second}, "delays before each reconcile pass")
	return cmd
}
