package reconcile

import (
	"fmt"
	"strings"
	"text/template"

	"github.com/kdwils/homelab/internal/config"
	"github.com/kdwils/homelab/internal/pullrequest"
)

//go:generate mockgen -destination=mocks/mock_pull_request_describer.go -package=mocks github.com/kdwils/homelab/internal/reconcile PullRequestDescriber
type PullRequestDescriber interface {
	Describe(in pullrequest.Description) (pullrequest.Text, error)
	UpToDate(existingBody string, in pullrequest.Description) (bool, error)
}

type templateData struct {
	App            string
	Repository     string
	DrySHA         string
	ShortSHA       string
	Subject        string
	Head           string
	Base           string
	Classification string
	Auto           bool
	ChartLabel     string
	MergeMethod    string
	Sentence       string
	Footer         string
	Marker         string
}

type Describer struct {
	settings config.PullRequest
	title    *template.Template
	body     *template.Template
	auto     *template.Template
	review   *template.Template
	footer   *template.Template
	marker   *template.Template
}

func NewDescriber(cfg config.PullRequest) (*Describer, error) {
	sources := []struct {
		name string
		text string
	}{
		{"titleTemplate", cfg.TitleTemplate},
		{"bodyTemplate", cfg.BodyTemplate},
		{"autoSentence", cfg.AutoSentence},
		{"reviewSentence", cfg.ReviewSentence},
		{"footer", cfg.Footer},
		{"markerTemplate", cfg.MarkerTemplate},
	}
	parsed := make([]*template.Template, 0, len(sources))
	for _, s := range sources {
		tmpl, err := config.ParseTemplate(s.name, s.text)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", s.name, err)
		}
		parsed = append(parsed, tmpl)
	}
	return &Describer{
		settings: cfg,
		title:    parsed[0],
		body:     parsed[1],
		auto:     parsed[2],
		review:   parsed[3],
		footer:   parsed[4],
		marker:   parsed[5],
	}, nil
}

func (d *Describer) Describe(in pullrequest.Description) (pullrequest.Text, error) {
	data := d.data(in)
	sentence := d.review
	if in.Result.Auto {
		sentence = d.auto
	}
	var err error
	if data.Sentence, err = render(sentence, data); err != nil {
		return pullrequest.Text{}, err
	}
	if data.Footer, err = render(d.footer, data); err != nil {
		return pullrequest.Text{}, err
	}
	if data.Marker, err = render(d.marker, data); err != nil {
		return pullrequest.Text{}, err
	}
	body, err := render(d.body, data)
	if err != nil {
		return pullrequest.Text{}, err
	}
	titleData := data
	titleData.Subject = truncate(data.Subject, d.settings.TitleMaxLength)
	title, err := render(d.title, titleData)
	if err != nil {
		return pullrequest.Text{}, err
	}
	return pullrequest.Text{Title: title, Body: body}, nil
}

func (d *Describer) UpToDate(existingBody string, in pullrequest.Description) (bool, error) {
	marker, err := render(d.marker, d.data(in))
	if err != nil {
		return false, err
	}
	return strings.Contains(existingBody, marker), nil
}

func (d *Describer) data(in pullrequest.Description) templateData {
	drySHA := d.orUnknown(in.DrySHA)
	return templateData{
		App:            in.App,
		Repository:     in.Repository,
		DrySHA:         drySHA,
		ShortSHA:       shortSHA(drySHA, d.settings.ShortSHALength),
		Subject:        d.orUnknown(in.Subject),
		Head:           in.Head,
		Base:           in.Base,
		Classification: in.Result.String(),
		Auto:           in.Result.Auto,
		ChartLabel:     in.ChartLabel,
		MergeMethod:    in.MergeMethod,
	}
}

func (d *Describer) orUnknown(s string) string {
	if s == "" {
		return d.settings.Unknown
	}
	return s
}

func render(tmpl *template.Template, data templateData) (string, error) {
	var b strings.Builder
	if err := tmpl.Execute(&b, data); err != nil {
		return "", fmt.Errorf("render %s: %w", tmpl.Name(), err)
	}
	return b.String(), nil
}

func shortSHA(sha string, length int) string {
	runes := []rune(sha)
	if len(runes) <= length {
		return sha
	}
	return string(runes[:length])
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
