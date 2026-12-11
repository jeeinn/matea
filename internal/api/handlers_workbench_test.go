package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/jeeinn/matea/internal/auth"
	"github.com/jeeinn/matea/internal/config"
	"github.com/jeeinn/matea/internal/dispatcher"
	"github.com/jeeinn/matea/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeMissionController struct {
	calledMissionID int64
	calledAgentID   int64
}

func (f *fakeMissionController) EnqueueMissionAnalyze(missionID, agentID int64, _ string, _ bool) (*store.Task, error) {
	f.calledMissionID = missionID
	f.calledAgentID = agentID
	return &store.Task{ID: 99, MissionID: missionID, AgentID: agentID, TaskType: "mission_analyze", Status: store.StatusPending}, nil
}

func (f *fakeMissionController) StartMission(missionID, overrideAgentID int64, extraPrompt string, force bool) (*store.Mission, *store.Task, error) {
	t, err := f.EnqueueMissionAnalyze(missionID, overrideAgentID, extraPrompt, force)
	return &store.Mission{ID: missionID, Status: store.MissionStatusRunning}, t, err
}

func (f *fakeMissionController) ApproveMissionNode(missionID int64, _ []dispatcher.WorkItemSpec, _ bool) (*store.Mission, []*store.MissionWorkItem, error) {
	return &store.Mission{ID: missionID, Status: store.MissionStatusCompleted, CurrentNodeKey: "done"}, nil, nil
}

func (f *fakeMissionController) DispatchMissionWorkItems(_ int64, _ []dispatcher.WorkItemSpec, _ bool) ([]*store.MissionWorkItem, error) {
	return nil, nil
}

func (f *fakeMissionController) ResetMission(missionID int64) (*store.Mission, error) {
	return &store.Mission{ID: missionID, Status: store.MissionStatusDraft}, nil
}

func (f *fakeMissionController) ConsolidateMissionMemories(_ context.Context, missionID int64) (*store.MemoryConsolidationRun, error) {
	return &store.MemoryConsolidationRun{ID: 1, MissionID: missionID, Status: store.ConsolidationStatusPendingReview, Proposals: "[]"}, nil
}

func (f *fakeMissionController) ApproveMemoryConsolidation(runID, _ int64) (*store.MemoryConsolidationRun, error) {
	return &store.MemoryConsolidationRun{ID: runID, Status: store.ConsolidationStatusApplied, Proposals: "[]"}, nil
}

func (f *fakeMissionController) RejectMemoryConsolidation(runID, _ int64) (*store.MemoryConsolidationRun, error) {
	return &store.MemoryConsolidationRun{ID: runID, Status: store.ConsolidationStatusRejected, Proposals: "[]"}, nil
}

func TestWorkbenchAPIEndpoints(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "api_workbench.db"))
	require.NoError(t, err)
	defer db.Close()

	cfg := &config.Config{
		API: config.APIConfig{AuthToken: "test-bearer-token"},
	}
	jwtMgr := auth.NewJWTManager("test-secret", 0)
	h := NewHandler(db, nil, cfg, jwtMgr, nil, nil)
	mc := &fakeMissionController{}
	h.SetMissionController(mc)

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

	// 1. 创建 VCS Provider
	rec := doJSON("POST", "/api/vcs-providers", map[string]any{
		"name":     "local-gitea",
		"driver":   "gitea",
		"base_url": "http://127.0.0.1:3000",
	})
	require.Equal(t, http.StatusCreated, rec.Code)

	// 2. 创建跨仓 Project
	rec = doJSON("POST", "/api/projects", map[string]any{
		"name": "商城核心",
		"slug": "shop-core",
		"kind": "software",
		"repos": []map[string]any{
			{"vcs_provider_id": 1, "repo_full_name": "acme/be-api", "role_tag": "backend", "is_primary": true},
			{"vcs_provider_id": 1, "repo_full_name": "acme/fe-app", "role_tag": "frontend"},
		},
	})
	require.Equal(t, http.StatusCreated, rec.Code)

	// 3. 写入并检索 Project Shared Memory
	rec = doJSON("POST", "/api/projects/1/memories", map[string]any{
		"page_key":   "proc/testing",
		"tier":       "procedural",
		"title":      "回归测试流程",
		"summary":    "执行 go test ./...",
		"content_md": "提交 PR 前必须跑通契约测试与单元测试",
		"tags":       []string{"测试流程", "go-test"},
	})
	require.Equal(t, http.StatusCreated, rec.Code)

	rec = doJSON("GET", "/api/projects/1/memories/search?q=%E6%B5%8B%E8%AF%95%E6%B5%81%E7%A8%8B", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "proc/testing")

	// 4. 创建独立 Mission（附带初始 PRD）
	rec = doJSON("POST", "/api/missions", map[string]any{
		"title":       "前后端登录改版",
		"project_id":  1,
		"prd_content": "支持 OIDC 与扫码登录",
	})
	require.Equal(t, http.StatusCreated, rec.Code)

	// 5. Dash 拉取 Mission 卡片列表
	rec = doJSON("GET", "/api/missions", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "前后端登录改版")
	assert.Contains(t, rec.Body.String(), "商城核心")

	// 6. 启动 Mission 分析任务
	rec = doJSON("POST", "/api/missions/1/start", map[string]any{"agent_id": 5})
	require.Equal(t, http.StatusAccepted, rec.Code)
	assert.Equal(t, int64(1), mc.calledMissionID)
	assert.Equal(t, int64(5), mc.calledAgentID)

	// 7. 人工审批完成 Mission
	rec = doJSON("POST", "/api/missions/1/approve", map[string]any{"status": "completed"})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"completed"`)
}
