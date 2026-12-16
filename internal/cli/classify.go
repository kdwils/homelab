package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/kdwils/homelab/internal/apps"
	"github.com/kdwils/homelab/internal/classify"
	"github.com/kdwils/homelab/internal/config"
	"github.com/kdwils/homelab/internal/git"
)

func newClassifyCmd(cfg *config.Config) *cobra.Command {
	var app, base, head string
	cmd := &cobra.Command{
		Use:   "classify",
		Short: "Print auto or review: <reason> for a hydrated PR, given its base and head commits",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			found, err := apps.NewDiscoverer(cfg.Apps, cfg.Hydrator).Lookup(cfg.Root, app)
			if err != nil {
				return err
			}
			classifier, err := classify.NewClassifier(git.NewClient(cfg.Root), cfg.Classify, cfg.Hydrator)
			if err != nil {
				return err
			}
			result := classifier.Classify(cmd.Context(), found, base, head)
			_, err = fmt.Fprintln(cmd.OutOrStdout(), result.String())
			return err
		},
	}
	cmd.Flags().StringVar(&app, "app", "", "Application name")
	cmd.Flags().StringVar(&base, "base", "", "base commit (sync branch head)")
	cmd.Flags().StringVar(&head, "head", "", "head commit (-next branch head)")
	_ = cmd.MarkFlagRequired("app")
	_ = cmd.MarkFlagRequired("base")
	_ = cmd.MarkFlagRequired("head")
	return cmd
}
