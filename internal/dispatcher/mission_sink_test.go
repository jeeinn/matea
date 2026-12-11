package dispatcher

import (
	"errors"
	"testing"

	"github.com/jeeinn/matea/internal/config"
	"github.com/jeeinn/matea/internal/sandbox"
	"github.com/jeeinn/matea/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMissionDocSinkWritesVersionedDocAndAdvancesMission(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	agent := createTestAgent(t, db)
	proj := &store.Project{Name: "跨仓系统", Slug: "cross-sys", Kind: store.ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))

	mission := &store.Mission{Title: "前后端登录改版", ProjectID: proj.ID, Status: store.MissionStatusRunning}
	require.NoError(t, db.CreateMission(mission))

	task := &store.Task{
		Event:      "mission_analyze",
		AgentID:    agent.ID,
		TaskType:   "mission_analyze",
		Status:     store.StatusRunning,
		Result:     "## 影响范围\n- `be-api`: 新增 OIDC 回调\n- `fe-app`: 切换登录重定向",
		MissionID:  mission.ID,
		OutputSink: store.OutputSinkMissionDoc,
	}
	require.NoError(t, db.CreateTask(task))

	exec := NewExecutor(1, 0, config.AgentConcurrencyParallel, nil, db, config.DefaultAgentDefaults(), config.DefaultAgentLoopConfig(), sandbox.DefaultConfig(), config.DefaultMCPConfig())
	exec.RegisterOutputSink(store.OutputSinkMissionDoc, NewMissionDocSink(db))

	exec.finalizeTaskResult(task, nil)

	gotTask, err := db.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, store.StatusSuccess, gotTask.Status)

	gotMission, err := db.GetMission(mission.ID)
	require.NoError(t, err)
	assert.Equal(t, store.MissionStatusWaitingApproval, gotMission.Status)
	assert.Equal(t, "review_brief", gotMission.CurrentNodeKey)

	doc, err := db.GetActiveMissionDocument(mission.ID, "shared_brief")
	require.NoError(t, err)
	require.NotNil(t, doc)
	assert.Equal(t, 1, doc.Version)
	assert.Equal(t, "agent", doc.AuthorType)
	assert.Contains(t, doc.ContentMD, "be-api")

	// 失败时应将 Mission 置为 blocked 以便 Dash 高亮提醒
	failTask := &store.Task{
		Event:      "mission_analyze",
		AgentID:    agent.ID,
		TaskType:   "mission_analyze",
		Status:     store.StatusRunning,
		MissionID:  mission.ID,
		OutputSink: store.OutputSinkMissionDoc,
	}
	require.NoError(t, db.CreateTask(failTask))
	exec.finalizeTaskResult(failTask, errors.New("provider unavailable"))

	blockedMission, err := db.GetMission(mission.ID)
	require.NoError(t, err)
	assert.Equal(t, store.MissionStatusBlocked, blockedMission.Status)
	assert.Equal(t, "analyze_failed", blockedMission.CurrentNodeKey)
}

func TestMissionDocSinkDoesNotRegressCompletedOrCanceled(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	agent := createTestAgent(t, db)
	proj := &store.Project{Name: "已完成项目", Slug: "done-proj", Kind: store.ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))

	sink := NewMissionDocSink(db)
	for _, status := range []string{store.MissionStatusCompleted, store.MissionStatusCanceled} {
		mission := &store.Mission{
			Title:     "已结束的 Mission " + status,
			ProjectID: proj.ID,
			Status:    status,
		}
		require.NoError(t, db.CreateMission(mission))
		require.NoError(t, db.UpdateMissionStatus(mission.ID, status, "done"))

		err := sink.WriteResult(&store.Task{
			AgentID:    agent.ID,
			TaskType:   "mission_analyze",
			Result:     "## 后到的分析结果\n不应把状态刷回待审批",
			MissionID:  mission.ID,
			OutputSink: store.OutputSinkMissionDoc,
		})
		require.NoError(t, err)

		got, err := db.GetMission(mission.ID)
		require.NoError(t, err)
		assert.Equal(t, status, got.Status, "sealed status must stay")
		assert.Equal(t, "done", got.CurrentNodeKey)

		doc, err := db.GetActiveMissionDocument(mission.ID, "shared_brief")
		require.NoError(t, err)
		require.NotNil(t, doc)
		assert.Contains(t, doc.ContentMD, "后到的分析结果")

		require.NoError(t, sink.WriteFailure(&store.Task{MissionID: mission.ID}, errors.New("late failure")))
		afterFail, err := db.GetMission(mission.ID)
		require.NoError(t, err)
		assert.Equal(t, status, afterFail.Status)
	}
}
