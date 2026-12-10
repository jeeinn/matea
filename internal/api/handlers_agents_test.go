package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jeeinn/matea/internal/agents"
	"github.com/jeeinn/matea/internal/auth"
	"github.com/jeeinn/matea/internal/config"
	"github.com/jeeinn/matea/internal/gitea"
	"github.com/jeeinn/matea/internal/store"
)

func TestAgentAPI_WorkbenchOnlyAndBindUnbind(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "api_agents.db"))
	require.NoError(t, err)
	defer db.Close()

	var giteaRequests []string
	var collabAdded []string
	giteaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		giteaRequests = append(giteaRequests, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/users/late-bot":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/users":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(gitea.UserResponse{ID: 10, Login: "late-bot"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/tokens"):
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(gitea.TokenResponse{SHA1: "late-token"})
		case r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/collaborators/"):
			collabAdded = append(collabAdded, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected Gitea API call: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer giteaSrv.Close()

	cfg := &config.Config{
		API: config.APIConfig{AuthToken: "test-bearer-token"},
		Gitea: config.GiteaConfig{
			URL:           giteaSrv.URL,
			AdminToken:    "admin-token",
			AutoProvision: true,
		},
	}
	mgr := agents.NewManager(db, &cfg.Gitea)
	reg := agents.NewRegistry()
	mgr.SetRegistry(reg)

	jwtMgr := auth.NewJWTManager("test-secret", 0)
	h := NewHandler(db, mgr, cfg, jwtMgr, nil, nil)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer test-bearer-token")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. 连续创建 2 个空 gitea_username 的纯工作台 Agent：即使带 repos 也不应调用 Gitea 或产生 repo_warnings
	rec := doJSON(http.MethodPost, "/api/agents", map[string]any{
		"name":           "wb-1",
		"gitea_username": "",
		"role":           "analyze",
		"provider":       "deepseek",
		"model":          "deepseek-chat",
		"repos":          []string{"acme/app"},
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Empty(t, giteaRequests)
	assert.NotContains(t, rec.Body.String(), "repo_warnings")

	rec2 := doJSON(http.MethodPost, "/api/agents", map[string]any{
		"name":     "wb-2",
		"role":     "coder",
		"provider": "deepseek",
		"model":    "deepseek-chat",
	})
	require.Equal(t, http.StatusCreated, rec2.Code, rec2.Body.String())
	assert.Empty(t, giteaRequests)

	var created struct {
		Agent AgentDTO `json:"agent"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	require.Greater(t, created.Agent.ID, int64(0))
	assert.Empty(t, created.Agent.GiteaUsername)

	// 2. PUT 补绑 gitea_username + repos：应触发 Gitea 建号并添加协作者
	rec = doJSON(http.MethodPut, "/api/agents/1", map[string]any{
		"name":           "wb-1-bound",
		"gitea_username": "late-bot",
		"role":           "analyze",
		"provider":       "deepseek",
		"model":          "deepseek-chat",
		"status":         "active",
		"repos":          []string{"acme/app"},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotEmpty(t, giteaRequests)
	require.Len(t, collabAdded, 1)
	assert.Equal(t, "/api/v1/repos/acme/app/collaborators/late-bot", collabAdded[0])

	got, err := db.GetAgent(1)
	require.NoError(t, err)
	assert.Equal(t, "late-bot", got.GiteaUsername)

	// 3. PUT 不传 gitea_username 字段时应保留原有绑定（向后兼容旧客户端）
	cfg.Gitea.AutoProvision = false
	mgr.ReloadGitea(&cfg.Gitea)
	rec = doJSON(http.MethodPut, "/api/agents/1", map[string]any{
		"name":     "wb-1-keep-binding",
		"role":     "analyze",
		"provider": "deepseek",
		"model":    "deepseek-chat",
		"status":   "active",
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got, err = db.GetAgent(1)
	require.NoError(t, err)
	assert.Equal(t, "late-bot", got.GiteaUsername, "omitting gitea_username must preserve existing binding")

	// 4. PUT 显式传 gitea_username: "" 解绑，不再调用 AddCollaboratorToRepos
	cfg.Gitea.AutoProvision = true
	mgr.ReloadGitea(&cfg.Gitea)
	reqCountBefore := len(giteaRequests)
	rec = doJSON(http.MethodPut, "/api/agents/1", map[string]any{
		"name":           "wb-1-unbound",
		"gitea_username": "",
		"role":           "analyze",
		"provider":       "deepseek",
		"model":          "deepseek-chat",
		"status":         "active",
		"repos":          []string{"acme/app"},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, reqCountBefore, len(giteaRequests), "unbinding must not call Gitea")
	got, err = db.GetAgent(1)
	require.NoError(t, err)
	assert.Empty(t, got.GiteaUsername)
	assert.Empty(t, got.GiteaToken)
}
