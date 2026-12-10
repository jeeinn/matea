package dispatcher

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jeeinn/matea/internal/config"
	"github.com/jeeinn/matea/internal/llm"
	"github.com/jeeinn/matea/internal/sandbox"
	"github.com/jeeinn/matea/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type countingLLMProvider struct {
	fn func(ctx context.Context, req *llm.ChatRequest) (*llm.ChatResponse, error)
}

func (p *countingLLMProvider) ChatCompletion(ctx context.Context, req *llm.ChatRequest) (*llm.ChatResponse, error) {
	return p.fn(ctx, req)
}

func TestTaskQueueDeduplicatesEnqueueLoadAndScan(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	agent := createTestAgent(t, db)
	q := NewTaskQueue(db, 16)

	task := &store.Task{
		Event:    "mission_analyze",
		AgentID:  agent.ID,
		TaskType: "mission_analyze",
		Status:   store.StatusPending,
	}
	require.NoError(t, q.Enqueue(task))
	assert.True(t, q.IsQueued(task.ID))
	assert.Equal(t, 1, len(q.ch))

	// Repeated LoadPending and scanPendingTasks must NOT duplicate an already-queued task.
	require.NoError(t, q.LoadPending())
	q.scanPendingTasks()
	q.scanPendingTasks()
	assert.Equal(t, 1, len(q.ch), "duplicate pending task must not be pushed into channel")

	// Dequeue and clear marker: if still pending in DB, next scan can load it once.
	got := <-q.Dequeue()
	require.Equal(t, task.ID, got.ID)
	q.MarkDequeued(got.ID)
	assert.False(t, q.IsQueued(task.ID))

	q.scanPendingTasks()
	assert.Equal(t, 1, len(q.ch))
	assert.True(t, q.IsQueued(task.ID))
}

func TestExecutorConcurrentClaimOnlyExecutesOnce(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	agent := createTestAgent(t, db)
	proj := &store.Project{Name: "P", Slug: "p-claim", Kind: store.ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))
	mission := &store.Mission{Title: "并发抢占验证", ProjectID: proj.ID, Status: store.MissionStatusRunning}
	require.NoError(t, db.CreateMission(mission))

	task := &store.Task{
		Event:      "mission_analyze",
		AgentID:    agent.ID,
		TaskType:   "mission_analyze",
		Status:     store.StatusPending,
		Context:    "test concurrent claim",
		MissionID:  mission.ID,
		OutputSink: store.OutputSinkMissionDoc,
	}
	require.NoError(t, db.CreateTask(task))

	var calls int32
	reg := llm.NewRegistry(nil)
	reg.Register(agent.Provider, &countingLLMProvider{
		fn: func(ctx context.Context, req *llm.ChatRequest) (*llm.ChatResponse, error) {
			atomic.AddInt32(&calls, 1)
			time.Sleep(40 * time.Millisecond)
			return &llm.ChatResponse{Content: "## 分析结论\n唯一执行"}, nil
		},
	})

	exec := NewExecutor(5, 0, config.AgentConcurrencyParallel, reg, db, config.DefaultAgentDefaults(), config.DefaultAgentLoopConfig(), sandbox.DefaultConfig(), config.DefaultMCPConfig())
	defer exec.Shutdown()
	exec.SetGiteaClientFactory(&fakeGiteaFactory{serverURL: "http://127.0.0.1:0"}, func() config.DebugConfig { return config.DebugConfig{} }, nil)
	exec.RegisterOutputSink(store.OutputSinkMissionDoc, NewMissionDocSink(db))

	const goroutines = 5
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		taskCopy := *task
		go func(tc store.Task) {
			defer wg.Done()
			<-start
			exec.execute(&tc)
		}(taskCopy)
	}
	close(start)
	wg.Wait()

	assert.Equal(t, int32(1), atomic.LoadInt32(&calls), "runner/LLM must only execute once across concurrent workers")

	got, err := db.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, store.StatusSuccess, got.Status)

	doc, err := db.GetActiveMissionDocument(mission.ID, "shared_brief")
	require.NoError(t, err)
	require.NotNil(t, doc)
	assert.Equal(t, 1, doc.Version, "shared_brief must only be written once (v1)")
}

func TestExecutorRetryAbortsWhenTaskStatusNoLongerRunning(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	agent := createTestAgent(t, db)
	task := &store.Task{
		Event:    "issues",
		Repo:     "owner/repo",
		IssueID:  9,
		AgentID:  agent.ID,
		TaskType: "analyze_issue",
		Status:   store.StatusPending,
		Context:  "retry guard test",
	}
	require.NoError(t, db.CreateTask(task))

	var calls int32
	reg := llm.NewRegistry(nil)
	reg.Register(agent.Provider, &countingLLMProvider{
		fn: func(ctx context.Context, req *llm.ChatRequest) (*llm.ChatResponse, error) {
			n := atomic.AddInt32(&calls, 1)
			if n == 1 {
				// Simulate external completion / cancellation flipping task out of running.
				_ = db.UpdateTaskStatus(task.ID, store.StatusSuccess, "preserved-result", "")
				return nil, errors.New("transient error after external finish")
			}
			return &llm.ChatResponse{Content: "should never run"}, nil
		},
	})

	exec := NewExecutor(1, 2, config.AgentConcurrencyParallel, reg, db, config.DefaultAgentDefaults(), config.DefaultAgentLoopConfig(), sandbox.DefaultConfig(), config.DefaultMCPConfig())
	exec.retryDelay = 10 * time.Millisecond
	defer exec.Shutdown()
	exec.SetGiteaClientFactory(&fakeGiteaFactory{serverURL: "http://127.0.0.1:0"}, func() config.DebugConfig { return config.DebugConfig{} }, nil)

	exec.execute(task)

	assert.Equal(t, int32(1), atomic.LoadInt32(&calls), "must abort before retry when DB status is no longer running")

	got, err := db.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, store.StatusSuccess, got.Status, "must not overwrite terminal status")
	assert.Equal(t, "preserved-result", got.Result, "must not overwrite existing result")
}
