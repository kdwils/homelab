package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/kdwils/homelab/internal/config"
)

func NewRootCmd() *cobra.Command {
	var cfgFile string
	cfg := &config.Config{}
	root := &cobra.Command{
		Use:           "homelabctl",
		Short:         "Helpers for the Source Hydrator pull request automation",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			v := config.GetViper(cfgFile)
			if err := config.BindFlags(v, cmd.Flags()); err != nil {
				return err
			}
			loaded, err := config.New(v)
			if err != nil {
				return err
			}
			*cfg = loaded
			return nil
		},
	}
	root.PersistentFlags().StringVar(&cfgFile, "config", "homelabctl.yaml", "config file (yaml or json)")
	root.PersistentFlags().String("root", "", "repository root")
	root.AddCommand(newAppsCmd(cfg), newClassifyCmd(cfg), newReconcileCmd(cfg))
	return root
}

func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := NewRootCmd().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		stop()
		os.Exit(1)
	}
}
