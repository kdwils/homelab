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
		expectMetadata(t, git, app)
		r := NewReconciler(testConfig(t, nil), discardLogger(), git, mocks.NewMockForge(ctrl), mocks.NewMockClassifier(ctrl), mocks.NewMockPullRequestDescriber(ctrl), newTestStale(t), mocks.NewMockSleeper(ctrl))

		drySHA, subject := r.metadata(t.Context(), app, testHead)

		assert.Equal(t, testDry, drySHA)
		assert.Equal(t, "bump blog", subject)
	})

	t.Run("returns empty values when metadata is missing or invalid", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		git := mocks.NewMockGit(ctrl)
		app := appNamed("blog-dev")
		git.EXPECT().Show(gomock.Any(), testHead, app.Path+"/hydrator.metadata").Return(nil, errors.New("missing"))
		git.EXPECT().Show(gomock.Any(), testHead, "hydrator.metadata").Return(fixture(t, "hydrator-metadata-malformed.json"), nil)
		r := NewReconciler(testConfig(t, nil), discardLogger(), git, mocks.NewMockForge(ctrl), mocks.NewMockClassifier(ctrl), mocks.NewMockPullRequestDescriber(ctrl), newTestStale(t), mocks.NewMockSleeper(ctrl))

		drySHA, subject := r.metadata(t.Context(), app, testHead)

		assert.Equal(t, "", drySHA)
		assert.Equal(t, "", subject)
	})
}
