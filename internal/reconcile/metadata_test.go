package reconcile

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/kdwils/homelab/internal/reconcile/mocks"
)

func TestReconciler_metadata(t *testing.T) {
	t.Run("reads the dry sha and subject", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		app := appNamed("blog-dev")
		expectMetadata(git, app)
		r := NewReconciler(Config{}, discardLogger(), git, mocks.NewMockForge(ctrl), mocks.NewMockClassifier(ctrl), mocks.NewMockSleeper(ctrl))

		drySHA, subject := r.metadata(t.Context(), app, testHead)

		assert.Equal(t, testDry, drySHA)
		assert.Equal(t, "bump blog", subject)
	})

	t.Run("falls back to unknown when metadata is missing or invalid", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		app := appNamed("blog-dev")
		git.EXPECT().Show(gomock.Any(), testHead, app.Path+"/hydrator.metadata").Return(nil, errors.New("missing"))
		git.EXPECT().Show(gomock.Any(), testHead, "hydrator.metadata").Return([]byte("{"), nil)
		r := NewReconciler(Config{}, discardLogger(), git, mocks.NewMockForge(ctrl), mocks.NewMockClassifier(ctrl), mocks.NewMockSleeper(ctrl))

		drySHA, subject := r.metadata(t.Context(), app, testHead)

		assert.Equal(t, "unknown", drySHA)
		assert.Equal(t, "unknown", subject)
	})
}
