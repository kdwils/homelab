package github

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	gogithub "github.com/google/go-github/v85/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	return newTestClientWithMethod(t, "squash", handler)
}

func newTestClientWithMethod(t *testing.T, method string, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	gh, err := gogithub.NewClient(nil).WithEnterpriseURLs(srv.URL, srv.URL)
	require.NoError(t, err)
	client, err := NewClient(gh, "kdwils/homelab", method)
	require.NoError(t, err)
	return client
}

func TestNewClient(t *testing.T) {
	t.Run("splits the repository into owner and name", func(t *testing.T) {
		gh := gogithub.NewClient(nil)

		got, err := NewClient(gh, "kdwils/homelab", "rebase")

		require.NoError(t, err)
		assert.Equal(t, &Client{client: gh, owner: "kdwils", repo: "homelab", mergeMethod: "rebase"}, got)
	})

	t.Run("rejects a repository without a slash", func(t *testing.T) {
		got, err := NewClient(gogithub.NewClient(nil), "homelab", "squash")

		assert.Error(t, err)
		assert.Nil(t, got)
	})

	t.Run("rejects an empty owner", func(t *testing.T) {
		got, err := NewClient(gogithub.NewClient(nil), "/homelab", "squash")

		assert.Error(t, err)
		assert.Nil(t, got)
	})
}

func TestClient_FindOpenPR(t *testing.T) {
	t.Run("returns the open pull request", func(t *testing.T) {
		var gotQuery string
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query().Encode()
			assert.Equal(t, "/api/v3/repos/kdwils/homelab/pulls", r.URL.Path)
			io.WriteString(w, `[{"number":7,"title":"t","body":"b","head":{"sha":"abc"}}]`)
		})

		got, err := client.FindOpenPR(t.Context(), "environments/blog-next", "environments/blog")

		require.NoError(t, err)
		assert.Equal(t, &PullRequest{Number: 7, Title: "t", Body: "b", HeadSHA: "abc"}, got)
		assert.Equal(t, "base=environments%2Fblog&head=kdwils%3Aenvironments%2Fblog-next&per_page=1&state=open", gotQuery)
	})

	t.Run("returns nil when there is none", func(t *testing.T) {
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `[]`)
		})

		got, err := client.FindOpenPR(t.Context(), "h", "b")

		require.NoError(t, err)
		assert.Nil(t, got)
	})

	t.Run("wraps api errors", func(t *testing.T) {
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
		})

		got, err := client.FindOpenPR(t.Context(), "h", "b")

		assert.Error(t, err)
		assert.Nil(t, got)
	})
}

func TestClient_CreatePR(t *testing.T) {
	t.Run("posts the pull request", func(t *testing.T) {
		var gotBody map[string]any
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "/api/v3/repos/kdwils/homelab/pulls", r.URL.Path)
			require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"number":9,"title":"t","body":"b","head":{"sha":"abc"}}`)
		})

		got, err := client.CreatePR(t.Context(), NewPullRequest{Title: "t", Body: "b", Head: "h", Base: "base"})

		require.NoError(t, err)
		assert.Equal(t, PullRequest{Number: 9, Title: "t", Body: "b", HeadSHA: "abc"}, got)
		assert.Equal(t, map[string]any{"title": "t", "body": "b", "head": "h", "base": "base"}, gotBody)
	})

	t.Run("wraps api errors", func(t *testing.T) {
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"message":"boom"}`, http.StatusUnprocessableEntity)
		})

		got, err := client.CreatePR(t.Context(), NewPullRequest{Head: "h"})

		assert.Error(t, err)
		assert.Equal(t, PullRequest{}, got)
	})
}

func TestClient_UpdatePR(t *testing.T) {
	t.Run("patches title and body", func(t *testing.T) {
		var gotBody map[string]any
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPatch, r.Method)
			assert.Equal(t, "/api/v3/repos/kdwils/homelab/pulls/9", r.URL.Path)
			require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
			io.WriteString(w, `{"number":9}`)
		})

		err := client.UpdatePR(t.Context(), 9, "t", "b")

		require.NoError(t, err)
		assert.Equal(t, map[string]any{"title": "t", "body": "b"}, gotBody)
	})

	t.Run("wraps api errors", func(t *testing.T) {
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
		})

		err := client.UpdatePR(t.Context(), 9, "t", "b")

		assert.Error(t, err)
	})
}

func TestClient_GetPR(t *testing.T) {
	t.Run("returns the pull request with its head sha", func(t *testing.T) {
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api/v3/repos/kdwils/homelab/pulls/9", r.URL.Path)
			io.WriteString(w, `{"number":9,"title":"t","body":"b","head":{"sha":"abc"}}`)
		})

		got, err := client.GetPR(t.Context(), 9)

		require.NoError(t, err)
		assert.Equal(t, PullRequest{Number: 9, Title: "t", Body: "b", HeadSHA: "abc"}, got)
	})

	t.Run("wraps api errors", func(t *testing.T) {
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"message":"nope"}`, http.StatusNotFound)
		})

		got, err := client.GetPR(t.Context(), 9)

		assert.Error(t, err)
		assert.Equal(t, PullRequest{}, got)
	})
}

func TestClient_MergePR(t *testing.T) {
	t.Run("squash merges pinned to the head sha", func(t *testing.T) {
		var gotBody map[string]any
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPut, r.Method)
			assert.Equal(t, "/api/v3/repos/kdwils/homelab/pulls/9/merge", r.URL.Path)
			require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
			io.WriteString(w, `{"merged":true,"message":"ok"}`)
		})

		err := client.MergePR(t.Context(), 9, "abc")

		require.NoError(t, err)
		assert.Equal(t, map[string]any{"sha": "abc", "merge_method": "squash"}, gotBody)
	})

	t.Run("uses the configured merge method", func(t *testing.T) {
		var gotBody map[string]any
		client := newTestClientWithMethod(t, "rebase", func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
			io.WriteString(w, `{"merged":true,"message":"ok"}`)
		})

		err := client.MergePR(t.Context(), 9, "abc")

		require.NoError(t, err)
		assert.Equal(t, map[string]any{"sha": "abc", "merge_method": "rebase"}, gotBody)
	})

	t.Run("errors when the api refuses the merge", func(t *testing.T) {
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"message":"Head branch was modified"}`, http.StatusConflict)
		})

		err := client.MergePR(t.Context(), 9, "abc")

		assert.Error(t, err)
	})

	t.Run("errors when the response says not merged", func(t *testing.T) {
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"merged":false,"message":"nope"}`)
		})

		err := client.MergePR(t.Context(), 9, "abc")

		assert.ErrorContains(t, err, "not merged")
	})
}
