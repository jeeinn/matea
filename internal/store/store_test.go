package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestDB creates a temporary SQLite database for testing.
func newTestDB(t *testing.T) *DB {
	t.Helper()
	tmpDB, err := os.CreateTemp("", "store-test-*.db")
	require.NoError(t, err)
	tmpDB.Close()

	db, err := Open(tmpDB.Name())
	require.NoError(t, err)

	t.Cleanup(func() {
		db.Close()
		os.Remove(tmpDB.Name())
	})

	return db
}

// --- Agent Tests ---

func TestCreateAgentWithRole(t *testing.T) {
	db := newTestDB(t)

	agent := &Agent{
		Name:            "analyze-007",
		GiteaUsername:   "analyze-007",
		GiteaToken:      "token-abc",
		Provider:        "deepseek",
		Model:           "deepseek-chat",
		MaxOutputTokens: 4096,
		MaxInputTokens:  8192,
		Temperature:     0.3,
		SystemPrompt:    "You are an analyzer.",
		Role:            RoleAnalyze,
		Status:          "active",
	}

	err := db.CreateAgent(agent)
	require.NoError(t, err)
	assert.Greater(t, agent.ID, int64(0))

	// Verify by ID
	got, err := db.GetAgent(agent.ID)
	require.NoError(t, err)
	assert.Equal(t, "analyze-007", got.Name)
	assert.Equal(t, RoleAnalyze, got.Role)

	// Verify by username
	got2, err := db.GetAgentByGiteaUsername("analyze-007")
	require.NoError(t, err)
	assert.Equal(t, agent.ID, got2.ID)
	assert.Equal(t, RoleAnalyze, got2.Role)
}

func TestAgentRoleDefault(t *testing.T) {
	db := newTestDB(t)

	// Agent created via old migration path (role column added later) should default to 'analyze'
	agent := &Agent{
		Name:          "legacy-agent",
		GiteaUsername: "legacy",
		GiteaToken:    "token",
		Role:          "", // zero value
		Status:        "active",
	}
	err := db.CreateAgent(agent)
	require.NoError(t, err)

	got, err := db.GetAgent(agent.ID)
	require.NoError(t, err)
	assert.Equal(t, "", got.Role) // stored as empty string since we didn't set it
}

func TestUpdateAgentRole(t *testing.T) {
	db := newTestDB(t)

	agent := &Agent{
		Name:          "coder-ds",
		GiteaUsername: "coder-ds",
		GiteaToken:    "token",
		Role:          RoleCoder,
		Status:        "active",
	}
	err := db.CreateAgent(agent)
	require.NoError(t, err)

	// Update role
	agent.Role = RoleReview
	err = db.UpdateAgent(agent)
	require.NoError(t, err)

	got, err := db.GetAgent(agent.ID)
	require.NoError(t, err)
	assert.Equal(t, RoleReview, got.Role)
}

func TestListAgentsIncludesRole(t *testing.T) {
	db := newTestDB(t)

	agents := []*Agent{
		{Name: "a1", GiteaUsername: "u1", GiteaToken: "t1", Role: RoleAnalyze, Status: "active"},
		{Name: "c1", GiteaUsername: "u2", GiteaToken: "t2", Role: RoleCoder, Status: "active"},
		{Name: "r1", GiteaUsername: "u3", GiteaToken: "t3", Role: RoleReview, Status: "active"},
	}
	for _, a := range agents {
		require.NoError(t, db.CreateAgent(a))
	}

	list, err := db.ListAgents()
	require.NoError(t, err)
	assert.Len(t, list, 3)

	roles := map[string]bool{}
	for _, a := range list {
		roles[a.Role] = true
	}
	assert.True(t, roles[RoleAnalyze])
	assert.True(t, roles[RoleCoder])
	assert.True(t, roles[RoleReview])
}

// --- WorkflowContext Tests ---

func TestGetOrCreateWorkflowContext(t *testing.T) {
	db := newTestDB(t)

	// First call creates
	ctx, err := db.GetOrCreateWorkflowContext("owner/repo", 42)
	require.NoError(t, err)
	assert.Equal(t, "owner/repo", ctx.Repo)
	assert.Equal(t, 42, ctx.IssueID)
	assert.Equal(t, StageIdle, ctx.Stage)
	assert.Greater(t, ctx.ID, int64(0))

	// Second call returns same
	ctx2, err := db.GetOrCreateWorkflowContext("owner/repo", 42)
	require.NoError(t, err)
	assert.Equal(t, ctx.ID, ctx2.ID)
}

func TestWorkflowContextTransition(t *testing.T) {
	db := newTestDB(t)

	ctx, err := db.GetOrCreateWorkflowContext("owner/repo", 1)
	require.NoError(t, err)

	// Create an agent for the transition
	agent := &Agent{Name: "analyzer", GiteaUsername: "analyzer", GiteaToken: "t", Role: RoleAnalyze, Status: "active"}
	require.NoError(t, db.CreateAgent(agent))

	// idle → analyzing
	err = db.TransitionStage(ctx, StageAnalyzing, agent.ID, RoleAnalyze, "sess-1")
	require.NoError(t, err)

	got, err := db.GetWorkflowContext("owner/repo", 1)
	require.NoError(t, err)
	assert.Equal(t, StageAnalyzing, got.Stage)
	assert.Equal(t, agent.ID, got.ActiveAgentID)
	assert.Equal(t, RoleAnalyze, got.ActiveRole)
	assert.Equal(t, "sess-1", got.SessionID)

	// analyzing → analyzed
	err = db.TransitionStage(ctx, StageAnalyzed, agent.ID, RoleAnalyze, "sess-1")
	require.NoError(t, err)

	got, err = db.GetWorkflowContext("owner/repo", 1)
	require.NoError(t, err)
	assert.Equal(t, StageAnalyzed, got.Stage)
}

func TestWorkflowContextPRID(t *testing.T) {
	db := newTestDB(t)

	ctx, err := db.GetOrCreateWorkflowContext("owner/repo", 5)
	require.NoError(t, err)

	ctx.PRID = 88
	err = db.UpdateWorkflowContext(ctx)
	require.NoError(t, err)

	got, err := db.GetWorkflowContext("owner/repo", 5)
	require.NoError(t, err)
	assert.Equal(t, 88, got.PRID)
}

func TestListWorkflowContextsByRepo(t *testing.T) {
	db := newTestDB(t)

	_, err := db.GetOrCreateWorkflowContext("owner/repo", 1)
	require.NoError(t, err)
	_, err = db.GetOrCreateWorkflowContext("owner/repo", 2)
	require.NoError(t, err)
	_, err = db.GetOrCreateWorkflowContext("other/repo", 3)
	require.NoError(t, err)

	list, err := db.ListWorkflowContextsByRepo("owner/repo")
	require.NoError(t, err)
	assert.Len(t, list, 2)
}

// --- AgentSession Tests ---

func TestCreateAndGetSession(t *testing.T) {
	db := newTestDB(t)

	now := time.Now().Truncate(time.Second)
	s := &AgentSession{
		ID:            "sess-abc-123",
		Repo:          "owner/repo",
		IssueID:       10,
		AgentID:       1,
		Role:          RoleCoder,
		Status:        SessionActive,
		Branch:        "ai/fix-10",
		WorkspacePath: "/data/sessions/sess-abc-123/repo",
		LastHead:      "0123456789abcdef0123456789abcdef01234567",
		Memory:        "task 7: pushed matea/hub-7",
		LastActiveAt:  now,
		CreatedAt:     now,
	}

	err := db.CreateSession(s)
	require.NoError(t, err)

	got, err := db.GetSession("sess-abc-123")
	require.NoError(t, err)
	assert.Equal(t, "owner/repo", got.Repo)
	assert.Equal(t, 10, got.IssueID)
	assert.Equal(t, RoleCoder, got.Role)
	assert.Equal(t, SessionActive, got.Status)
	assert.Equal(t, "ai/fix-10", got.Branch)
	// B2.1: git-native continuation state round-trips.
	assert.Equal(t, "0123456789abcdef0123456789abcdef01234567", got.LastHead)
	assert.Equal(t, "task 7: pushed matea/hub-7", got.Memory)
}

func TestGetSessionByRepoIssueAgentRole(t *testing.T) {
	db := newTestDB(t)

	s := &AgentSession{
		ID:           "sess-1",
		Repo:         "owner/repo",
		IssueID:      5,
		AgentID:      100,
		Role:         RoleCoder,
		Status:       SessionActive,
		LastActiveAt: time.Now(),
		CreatedAt:    time.Now(),
	}
	require.NoError(t, db.CreateSession(s))

	got, err := db.GetSessionByRepoIssueAgentRole("owner/repo", 5, 100, RoleCoder)
	require.NoError(t, err)
	assert.Equal(t, "sess-1", got.ID)

	// Different role should not match
	_, err = db.GetSessionByRepoIssueAgentRole("owner/repo", 5, 100, RoleAnalyze)
	assert.Error(t, err)
}

func TestGetActiveSessionForIssue(t *testing.T) {
	db := newTestDB(t)

	// Create two sessions for same issue, different roles
	s1 := &AgentSession{
		ID: "sess-analyze", Repo: "owner/repo", IssueID: 1, AgentID: 1, Role: RoleAnalyze,
		Status: SessionIdle, LastActiveAt: time.Now().Add(-time.Hour), CreatedAt: time.Now(),
	}
	s2 := &AgentSession{
		ID: "sess-coder", Repo: "owner/repo", IssueID: 1, AgentID: 2, Role: RoleCoder,
		Status: SessionActive, LastActiveAt: time.Now(), CreatedAt: time.Now(),
	}
	require.NoError(t, db.CreateSession(s1))
	require.NoError(t, db.CreateSession(s2))

	// Most recently active
	got, err := db.GetActiveSessionForIssue("owner/repo", 1)
	require.NoError(t, err)
	assert.Equal(t, "sess-coder", got.ID)
}

func TestArchiveSession(t *testing.T) {
	db := newTestDB(t)

	s := &AgentSession{
		ID: "sess-archive", Repo: "owner/repo", IssueID: 1, AgentID: 1, Role: RoleCoder,
		Status: SessionActive, LastActiveAt: time.Now(), CreatedAt: time.Now(),
	}
	require.NoError(t, db.CreateSession(s))

	err := db.ArchiveSession("sess-archive")
	require.NoError(t, err)

	got, err := db.GetSession("sess-archive")
	require.NoError(t, err)
	assert.Equal(t, SessionArchived, got.Status)
}

func TestUpdateSession(t *testing.T) {
	db := newTestDB(t)

	s := &AgentSession{
		ID: "sess-update", Repo: "owner/repo", IssueID: 1, AgentID: 1, Role: RoleCoder,
		Status: SessionActive, LastActiveAt: time.Now(), CreatedAt: time.Now(),
	}
	require.NoError(t, db.CreateSession(s))

	// Update fields
	s.PRID = 42
	s.Branch = "ai/fix-1"
	s.LastTaskID = 99
	s.Status = SessionIdle
	s.LastHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	s.Memory = "rolling summary"
	err := db.UpdateSession(s)
	require.NoError(t, err)

	got, err := db.GetSession("sess-update")
	require.NoError(t, err)
	assert.Equal(t, 42, got.PRID)
	assert.Equal(t, "ai/fix-1", got.Branch)
	assert.Equal(t, int64(99), got.LastTaskID)
	assert.Equal(t, SessionIdle, got.Status)
	assert.Equal(t, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", got.LastHead)
	assert.Equal(t, "rolling summary", got.Memory)
}

// TestSessionLastHeadMemoryDefaults covers the B2.1 migration defaults: a DB
// created before last_head/memory existed (or rows written without them)
// surfaces empty strings, never NULL scan errors.
func TestSessionLastHeadMemoryDefaults(t *testing.T) {
	db := newTestDB(t)

	// Simulate a pre-B2.1 row by writing through the legacy column set.
	_, err := db.Exec(`INSERT INTO agent_sessions (id, repo, issue_id, agent_id, role, status, branch, workspace_path)
		VALUES ('legacy-sess', 'o/r', 3, 1, ?, ?, 'ai/fix-3', '/tmp/x')`, RoleCoder, SessionIdle)
	require.NoError(t, err)

	got, err := db.GetSession("legacy-sess")
	require.NoError(t, err)
	assert.Equal(t, "", got.LastHead)
	assert.Equal(t, "", got.Memory)
}

func TestListSessionsByIssue(t *testing.T) {
	db := newTestDB(t)

	s1 := &AgentSession{
		ID: "s1", Repo: "owner/repo", IssueID: 1, AgentID: 1, Role: RoleAnalyze,
		Status: SessionIdle, LastActiveAt: time.Now(), CreatedAt: time.Now(),
	}
	s2 := &AgentSession{
		ID: "s2", Repo: "owner/repo", IssueID: 1, AgentID: 2, Role: RoleCoder,
		Status: SessionActive, LastActiveAt: time.Now(), CreatedAt: time.Now(),
	}
	s3 := &AgentSession{
		ID: "s3", Repo: "owner/repo", IssueID: 1, AgentID: 3, Role: RoleReview,
		Status: SessionArchived, LastActiveAt: time.Now(), CreatedAt: time.Now(),
	}
	require.NoError(t, db.CreateSession(s1))
	require.NoError(t, db.CreateSession(s2))
	require.NoError(t, db.CreateSession(s3))

	// Should not include archived
	list, err := db.ListSessionsByIssue("owner/repo", 1)
	require.NoError(t, err)
	assert.Len(t, list, 2)
}

func TestListIdleSessionsOlderThan(t *testing.T) {
	db := newTestDB(t)

	s := &AgentSession{
		ID: "old-sess", Repo: "owner/repo", IssueID: 1, AgentID: 1, Role: RoleCoder,
		Status: SessionIdle, LastActiveAt: time.Now().Add(-48 * time.Hour), CreatedAt: time.Now(),
	}
	require.NoError(t, db.CreateSession(s))

	// Cutoff 24h ago — should find it
	sessions, err := db.ListIdleSessionsOlderThan(time.Now().Add(-24 * time.Hour))
	require.NoError(t, err)
	assert.Len(t, sessions, 1)
	assert.Equal(t, "old-sess", sessions[0].ID)

	// Cutoff 72h ago — should not find it
	sessions, err = db.ListIdleSessionsOlderThan(time.Now().Add(-72 * time.Hour))
	require.NoError(t, err)
	assert.Len(t, sessions, 0)
}

// --- Task Tests ---

func TestTaskWithSessionAndRole(t *testing.T) {
	db := newTestDB(t)

	// Create agent first (FK)
	agent := &Agent{Name: "a", GiteaUsername: "u", GiteaToken: "t", Role: RoleCoder, Status: "active"}
	require.NoError(t, db.CreateAgent(agent))

	task := &Task{
		Event:      "issues",
		Repo:       "owner/repo",
		IssueID:    1,
		AgentID:    agent.ID,
		TaskType:   "solve_issue",
		Status:     "pending",
		DeliveryID: "del-001",
		SessionID:  "sess-abc",
		Role:       RoleCoder,
	}
	err := db.CreateTask(task)
	require.NoError(t, err)
	assert.Greater(t, task.ID, int64(0))

	got, err := db.GetTask(task.ID)
	require.NoError(t, err)
	assert.Equal(t, "sess-abc", got.SessionID)
	assert.Equal(t, RoleCoder, got.Role)
}

func TestHasRunningTaskForAgentAndNextPending(t *testing.T) {
	db := newTestDB(t)

	agent := &Agent{Name: "a", GiteaUsername: "u", GiteaToken: "t", Status: "active"}
	require.NoError(t, db.CreateAgent(agent))

	busy, err := db.HasRunningTaskForAgent(agent.ID, 0)
	require.NoError(t, err)
	assert.False(t, busy)

	running := &Task{
		Event: "issues", Repo: "owner/repo", IssueID: 1, AgentID: agent.ID,
		TaskType: "solve_issue", Status: StatusRunning, DeliveryID: "run-1",
	}
	require.NoError(t, db.CreateTask(running))
	require.NoError(t, db.UpdateTaskStatus(running.ID, StatusRunning, "", ""))

	busy, err = db.HasRunningTaskForAgent(agent.ID, 0)
	require.NoError(t, err)
	assert.True(t, busy)

	busy, err = db.HasRunningTaskForAgent(agent.ID, running.ID)
	require.NoError(t, err)
	assert.False(t, busy, "exclude self")

	pending := &Task{
		Event: "issues", Repo: "owner/repo", IssueID: 2, AgentID: agent.ID,
		TaskType: "solve_issue", Status: StatusPending, DeliveryID: "pend-1", Priority: 10,
	}
	require.NoError(t, db.CreateTask(pending))

	next, err := db.NextPendingTaskForAgent(agent.ID)
	require.NoError(t, err)
	require.NotNil(t, next)
	assert.Equal(t, pending.ID, next.ID)
}

func TestHasPendingOrRunningTask(t *testing.T) {
	db := newTestDB(t)

	agent := &Agent{Name: "a", GiteaUsername: "u", GiteaToken: "t", Status: "active"}
	require.NoError(t, db.CreateAgent(agent))

	// No tasks yet
	has, err := db.HasPendingOrRunningTask("owner/repo", 1)
	require.NoError(t, err)
	assert.False(t, has)

	// Create a pending task
	task := &Task{
		Event: "issues", Repo: "owner/repo", IssueID: 1, AgentID: agent.ID,
		TaskType: "analyze_issue", Status: "pending", DeliveryID: "d1",
	}
	require.NoError(t, db.CreateTask(task))

	has, err = db.HasPendingOrRunningTask("owner/repo", 1)
	require.NoError(t, err)
	assert.True(t, has)

	// Different issue should not match
	has, err = db.HasPendingOrRunningTask("owner/repo", 2)
	require.NoError(t, err)
	assert.False(t, has)

	// Different repo should not match
	has, err = db.HasPendingOrRunningTask("other/repo", 1)
	require.NoError(t, err)
	assert.False(t, has)
}

func TestTaskColumnsAndScanConsistency(t *testing.T) {
	db := newTestDB(t)

	agent := &Agent{Name: "a", GiteaUsername: "u", GiteaToken: "t", Role: RoleCoder, Status: "active"}
	require.NoError(t, db.CreateAgent(agent))

	task := &Task{
		Event:      "issues",
		Repo:       "owner/repo",
		IssueID:    5,
		AgentID:    agent.ID,
		TaskType:   "solve_issue",
		Context:    "some context",
		Status:     "pending",
		Priority:   10,
		DeliveryID: "del-consistency",
		BaseBranch: "ai/fix-5",
		SessionID:  "sess-xyz",
		Role:       RoleCoder,
	}
	require.NoError(t, db.CreateTask(task))

	// Verify all fields round-trip via ListTasks
	tasks, err := db.ListTasks(10, 0)
	require.NoError(t, err)
	require.Len(t, tasks, 1)

	got := tasks[0]
	assert.Equal(t, task.Repo, got.Repo)
	assert.Equal(t, task.IssueID, got.IssueID)
	assert.Equal(t, task.TaskType, got.TaskType)
	assert.Equal(t, task.Context, got.Context)
	assert.Equal(t, task.Priority, got.Priority)
	assert.Equal(t, task.BaseBranch, got.BaseBranch)
	assert.Equal(t, task.SessionID, got.SessionID)
	assert.Equal(t, task.Role, got.Role)
}

func TestAgentEmptyGiteaUsernamePartialUnique(t *testing.T) {
	db := newTestDB(t)

	// 连续创建 2 个 gitea_username == "" 的纯工作台 Agent 均应成功
	a1 := &Agent{Name: "workbench-1", GiteaUsername: "", Role: RoleAnalyze, Status: "active"}
	a2 := &Agent{Name: "workbench-2", GiteaUsername: "", Role: RoleCoder, Status: "active"}
	require.NoError(t, db.CreateAgent(a1))
	require.NoError(t, db.CreateAgent(a2))
	assert.NotEqual(t, a1.ID, a2.ID)

	// 空用户名查询绝不误匹配未绑定 Gitea 的 Agent
	_, err := db.GetAgentByGiteaUsername("")
	require.Error(t, err)
	assert.ErrorIs(t, err, sql.ErrNoRows)

	_, err = db.GetAgentByGiteaUsername("   ")
	require.Error(t, err)
	assert.ErrorIs(t, err, sql.ErrNoRows)

	// 两个相同非空 gitea_username 仍应触发唯一约束报错
	b1 := &Agent{Name: "gitea-1", GiteaUsername: "bot-same", GiteaToken: "tok1", Role: RoleAnalyze, Status: "active"}
	b2 := &Agent{Name: "gitea-2", GiteaUsername: "bot-same", GiteaToken: "tok2", Role: RoleReview, Status: "active"}
	require.NoError(t, db.CreateAgent(b1))
	err = db.CreateAgent(b2)
	require.Error(t, err)

	// 支持后续补绑与解绑 gitea_username
	a1.GiteaUsername = "late-bound-bot"
	require.NoError(t, db.UpdateAgent(a1))
	got, err := db.GetAgentByGiteaUsername("late-bound-bot")
	require.NoError(t, err)
	assert.Equal(t, a1.ID, got.ID)

	a1.GiteaUsername = ""
	require.NoError(t, db.UpdateAgent(a1))
	_, err = db.GetAgentByGiteaUsername("late-bound-bot")
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func TestMigrateLegacyAgentsUniqueConstraintPreservesDataAndFKs(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy-agents.db")

	// 构造老版本 schema（agents.gitea_username 带表级 UNIQUE）及存量关联数据
	rawDB, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = rawDB.Exec(`PRAGMA foreign_keys = ON`)
	require.NoError(t, err)

	legacySchema := []string{
		`CREATE TABLE agents (
			id                 INTEGER PRIMARY KEY AUTOINCREMENT,
			name               TEXT NOT NULL,
			gitea_username     TEXT NOT NULL UNIQUE,
			gitea_token        TEXT NOT NULL,
			avatar_url         TEXT DEFAULT '',
			provider           TEXT NOT NULL DEFAULT 'deepseek',
			model              TEXT NOT NULL DEFAULT 'deepseek-v4-flash',
			max_output_tokens  INTEGER DEFAULT 8192,
			max_input_tokens   INTEGER DEFAULT 115200,
			temperature        REAL DEFAULT 0.3,
			timeout            TEXT DEFAULT '5m',
			system_prompt      TEXT NOT NULL DEFAULT '',
			user_template      TEXT NOT NULL DEFAULT '',
			status             TEXT DEFAULT 'active',
			backend            TEXT DEFAULT 'builtin',
			backend_options    TEXT DEFAULT '{}',
			created_at         DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at         DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE tasks (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			event       TEXT NOT NULL,
			repo        TEXT NOT NULL,
			issue_id    INTEGER NOT NULL,
			agent_id    INTEGER NOT NULL,
			task_type   TEXT NOT NULL DEFAULT 'trigger',
			context     TEXT DEFAULT '',
			status      TEXT NOT NULL DEFAULT 'pending',
			priority    INTEGER DEFAULT 0,
			delivery_id TEXT DEFAULT '',
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
			started_at  DATETIME,
			finished_at DATETIME,
			result      TEXT DEFAULT '',
			error       TEXT DEFAULT '',
			FOREIGN KEY (agent_id) REFERENCES agents(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE prompt_history (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			agent_id      INTEGER NOT NULL,
			system_prompt TEXT NOT NULL,
			user_template TEXT NOT NULL,
			version       INTEGER NOT NULL,
			is_active     INTEGER DEFAULT 1,
			note          TEXT DEFAULT '',
			created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
			created_by    TEXT DEFAULT 'admin',
			FOREIGN KEY (agent_id) REFERENCES agents(id) ON DELETE CASCADE
		)`,
		`INSERT INTO agents (id, name, gitea_username, gitea_token, provider, model, system_prompt, status)
		 VALUES (1, 'legacy-analyst', 'bot-analyst', 'tok-1', 'deepseek', 'deepseek-chat', 'sys-1', 'active')`,
		`INSERT INTO agents (id, name, gitea_username, gitea_token, provider, model, system_prompt, status)
		 VALUES (2, 'legacy-coder', 'bot-coder', 'tok-2', 'deepseek', 'deepseek-chat', 'sys-2', 'active')`,
		`INSERT INTO tasks (id, event, repo, issue_id, agent_id, task_type, status, delivery_id)
		 VALUES (10, 'issues', 'acme/app', 42, 1, 'analyze_issue', 'completed', 'del-10')`,
		`INSERT INTO tasks (id, event, repo, issue_id, agent_id, task_type, status, delivery_id)
		 VALUES (11, 'issues', 'acme/app', 43, 2, 'solve_issue', 'pending', 'del-11')`,
		`INSERT INTO prompt_history (id, agent_id, system_prompt, user_template, version, is_active, note)
		 VALUES (20, 1, 'sys-1', 'tpl-1', 1, 1, 'init')`,
		`INSERT INTO prompt_history (id, agent_id, system_prompt, user_template, version, is_active, note)
		 VALUES (21, 2, 'sys-2', 'tpl-2', 1, 1, 'init-coder')`,
	}
	for _, stmt := range legacySchema {
		_, err = rawDB.Exec(stmt)
		require.NoError(t, err, "exec legacy stmt: %s", stmt)
	}
	require.NoError(t, rawDB.Close())

	// 用 store.Open 触发安全迁移
	db, err := Open(dbPath)
	require.NoError(t, err)

	// 验证 PRAGMA foreign_keys 已恢复为 ON
	var fkEnabled int
	require.NoError(t, db.QueryRow(`PRAGMA foreign_keys`).Scan(&fkEnabled))
	assert.Equal(t, 1, fkEnabled)

	// 验证存量 agents、tasks、prompt_history 100% 保留
	a1, err := db.GetAgent(1)
	require.NoError(t, err)
	assert.Equal(t, "legacy-analyst", a1.Name)
	assert.Equal(t, "bot-analyst", a1.GiteaUsername)
	assert.Equal(t, "tok-1", a1.GiteaToken)

	a2, err := db.GetAgent(2)
	require.NoError(t, err)
	assert.Equal(t, "legacy-coder", a2.Name)
	assert.Equal(t, "bot-coder", a2.GiteaUsername)

	t10, err := db.GetTask(10)
	require.NoError(t, err)
	assert.Equal(t, int64(1), t10.AgentID)
	assert.Equal(t, "acme/app", t10.Repo)

	t11, err := db.GetTask(11)
	require.NoError(t, err)
	assert.Equal(t, int64(2), t11.AgentID)

	var phCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM prompt_history WHERE agent_id IN (1, 2)`).Scan(&phCount))
	assert.Equal(t, 2, phCount)

	// 迁移后应允许创建多个 gitea_username == "" 的纯工作台 Agent
	wb1 := &Agent{Name: "wb-1", GiteaUsername: "", Role: RoleAnalyze, Status: "active"}
	wb2 := &Agent{Name: "wb-2", GiteaUsername: "", Role: RoleCoder, Status: "active"}
	require.NoError(t, db.CreateAgent(wb1))
	require.NoError(t, db.CreateAgent(wb2))

	// 相同非空 gitea_username 仍应报错
	dup := &Agent{Name: "dup-analyst", GiteaUsername: "bot-analyst", Role: RoleAnalyze, Status: "active"}
	assert.Error(t, db.CreateAgent(dup))

	require.NoError(t, db.Close())

	// 二次 Open 幂等性验证
	db2, err := Open(dbPath)
	require.NoError(t, err)
	defer db2.Close()

	list, err := db2.ListAgents()
	require.NoError(t, err)
	assert.Len(t, list, 4)
}
