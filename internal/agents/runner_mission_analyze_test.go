package agents

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jeeinn/matea/internal/config"
	"github.com/jeeinn/matea/internal/llm"
	"github.com/jeeinn/matea/internal/sandbox"
	"github.com/jeeinn/matea/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type missionMockProvider struct {
	calls    int
	requests []*llm.ChatRequest
}

func (m *missionMockProvider) ChatCompletion(_ context.Context, req *llm.ChatRequest) (*llm.ChatResponse, error) {
	m.calls++
	m.requests = append(m.requests, req)
	// 第一轮主动调用 L1 project_memory_search 工具，第二轮返回综合方案
	if m.calls == 1 {
		return &llm.ChatResponse{
			ToolCalls: []llm.ToolCall{
				{
					ID: "call-1",
					Function: llm.FuncCall{
						Name:      "project_memory_search",
						Arguments: `{"query":"OIDC"}`,
					},
				},
			},
		}, nil
	}
	return &llm.ChatResponse{
		Content: "## 跨仓方案\n已结合项目共享记忆中的 OIDC 契约，建议同步改动 `be-api` 与 `fe-app`。",
	}, nil
}

func TestMissionAnalyzeRunnerInjectsL0AndExecutesL1MemoryTool(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "mission_runner.db"))
	require.NoError(t, err)
	defer db.Close()

	proj := &store.Project{Name: "全栈商城", Slug: "shop", Kind: store.ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))

	require.NoError(t, db.UpsertProjectMemory(&store.ProjectMemory{
		ProjectID: proj.ID,
		PageKey:   "arch/oidc",
		Tier:      store.MemoryTierCore,
		Title:     "OIDC 鉴权契约",
		Summary:   "统一由网关签发 OIDC 令牌",
		ContentMD: "所有前端请求携带 OIDC Bearer Token，后端校验 jwks",
		Tags:      []string{"oidc", "鉴权"},
	}, true, false))

	mission := &store.Mission{Title: "前后端登录页改版", ProjectID: proj.ID, Status: store.MissionStatusRunning}
	require.NoError(t, db.CreateMission(mission))
	require.NoError(t, db.SaveMissionDocument(&store.MissionDocument{
		MissionID: mission.ID,
		DocKey:    "prd",
		DocType:   store.DocTypePRD,
		Title:     "登录改版 PRD",
		ContentMD: "支持扫码登录与单点登出",
	}))

	agent := &store.Agent{
		Name:          "architect",
		GiteaUsername: "architect",
		GiteaToken:    "tok",
		Role:          store.RoleAnalyze,
		Provider:      "mock",
		Model:         "mock-model",
		Status:        "active",
	}
	require.NoError(t, db.CreateAgent(agent))

	task := &store.Task{
		Event:      "mission_analyze",
		AgentID:    agent.ID,
		TaskType:   "mission_analyze",
		Status:     store.StatusRunning,
		MissionID:  mission.ID,
		OutputSink: store.OutputSinkMissionDoc,
	}
	require.NoError(t, db.CreateTask(task))

	mockProv := &missionMockProvider{}
	reg := llm.NewRegistry(&config.LLMConfig{})
	reg.Register("mock", mockProv)

	sbCfg := sandbox.DefaultConfig()
	sbCfg.BaseDir = t.TempDir()
	factory := NewRunnerFactory(reg, nil, db, config.DefaultAgentDefaults(), config.DefaultAgentLoopConfig(), nil, nil, nil, sbCfg, nil, "")

	runner := factory.GetRunner("mission_analyze")
	res, err := runner.Run(context.Background(), task, agent)
	require.NoError(t, err)
	assert.Equal(t, "mission_doc", res.Action)
	assert.Contains(t, res.Content, "OIDC 契约")
	assert.Equal(t, 2, mockProv.calls, "expected 1 tool call round + 1 final answer")

	// 验证第一轮 user prompt 已注入 L0 摘要和 PRD 文档，且工具列表包含 project_memory_search
	require.GreaterOrEqual(t, len(mockProv.requests), 2)
	userMsg := mockProv.requests[0].Messages[1].Content
	assert.Contains(t, userMsg, "登录改版 PRD")
	assert.Contains(t, userMsg, "统一由网关签发 OIDC 令牌")

	// 验证第二轮 messages 包含工具返回的 L1 检索结果
	var foundToolResp bool
	for _, msg := range mockProv.requests[1].Messages {
		if msg.Role == "tool" && assert.NotEmpty(t, msg.Content) {
			assert.Contains(t, msg.Content, "arch/oidc")
			foundToolResp = true
		}
	}
	assert.True(t, foundToolResp, "expected L1 project_memory_search tool response in loop messages")
}

type singleShotCaptureProvider struct {
	calls    int
	requests []*llm.ChatRequest
	content  string
}

func (p *singleShotCaptureProvider) ChatCompletion(_ context.Context, req *llm.ChatRequest) (*llm.ChatResponse, error) {
	p.calls++
	p.requests = append(p.requests, req)
	return &llm.ChatResponse{Content: p.content, FinishReason: "stop"}, nil
}

func TestMissionAnalyzeRunnerFallsBackToSingleShotWhenModelToolsDenied(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "mission_notools.db"))
	require.NoError(t, err)
	defer db.Close()

	proj := &store.Project{Name: "知识项目", Slug: "kb", Kind: store.ProjectKindGeneral}
	require.NoError(t, db.CreateProject(proj))
	mission := &store.Mission{Title: "架构评估", ProjectID: proj.ID, Status: store.MissionStatusRunning}
	require.NoError(t, db.CreateMission(mission))

	agent := &store.Agent{
		Name:          "reasoner",
		GiteaUsername: "reasoner",
		GiteaToken:    "tok",
		Role:          store.RoleAnalyze,
		Provider:      "deepseek",
		Model:         "deepseek-reasoner",
		Status:        "active",
	}
	require.NoError(t, db.CreateAgent(agent))

	task := &store.Task{
		Event:      "mission_analyze",
		AgentID:    agent.ID,
		TaskType:   "mission_analyze",
		Status:     store.StatusRunning,
		MissionID:  mission.ID,
		OutputSink: store.OutputSinkMissionDoc,
	}
	require.NoError(t, db.CreateTask(task))

	prov := &singleShotCaptureProvider{content: "## 单轮分析结论"}
	reg := llm.NewRegistry(&config.LLMConfig{})
	reg.Register("deepseek", prov)

	sbCfg := sandbox.DefaultConfig()
	sbCfg.BaseDir = t.TempDir()
	factory := NewRunnerFactory(reg, nil, db, config.DefaultAgentDefaults(), config.DefaultAgentLoopConfig(), nil, nil, nil, sbCfg, nil, "")
	factory.SetModelMetaProvider(&stubModelMeta{
		defs: map[string]*config.ModelDefinition{
			"deepseek/deepseek-reasoner": {
				ID:            "deepseek-reasoner",
				SupportsTools: false,
			},
		},
	})

	res, err := factory.GetRunner("mission_analyze").Run(context.Background(), task, agent)
	require.NoError(t, err)
	assert.Equal(t, "mission_doc", res.Action)
	assert.Equal(t, "## 单轮分析结论", res.Content)
	assert.Equal(t, 1, prov.calls)
	require.Len(t, prov.requests, 1)
	assert.Empty(t, prov.requests[0].Tools, "known non-tool model must not receive tools payload")
	assert.NotContains(t, prov.requests[0].Messages[0].Content, "project_memory_search",
		"single-shot fallback system prompt must not instruct model to invoke tools")
}

// 遵循 origin/fix/sensenova-model-tools-gate 原则：稀疏/未知模型元数据（ID-only）不得被误杀，
// 应照常进入多轮工具循环。
func TestMissionAnalyzeRunnerAllowsSparseUnknownModelTools(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "mission_sparse.db"))
	require.NoError(t, err)
	defer db.Close()

	proj := &store.Project{Name: "知识项目", Slug: "kb-sparse", Kind: store.ProjectKindGeneral}
	require.NoError(t, db.CreateProject(proj))
	mission := &store.Mission{Title: "方案分析", ProjectID: proj.ID, Status: store.MissionStatusRunning}
	require.NoError(t, db.CreateMission(mission))

	agent := &store.Agent{
		Name:          "sn-agent",
		GiteaUsername: "sn-agent",
		GiteaToken:    "tok",
		Role:          store.RoleAnalyze,
		Provider:      "sensenova",
		Model:         "sensenova-6.8-flash-lite",
		Status:        "active",
	}
	require.NoError(t, db.CreateAgent(agent))

	task := &store.Task{
		Event:      "mission_analyze",
		AgentID:    agent.ID,
		TaskType:   "mission_analyze",
		Status:     store.StatusRunning,
		MissionID:  mission.ID,
		OutputSink: store.OutputSinkMissionDoc,
	}
	require.NoError(t, db.CreateTask(task))

	prov := &singleShotCaptureProvider{content: "## 分析完成"}
	reg := llm.NewRegistry(&config.LLMConfig{})
	reg.Register("sensenova", prov)

	sbCfg := sandbox.DefaultConfig()
	sbCfg.BaseDir = t.TempDir()
	factory := NewRunnerFactory(reg, nil, db, config.DefaultAgentDefaults(), config.DefaultAgentLoopConfig(), nil, nil, nil, sbCfg, nil, "")
	factory.SetModelMetaProvider(&stubModelMeta{
		defs: map[string]*config.ModelDefinition{
			"sensenova/sensenova-6.8-flash-lite": {
				ID:            "sensenova-6.8-flash-lite",
				Name:          "sensenova-6.8-flash-lite",
				SupportsTools: false, // sparse discovery-shaped zero-value
			},
		},
	})

	res, err := factory.GetRunner("mission_analyze").Run(context.Background(), task, agent)
	require.NoError(t, err)
	assert.Equal(t, "## 分析完成", res.Content)
	require.Len(t, prov.requests, 1)
	assert.NotEmpty(t, prov.requests[0].Tools, "sparse unknown model must stay allowed to use tools")
}

func TestAnalyzeRunnerLoopFallsBackToSingleShotWhenModelToolsDenied(t *testing.T) {
	prov := &singleShotCaptureProvider{content: "单轮 Issue 分析结果"}
	reg := llm.NewRegistry(&config.LLMConfig{})
	reg.Register("deepseek", prov)

	sb := newMinimalSandbox(t)
	factory := NewRunnerFactory(reg, nil, nil, config.DefaultAgentDefaults(), config.DefaultAgentLoopConfig(), nil, nil, nil, sandbox.DefaultConfig(), nil, "")
	factory.SetModelMetaProvider(&stubModelMeta{
		defs: map[string]*config.ModelDefinition{
			"deepseek/deepseek-reasoner": {
				ID:            "deepseek-reasoner",
				SupportsTools: false,
			},
		},
	})

	runner := NewAnalyzeRunner(factory)
	agent := &store.Agent{Provider: "deepseek", Model: "deepseek-reasoner", Role: store.RoleAnalyze}
	task := &store.Task{ID: 7, Repo: "owner/repo", IssueID: 1, TaskType: "analyze_issue", Context: "分析这个 issue"}

	res, err := runner.runAnalyzeLoop(context.Background(), task, agent, prov, sb)
	require.NoError(t, err)
	assert.Contains(t, res.Content, "单轮 Issue 分析结果")
	require.Len(t, prov.requests, 1)
	assert.Empty(t, prov.requests[0].Tools, "analyze loop must fall back to single-shot without tools for known non-tool model")
}
