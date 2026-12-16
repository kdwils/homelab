package github

import (
	"context"
	"fmt"
	"strings"

	gogithub "github.com/google/go-github/v85/github"
)

type PullRequest struct {
	Number  int
	Title   string
	Body    string
	HeadSHA string
}

type NewPullRequest struct {
	Title string
	Body  string
	Head  string
	Base  string
}

type Client struct {
	client *gogithub.Client
	owner  string
	repo   string

	mergeMethod string
}

func NewClient(client *gogithub.Client, repository, mergeMethod string) (*Client, error) {
	owner, repo, ok := strings.Cut(repository, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
		return nil, fmt.Errorf("repository %q is not in owner/name form", repository)
	}
	return &Client{client: client, owner: owner, repo: repo, mergeMethod: mergeMethod}, nil
}

func (c *Client) FindOpenPR(ctx context.Context, head, base string) (*PullRequest, error) {
	opts := &gogithub.PullRequestListOptions{
		State:       "open",
		Head:        c.owner + ":" + head,
		Base:        base,
		ListOptions: gogithub.ListOptions{PerPage: 1},
	}
	prs, _, err := c.client.PullRequests.List(ctx, c.owner, c.repo, opts)
	if err != nil {
		return nil, fmt.Errorf("list pull requests for %s: %w", head, err)
	}
	if len(prs) == 0 {
		return nil, nil
	}
	found := convert(prs[0])
	return &found, nil
}

func (c *Client) CreatePR(ctx context.Context, in NewPullRequest) (PullRequest, error) {
	pr, _, err := c.client.PullRequests.Create(ctx, c.owner, c.repo, &gogithub.NewPullRequest{
		Title: &in.Title,
		Body:  &in.Body,
		Head:  &in.Head,
		Base:  &in.Base,
	})
	if err != nil {
		return PullRequest{}, fmt.Errorf("create pull request for %s: %w", in.Head, err)
	}
	return convert(pr), nil
}

func (c *Client) UpdatePR(ctx context.Context, number int, title, body string) error {
	_, _, err := c.client.PullRequests.Edit(ctx, c.owner, c.repo, number, &gogithub.PullRequest{
		Title: &title,
		Body:  &body,
	})
	if err != nil {
		return fmt.Errorf("update pull request #%d: %w", number, err)
	}
	return nil
}

func (c *Client) GetPR(ctx context.Context, number int) (PullRequest, error) {
	pr, _, err := c.client.PullRequests.Get(ctx, c.owner, c.repo, number)
	if err != nil {
		return PullRequest{}, fmt.Errorf("get pull request #%d: %w", number, err)
	}
	return convert(pr), nil
}

func (c *Client) MergePR(ctx context.Context, number int, sha string) error {
	opts := &gogithub.PullRequestOptions{MergeMethod: c.mergeMethod, SHA: sha}
	result, _, err := c.client.PullRequests.Merge(ctx, c.owner, c.repo, number, "", opts)
	if err != nil {
		return fmt.Errorf("merge pull request #%d: %w", number, err)
	}
	if !result.GetMerged() {
		return fmt.Errorf("merge pull request #%d: not merged: %s", number, result.GetMessage())
	}
	return nil
}

func convert(pr *gogithub.PullRequest) PullRequest {
	return PullRequest{
		Number:  pr.GetNumber(),
		Title:   pr.GetTitle(),
		Body:    pr.GetBody(),
		HeadSHA: pr.GetHead().GetSHA(),
	}
}
