package api

import (
	"bytes"
	"encoding/json"
	"fmt"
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

func TestCompletedMissionStartAndDispatchConflictUntilReset(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "mission_gate.db"))
	require.NoError(t, err)
	defer db.Close()

	analyst := &store.Agent{
		Name: "arch-gate", GiteaUsername: "arch-gate", GiteaToken: "tok",
		Provider: "deepseek", Model: "m", Role: store.RoleAnalyze, Status: "active",
		MaxOutputTokens: 1024, MaxInputTokens: 4096, Temperature: 0.2, Timeout: "2m",
	}
	require.NoError(t, db.CreateAgent(analyst))

	proj := &store.Project{Name: "门禁项目", Slug: "gate-proj", Kind: store.ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))

	mission := &store.Mission{Title: "已完成的跨仓任务", ProjectID: proj.ID, Status: store.MissionStatusCompleted}
	require.NoError(t, db.CreateMission(mission))
	require.NoError(t, db.UpdateMissionStatus(mission.ID, store.MissionStatusCompleted, "done"))

	require.NoError(t, db.CreateMissionNodeRun(&store.MissionNodeRun{
		MissionID: mission.ID,
		NodeKey:   "architect_analyze",
		NodeType:  store.NodeTypeSingleAgent,
		Status:    store.NodeRunStatusSucceeded,
		Summary:   "分析已完成",
	}))
	require.NoError(t, db.CreateMissionWorkItem(&store.MissionWorkItem{
		MissionID: mission.ID,
		Repo:      "acme/pay-api",
		AgentID:   analyst.ID,
		Intent:    "已交付",
		Status:    store.WorkItemStatusMerged,
	}))

	disp := dispatcher.NewDispatcher(
		db,
		&config.GiteaConfig{URL: "http://127.0.0.1:3000"},
		&config.DispatcherConfig{MaxConcurrent: 1, QueueSize: 8},
		nil,
		&config.AgentsConfig{},
		sandbox.DefaultConfig(),
		config.DefaultMCPConfig(),
	)
	defer disp.Shutdown()

	cfg := &config.Config{API: config.APIConfig{AuthToken: "gate-token"}}
	h := NewHandler(db, nil, cfg, auth.NewJWTManager("gate-secret", 0), nil, nil)
	h.SetMissionController(disp)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			require.NoError(t, json.NewEncoder(&buf).Encode(body))
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer gate-token")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	startPath := fmt.Sprintf("/api/missions/%d/start", mission.ID)
	dispatchPath := fmt.Sprintf("/api/missions/%d/work-items/dispatch", mission.ID)
	resetPath := fmt.Sprintf("/api/missions/%d/reset", mission.ID)
	approvePath := fmt.Sprintf("/api/missions/%d/approve", mission.ID)

	rec := doJSON(http.MethodPost, startPath, map[string]any{"agent_id": analyst.ID})
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "已完成")

	rec = doJSON(http.MethodPost, dispatchPath, map[string]any{
		"work_items": []map[string]any{{"repo": "acme/pay-api", "agent_id": analyst.ID, "intent": "再派一次"}},
	})
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "已完成")

	rec = doJSON(http.MethodPost, approvePath, map[string]any{})
	require.Equal(t, http.StatusConflict, rec.Code)

	stillDone, err := db.GetMission(mission.ID)
	require.NoError(t, err)
	assert.Equal(t, store.MissionStatusCompleted, stillDone.Status)

	rec = doJSON(http.MethodPost, resetPath, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), store.MissionStatusDraft)

	runs, err := db.ListMissionNodeRuns(mission.ID)
	require.NoError(t, err)
	require.NotEmpty(t, runs)
	assert.Equal(t, store.NodeRunStatusCanceled, runs[0].Status)

	items, err := db.ListMissionWorkItems(mission.ID)
	require.NoError(t, err)
	require.NotEmpty(t, items)
	assert.Equal(t, store.WorkItemStatusCanceled, items[0].Status)

	rec = doJSON(http.MethodPost, startPath, map[string]any{"agent_id": analyst.ID})
	require.Equal(t, http.StatusAccepted, rec.Code)

	rec = doJSON(http.MethodPost, startPath, map[string]any{"agent_id": analyst.ID})
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "当前 Mission 正在执行或待审批，请先完成或重置")
}
