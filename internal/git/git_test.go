package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	full := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "change "+name)
	return gitRun(t, dir, "rev-parse", "HEAD")
}

func newRepo(t *testing.T) (*Client, string) {
	t.Helper()
	origin := t.TempDir()
	gitRun(t, origin, "init", "-q", "--bare", "-b", "main")
	work := t.TempDir()
	gitRun(t, work, "init", "-q", "-b", "main")
	gitRun(t, work, "remote", "add", "origin", origin)
	return NewClient(work), work
}

func TestNewClient(t *testing.T) {
	t.Run("builds a client for the directory", func(t *testing.T) {
		got := NewClient("/repo")

		assert.Equal(t, &Client{dir: "/repo"}, got)
	})
}

func TestClient_Show(t *testing.T) {
	t.Run("returns file content at a revision", func(t *testing.T) {
		client, work := newRepo(t)
		sha := commitFile(t, work, "a/b.txt", "hello")

		got, err := client.Show(t.Context(), sha, "a/b.txt")

		require.NoError(t, err)
		assert.Equal(t, []byte("hello"), got)
	})

	t.Run("fails for a missing path", func(t *testing.T) {
		client, work := newRepo(t)
		sha := commitFile(t, work, "a.txt", "x")

		got, err := client.Show(t.Context(), sha, "missing.txt")

		assert.Error(t, err)
		assert.Equal(t, []byte(nil), got)
	})
}

func TestClient_Exists(t *testing.T) {
	t.Run("true when the path exists", func(t *testing.T) {
		client, work := newRepo(t)
		sha := commitFile(t, work, "a/b.txt", "x")

		got, err := client.Exists(t.Context(), sha, "a/b.txt")

		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("false when the path is missing", func(t *testing.T) {
		client, work := newRepo(t)
		sha := commitFile(t, work, "a.txt", "x")

		got, err := client.Exists(t.Context(), sha, "b.txt")

		require.NoError(t, err)
		assert.False(t, got)
	})

	t.Run("errors for an unknown revision", func(t *testing.T) {
		client, work := newRepo(t)
		commitFile(t, work, "a.txt", "x")

		got, err := client.Exists(t.Context(), "deadbeef", "a.txt")

		assert.Error(t, err)
		assert.False(t, got)
	})
}

func TestClient_ChangedFiles(t *testing.T) {
	t.Run("lists files changed between two commits", func(t *testing.T) {
		client, work := newRepo(t)
		base := commitFile(t, work, "a.txt", "1")
		commitFile(t, work, "dir/b.txt", "2")
		head := commitFile(t, work, "a.txt", "3")

		got, err := client.ChangedFiles(t.Context(), base, head)

		require.NoError(t, err)
		assert.Equal(t, []string{"a.txt", "dir/b.txt"}, got)
	})

	t.Run("returns nothing when commits are equal", func(t *testing.T) {
		client, work := newRepo(t)
		sha := commitFile(t, work, "a.txt", "1")

		got, err := client.ChangedFiles(t.Context(), sha, sha)

		require.NoError(t, err)
		assert.Equal(t, []string(nil), got)
	})
}

func TestClient_Fetch(t *testing.T) {
	t.Run("fetches branches into remote tracking refs", func(t *testing.T) {
		client, work := newRepo(t)
		sha := commitFile(t, work, "a.txt", "1")
		gitRun(t, work, "push", "-q", "origin", "main:environments/app", "main:environments/app-next")
		gitRun(t, work, "update-ref", "-d", "refs/remotes/origin/environments/app")
		gitRun(t, work, "update-ref", "-d", "refs/remotes/origin/environments/app-next")

		err := client.Fetch(t.Context(), "environments/app", "environments/app-next")

		require.NoError(t, err)
		assert.Equal(t, sha, gitRun(t, work, "rev-parse", "refs/remotes/origin/environments/app"))
		assert.Equal(t, sha, gitRun(t, work, "rev-parse", "refs/remotes/origin/environments/app-next"))
	})

	t.Run("fails when a branch does not exist", func(t *testing.T) {
		client, work := newRepo(t)
		commitFile(t, work, "a.txt", "1")

		err := client.Fetch(t.Context(), "environments/nope")

		assert.Error(t, err)
	})
}

func TestClient_ResolveRemote(t *testing.T) {
	t.Run("resolves a remote tracking branch to its sha", func(t *testing.T) {
		client, work := newRepo(t)
		sha := commitFile(t, work, "a.txt", "1")
		gitRun(t, work, "push", "-q", "origin", "main:environments/app")

		got, err := client.ResolveRemote(t.Context(), "environments/app")

		require.NoError(t, err)
		assert.Equal(t, sha, got)
	})

	t.Run("fails for an unknown branch", func(t *testing.T) {
		client, work := newRepo(t)
		commitFile(t, work, "a.txt", "1")

		got, err := client.ResolveRemote(t.Context(), "environments/nope")

		assert.Error(t, err)
		assert.Equal(t, "", got)
	})
}

func TestClient_SameTree(t *testing.T) {
	t.Run("true when commits have the same tree", func(t *testing.T) {
		client, work := newRepo(t)
		first := commitFile(t, work, "a.txt", "1")
		gitRun(t, work, "commit", "-q", "--allow-empty", "-m", "empty")
		second := gitRun(t, work, "rev-parse", "HEAD")

		got, err := client.SameTree(t.Context(), first, second)

		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("false when trees differ", func(t *testing.T) {
		client, work := newRepo(t)
		first := commitFile(t, work, "a.txt", "1")
		second := commitFile(t, work, "a.txt", "2")

		got, err := client.SameTree(t.Context(), first, second)

		require.NoError(t, err)
		assert.False(t, got)
	})

	t.Run("errors for an unknown revision", func(t *testing.T) {
		client, work := newRepo(t)
		first := commitFile(t, work, "a.txt", "1")

		got, err := client.SameTree(t.Context(), first, "deadbeef")

		assert.Error(t, err)
		assert.False(t, got)
	})
}

func TestClient_IsAncestor(t *testing.T) {
	t.Run("true when the first commit is an ancestor", func(t *testing.T) {
		client, work := newRepo(t)
		first := commitFile(t, work, "a.txt", "1")
		second := commitFile(t, work, "a.txt", "2")

		got, err := client.IsAncestor(t.Context(), first, second)

		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("false when the first commit is not an ancestor", func(t *testing.T) {
		client, work := newRepo(t)
		first := commitFile(t, work, "a.txt", "1")
		second := commitFile(t, work, "a.txt", "2")

		got, err := client.IsAncestor(t.Context(), second, first)

		require.NoError(t, err)
		assert.False(t, got)
	})

	t.Run("errors for an unknown revision", func(t *testing.T) {
		client, work := newRepo(t)
		first := commitFile(t, work, "a.txt", "1")

		got, err := client.IsAncestor(t.Context(), first, "deadbeef")

		assert.Error(t, err)
		assert.False(t, got)
	})
}

func TestClient_ListRemoteBranches(t *testing.T) {
	t.Run("lists remote branches under a prefix", func(t *testing.T) {
		client, work := newRepo(t)
		commitFile(t, work, "a.txt", "1")
		gitRun(t, work, "push", "-q", "origin", "main", "main:environments/app", "main:environments/app-next")

		got, err := client.ListRemoteBranches(t.Context(), "environments/")

		require.NoError(t, err)
		assert.Equal(t, []string{"environments/app", "environments/app-next"}, got)
	})

	t.Run("returns nothing when no branch matches", func(t *testing.T) {
		client, work := newRepo(t)
		commitFile(t, work, "a.txt", "1")
		gitRun(t, work, "push", "-q", "origin", "main")

		got, err := client.ListRemoteBranches(t.Context(), "environments/")

		require.NoError(t, err)
		assert.Equal(t, []string(nil), got)
	})
}
