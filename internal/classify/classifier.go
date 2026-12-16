package classify

import (
	"context"
	"fmt"

	"github.com/kdwils/homelab/internal/apps"
)

//go:generate mockgen -destination=mocks/mock_reader.go -package=mocks github.com/kdwils/homelab/internal/classify Reader
type Reader interface {
	Show(ctx context.Context, rev, path string) ([]byte, error)
	Exists(ctx context.Context, rev, path string) (bool, error)
	ChangedFiles(ctx context.Context, base, head string) ([]string, error)
}

type Classifier struct {
	reader Reader
}

func NewClassifier(reader Reader) *Classifier {
	return &Classifier{reader: reader}
}

func (c *Classifier) Classify(ctx context.Context, app apps.App, base, head string) Result {
	input, err := c.input(ctx, app, base, head)
	if err != nil {
		return Result{Reason: err.Error()}
	}
	return Evaluate(input)
}

func (c *Classifier) input(ctx context.Context, app apps.App, base, head string) (Input, error) {
	files, err := c.reader.ChangedFiles(ctx, base, head)
	if err != nil {
		return Input{}, fmt.Errorf("list changed files: %w", err)
	}
	manifest := app.Path + "/manifest.yaml"
	headManifest, err := c.reader.Show(ctx, head, manifest)
	if err != nil {
		return Input{}, fmt.Errorf("read head manifest: %w", err)
	}
	baseManifest, err := c.baseManifest(ctx, base, manifest)
	if err != nil {
		return Input{}, err
	}
	return Input{
		PatternA:     app.PatternA,
		Alias:        app.Alias,
		Path:         app.Path,
		ChangedFiles: files,
		Base:         baseManifest,
		Head:         headManifest,
	}, nil
}

func (c *Classifier) baseManifest(ctx context.Context, base, manifest string) ([]byte, error) {
	exists, err := c.reader.Exists(ctx, base, manifest)
	if err != nil {
		return nil, fmt.Errorf("check base manifest: %w", err)
	}
	if !exists {
		return nil, nil
	}
	data, err := c.reader.Show(ctx, base, manifest)
	if err != nil {
		return nil, fmt.Errorf("read base manifest: %w", err)
	}
	return data, nil
}
