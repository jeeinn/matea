package vcs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jeeinn/matea/internal/gitea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRepoFullName(t *testing.T) {
	owner, repo, err := ParseRepoFullName("acme/be-api")
	require.NoError(t, err)
	assert.Equal(t, "acme", owner)
	assert.Equal(t, "be-api", repo)

	owner, repo, err = ParseRepoFullName(" acme / fe-app ")
	require.NoError(t, err)
	assert.Equal(t, "acme", owner)
	assert.Equal(t, "fe-app", repo)

	for _, bad := range []string{"", "onlyname", "/repo", "owner/", "   /   "} {
		_, _, err := ParseRepoFullName(bad)
		assert.Error(t, err, "expected error for %q", bad)
	}
}

func TestGiteaProviderNilAndCanceledContext(t *testing.T) {
	p := NewGiteaProvider(nil)
	_, err := p.ListRepos(context.Background())
	require.Error(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p2 := NewGiteaProvider(gitea.NewClient("http://127.0.0.1:1", "tok"))
	_, err = p2.ListRepos(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

func TestGiteaProviderAdapterRoundTrip(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/search", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"full_name": "acme/fe-app", "name": "fe-app", "default_branch": "main"},
			},
		})
	})
	mux.HandleFunc("GET /api/v1/repos/acme/fe-app", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"default_branch": "main",
			"language":       "TypeScript",
			"clone_url":      "https://gitea.local/acme/fe-app.git",
			"ssh_url":        "git@gitea.local:acme/fe-app.git",
		})
	})
	mux.HandleFunc("GET /api/v1/repos/acme/fe-app/branches/main", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":   "main",
			"commit": map[string]any{"id": "abc1234"},
		})
	})
	mux.HandleFunc("GET /api/v1/repos/acme/fe-app/contents/README.md", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content":  "aGVsbG8=",
			"encoding": "base64",
		})
	})
	mux.HandleFunc("POST /api/v1/repos/acme/fe-app/pulls", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":       101,
			"number":   12,
			"title":    "feat: cross-repo",
			"html_url": "https://gitea.local/acme/fe-app/pulls/12",
		})
	})
	mux.HandleFunc("GET /api/v1/repos/acme/fe-app/pulls/12", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":       101,
			"number":   12,
			"title":    "feat: cross-repo",
			"state":    "open",
			"html_url": "https://gitea.local/acme/fe-app/pulls/12",
			"head":     map[string]any{"ref": "matea/hub-1", "sha": "deadbeef"},
			"base":     map[string]any{"ref": "main"},
		})
	})
	mux.HandleFunc("GET /api/v1/repos/acme/fe-app/pulls/12.diff", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("diff --git a/a.ts b/a.ts"))
	})
	mux.HandleFunc("GET /api/v1/repos/acme/fe-app/pulls/12/files", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"filename": "src/a.ts", "status": "modified", "additions": 3, "deletions": 1, "changes": 4},
		})
	})
	mux.HandleFunc("POST /api/v1/repos/acme/fe-app/issues/12/comments", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":   55,
			"body": "LGTM",
			"user": map[string]any{"login": "matea-review"},
		})
	})
	mux.HandleFunc("PATCH /api/v1/repos/acme/fe-app/issues/comments/55", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":55}`))
	})
	mux.HandleFunc("GET /api/v1/repos/acme/fe-app/issues/12/comments", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 55, "body": "LGTM updated", "user": map[string]any{"login": "matea-review"}},
		})
	})
	mux.HandleFunc("POST /api/v1/repos/acme/fe-app/keys", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 9, "title": "task-1", "fingerprint": "SHA256:xxx", "read_only": false,
		})
	})
	mux.HandleFunc("GET /api/v1/repos/acme/fe-app/keys", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 9, "title": "task-1", "fingerprint": "SHA256:xxx", "read_only": false},
		})
	})
	mux.HandleFunc("DELETE /api/v1/repos/acme/fe-app/keys/9", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx := context.Background()
	p := NewGiteaProvider(gitea.NewClient(srv.URL, "test-token"))

	assert.Equal(t, DriverGitea, p.Driver())
	assert.True(t, p.Capabilities().DeployKey)
	assert.True(t, p.Capabilities().AutoProvisionUser)

	repos, err := p.ListRepos(ctx)
	require.NoError(t, err)
	require.Len(t, repos, 1)
	assert.Equal(t, "acme/fe-app", repos[0].FullName)

	info, err := p.GetRepo(ctx, "acme", "fe-app")
	require.NoError(t, err)
	assert.Equal(t, "acme/fe-app", info.FullName)
	assert.Equal(t, "main", info.DefaultBranch)
	assert.Equal(t, "git@gitea.local:acme/fe-app.git", info.SSHURL)

	branch, err := p.GetBranch(ctx, "acme", "fe-app", "main")
	require.NoError(t, err)
	assert.Equal(t, "abc1234", branch.HeadSHA)

	content, err := p.GetFileContent(ctx, "acme", "fe-app", "main", "README.md")
	require.NoError(t, err)
	assert.Equal(t, "aGVsbG8=", content)

	createdPR, err := p.CreatePR(ctx, "acme", "fe-app", CreatePRRequest{
		Title: "feat: cross-repo", Body: "body", Head: "matea/hub-1", Base: "main",
	})
	require.NoError(t, err)
	assert.Equal(t, 12, createdPR.Number)

	pr, err := p.GetPR(ctx, "acme", "fe-app", 12)
	require.NoError(t, err)
	assert.Equal(t, "matea/hub-1", pr.HeadRef)
	assert.Equal(t, "deadbeef", pr.HeadSHA)
	assert.Equal(t, "main", pr.BaseRef)

	diff, err := p.GetPRDiff(ctx, "acme", "fe-app", 12)
	require.NoError(t, err)
	assert.Contains(t, diff, "diff --git")

	files, err := p.GetPRFiles(ctx, "acme", "fe-app", 12)
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, "src/a.ts", files[0].Filename)

	posted, err := p.PostComment(ctx, "acme", "fe-app", 12, "LGTM")
	require.NoError(t, err)
	assert.Equal(t, 55, posted.ID)
	assert.Equal(t, "matea-review", posted.Author)

	require.NoError(t, p.EditComment(ctx, "acme", "fe-app", 55, "LGTM updated"))

	comments, err := p.ListComments(ctx, "acme", "fe-app", 12)
	require.NoError(t, err)
	require.Len(t, comments, 1)
	assert.Equal(t, "LGTM updated", comments[0].Body)

	dk, err := p.CreateDeployKey(ctx, "acme", "fe-app", "task-1", "ssh-ed25519 AAAA", false)
	require.NoError(t, err)
	assert.Equal(t, int64(9), dk.ID)

	dks, err := p.ListDeployKeys(ctx, "acme", "fe-app")
	require.NoError(t, err)
	require.Len(t, dks, 1)

	require.NoError(t, p.DeleteDeployKey(ctx, "acme", "fe-app", 9))
}
