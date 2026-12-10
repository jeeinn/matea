package dispatcher

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/jeeinn/matea/internal/config"
	"github.com/jeeinn/matea/internal/sandbox"
	"github.com/jeeinn/matea/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubOutputSink struct {
	name             string
	resultErr        error
	failureErr       error
	partialErr       error
	resultCount      int32
	failureCount     int32
	partialCount     int32
	lastWrittenBody  string
	lastFailureError error
}

func (s *stubOutputSink) Name() string { return s.name }

func (s *stubOutputSink) WriteResult(task *store.Task) error {
	atomic.AddInt32(&s.resultCount, 1)
	s.lastWrittenBody = task.Result
	return s.resultErr
}

func (s *stubOutputSink) WriteFailure(task *store.Task, taskErr error) error {
	atomic.AddInt32(&s.failureCount, 1)
	s.lastFailureError = taskErr
	return s.failureErr
}

func (s *stubOutputSink) WritePartialFailure(task *store.Task, wbErr error) error {
	atomic.AddInt32(&s.partialCount, 1)
	return s.partialErr
}

func TestExecutorOutputSinkMissionDocWithoutGiteaTarget(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	agent := createTestAgent(t, db)
	// 无 Gitea IssueID / PRID，且未配置 GiteaClientFactory：
	// 只要 OutputSink = mission_doc，任务应成功写回 MissionDocSink 而不走 Gitea。
	task := &store.Task{
		Event:      "mission",
		Repo:       "",
		IssueID:    0,
		PRID:       0,
		AgentID:    agent.ID,
		TaskType:   "analyze_issue",
		Status:     store.StatusRunning,
		Result:     "# 架构方案\n前后端契约定义",
		MissionID:  42,
		NodeRunID:  7,
		WorkItemID: 0,
		OutputSink: store.OutputSinkMissionDoc,
	}
	require.NoError(t, db.CreateTask(task))

	persisted, err := db.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(42), persisted.MissionID)
	assert.Equal(t, int64(7), persisted.NodeRunID)
	assert.Equal(t, store.OutputSinkMissionDoc, persisted.OutputSink)

	exec := NewExecutor(1, 0, config.AgentConcurrencyParallel, nil, db, config.DefaultAgentDefaults(), config.DefaultAgentLoopConfig(), sandbox.DefaultConfig(), config.DefaultMCPConfig())
	sink := &stubOutputSink{name: store.OutputSinkMissionDoc}
	exec.RegisterOutputSink(store.OutputSinkMissionDoc, sink)

	var completed, failed int32
	exec.SetOnComplete(func(*store.Task) { atomic.AddInt32(&completed, 1) })
	exec.SetOnFailed(func(*store.Task) { atomic.AddInt32(&failed, 1) })

	exec.finalizeTaskResult(task, nil)

	assert.Equal(t, int32(1), atomic.LoadInt32(&sink.resultCount))
	assert.Equal(t, "# 架构方案\n前后端契约定义", sink.lastWrittenBody)
	assert.Equal(t, int32(1), atomic.LoadInt32(&completed))
	assert.Equal(t, int32(0), atomic.LoadInt32(&failed))

	got, err := db.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, store.StatusSuccess, got.Status)
}

func TestExecutorOutputSinkFailureAndPartialRouting(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	agent := createTestAgent(t, db)
	exec := NewExecutor(1, 0, config.AgentConcurrencyParallel, nil, db, config.DefaultAgentDefaults(), config.DefaultAgentLoopConfig(), sandbox.DefaultConfig(), config.DefaultMCPConfig())

	t.Run("failure routes to mission_doc sink", func(t *testing.T) {
		task := &store.Task{
			Event:      "mission",
			AgentID:    agent.ID,
			TaskType:   "analyze_issue",
			Status:     store.StatusRunning,
			MissionID:  10,
			OutputSink: store.OutputSinkMissionDoc,
		}
		require.NoError(t, db.CreateTask(task))

		sink := &stubOutputSink{name: store.OutputSinkMissionDoc}
		exec.RegisterOutputSink(store.OutputSinkMissionDoc, sink)

		runErr := errors.New("llm timeout")
		exec.finalizeTaskResult(task, runErr)

		assert.Equal(t, int32(1), atomic.LoadInt32(&sink.failureCount))
		assert.Equal(t, runErr, sink.lastFailureError)

		got, err := db.GetTask(task.ID)
		require.NoError(t, err)
		assert.Equal(t, store.StatusFailed, got.Status)
	})

	t.Run("sink write error marks partial and invokes partial notice", func(t *testing.T) {
		task := &store.Task{
			Event:      "mission",
			AgentID:    agent.ID,
			TaskType:   "analyze_issue",
			Status:     store.StatusRunning,
			Result:     "draft doc",
			MissionID:  11,
			OutputSink: store.OutputSinkMissionDoc,
		}
		require.NoError(t, db.CreateTask(task))

		sink := &stubOutputSink{
			name:      store.OutputSinkMissionDoc,
			resultErr: errors.New("disk full"),
		}
		exec.RegisterOutputSink(store.OutputSinkMissionDoc, sink)

		exec.finalizeTaskResult(task, nil)

		assert.Equal(t, int32(1), atomic.LoadInt32(&sink.resultCount))
		assert.Equal(t, int32(1), atomic.LoadInt32(&sink.partialCount))

		got, err := db.GetTask(task.ID)
		require.NoError(t, err)
		assert.Equal(t, store.StatusPartial, got.Status)
		assert.Contains(t, got.Error, "disk full")
	})

	t.Run("unregistered output sink marks partial visibly", func(t *testing.T) {
		task := &store.Task{
			Event:      "mission",
			AgentID:    agent.ID,
			TaskType:   "analyze_issue",
			Status:     store.StatusRunning,
			Result:     "draft doc",
			OutputSink: "unknown_sink",
		}
		require.NoError(t, db.CreateTask(task))

		exec.finalizeTaskResult(task, nil)

		got, err := db.GetTask(task.ID)
		require.NoError(t, err)
		assert.Equal(t, store.StatusPartial, got.Status)
		assert.Contains(t, got.Error, "not registered")
	})
}
