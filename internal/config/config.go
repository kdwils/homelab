package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/template"
	"text/template/parse"
	"time"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

const MarkerField = "Marker"

var mergeMethods = []string{"squash", "merge", "rebase"}

var flagKeys = map[string]string{
	"root":           "root",
	"dry-run":        "reconcile.dryRun",
	"merge-interval": "reconcile.mergeInterval",
	"passes":         "reconcile.passes",
}

type Config struct {
	Root      string    `yaml:"root" json:"root"`
	Apps      Apps      `yaml:"apps" json:"apps"`
	Hydrator  Hydrator  `yaml:"hydrator" json:"hydrator"`
	Classify  Classify  `yaml:"classify" json:"classify"`
	Reconcile Reconcile `yaml:"reconcile" json:"reconcile"`
	GitHub    GitHub    `yaml:"github" json:"github"`
}

type Apps struct {
	ConsolidatedChart string   `yaml:"consolidatedChart" json:"consolidatedChart"`
	ChartName         string   `yaml:"chartName" json:"chartName"`
	ApplicationsDir   string   `yaml:"applicationsDir" json:"applicationsDir"`
	FileSuffix        string   `yaml:"fileSuffix" json:"fileSuffix"`
	SkipDirs          []string `yaml:"skipDirs" json:"skipDirs"`
}

type Hydrator struct {
	BranchPrefix   string `yaml:"branchPrefix" json:"branchPrefix"`
	ManifestFile   string `yaml:"manifestFile" json:"manifestFile"`
	MetadataFile   string `yaml:"metadataFile" json:"metadataFile"`
	ReadmeFile     string `yaml:"readmeFile" json:"readmeFile"`
	AttributesFile string `yaml:"attributesFile" json:"attributesFile"`
}

type Classify struct {
	ChartLabel     string     `yaml:"chartLabel" json:"chartLabel"`
	LabelPaths     [][]string `yaml:"labelPaths" json:"labelPaths"`
	VersionPattern string     `yaml:"versionPattern" json:"versionPattern"`
}

type Reconcile struct {
	DryRun        bool            `yaml:"dryRun" json:"dryRun"`
	MergeInterval time.Duration   `yaml:"mergeInterval" json:"mergeInterval"`
	Passes        []time.Duration `yaml:"passes" json:"passes"`
	MergeMethod   string          `yaml:"mergeMethod" json:"mergeMethod"`
	PullRequest   PullRequest     `yaml:"pullRequest" json:"pullRequest"`
}

type PullRequest struct {
	TitleMaxLength int    `yaml:"titleMaxLength" json:"titleMaxLength"`
	ShortSHALength int    `yaml:"shortShaLength" json:"shortShaLength"`
	Unknown        string `yaml:"unknown" json:"unknown"`
	TitleTemplate  string `yaml:"titleTemplate" json:"titleTemplate"`
	BodyTemplate   string `yaml:"bodyTemplate" json:"bodyTemplate"`
	AutoSentence   string `yaml:"autoSentence" json:"autoSentence"`
	ReviewSentence string `yaml:"reviewSentence" json:"reviewSentence"`
	Footer         string `yaml:"footer" json:"footer"`
	MarkerTemplate string `yaml:"markerTemplate" json:"markerTemplate"`
}

type GitHub struct {
	Repository  string `yaml:"repository" json:"repository"`
	Token       string `yaml:"token" json:"token"`
	StepSummary string `yaml:"stepSummary" json:"stepSummary"`
}

func (c Config) Validate() error {
	return errors.Join(
		requireValue("root", c.Root),
		c.Apps.Validate(),
		c.Hydrator.Validate(),
		c.Classify.Validate(),
		c.Reconcile.Validate(),
	)
}

func (c Config) ValidateReconcile() error {
	return errors.Join(
		requireValue("github.repository", c.GitHub.Repository),
		requireValue("github.token", c.GitHub.Token),
	)
}

func (a Apps) Validate() error {
	errs := []error{
		requireValue("apps.consolidatedChart", a.ConsolidatedChart),
		requireValue("apps.chartName", a.ChartName),
		requireValue("apps.applicationsDir", a.ApplicationsDir),
		requireValue("apps.fileSuffix", a.FileSuffix),
	}
	if slices.Contains(a.SkipDirs, "") {
		errs = append(errs, errors.New("apps.skipDirs must not contain empty entries"))
	}
	return errors.Join(errs...)
}

func (h Hydrator) Validate() error {
	return errors.Join(
		requireValue("hydrator.branchPrefix", h.BranchPrefix),
		requireValue("hydrator.manifestFile", h.ManifestFile),
		requireValue("hydrator.metadataFile", h.MetadataFile),
		requireValue("hydrator.readmeFile", h.ReadmeFile),
		requireValue("hydrator.attributesFile", h.AttributesFile),
	)
}

func (c Classify) Validate() error {
	errs := []error{requireValue("classify.chartLabel", c.ChartLabel)}
	if len(c.LabelPaths) == 0 {
		errs = append(errs, errors.New("classify.labelPaths must not be empty"))
	}
	for i, p := range c.LabelPaths {
		if len(p) == 0 || slices.Contains(p, "") {
			errs = append(errs, fmt.Errorf("classify.labelPaths[%d] must be a non-empty path without empty segments", i))
		}
	}
	if c.VersionPattern == "" {
		return errors.Join(append(errs, errors.New("classify.versionPattern is required"))...)
	}
	if _, err := regexp.Compile(c.VersionPattern); err != nil {
		errs = append(errs, fmt.Errorf("classify.versionPattern: %w", err))
	}
	return errors.Join(errs...)
}

func (r Reconcile) Validate() error {
	var errs []error
	if r.MergeInterval < 0 {
		errs = append(errs, errors.New("reconcile.mergeInterval must not be negative"))
	}
	for i, p := range r.Passes {
		if p < 0 {
			errs = append(errs, fmt.Errorf("reconcile.passes[%d] must not be negative", i))
		}
	}
	if !slices.Contains(mergeMethods, r.MergeMethod) {
		errs = append(errs, fmt.Errorf("reconcile.mergeMethod %q must be one of %s", r.MergeMethod, strings.Join(mergeMethods, ", ")))
	}
	errs = append(errs, r.PullRequest.Validate())
	return errors.Join(errs...)
}

func (p PullRequest) Validate() error {
	var errs []error
	if p.TitleMaxLength <= 0 {
		errs = append(errs, errors.New("reconcile.pullRequest.titleMaxLength must be positive"))
	}
	if p.ShortSHALength <= 0 {
		errs = append(errs, errors.New("reconcile.pullRequest.shortShaLength must be positive"))
	}
	errs = append(errs, requireValue("reconcile.pullRequest.unknown", p.Unknown))
	errs = append(errs,
		validateTemplate("titleTemplate", p.TitleTemplate),
		validateTemplate("bodyTemplate", p.BodyTemplate),
		validateTemplate("autoSentence", p.AutoSentence),
		validateTemplate("reviewSentence", p.ReviewSentence),
		validateTemplate("footer", p.Footer),
		validateTemplate("markerTemplate", p.MarkerTemplate),
	)
	errs = append(errs, p.validateMarkerReference())
	return errors.Join(errs...)
}

func (p PullRequest) validateMarkerReference() error {
	tmpl, err := ParseTemplate("bodyTemplate", p.BodyTemplate)
	if err != nil || tmpl.Tree == nil {
		return nil
	}
	if references(tmpl.Tree.Root, MarkerField) {
		return nil
	}
	return fmt.Errorf("reconcile.pullRequest.bodyTemplate must reference .%s", MarkerField)
}

func validateTemplate(name, text string) error {
	key := "reconcile.pullRequest." + name
	if err := requireValue(key, text); err != nil {
		return err
	}
	if _, err := ParseTemplate(name, text); err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	return nil
}

func ParseTemplate(name, text string) (*template.Template, error) {
	return template.New(name).Option("missingkey=error").Parse(text)
}

func references(node parse.Node, field string) bool {
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return false
		}
		return slices.ContainsFunc(n.Nodes, func(child parse.Node) bool { return references(child, field) })
	case *parse.ActionNode:
		return references(n.Pipe, field)
	case *parse.PipeNode:
		if n == nil {
			return false
		}
		return slices.ContainsFunc(n.Cmds, func(cmd *parse.CommandNode) bool { return references(cmd, field) })
	case *parse.CommandNode:
		return slices.ContainsFunc(n.Args, func(arg parse.Node) bool { return references(arg, field) })
	case *parse.FieldNode:
		return len(n.Ident) == 1 && n.Ident[0] == field
	case *parse.IfNode:
		return branchReferences(n.BranchNode, field)
	case *parse.RangeNode:
		return branchReferences(n.BranchNode, field)
	case *parse.WithNode:
		return branchReferences(n.BranchNode, field)
	}
	return false
}

func branchReferences(b parse.BranchNode, field string) bool {
	return references(b.Pipe, field) || references(b.List, field) || references(b.ElseList, field)
}

func requireValue(key, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is required", key)
	}
	return nil
}

func New(v *viper.Viper) (Config, error) {
	c := Config{}
	if v == nil {
		return c, errors.New("viper not initialized")
	}

	if v.ConfigFileUsed() == "" {
		return c, errors.New("config file is required")
	}
	err := v.ReadInConfig()
	if err != nil {
		return c, fmt.Errorf("read config file %s: %w", v.ConfigFileUsed(), err)
	}
	err = v.Unmarshal(&c)
	if err != nil {
		return c, err
	}
	return c, c.Validate()
}

func BindFlags(v *viper.Viper, flags *pflag.FlagSet) error {
	for name, key := range flagKeys {
		flag := flags.Lookup(name)
		if flag == nil {
			continue
		}
		if err := v.BindPFlag(key, flag); err != nil {
			return fmt.Errorf("bind flag %s: %w", name, err)
		}
	}
	return nil
}

func GetViper(cfgFile string) *viper.Viper {
	v := viper.New()

	if cfgFile != "" {
		v.SetConfigFile(cfgFile)
	}

	v.SetEnvPrefix("HOMELABCTL")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_", "-", ""))
	v.AutomaticEnv()

	_ = v.BindEnv("github.repository", "GITHUB_REPOSITORY")
	_ = v.BindEnv("github.token", "GITHUB_TOKEN")
	_ = v.BindEnv("github.stepSummary", "GITHUB_STEP_SUMMARY")

	return v
}
