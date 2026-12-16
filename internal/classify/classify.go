package classify

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const chartLabel = "helm.sh/chart"

var maskedPaths = [][]string{
	{"metadata", "labels"},
	{"spec", "template", "metadata", "labels"},
}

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

var aliasRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

func Evaluate(in Input) Result {
	if !in.PatternA {
		return review("not a Pattern A (charts/homelab) app")
	}
	if !aliasRE.MatchString(in.Alias) {
		return review("chart alias unknown or invalid (%q)", in.Alias)
	}
	if r, ok := checkFiles(in); !ok {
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

	versionRE := regexp.MustCompile(`^` + regexp.QuoteMeta(in.Alias) + `-(\d+\.\d+\.\d+)$`)
	changed := 0
	for _, id := range sortedKeys(base) {
		b, h := base[id], head[id]
		n, err := maskLabels(b, h, versionRE)
		if err != nil {
			return review("%s: %v", id, err)
		}
		changed += n
		if !reflect.DeepEqual(b, h) {
			return review("%s differs beyond the %s label", id, chartLabel)
		}
	}
	if changed == 0 {
		return review("no %s label change (nothing to auto-merge)", chartLabel)
	}
	return Result{Auto: true, Reason: fmt.Sprintf("only %s label values changed (%d)", chartLabel, changed)}
}

func checkFiles(in Input) (Result, bool) {
	allowed := map[string]bool{
		".gitattributes":               true,
		"hydrator.metadata":            true,
		in.Path + "/README.md":         true,
		in.Path + "/hydrator.metadata": true,
		in.Path + "/manifest.yaml":     true,
	}
	manifest := false
	for _, f := range in.ChangedFiles {
		if !allowed[f] {
			return review("unexpected changed file %q", f), false
		}
		if f == in.Path+"/manifest.yaml" {
			manifest = true
		}
	}
	if !manifest {
		return review("manifest.yaml is not part of the diff"), false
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

func maskLabels(base, head map[string]any, versionRE *regexp.Regexp) (int, error) {
	changed := 0
	for _, p := range maskedPaths {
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
		bv, bhas := bl[chartLabel]
		hv, hhas := hl[chartLabel]
		if bhas != hhas {
			return 0, fmt.Errorf("%s label at %s exists on one side only", chartLabel, strings.Join(p, "."))
		}
		if !bhas {
			continue
		}
		bs, bstr := bv.(string)
		hs, hstr := hv.(string)
		if !bstr || !hstr || !versionRE.MatchString(bs) || !versionRE.MatchString(hs) {
			return 0, fmt.Errorf("%s label %v -> %v is not <alias>-<semver>", chartLabel, bv, hv)
		}
		if bs != hs {
			changed++
		}
		delete(bl, chartLabel)
		delete(hl, chartLabel)
	}
	return changed, nil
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
