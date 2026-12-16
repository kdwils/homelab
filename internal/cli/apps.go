package cli

import (
	"github.com/spf13/cobra"

	"github.com/kdwils/homelab/internal/apps"
	"github.com/kdwils/homelab/internal/config"
)

func newAppsCmd(cfg *config.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "apps",
		Short: "Print the hydrator Applications as JSON",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			list, err := apps.NewDiscoverer(cfg.Apps, cfg.Hydrator).Discover(cfg.Root)
			if err != nil {
				return err
			}
			return apps.WriteJSON(cmd.OutOrStdout(), list)
		},
	}
}
