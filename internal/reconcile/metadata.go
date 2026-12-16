package reconcile

import (
	"context"
	"encoding/json"
	"path"

	"github.com/kdwils/homelab/internal/apps"
)

type dryMetadata struct {
	DrySHA string `json:"drySha"`
}

type rootMetadata struct {
	Subject string `json:"subject"`
}

func (r *Reconciler) metadata(ctx context.Context, app apps.App, head string) (string, string) {
	var dry dryMetadata
	r.readMetadata(ctx, head, path.Join(app.Path, r.config.Hydrator.MetadataFile), &dry)
	var root rootMetadata
	r.readMetadata(ctx, head, r.config.Hydrator.MetadataFile, &root)
	return dry.DrySHA, root.Subject
}

func (r *Reconciler) readMetadata(ctx context.Context, head, path string, into any) {
	data, err := r.git.Show(ctx, head, path)
	if err != nil {
		r.logger.Warn("cannot read hydrator metadata", "path", path, "error", err)
		return
	}
	if err := json.Unmarshal(data, into); err != nil {
		r.logger.Warn("invalid hydrator metadata", "path", path, "error", err)
	}
}
