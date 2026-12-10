package store

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestP1TeamsAndProjectTeamBindings(t *testing.T) {
	db := newTestDB(t)

	proj := &Project{Name: "电商核心", Slug: "shop-p1", Kind: ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))

	specBytes, err := json.Marshal(DefaultStandardRDWorkflowSpec())
	require.NoError(t, err)

	team1 := &Team{
		Name:         "标准研发流",
		Category:     TeamCategoryRDPipeline,
		Mode:         TeamModeWorkflow,
		Description:  "架构分析 -> 契约审批 -> 分仓并行开发提 PR",
		WorkflowSpec: string(specBytes),
	}
	require.NoError(t, db.CreateTeam(team1))
	require.Greater(t, team1.ID, int64(0))

	team2 := &Team{
		Name:         "轻量快修流",
		Category:     TeamCategoryBugfix,
		Mode:         TeamModeWorkflow,
		Description:  "快速修复线上故障",
		WorkflowSpec: `{"nodes":[]}`,
	}
	require.NoError(t, db.CreateTeam(team2))

	// Update & Get
	team1.Description = "更新后的标准研发流"
	require.NoError(t, db.UpdateTeam(team1))
	gotTeam, err := db.GetTeam(team1.ID)
	require.NoError(t, err)
	assert.Equal(t, "更新后的标准研发流", gotTeam.Description)
	parsedSpec, err := gotTeam.ParseWorkflowSpec()
	require.NoError(t, err)
	assert.Len(t, parsedSpec.Nodes, 3)

	// Bind two teams to project; only first is_default=true should stay default
	require.NoError(t, db.SetProjectTeams(proj.ID, []ProjectTeamBinding{
		{TeamID: team1.ID, IsDefault: true, RepoBindings: `{"acme/be-api":"be-coder","acme/fe-app":"fe-coder"}`},
		{TeamID: team2.ID, IsDefault: true, RepoBindings: `{}`},
	}))

	details, err := db.ListProjectTeamsWithDetails(proj.ID)
	require.NoError(t, err)
	require.Len(t, details, 2)
	assert.Equal(t, team1.ID, details[0].TeamID)
	assert.True(t, details[0].IsDefault)
	assert.NotNil(t, details[0].Team)
	assert.Equal(t, "标准研发流", details[0].Team.Name)
	assert.False(t, details[1].IsDefault, "at most one binding may be default")

	// Delete team cascades project_teams binding
	require.NoError(t, db.DeleteTeam(team2.ID))
	details, err = db.ListProjectTeamsWithDetails(proj.ID)
	require.NoError(t, err)
	assert.Len(t, details, 1)
}

func TestP1NodeRunsWorkItemsAndConsolidations(t *testing.T) {
	db := newTestDB(t)

	proj := &Project{Name: "多仓平台", Slug: "multi-p1", Kind: ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))
	mission := &Mission{Title: "登录改版", ProjectID: proj.ID, Status: MissionStatusRunning}
	require.NoError(t, db.CreateMission(mission))

	// Node runs
	nr := &MissionNodeRun{
		MissionID: mission.ID,
		NodeKey:   "parallel_dev",
		NodeType:  NodeTypeParallelWorkItems,
		Status:    NodeRunStatusRunning,
		Summary:   "派发 2 个子仓",
	}
	require.NoError(t, db.CreateMissionNodeRun(nr))
	require.Greater(t, nr.ID, int64(0))
	assert.NotNil(t, nr.StartedAt)

	require.NoError(t, db.UpdateMissionNodeRunStatus(nr.ID, NodeRunStatusSucceeded, "全部提 PR", ""))
	gotNR, err := db.GetMissionNodeRun(nr.ID)
	require.NoError(t, err)
	assert.Equal(t, NodeRunStatusSucceeded, gotNR.Status)
	assert.Equal(t, "全部提 PR", gotNR.Summary)
	assert.NotNil(t, gotNR.FinishedAt)

	// Work items
	wi := &MissionWorkItem{
		MissionID:     mission.ID,
		NodeRunID:     nr.ID,
		VCSProviderID: 1,
		Repo:          "acme/be-api",
		Intent:        "新增 OIDC 回调",
		AgentID:       7,
		Status:        WorkItemStatusPending,
	}
	require.NoError(t, db.CreateMissionWorkItem(wi))
	require.NoError(t, db.UpdateMissionWorkItemTaskID(wi.ID, 55))
	require.NoError(t, db.UpdateMissionWorkItemStatus(wi.ID, WorkItemStatusPROpened, "matea/mission-1", 12, "http://gitea/acme/be-api/pulls/12"))

	byTask, err := db.GetMissionWorkItemByTaskID(55)
	require.NoError(t, err)
	require.NotNil(t, byTask)
	assert.Equal(t, wi.ID, byTask.ID)
	assert.Equal(t, WorkItemStatusPROpened, byTask.Status)
	assert.Equal(t, 12, byTask.PRNumber)
	assert.Equal(t, "http://gitea/acme/be-api/pulls/12", byTask.PRURL)

	// Memory consolidation runs
	proposalsJSON, err := json.Marshal([]MemoryProposal{
		{
			Op:        "ADD",
			PageKey:   "core/oidc-flow",
			Tier:      MemoryTierCore,
			Title:     "OIDC 登录流程",
			Summary:   "新增 OIDC 回调与会话交换",
			ContentMD: "## 流程\n前端跳转 -> 后端换 token",
			Tags:      []string{"oidc", "auth"},
		},
	})
	require.NoError(t, err)

	run := &MemoryConsolidationRun{
		ProjectID: proj.ID,
		MissionID: mission.ID,
		Status:    ConsolidationStatusPendingReview,
		Proposals: string(proposalsJSON),
	}
	require.NoError(t, db.CreateMemoryConsolidationRun(run))
	require.Greater(t, run.ID, int64(0))

	runs, err := db.ListMemoryConsolidationRuns(proj.ID, ConsolidationStatusPendingReview)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	parsed, err := runs[0].ParseProposals()
	require.NoError(t, err)
	require.Len(t, parsed, 1)
	assert.Equal(t, "core/oidc-flow", parsed[0].PageKey)

	require.NoError(t, db.UpdateMemoryConsolidationStatus(run.ID, ConsolidationStatusApplied, 1))
	gotRun, err := db.GetMemoryConsolidationRun(run.ID)
	require.NoError(t, err)
	assert.Equal(t, ConsolidationStatusApplied, gotRun.Status)
	assert.Equal(t, int64(1), gotRun.ReviewedBy)
	assert.NotNil(t, gotRun.AppliedAt)
}
