package cli

import (
	"github.com/spf13/cobra"

	"github.com/kdwils/homelab/internal/apps"
)

func newAppsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "apps",
		Short: "Print the hydrator Applications as JSON",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := cmd.Flags().GetString("root")
			if err != nil {
				return err
			}
			list, err := apps.Discover(root)
			if err != nil {
				return err
			}
			return apps.WriteJSON(cmd.OutOrStdout(), list)
		},
	}
}
