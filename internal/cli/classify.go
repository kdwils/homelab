package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/kdwils/homelab/internal/apps"
	"github.com/kdwils/homelab/internal/classify"
	"github.com/kdwils/homelab/internal/git"
)

func newClassifyCmd() *cobra.Command {
	var app, base, head string
	cmd := &cobra.Command{
		Use:   "classify",
		Short: "Print auto or review: <reason> for a hydrated PR, given its base and head commits",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := cmd.Flags().GetString("root")
			if err != nil {
				return err
			}
			found, err := apps.Lookup(root, app)
			if err != nil {
				return err
			}
			classifier := classify.NewClassifier(git.NewClient(root))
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
