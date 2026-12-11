package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jeeinn/matea/internal/config"
	"github.com/jeeinn/matea/internal/llm"
	"github.com/jeeinn/matea/internal/sandbox"
	"github.com/jeeinn/matea/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMissionPipelineEndToEndWithWorkItemsAndConsolidation(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	// Create mock Gitea server for PR comment writeback
	giteaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id": 100}`))
	}))
	defer giteaSrv.Close()

	// Create analyst + two coders
	analyst := &store.Agent{
		Name: "architect", GiteaUsername: "arch-bot", GiteaToken: "tok",
		Provider: "mock", Model: "m1", Role: store.RoleAnalyze, Status: "active",
		MaxOutputTokens: 1024, MaxInputTokens: 4096, Temperature: 0.2, Timeout: "2m",
	}
	require.NoError(t, db.CreateAgent(analyst))

	beCoder := &store.Agent{
		Name: "be-coder", GiteaUsername: "be-bot", GiteaToken: "tok",
		Provider: "mock", Model: "m1", Role: store.RoleCoder, Status: "active",
		MaxOutputTokens: 1024, MaxInputTokens: 4096, Temperature: 0.2, Timeout: "2m",
	}
	require.NoError(t, db.CreateAgent(beCoder))

	feCoder := &store.Agent{
		Name: "fe-coder", GiteaUsername: "fe-bot", GiteaToken: "tok",
		Provider: "mock", Model: "m1", Role: store.RoleCoder, Status: "active",
		MaxOutputTokens: 1024, MaxInputTokens: 4096, Temperature: 0.2, Timeout: "2m",
	}
	require.NoError(t, db.CreateAgent(feCoder))

	// VCS Provider + multi-repo Project
	vp := &store.VCSProviderRecord{Name: "gitea-local", Driver: "gitea", BaseURL: giteaSrv.URL}
	require.NoError(t, db.CreateVCSProvider(vp))

	proj := &store.Project{Name: "商城核心", Slug: "shop-pipe", Kind: store.ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))
	require.NoError(t, db.SetProjectRepos(proj.ID, []store.ProjectRepo{
		{VCSProviderID: vp.ID, RepoFullName: "acme/be-api", RoleTag: "backend", IsPrimary: true},
		{VCSProviderID: vp.ID, RepoFullName: "acme/fe-app", RoleTag: "frontend"},
	}))

	// Standard RD Team bound to Project with repo_bindings
	specBytes, err := json.Marshal(store.DefaultStandardRDWorkflowSpec())
	require.NoError(t, err)
	team := &store.Team{
		Name:         "标准全栈研发流",
		Category:     store.TeamCategoryRDPipeline,
		Mode:         store.TeamModeWorkflow,
		WorkflowSpec: string(specBytes),
	}
	require.NoError(t, db.CreateTeam(team))
	require.NoError(t, db.SetProjectTeams(proj.ID, []store.ProjectTeamBinding{
		{
			TeamID:       team.ID,
			IsDefault:    true,
			RepoBindings: `{"be-coder":"acme/be-api","fe-coder":"acme/fe-app"}`,
		},
	}))

	// Create Mission bound to Team with PRD
	mission := &store.Mission{
		Title:     "前后端 OIDC 联合改造",
		ProjectID: proj.ID,
		TeamID:    team.ID,
		Status:    store.MissionStatusDraft,
	}
	require.NoError(t, db.CreateMission(mission))
	require.NoError(t, db.SaveMissionDocument(&store.MissionDocument{
		MissionID:  mission.ID,
		DocKey:     "prd",
		DocType:    store.DocTypePRD,
		Title:      "OIDC PRD",
		ContentMD:  "后端新增 /oidc/callback，前端增加 OIDC 登录按钮",
		AuthorType: "human",
	}))

	// Mock LLM provider returning proposals JSON for MemoryConsolidator
	reg := llm.NewRegistry(nil)
	reg.Register("mock", &countingLLMProvider{
		fn: func(ctx context.Context, req *llm.ChatRequest) (*llm.ChatResponse, error) {
			return &llm.ChatResponse{
				Content: `[{"op":"ADD","page_key":"core/oidc","tier":"core","title":"OIDC 登录架构","summary":"前后端 OIDC 回调规范","content_md":"新增 /oidc/callback 接口与前端跳转","tags":["oidc","登录"]}]`,
			}, nil
		},
	})

	d := NewDispatcher(
		db,
		&config.GiteaConfig{URL: giteaSrv.URL, AdminToken: "admin-tok"},
		&config.DispatcherConfig{MaxConcurrent: 2, QueueSize: 16},
		reg,
		&config.AgentsConfig{},
		sandbox.DefaultConfig(),
		config.DefaultMCPConfig(),
	)
	defer d.Shutdown()

	// Step 1: StartMission freezes snapshot and dispatches node 0 (architect_analyze)
	startedMission, analyzeTask, err := d.StartMission(mission.ID, 0, "聚焦接口契约", false)
	require.NoError(t, err)
	require.NotNil(t, analyzeTask)
	assert.Equal(t, store.MissionStatusRunning, startedMission.Status)
	assert.Equal(t, "architect_analyze", startedMission.CurrentNodeKey)
	assert.Equal(t, analyst.ID, analyzeTask.AgentID)
	assert.Greater(t, analyzeTask.NodeRunID, int64(0))
	assert.Contains(t, startedMission.TeamSnapshot, "标准全栈研发流")

	// Simulate analyze task completion via Executor.finalizeTaskResult
	analyzeTask.Result = "## 接口契约\n- be-api: POST /oidc/callback\n- fe-app: 跳转登录页"
	d.executor.finalizeTaskResult(analyzeTask, nil)

	// Mission must now have moved automatically to node 1 (contract_approval human_gate)
	afterAnalyze, err := db.GetMission(mission.ID)
	require.NoError(t, err)
	assert.Equal(t, store.MissionStatusWaitingApproval, afterAnalyze.Status)
	assert.Equal(t, "contract_approval", afterAnalyze.CurrentNodeKey)

	briefDoc, err := db.GetActiveMissionDocument(mission.ID, "shared_brief")
	require.NoError(t, err)
	require.NotNil(t, briefDoc)
	assert.Contains(t, briefDoc.ContentMD, "/oidc/callback")

	// Step 2: Approve human_gate -> auto-dispatches parallel_work_items for both repos using repo_bindings
	approvedMission, workItems, err := d.ApproveMissionNode(mission.ID, nil, false)
	require.NoError(t, err)
	assert.Equal(t, store.MissionStatusRunning, approvedMission.Status)
	assert.Equal(t, "parallel_dev", approvedMission.CurrentNodeKey)
	require.Len(t, workItems, 2)

	wiByRepo := map[string]*store.MissionWorkItem{}
	for _, wi := range workItems {
		wiByRepo[wi.Repo] = wi
	}
	require.Contains(t, wiByRepo, "acme/be-api")
	require.Contains(t, wiByRepo, "acme/fe-app")
	assert.Equal(t, beCoder.ID, wiByRepo["acme/be-api"].AgentID)
	assert.Equal(t, feCoder.ID, wiByRepo["acme/fe-app"].AgentID)

	// Verify generated solve_issue tasks carry PRD + shared_brief context
	beTask, err := db.GetTask(wiByRepo["acme/be-api"].TaskID)
	require.NoError(t, err)
	assert.Equal(t, "solve_issue", beTask.TaskType)
	assert.Equal(t, store.OutputSinkVCS, beTask.OutputSink)
	assert.Equal(t, wiByRepo["acme/be-api"].ID, beTask.WorkItemID)
	assert.Contains(t, beTask.Context, "OIDC")
	assert.Contains(t, beTask.Context, "/oidc/callback")

	feTask, err := db.GetTask(wiByRepo["acme/fe-app"].TaskID)
	require.NoError(t, err)

	// Step 3: First work item finishes (PR #11) -> Mission stays running until second finishes
	beTask.PRID = 11
	beTask.Result = "后端 OIDC 已完成"
	d.executor.finalizeTaskResult(beTask, nil)

	midMission, err := db.GetMission(mission.ID)
	require.NoError(t, err)
	assert.Equal(t, store.MissionStatusRunning, midMission.Status)

	gotBE, err := db.GetMissionWorkItem(wiByRepo["acme/be-api"].ID)
	require.NoError(t, err)
	assert.Equal(t, store.WorkItemStatusPROpened, gotBE.Status)
	assert.Equal(t, 11, gotBE.PRNumber)
	assert.Contains(t, gotBE.PRURL, "/acme/be-api/pulls/11")

	// Step 4: Second work item finishes (PR #22) -> Node succeeds -> Mission completes -> async MemoryConsolidator fires
	feTask.PRID = 22
	feTask.Result = "前端 OIDC 已完成"
	d.executor.finalizeTaskResult(feTask, nil)

	finalMission, err := db.GetMission(mission.ID)
	require.NoError(t, err)
	assert.Equal(t, store.MissionStatusCompleted, finalMission.Status)
	assert.Equal(t, "done", finalMission.CurrentNodeKey)

	// Wait briefly for async MemoryConsolidator goroutine
	var runs []*store.MemoryConsolidationRun
	require.Eventually(t, func() bool {
		runs, err = db.ListMemoryConsolidationRuns(proj.ID, store.ConsolidationStatusPendingReview)
		return err == nil && len(runs) == 1
	}, 3*time.Second, 30*time.Millisecond)

	// Step 5: Approve consolidation run -> writes memory with confidence 0.90
	appliedRun, err := d.ApproveMemoryConsolidation(runs[0].ID, 1)
	require.NoError(t, err)
	assert.Equal(t, store.ConsolidationStatusApplied, appliedRun.Status)

	mem, err := db.GetActiveProjectMemory(proj.ID, "core/oidc")
	require.NoError(t, err)
	require.NotNil(t, mem)
	assert.Equal(t, store.MemoryConfirmedConfidence, mem.Confidence)
	assert.Equal(t, mission.ID, mem.SourceMissionID)
}

func TestWorkItemFailureBlocksMissionAndConsolidatorRespectsPinnedMemory(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	coder := createTestAgent(t, db)
	proj := &store.Project{Name: "P2", Slug: "p2-fail", Kind: store.ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))

	// Create a pinned memory that must NOT be overwritten by consolidation approval
	require.NoError(t, db.UpsertProjectMemory(&store.ProjectMemory{
		ProjectID:  proj.ID,
		PageKey:    "core/immutable",
		Tier:       store.MemoryTierCore,
		Title:      "不可自动覆盖规范",
		ContentMD:  "原始置顶内容",
		Confidence: 0.90,
		Pinned:     true,
	}, true, true))

	mission := &store.Mission{Title: "失败阻断与置顶保护", ProjectID: proj.ID, Status: store.MissionStatusRunning}
	require.NoError(t, db.CreateMission(mission))

	d := NewDispatcher(db, &config.GiteaConfig{}, &config.DispatcherConfig{MaxConcurrent: 1, QueueSize: 8}, nil, &config.AgentsConfig{}, sandbox.DefaultConfig(), config.DefaultMCPConfig())
	defer d.Shutdown()

	items, err := d.DispatchMissionWorkItems(mission.ID, []WorkItemSpec{
		{Repo: "acme/svc", AgentID: coder.ID, Intent: "修复接口"},
	}, false)
	require.NoError(t, err)
	require.Len(t, items, 1)

	task, err := db.GetTask(items[0].TaskID)
	require.NoError(t, err)
	d.executor.finalizeTaskResult(task, errors.New("compile failed"))

	gotWI, err := db.GetMissionWorkItem(items[0].ID)
	require.NoError(t, err)
	assert.Equal(t, store.WorkItemStatusFailed, gotWI.Status)

	gotMission, err := db.GetMission(mission.ID)
	require.NoError(t, err)
	assert.Equal(t, store.MissionStatusBlocked, gotMission.Status)

	// Deterministic fallback consolidation (no LLM configured) + pinned protection test
	run, err := d.ConsolidateMissionMemories(context.Background(), mission.ID)
	require.NoError(t, err)
	assert.Equal(t, store.ConsolidationStatusPendingReview, run.Status)
	proposals, err := run.ParseProposals()
	require.NoError(t, err)
	require.Len(t, proposals, 1)
	assert.Equal(t, store.MemoryTierEpisodic, proposals[0].Tier)

	// Create a consolidation run attempting to supersede the pinned memory + add a new one
	mixedJSON, _ := json.Marshal([]store.MemoryProposal{
		{Op: "SUPERSEDE", PageKey: "core/immutable", Tier: "core", Title: "企图覆盖", ContentMD: "新内容"},
		{Op: "ADD", PageKey: "episodic/ok", Tier: "episodic", Title: "正常入库", ContentMD: "可入库内容"},
	})
	pinnedRun := &store.MemoryConsolidationRun{
		ProjectID: proj.ID,
		MissionID: mission.ID,
		Status:    store.ConsolidationStatusPendingReview,
		Proposals: string(mixedJSON),
	}
	require.NoError(t, db.CreateMemoryConsolidationRun(pinnedRun))

	_, err = d.ApproveMemoryConsolidation(pinnedRun.ID, 1)
	require.NoError(t, err)

	pinnedMem, err := db.GetActiveProjectMemory(proj.ID, "core/immutable")
	require.NoError(t, err)
	assert.Equal(t, "原始置顶内容", pinnedMem.ContentMD, "pinned memory must remain untouched")
	assert.Equal(t, 1, pinnedMem.Version)

	addedMem, err := db.GetActiveProjectMemory(proj.ID, "episodic/ok")
	require.NoError(t, err)
	require.NotNil(t, addedMem)
	assert.Equal(t, store.MemoryConfirmedConfidence, addedMem.Confidence)
}
