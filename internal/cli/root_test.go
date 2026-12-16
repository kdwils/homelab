package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewRootCmd(t *testing.T) {
	t.Run("registers the three subcommands", func(t *testing.T) {
		root := NewRootCmd()

		var got []string
		for _, c := range root.Commands() {
			got = append(got, c.Name())
		}

		assert.ElementsMatch(t, []string{"apps", "classify", "reconcile"}, got)
	})

	t.Run("reconcile exposes its flags", func(t *testing.T) {
		root := NewRootCmd()

		cmd, _, err := root.Find([]string{"reconcile"})

		assert.NoError(t, err)
		assert.Equal(t, "[30s,1m0s,1m30s]", cmd.Flags().Lookup("passes").DefValue)
	})
}
