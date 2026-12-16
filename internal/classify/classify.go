package classify

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/kdwils/homelab/internal/config"
)

type Result struct {
	Auto bool

	Reason string
}

func (r Result) String() string {
	if r.Auto {
		return "auto"
	}
	return "review: " + r.Reason
}

func review(format string, args ...any) Result {
	return Result{Reason: fmt.Sprintf(format, args...)}
}

type Input struct {
	PatternA bool

	Alias string

	Path string

	ChangedFiles []string

	Base, Head []byte
}

type Evaluator struct {
	classify  config.Classify
	hydrator  config.Hydrator
	versionRE *regexp.Regexp
}

func NewEvaluator(classify config.Classify, hydrator config.Hydrator) (*Evaluator, error) {
	versionRE, err := regexp.Compile(`^(.+)-(?:` + classify.VersionPattern + `)$`)
	if err != nil {
		return nil, fmt.Errorf("compile version pattern: %w", err)
	}
	return &Evaluator{classify: classify, hydrator: hydrator, versionRE: versionRE}, nil
}

func (e *Evaluator) Evaluate(in Input) Result {
	if !in.PatternA {
		return review("not a consolidated chart app")
	}
	if in.Alias == "" {
		return review("chart alias unknown or invalid (%q)", in.Alias)
	}
	if r, ok := e.checkFiles(in); !ok {
		return r
	}
	if len(bytes.TrimSpace(in.Base)) == 0 {
		return review("base has no manifest (first PR for this app)")
	}
	base, err := parseObjects(in.Base)
	if err != nil {
		return review("base manifest: %v", err)
	}
	head, err := parseObjects(in.Head)
	if err != nil {
		return review("head manifest: %v", err)
	}
	if len(base) == 0 || len(head) == 0 {
		return review("manifest has no objects")
	}
	if r, ok := checkObjectSets(base, head); !ok {
		return r
	}

	changed := 0
	for _, id := range sortedKeys(base) {
		b, h := base[id], head[id]
		n, err := e.maskLabels(b, h, in.Alias)
		if err != nil {
			return review("%s: %v", id, err)
		}
		changed += n
		if !reflect.DeepEqual(b, h) {
			return review("%s differs beyond the %s label", id, e.classify.ChartLabel)
		}
	}
	if changed == 0 {
		return review("no %s label change (nothing to auto-merge)", e.classify.ChartLabel)
	}
	return Result{Auto: true, Reason: fmt.Sprintf("only %s label values changed (%d)", e.classify.ChartLabel, changed)}
}

func (e *Evaluator) checkFiles(in Input) (Result, bool) {
	manifestPath := path.Join(in.Path, e.hydrator.ManifestFile)
	allowed := map[string]bool{
		e.hydrator.AttributesFile:                   true,
		e.hydrator.MetadataFile:                     true,
		path.Join(in.Path, e.hydrator.ReadmeFile):   true,
		path.Join(in.Path, e.hydrator.MetadataFile): true,
		manifestPath: true,
	}
	manifest := false
	for _, f := range in.ChangedFiles {
		if !allowed[f] {
			return review("unexpected changed file %q", f), false
		}
		if f == manifestPath {
			manifest = true
		}
	}
	if !manifest {
		return review("%s is not part of the diff", e.hydrator.ManifestFile), false
	}
	return Result{}, true
}

func checkObjectSets(base, head map[string]map[string]any) (Result, bool) {
	var added, removed []string
	for id := range head {
		if _, ok := base[id]; !ok {
			added = append(added, id)
		}
	}
	for id := range base {
		if _, ok := head[id]; !ok {
			removed = append(removed, id)
		}
	}
	if len(added) == 0 && len(removed) == 0 {
		return Result{}, true
	}
	sort.Strings(added)
	sort.Strings(removed)
	return review("object set changed (added %v, removed %v)", added, removed), false
}

func (e *Evaluator) maskLabels(base, head map[string]any, alias string) (int, error) {
	changed := 0
	for _, p := range e.classify.LabelPaths {
		bl, bok, err := labelsAt(base, p)
		if err != nil {
			return 0, err
		}
		hl, hok, err := labelsAt(head, p)
		if err != nil {
			return 0, err
		}
		if bok != hok {
			return 0, fmt.Errorf("labels at %s exist on one side only", strings.Join(p, "."))
		}
		if !bok {
			continue
		}
		bv, bhas := bl[e.classify.ChartLabel]
		hv, hhas := hl[e.classify.ChartLabel]
		if bhas != hhas {
			return 0, fmt.Errorf("%s label at %s exists on one side only", e.classify.ChartLabel, strings.Join(p, "."))
		}
		if !bhas {
			continue
		}
		bs, bstr := bv.(string)
		hs, hstr := hv.(string)
		if !bstr || !hstr || !e.matchesVersion(bs, alias) || !e.matchesVersion(hs, alias) {
			return 0, fmt.Errorf("%s label %v -> %v is not <alias>-<semver>", e.classify.ChartLabel, bv, hv)
		}
		if bs != hs {
			changed++
		}
		delete(bl, e.classify.ChartLabel)
		delete(hl, e.classify.ChartLabel)
	}
	return changed, nil
}

func (e *Evaluator) matchesVersion(label, alias string) bool {
	match := e.versionRE.FindStringSubmatch(label)
	return match != nil && match[1] == alias
}

func labelsAt(obj map[string]any, p []string) (map[string]any, bool, error) {
	cur := obj
	for i, k := range p {
		v, ok := cur[k]
		if !ok {
			return nil, false, nil
		}
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false, fmt.Errorf("%s is not a map", strings.Join(p[:i+1], "."))
		}
		cur = m
	}
	return cur, true, nil
}

func parseObjects(data []byte) (map[string]map[string]any, error) {
	out := map[string]map[string]any{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for i := 0; ; i++ {
		var doc any
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("document %d: %w", i, err)
		}
		if doc == nil {
			continue
		}
		obj, ok := doc.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("document %d is not a mapping", i)
		}
		id, err := identity(obj)
		if err != nil {
			return nil, fmt.Errorf("document %d: %w", i, err)
		}
		if _, dup := out[id]; dup {
			return nil, fmt.Errorf("duplicate object %s", id)
		}
		out[id] = obj
	}
}

func identity(obj map[string]any) (string, error) {
	apiVersion, _ := obj["apiVersion"].(string)
	kind, _ := obj["kind"].(string)
	meta, _ := obj["metadata"].(map[string]any)
	name, _ := meta["name"].(string)
	ns, _ := meta["namespace"].(string)
	if apiVersion == "" || kind == "" || name == "" {
		return "", errors.New("object is missing apiVersion, kind or metadata.name")
	}
	return fmt.Sprintf("%s/%s/%s/%s", apiVersion, kind, ns, name), nil
}

func sortedKeys(m map[string]map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
