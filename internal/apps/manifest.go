package apps

type application struct {
	Kind     string          `yaml:"kind"`
	Metadata objectMeta      `yaml:"metadata"`
	Spec     applicationSpec `yaml:"spec"`
}

type objectMeta struct {
	Name string `yaml:"name"`
}

type applicationSpec struct {
	SourceHydrator *sourceHydrator `yaml:"sourceHydrator"`
}

type sourceHydrator struct {
	DrySource  drySource  `yaml:"drySource"`
	SyncSource syncSource `yaml:"syncSource"`
	HydrateTo  hydrateTo  `yaml:"hydrateTo"`
}

type drySource struct {
	Path string   `yaml:"path"`
	Helm helmSpec `yaml:"helm"`
}

type helmSpec struct {
	ValueFiles []string `yaml:"valueFiles"`
}

type syncSource struct {
	TargetBranch string `yaml:"targetBranch"`
	Path         string `yaml:"path"`
}

type hydrateTo struct {
	TargetBranch string `yaml:"targetBranch"`
}

type chart struct {
	Dependencies []chartDependency `yaml:"dependencies"`
}

type chartDependency struct {
	Name  string `yaml:"name"`
	Alias string `yaml:"alias"`
}
