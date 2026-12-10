package store

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaimPendingTaskConcurrent(t *testing.T) {
	db := newTestDB(t)

	agent := &Agent{
		Name: "claim-agent", GiteaUsername: "claim-bot", GiteaToken: "tok",
		Provider: "deepseek", Model: "m", MaxOutputTokens: 1024, MaxInputTokens: 2048,
		Temperature: 0.3, Timeout: "5m", Role: RoleAnalyze, Status: "active",
	}
	require.NoError(t, db.CreateAgent(agent))

	task := &Task{
		Event:    "mission_analyze",
		Repo:     "owner/repo",
		IssueID:  1,
		AgentID:  agent.ID,
		TaskType: "mission_analyze",
		Status:   StatusPending,
	}
	require.NoError(t, db.CreateTask(task))

	const workers = 5
	var won int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			<-start
			ok, err := db.ClaimPendingTask(task.ID)
			require.NoError(t, err)
			if ok {
				atomic.AddInt32(&won, 1)
			}
		}()
	}
	close(start)
	wg.Wait()

	assert.Equal(t, int32(1), won, "exactly one goroutine must win ClaimPendingTask")

	got, err := db.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusRunning, got.Status)
	assert.NotNil(t, got.StartedAt)
}

func TestClaimPendingTaskRejectsNonPending(t *testing.T) {
	db := newTestDB(t)

	agent := &Agent{
		Name: "claim-agent-2", GiteaUsername: "claim-bot-2", GiteaToken: "tok",
		Provider: "deepseek", Model: "m", MaxOutputTokens: 1024, MaxInputTokens: 2048,
		Temperature: 0.3, Timeout: "5m", Role: RoleAnalyze, Status: "active",
	}
	require.NoError(t, db.CreateAgent(agent))

	for _, st := range []string{StatusRunning, StatusSuccess, StatusFailed, StatusPartial} {
		task := &Task{
			Event:    "issues",
			Repo:     "owner/repo",
			IssueID:  2,
			AgentID:  agent.ID,
			TaskType: "analyze_issue",
			Status:   st,
		}
		require.NoError(t, db.CreateTask(task))

		ok, err := db.ClaimPendingTask(task.ID)
		require.NoError(t, err)
		assert.False(t, ok, "status %s must not be claimable", st)
	}
}
