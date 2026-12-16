package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

const remote = "origin"

type Client struct {
	dir string
}

func NewClient(dir string) *Client {
	return &Client{dir: dir}
}

func (c *Client) Show(ctx context.Context, rev, path string) ([]byte, error) {
	out, _, err := c.run(ctx, "show", rev+":"+path)
	return out, err
}

func (c *Client) Exists(ctx context.Context, rev, path string) (bool, error) {
	out, _, err := c.run(ctx, "ls-tree", "--name-only", rev, "--", path)
	if err != nil {
		return false, err
	}
	return len(bytes.TrimSpace(out)) > 0, nil
}

func (c *Client) ChangedFiles(ctx context.Context, base, head string) ([]string, error) {
	out, _, err := c.run(ctx, "diff", "--name-only", "-z", base, head)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f == "" {
			continue
		}
		files = append(files, f)
	}
	return files, nil
}

func (c *Client) Fetch(ctx context.Context, branches ...string) error {
	args := []string{"fetch", "--quiet", remote}
	for _, b := range branches {
		args = append(args, fmt.Sprintf("+refs/heads/%s:refs/remotes/%s/%s", b, remote, b))
	}
	_, _, err := c.run(ctx, args...)
	return err
}

func (c *Client) ResolveRemote(ctx context.Context, branch string) (string, error) {
	out, _, err := c.run(ctx, "rev-parse", "--verify", "refs/remotes/"+remote+"/"+branch)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func (c *Client) SameTree(ctx context.Context, a, b string) (bool, error) {
	_, code, err := c.run(ctx, "diff", "--quiet", a, b)
	if err == nil {
		return true, nil
	}
	if code == 1 {
		return false, nil
	}
	return false, err
}

func (c *Client) IsAncestor(ctx context.Context, ancestor, descendant string) (bool, error) {
	_, code, err := c.run(ctx, "merge-base", "--is-ancestor", ancestor, descendant)
	if err == nil {
		return true, nil
	}
	if code == 1 {
		return false, nil
	}
	return false, err
}

func (c *Client) ListRemoteBranches(ctx context.Context, prefix string) ([]string, error) {
	out, _, err := c.run(ctx, "ls-remote", "--heads", remote, "refs/heads/"+prefix+"*")
	if err != nil {
		return nil, err
	}
	var branches []string
	for _, line := range strings.Split(string(out), "\n") {
		_, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok {
			continue
		}
		branches = append(branches, strings.TrimPrefix(ref, "refs/heads/"))
	}
	return branches, nil
}

func (c *Client) run(ctx context.Context, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = c.dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err == nil {
		return out, 0, nil
	}
	code := -1
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code = exitErr.ExitCode()
	}
	return nil, code, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
}
