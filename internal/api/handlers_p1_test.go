package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/jeeinn/matea/internal/auth"
	"github.com/jeeinn/matea/internal/config"
	"github.com/jeeinn/matea/internal/dispatcher"
	"github.com/jeeinn/matea/internal/sandbox"
	"github.com/jeeinn/matea/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestP1APIEndpointsEndToEnd(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "api_p1.db"))
	require.NoError(t, err)
	defer db.Close()

	analyst := &store.Agent{
		Name: "arch-1", GiteaUsername: "arch1", GiteaToken: "tok",
		Provider: "deepseek", Model: "m", Role: store.RoleAnalyze, Status: "active",
		MaxOutputTokens: 1024, MaxInputTokens: 4096, Temperature: 0.2, Timeout: "2m",
	}
	require.NoError(t, db.CreateAgent(analyst))

	coder := &store.Agent{
		Name: "coder-1", GiteaUsername: "coder1", GiteaToken: "tok",
		Provider: "deepseek", Model: "m", Role: store.RoleCoder, Status: "active",
		MaxOutputTokens: 1024, MaxInputTokens: 4096, Temperature: 0.2, Timeout: "2m",
	}
	require.NoError(t, db.CreateAgent(coder))

	disp := dispatcher.NewDispatcher(
		db,
		&config.GiteaConfig{URL: "http://127.0.0.1:3000"},
		&config.DispatcherConfig{MaxConcurrent: 1, QueueSize: 16},
		nil,
		&config.AgentsConfig{},
		sandbox.DefaultConfig(),
		config.DefaultMCPConfig(),
	)
	defer disp.Shutdown()

	cfg := &config.Config{API: config.APIConfig{AuthToken: "p1-token"}}
	jwtMgr := auth.NewJWTManager("p1-secret", 0)
	h := NewHandler(db, nil, cfg, jwtMgr, nil, nil)
	h.SetMissionController(disp)

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer p1-token")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Get presets & create standard RD team from preset
	rec := doJSON("GET", "/api/teams/presets", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "standard_rd")

	rec = doJSON("POST", "/api/teams", map[string]any{
		"preset": "standard_rd",
		"name":   "全栈标准研发流",
	})
	require.Equal(t, http.StatusCreated, rec.Code)
	var createdTeam store.Team
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &createdTeam))
	require.Greater(t, createdTeam.ID, int64(0))

	// Update team
	rec = doJSON("PUT", "/api/teams/1", map[string]any{
		"name":        "全栈标准研发流",
		"description": "已更新描述",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "已更新描述")

	// 2. Create VCS provider & Project & bind Team
	rec = doJSON("POST", "/api/vcs-providers", map[string]any{
		"name": "gitea-p1", "driver": "gitea", "base_url": "http://127.0.0.1:3000",
	})
	require.Equal(t, http.StatusCreated, rec.Code)

	rec = doJSON("POST", "/api/projects", map[string]any{
		"name": "支付系统", "slug": "pay-p1", "kind": "software",
		"repos": []map[string]any{
			{"vcs_provider_id": 1, "repo_full_name": "acme/pay-api", "role_tag": "backend", "is_primary": true},
		},
	})
	require.Equal(t, http.StatusCreated, rec.Code)

	rec = doJSON("PUT", "/api/projects/1/teams", map[string]any{
		"teams": []map[string]any{
			{
				"team_id":       createdTeam.ID,
				"is_default":    true,
				"repo_bindings": map[string]string{"acme/pay-api": "coder-1"},
			},
		},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "全栈标准研发流")

	rec = doJSON("GET", "/api/projects/1/teams", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "pay-api")

	// 3. Create Mission with Team & start pipeline
	rec = doJSON("POST", "/api/missions", map[string]any{
		"title":       "新增微信退款",
		"project_id":  1,
		"team_id":     createdTeam.ID,
		"prd_content": "支持部分退款与幂等重试",
	})
	require.Equal(t, http.StatusCreated, rec.Code)

	rec = doJSON("POST", "/api/missions/1/start", map[string]any{})
	require.Equal(t, http.StatusAccepted, rec.Code)
	assert.Contains(t, rec.Body.String(), "architect_analyze")

	// 4. GET /api/missions/1 returns node_runs, work_items, consolidations
	rec = doJSON("GET", "/api/missions/1", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var detail map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detail))
	assert.Contains(t, detail, "node_runs")
	assert.Contains(t, detail, "work_items")
	assert.Contains(t, detail, "consolidations")

	// 5. Explicit work-items dispatch
	rec = doJSON("POST", "/api/missions/1/work-items/dispatch", map[string]any{
		"work_items": []map[string]any{
			{"repo": "acme/pay-api", "agent_id": coder.ID, "intent": "新增退款接口"},
		},
	})
	require.Equal(t, http.StatusAccepted, rec.Code)
	assert.Contains(t, rec.Body.String(), "acme/pay-api")

	// 6. Trigger memory consolidation & approve via project endpoint
	rec = doJSON("POST", "/api/missions/1/consolidate", nil)
	require.Equal(t, http.StatusCreated, rec.Code)
	var run store.MemoryConsolidationRun
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &run))
	assert.Equal(t, store.ConsolidationStatusPendingReview, run.Status)

	rec = doJSON("GET", "/api/projects/1/memory-consolidations", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "pending_review")

	rec = doJSON("POST", "/api/projects/1/memory-consolidations/1/approve", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "applied")

	// Trigger a second consolidation & reject it
	rec = doJSON("POST", "/api/missions/1/consolidate", nil)
	require.Equal(t, http.StatusCreated, rec.Code)
	rec = doJSON("POST", "/api/projects/1/memory-consolidations/2/reject", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "rejected")
}
