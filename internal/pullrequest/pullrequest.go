package pullrequest

import "github.com/kdwils/homelab/internal/classify"

type Description struct {
	App         string
	Repository  string
	ChartLabel  string
	MergeMethod string
	DrySHA      string
	Subject     string
	Head        string
	Base        string
	Result      classify.Result
}

type Text struct {
	Title string
	Body  string
}
