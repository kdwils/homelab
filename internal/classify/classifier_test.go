package classify

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/kdwils/homelab/internal/apps"
	"github.com/kdwils/homelab/internal/classify/mocks"
)

func blogApp() apps.App {
	return apps.App{
		Name:       "blog-dev",
		SyncBranch: "environments/blog-dev",
		NextBranch: "environments/blog-dev-next",
		Path:       "blog-dev",
		DryPath:    "charts/homelab",
		PatternA:   true,
		Alias:      "blog",
	}
}

var blogFiles = []string{
	"hydrator.metadata",
	"blog-dev/README.md",
	"blog-dev/hydrator.metadata",
	"blog-dev/manifest.yaml",
}

func TestNewClassifier(t *testing.T) {
	t.Run("builds a classifier around the reader", func(t *testing.T) {
		reader := mocks.NewMockReader(gomock.NewController(t))

		got := NewClassifier(reader)

		assert.Equal(t, &Classifier{reader: reader}, got)
	})
}

func TestClassifier_Classify(t *testing.T) {
	t.Run("label only bump is auto", func(t *testing.T) {
		reader := mocks.NewMockReader(gomock.NewController(t))
		reader.EXPECT().ChangedFiles(gomock.Any(), "base", "head").Return(blogFiles, nil)
		reader.EXPECT().Show(gomock.Any(), "head", "blog-dev/manifest.yaml").Return(fixture(t, "blog-dev-0.3.3-labels-only.yaml"), nil)
		reader.EXPECT().Exists(gomock.Any(), "base", "blog-dev/manifest.yaml").Return(true, nil)
		reader.EXPECT().Show(gomock.Any(), "base", "blog-dev/manifest.yaml").Return(fixture(t, "blog-dev-0.3.2.yaml"), nil)
		classifier := NewClassifier(reader)

		got := classifier.Classify(t.Context(), blogApp(), "base", "head")

		want := Result{Auto: true, Reason: "only helm.sh/chart label values changed (6)"}
		assert.Equal(t, want, got)
	})

	t.Run("first PR with no base manifest is reviewed", func(t *testing.T) {
		reader := mocks.NewMockReader(gomock.NewController(t))
		reader.EXPECT().ChangedFiles(gomock.Any(), "base", "head").Return(blogFiles, nil)
		reader.EXPECT().Show(gomock.Any(), "head", "blog-dev/manifest.yaml").Return(fixture(t, "blog-dev-0.3.3-labels-only.yaml"), nil)
		reader.EXPECT().Exists(gomock.Any(), "base", "blog-dev/manifest.yaml").Return(false, nil)
		classifier := NewClassifier(reader)

		got := classifier.Classify(t.Context(), blogApp(), "base", "head")

		want := Result{Auto: false, Reason: "base has no manifest (first PR for this app)"}
		assert.Equal(t, want, got)
	})

	t.Run("changed files error is reviewed", func(t *testing.T) {
		reader := mocks.NewMockReader(gomock.NewController(t))
		reader.EXPECT().ChangedFiles(gomock.Any(), "base", "head").Return(nil, errors.New("boom"))
		classifier := NewClassifier(reader)

		got := classifier.Classify(t.Context(), blogApp(), "base", "head")

		want := Result{Auto: false, Reason: "list changed files: boom"}
		assert.Equal(t, want, got)
	})

	t.Run("head manifest read error is reviewed", func(t *testing.T) {
		reader := mocks.NewMockReader(gomock.NewController(t))
		reader.EXPECT().ChangedFiles(gomock.Any(), "base", "head").Return(blogFiles, nil)
		reader.EXPECT().Show(gomock.Any(), "head", "blog-dev/manifest.yaml").Return(nil, errors.New("boom"))
		classifier := NewClassifier(reader)

		got := classifier.Classify(t.Context(), blogApp(), "base", "head")

		want := Result{Auto: false, Reason: "read head manifest: boom"}
		assert.Equal(t, want, got)
	})

	t.Run("base existence check error is reviewed", func(t *testing.T) {
		reader := mocks.NewMockReader(gomock.NewController(t))
		reader.EXPECT().ChangedFiles(gomock.Any(), "base", "head").Return(blogFiles, nil)
		reader.EXPECT().Show(gomock.Any(), "head", "blog-dev/manifest.yaml").Return([]byte("x"), nil)
		reader.EXPECT().Exists(gomock.Any(), "base", "blog-dev/manifest.yaml").Return(false, errors.New("boom"))
		classifier := NewClassifier(reader)

		got := classifier.Classify(t.Context(), blogApp(), "base", "head")

		want := Result{Auto: false, Reason: "check base manifest: boom"}
		assert.Equal(t, want, got)
	})

	t.Run("base manifest read error is reviewed", func(t *testing.T) {
		reader := mocks.NewMockReader(gomock.NewController(t))
		reader.EXPECT().ChangedFiles(gomock.Any(), "base", "head").Return(blogFiles, nil)
		reader.EXPECT().Show(gomock.Any(), "head", "blog-dev/manifest.yaml").Return([]byte("x"), nil)
		reader.EXPECT().Exists(gomock.Any(), "base", "blog-dev/manifest.yaml").Return(true, nil)
		reader.EXPECT().Show(gomock.Any(), "base", "blog-dev/manifest.yaml").Return(nil, errors.New("boom"))
		classifier := NewClassifier(reader)

		got := classifier.Classify(t.Context(), blogApp(), "base", "head")

		want := Result{Auto: false, Reason: "read base manifest: boom"}
		assert.Equal(t, want, got)
	})
}
