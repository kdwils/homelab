package apps

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/kdwils/homelab/internal/config"
)

type App struct {
	Name       string `json:"name"`
	SyncBranch string `json:"syncBranch"`
	NextBranch string `json:"nextBranch"`
	Path       string `json:"path"`
	DryPath    string `json:"dryPath"`
	PatternA   bool   `json:"patternA"`
	Alias      string `json:"alias"`
}

type Discoverer struct {
	apps     config.Apps
	hydrator config.Hydrator
}

func NewDiscoverer(apps config.Apps, hydrator config.Hydrator) *Discoverer {
	return &Discoverer{apps: apps, hydrator: hydrator}
}

func (d *Discoverer) Discover(root string) ([]App, error) {
	aliases, aliasErr := d.homelabAliases(filepath.Join(root, d.apps.ConsolidatedChart, "Chart.yaml"))

	var out []App
	err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if slices.Contains(d.apps.SkipDirs, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Base(filepath.Dir(p)) != d.apps.ApplicationsDir || !strings.HasSuffix(p, d.apps.FileSuffix) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		found, err := d.parseApplications(data, root, aliases, aliasErr)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		out = append(out, found...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (d *Discoverer) parseApplications(data []byte, root string, aliases map[string]bool, aliasErr error) ([]App, error) {
	var out []App
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var a application
		err := dec.Decode(&a)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if a.Kind != "Application" || a.Spec.SourceHydrator == nil {
			continue
		}
		h := a.Spec.SourceHydrator
		app := App{
			Name:       a.Metadata.Name,
			SyncBranch: h.SyncSource.TargetBranch,
			NextBranch: h.HydrateTo.TargetBranch,
			Path:       h.SyncSource.Path,
			DryPath:    path.Clean(h.DrySource.Path),
			PatternA:   path.Clean(h.DrySource.Path) == d.apps.ConsolidatedChart,
		}
		if app.Name == "" || app.SyncBranch == "" || app.NextBranch == "" || app.Path == "" {
			return nil, fmt.Errorf("application %q: sourceHydrator needs syncSource.targetBranch, syncSource.path and hydrateTo.targetBranch", app.Name)
		}
		if app.PatternA && aliasErr == nil {
			app.Alias = d.valuesAlias(root, h.DrySource.Path, h.DrySource.Helm.ValueFiles, aliases)
		}
		out = append(out, app)
	}
}

func (d *Discoverer) valuesAlias(root, dryPath string, valueFiles []string, aliases map[string]bool) string {
	found := map[string]bool{}
	for _, vf := range valueFiles {
		data, err := os.ReadFile(filepath.Join(root, dryPath, vf))
		if err != nil {
			return ""
		}
		var top map[string]any
		if err := yaml.Unmarshal(data, &top); err != nil {
			return ""
		}
		for k := range top {
			if aliases[k] {
				found[k] = true
			}
		}
	}
	if len(found) != 1 {
		return ""
	}
	for k := range found {
		return k
	}
	return ""
}

func (d *Discoverer) homelabAliases(chartYAML string) (map[string]bool, error) {
	data, err := os.ReadFile(chartYAML)
	if err != nil {
		return nil, err
	}
	var c chart
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, dep := range c.Dependencies {
		if dep.Name == d.apps.ChartName && dep.Alias != "" {
			out[dep.Alias] = true
		}
	}
	return out, nil
}

func Find(list []App, name string) (App, bool) {
	for _, a := range list {
		if a.Name == name {
			return a, true
		}
	}
	return App{}, false
}

func (d *Discoverer) Stale(list []App, branches []string) []string {
	owned := map[string]bool{}
	for _, a := range list {
		owned[a.SyncBranch] = true
		owned[a.NextBranch] = true
	}
	var out []string
	for _, b := range branches {
		b = strings.TrimSpace(b)
		if b == "" || owned[b] || !strings.HasPrefix(b, d.hydrator.BranchPrefix) {
			continue
		}
		out = append(out, b)
	}
	sort.Strings(out)
	return out
}

func (d *Discoverer) Lookup(root, name string) (App, error) {
	list, err := d.Discover(root)
	if err != nil {
		return App{}, fmt.Errorf("discover applications: %w", err)
	}
	app, ok := Find(list, name)
	if !ok {
		return App{}, fmt.Errorf("application %q is not a hydrator app on this checkout", name)
	}
	return app, nil
}

func WriteJSON(w io.Writer, list []App) error {
	if list == nil {
		list = []App{}
	}
	return json.NewEncoder(w).Encode(list)
}
