package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// DB wraps the SQLite database connection.
type DB struct {
	*sql.DB
}

// Open creates or opens the SQLite database at the given path.
// It also creates all required tables if they don't exist.
func Open(dbPath string) (*DB, error) {
	// Ensure parent directory exists
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	sqlDB, err := sql.Open("sqlite", dbPath+"?_journal_mode=WAL&_busy_timeout=10000&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	// Set connection pool settings for SQLite
	sqlDB.SetMaxOpenConns(1) // SQLite only supports one writer at a time
	sqlDB.SetMaxIdleConns(1)

	// Enable foreign keys
	if _, err := sqlDB.Exec("PRAGMA foreign_keys = ON"); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}

	db := &DB{sqlDB}
	if err := db.migrate(); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}

	return db, nil
}

// migrate creates all required tables.
func (db *DB) migrate() error {
	// Step 1: Create tables (IF NOT EXISTS is safe to repeat)
	migrations := []string{
		`CREATE TABLE IF NOT EXISTS agents (
			id                 INTEGER PRIMARY KEY AUTOINCREMENT,
			name               TEXT NOT NULL,
			gitea_username     TEXT NOT NULL DEFAULT '',
			gitea_token        TEXT NOT NULL DEFAULT '',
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
		`CREATE TABLE IF NOT EXISTS routes (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			event       TEXT NOT NULL,
			action      TEXT DEFAULT '',
			label       TEXT DEFAULT '',
			assignee    TEXT DEFAULT '',
			mention     TEXT DEFAULT '',
			agent_id    INTEGER NOT NULL,
			priority    INTEGER DEFAULT 0,
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (agent_id) REFERENCES agents(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS tasks (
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
		`CREATE TABLE IF NOT EXISTS prompt_history (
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
		`CREATE TABLE IF NOT EXISTS processed_deliveries (
			delivery_id TEXT PRIMARY KEY,
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS operation_logs (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			agent_id    INTEGER,
			task_id     INTEGER,
			action      TEXT NOT NULL,
			detail      TEXT DEFAULT '',
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS users (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			username      TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			role          TEXT NOT NULL DEFAULT 'user',
			display_name  TEXT DEFAULT '',
			email         TEXT DEFAULT '',
			is_active     INTEGER DEFAULT 1,
			must_change_password INTEGER NOT NULL DEFAULT 0,
			last_login    DATETIME,
			created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at    DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_agent_id ON tasks(agent_id)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_delivery_id ON tasks(delivery_id)`,
		`CREATE TABLE IF NOT EXISTS task_usage (
			id                INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id           INTEGER NOT NULL,
			provider          TEXT NOT NULL,
			model             TEXT NOT NULL,
			prompt_tokens     INTEGER DEFAULT 0,
			completion_tokens INTEGER DEFAULT 0,
			total_tokens      INTEGER DEFAULT 0,
			cost              REAL DEFAULT 0.0,
			created_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_usage_task_id ON task_usage(task_id)`,
		`CREATE INDEX IF NOT EXISTS idx_users_username ON users(username)`,
		`CREATE TABLE IF NOT EXISTS system_config (
			key         TEXT PRIMARY KEY,
			value       TEXT NOT NULL,
			updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS workflow_contexts (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			repo            TEXT NOT NULL,
			issue_id        INTEGER NOT NULL DEFAULT 0,
			pr_id           INTEGER NOT NULL DEFAULT 0,
			stage           TEXT NOT NULL DEFAULT 'idle',
			active_agent_id INTEGER NOT NULL DEFAULT 0,
			active_role     TEXT NOT NULL DEFAULT '',
			session_id      TEXT NOT NULL DEFAULT '',
			updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(repo, issue_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_workflow_repo_issue ON workflow_contexts(repo, issue_id)`,
		`CREATE TABLE IF NOT EXISTS agent_sessions (
			id              TEXT PRIMARY KEY,
			repo            TEXT NOT NULL,
			issue_id        INTEGER NOT NULL DEFAULT 0,
			pr_id           INTEGER NOT NULL DEFAULT 0,
			agent_id        INTEGER NOT NULL,
			role            TEXT NOT NULL,
			status          TEXT NOT NULL DEFAULT 'active',
			branch          TEXT NOT NULL DEFAULT '',
			workspace_path  TEXT NOT NULL DEFAULT '',
			last_head       TEXT NOT NULL DEFAULT '',
			memory          TEXT NOT NULL DEFAULT '',
			last_task_id    INTEGER NOT NULL DEFAULT 0,
			message_count   INTEGER NOT NULL DEFAULT 0,
			last_active_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
			created_at      DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_repo_issue ON agent_sessions(repo, issue_id)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_status ON agent_sessions(status)`,
		`CREATE TABLE IF NOT EXISTS task_conversation_logs (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id      INTEGER NOT NULL,
			iteration    INTEGER NOT NULL,
			seq          INTEGER NOT NULL,
			role         TEXT NOT NULL,
			content      TEXT DEFAULT '',
			tool_calls   TEXT DEFAULT '',
			tool_call_id TEXT DEFAULT '',
			created_at   DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_conv_logs_task_id ON task_conversation_logs(task_id)`,
		`CREATE INDEX IF NOT EXISTS idx_task_conv_logs_task_iter ON task_conversation_logs(task_id, iteration)`,
		`CREATE TABLE IF NOT EXISTS workflow_policies (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			repo        TEXT NOT NULL UNIQUE,
			preset      TEXT DEFAULT 'standard',
			gates       TEXT DEFAULT '{}',
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_workflow_policies_repo ON workflow_policies(repo)`,
		`CREATE TABLE IF NOT EXISTS memories (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			repo        TEXT NOT NULL,
			issue_id    INTEGER NOT NULL DEFAULT 0,
			key         TEXT NOT NULL,
			value       TEXT NOT NULL,
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(repo, issue_id, key)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_memories_repo_issue ON memories(repo, issue_id)`,
		// Hub handle persistence (HubBackend contract §1.2.1): the persistable
		// reference to a task submitted to a hub backend, keyed by task_id so
		// the Executor can re-attach polling after a restart and idempotent
		// re-submission can reuse the same remote run instead of double-starting.
		`CREATE TABLE IF NOT EXISTS hub_handles (
			task_id         INTEGER PRIMARY KEY,
			backend         TEXT NOT NULL,
			remote_id       TEXT NOT NULL,
			idempotency_key TEXT NOT NULL DEFAULT '',
			status          TEXT NOT NULL DEFAULT 'running',
			draft_branch    TEXT NOT NULL DEFAULT '',
			base_branch     TEXT NOT NULL DEFAULT '',
			base_head       TEXT NOT NULL DEFAULT '',
			anchor_head     TEXT NOT NULL DEFAULT '',
			deploy_key_id   INTEGER NOT NULL DEFAULT 0,
			created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_hub_handles_status ON hub_handles(status)`,
		// Workbench P0 (Track B+C): pluggable VCS providers, multi-repo Projects,
		// independent Missions + versioned MissionDocuments, and Project Shared Memory (FTS5).
		`CREATE TABLE IF NOT EXISTS vcs_providers (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			name         TEXT NOT NULL UNIQUE,
			driver       TEXT NOT NULL,
			base_url     TEXT NOT NULL,
			auth_config  TEXT NOT NULL DEFAULT '{}',
			capabilities TEXT NOT NULL DEFAULT '{}',
			status       TEXT NOT NULL DEFAULT 'active',
			created_at   DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at   DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS projects (
			id                  INTEGER PRIMARY KEY AUTOINCREMENT,
			name                TEXT NOT NULL,
			slug                TEXT NOT NULL UNIQUE,
			kind                TEXT NOT NULL DEFAULT 'software',
			description         TEXT DEFAULT '',
			repo_links          TEXT NOT NULL DEFAULT '[]',
			spec_archive_config TEXT NOT NULL DEFAULT '{}',
			default_policy      TEXT NOT NULL DEFAULT '{}',
			created_at          DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at          DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS project_repos (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id      INTEGER NOT NULL,
			vcs_provider_id INTEGER NOT NULL,
			repo_full_name  TEXT NOT NULL,
			role_tag        TEXT DEFAULT '',
			default_branch  TEXT DEFAULT '',
			is_primary      INTEGER NOT NULL DEFAULT 0,
			UNIQUE(project_id, vcs_provider_id, repo_full_name),
			FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
			FOREIGN KEY (vcs_provider_id) REFERENCES vcs_providers(id) ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_project_repos_project ON project_repos(project_id)`,
		`CREATE TABLE IF NOT EXISTS missions (
			id               INTEGER PRIMARY KEY AUTOINCREMENT,
			title            TEXT NOT NULL,
			project_id       INTEGER NOT NULL,
			team_id          INTEGER NOT NULL DEFAULT 0,
			team_snapshot    TEXT NOT NULL DEFAULT '{}',
			status           TEXT NOT NULL DEFAULT 'draft',
			current_node_key TEXT DEFAULT '',
			difficulty       TEXT DEFAULT '',
			external_anchor  TEXT DEFAULT '',
			workflow_run_id  TEXT DEFAULT '',
			created_by       INTEGER DEFAULT 0,
			created_at       DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at       DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_missions_project_status ON missions(project_id, status)`,
		`CREATE TABLE IF NOT EXISTS mission_documents (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			mission_id    INTEGER NOT NULL,
			doc_key       TEXT NOT NULL,
			doc_type      TEXT NOT NULL,
			title         TEXT NOT NULL,
			content_md    TEXT DEFAULT '',
			artifact_path TEXT DEFAULT '',
			artifact_mime TEXT DEFAULT '',
			version       INTEGER NOT NULL DEFAULT 1,
			is_active     INTEGER NOT NULL DEFAULT 1,
			author_type   TEXT NOT NULL DEFAULT 'human',
			author_id     INTEGER DEFAULT 0,
			node_run_id   INTEGER DEFAULT 0,
			created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (mission_id) REFERENCES missions(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_mission_docs_active ON mission_documents(mission_id, doc_key, is_active)`,
		`CREATE TABLE IF NOT EXISTS project_memories (
			id                INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id        INTEGER NOT NULL,
			page_key          TEXT NOT NULL,
			tier              TEXT NOT NULL,
			title             TEXT NOT NULL,
			summary           TEXT DEFAULT '',
			content_md        TEXT NOT NULL DEFAULT '',
			tags              TEXT NOT NULL DEFAULT '[]',
			search_tokens     TEXT NOT NULL DEFAULT '',
			source_refs       TEXT NOT NULL DEFAULT '[]',
			source_mission_id INTEGER DEFAULT 0,
			confidence        REAL NOT NULL DEFAULT 0.55,
			status            TEXT NOT NULL DEFAULT 'active',
			pinned            INTEGER NOT NULL DEFAULT 0,
			version           INTEGER NOT NULL DEFAULT 1,
			valid_from        DATETIME DEFAULT CURRENT_TIMESTAMP,
			valid_to          DATETIME,
			superseded_by     INTEGER DEFAULT 0,
			last_confirmed_at DATETIME,
			created_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at        DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_project_memories_active ON project_memories(project_id, tier, status, valid_to)`,
		`CREATE INDEX IF NOT EXISTS idx_project_memories_key ON project_memories(project_id, page_key, version)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS project_memories_fts USING fts5(
			title, summary, content_md, tags, search_tokens,
			content='project_memories', content_rowid='id',
			tokenize='unicode61'
		)`,
		`CREATE TRIGGER IF NOT EXISTS project_memories_ai AFTER INSERT ON project_memories BEGIN
			INSERT INTO project_memories_fts(rowid, title, summary, content_md, tags, search_tokens)
			VALUES (new.id, new.title, new.summary, new.content_md, new.tags, new.search_tokens);
		END`,
		`CREATE TRIGGER IF NOT EXISTS project_memories_ad AFTER DELETE ON project_memories BEGIN
			INSERT INTO project_memories_fts(project_memories_fts, rowid, title, summary, content_md, tags, search_tokens)
			VALUES ('delete', old.id, old.title, old.summary, old.content_md, old.tags, old.search_tokens);
		END`,
		`CREATE TRIGGER IF NOT EXISTS project_memories_au AFTER UPDATE ON project_memories BEGIN
			INSERT INTO project_memories_fts(project_memories_fts, rowid, title, summary, content_md, tags, search_tokens)
			VALUES ('delete', old.id, old.title, old.summary, old.content_md, old.tags, old.search_tokens);
			INSERT INTO project_memories_fts(rowid, title, summary, content_md, tags, search_tokens)
			VALUES (new.id, new.title, new.summary, new.content_md, new.tags, new.search_tokens);
		END`,
		// Workbench P1: Team 模板、Project<->Team 多对多绑定、节点执行记录、分仓 WorkItem、异步记忆整理提案
		`CREATE TABLE IF NOT EXISTS teams (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			name          TEXT NOT NULL UNIQUE,
			category      TEXT NOT NULL DEFAULT 'rd_pipeline',
			mode          TEXT NOT NULL DEFAULT 'workflow',
			description   TEXT DEFAULT '',
			workflow_spec TEXT NOT NULL DEFAULT '{}',
			created_at    DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at    DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS project_teams (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id      INTEGER NOT NULL,
			team_id         INTEGER NOT NULL,
			is_default      INTEGER NOT NULL DEFAULT 0,
			repo_bindings   TEXT NOT NULL DEFAULT '{}',
			policy_override TEXT NOT NULL DEFAULT '{}',
			created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(project_id, team_id),
			FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
			FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_project_teams_project ON project_teams(project_id)`,
		`CREATE TABLE IF NOT EXISTS mission_node_runs (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			mission_id    INTEGER NOT NULL,
			node_key      TEXT NOT NULL,
			node_type     TEXT NOT NULL,
			status        TEXT NOT NULL DEFAULT 'pending',
			staffing_plan TEXT NOT NULL DEFAULT '{}',
			summary       TEXT DEFAULT '',
			error         TEXT DEFAULT '',
			started_at    DATETIME,
			finished_at   DATETIME,
			FOREIGN KEY (mission_id) REFERENCES missions(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_mission_node_runs_mission ON mission_node_runs(mission_id, id)`,
		`CREATE TABLE IF NOT EXISTS mission_work_items (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			mission_id      INTEGER NOT NULL,
			node_run_id     INTEGER NOT NULL,
			vcs_provider_id INTEGER NOT NULL DEFAULT 0,
			repo            TEXT NOT NULL,
			intent          TEXT NOT NULL,
			agent_id        INTEGER NOT NULL,
			task_id         INTEGER DEFAULT 0,
			branch          TEXT DEFAULT '',
			pr_number       INTEGER DEFAULT 0,
			pr_url          TEXT DEFAULT '',
			status          TEXT NOT NULL DEFAULT 'pending',
			created_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (mission_id) REFERENCES missions(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_mission_work_items_mission ON mission_work_items(mission_id, node_run_id)`,
		`CREATE INDEX IF NOT EXISTS idx_mission_work_items_task ON mission_work_items(task_id)`,
		`CREATE TABLE IF NOT EXISTS memory_consolidation_runs (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id  INTEGER NOT NULL,
			mission_id  INTEGER NOT NULL,
			status      TEXT NOT NULL DEFAULT 'pending_review',
			proposals   TEXT NOT NULL DEFAULT '[]',
			reviewed_by INTEGER DEFAULT 0,
			created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
			applied_at  DATETIME,
			FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_memory_consolidation_project ON memory_consolidation_runs(project_id, status)`,
	}

	for _, m := range migrations {
		if _, err := db.Exec(m); err != nil {
			return fmt.Errorf("execute migration: %w\nSQL: %s", err, m)
		}
	}

	// Step 2: Schema evolution (ALTER TABLE) — runs after tables exist
	additionalMigrations := []string{
		`ALTER TABLE prompt_history ADD COLUMN is_active INTEGER DEFAULT 1`,
		`ALTER TABLE prompt_history ADD COLUMN note TEXT DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS idx_prompt_history_agent_id ON prompt_history(agent_id)`,
		`CREATE INDEX IF NOT EXISTS idx_prompt_history_is_active ON prompt_history(is_active)`,
		`ALTER TABLE agents ADD COLUMN loop_config TEXT DEFAULT '{}'`,
		`ALTER TABLE agents ADD COLUMN repos TEXT DEFAULT '[]'`,
		`ALTER TABLE tasks ADD COLUMN base_branch TEXT DEFAULT ''`,
		`ALTER TABLE agents ADD COLUMN role TEXT NOT NULL DEFAULT 'analyze'`,
		`ALTER TABLE tasks ADD COLUMN session_id TEXT DEFAULT ''`,
		`ALTER TABLE tasks ADD COLUMN role TEXT DEFAULT ''`,
		`ALTER TABLE tasks ADD COLUMN pr_id INTEGER NOT NULL DEFAULT 0`, // P0: PR number for review_pr tasks
		`ALTER TABLE workflow_contexts ADD COLUMN previous_stage TEXT DEFAULT ''`,
		`ALTER TABLE agents ADD COLUMN max_output_tokens INTEGER DEFAULT 2048`,
		`ALTER TABLE agents ADD COLUMN max_input_tokens INTEGER DEFAULT 65536`,
		`ALTER TABLE agents ADD COLUMN timeout TEXT DEFAULT '5m'`,
		`ALTER TABLE task_usage ADD COLUMN cost REAL DEFAULT 0.0`,
		`ALTER TABLE agents ADD COLUMN backend TEXT DEFAULT 'builtin'`,     // OpenCode Path A; canonical name since 1.2.6
		`ALTER TABLE agents ADD COLUMN backend_options TEXT DEFAULT '{}'`,  // OpenCode Path A
		`ALTER TABLE agents ADD COLUMN tool_pack TEXT DEFAULT ''`,          // P1.4: ToolPack per agent
		`ALTER TABLE agents ADD COLUMN mcp_servers TEXT DEFAULT '[]'`,      // P2.8: MCP servers per agent
		`ALTER TABLE agents ADD COLUMN managed_by_matea INTEGER DEFAULT 0`, // Phase 1.1.3: track Matea-managed Gitea accounts
		`DROP TABLE IF EXISTS routes`,                                      // v2: routes table removed (Assign model replaces Label trigger)
		// Webhook inbox: accept-before-200, replay accepted on startup
		`ALTER TABLE processed_deliveries ADD COLUMN status TEXT NOT NULL DEFAULT 'processed'`,
		`ALTER TABLE processed_deliveries ADD COLUMN event_type TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE processed_deliveries ADD COLUMN payload BLOB`,
		`ALTER TABLE users ADD COLUMN must_change_password INTEGER NOT NULL DEFAULT 0`,
		// git_sync (task A2): draft-branch contract state on hub handles.
		`ALTER TABLE hub_handles ADD COLUMN draft_branch TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE hub_handles ADD COLUMN base_head TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE hub_handles ADD COLUMN deploy_key_id INTEGER NOT NULL DEFAULT 0`,
		// git_sync base branch (20260829 start-point-anchoring fix): the merge
		// target Prepare resolved, persisted so a restart re-attach does not
		// fall back to store.Task.BaseBranch (which holds the PR head /
		// session working branch, never a valid merge target).
		`ALTER TABLE hub_handles ADD COLUMN base_branch TEXT NOT NULL DEFAULT ''`,
		// git_sync continuation (task B2.3): the exact anchor the hub was told to
		// branch from (session LastHead; empty = base_head). Persisted so a
		// restart re-attach validates against the ORIGINAL anchor even if a
		// concurrent same-session task has since moved session.last_head.
		`ALTER TABLE hub_handles ADD COLUMN anchor_head TEXT NOT NULL DEFAULT ''`,
		// git_sync sessions (task B2.1): git-native continuation state —
		// last_head anchors the next draft branch; memory carries the rolling
		// session summary injected into continuation prompts (B2.3).
		`ALTER TABLE agent_sessions ADD COLUMN last_head TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE agent_sessions ADD COLUMN memory TEXT NOT NULL DEFAULT ''`,
		// Status card (20260828-issue-status-card): the Gitea comment ID of a
		// task's single progress card, so it can be PATCHed in place across
		// restarts instead of stacking one comment per state change.
		`ALTER TABLE tasks ADD COLUMN status_comment_id INTEGER NOT NULL DEFAULT 0`,
		// Workbench S0 (T0.2): optional Mission linkage and OutputSink routing
		// so non-VCS tasks (e.g. architecture/PRD/research) write back to
		// mission_documents instead of requiring a Gitea issue/PR target.
		`ALTER TABLE tasks ADD COLUMN mission_id INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE tasks ADD COLUMN node_run_id INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE tasks ADD COLUMN work_item_id INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE tasks ADD COLUMN output_sink TEXT NOT NULL DEFAULT 'vcs'`,
	}

	for _, m := range additionalMigrations {
		if _, err := db.Exec(m); err != nil {
			// Ignore "duplicate column" and "no such table" errors
			if !isDuplicateColumnError(err) && !isNoSuchTableError(err) {
				return fmt.Errorf("execute additional migration: %w\nSQL: %s", err, m)
			}
		}
	}

	if err := db.migrateAgentTokenBudget(); err != nil {
		return err
	}

	if err := db.migrateBackendIdentifiers(); err != nil {
		return err
	}

	if err := db.migrateAgentsGiteaUsernameUnique(); err != nil {
		return err
	}

	return nil
}

// migrateAgentsGiteaUsernameUnique relaxes the legacy table-level UNIQUE constraint
// on agents.gitea_username into a partial unique index covering only non-empty
// usernames, allowing multiple workbench-only agents (gitea_username == ”) while
// preserving uniqueness for Gitea-bound agents. Safe and idempotent on both fresh
// and legacy databases; preserves all rows and referencing foreign keys.
func (db *DB) migrateAgentsGiteaUsernameUnique() error {
	var tableSQL string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='agents'`).Scan(&tableSQL); err != nil {
		return fmt.Errorf("inspect agents schema: %w", err)
	}

	if strings.Contains(strings.ToUpper(tableSQL), "UNIQUE") {
		if err := db.rebuildAgentsTableWithoutUnique(); err != nil {
			return err
		}
	}

	if _, err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_agents_gitea_username_nonempty ON agents(gitea_username) WHERE gitea_username != ''`); err != nil {
		return fmt.Errorf("create partial unique index on agents.gitea_username: %w", err)
	}
	return nil
}

// rebuildAgentsTableWithoutUnique rebuilds the agents table without the column-level
// UNIQUE constraint on gitea_username. PRAGMA foreign_keys MUST be toggled outside
// the transaction so SQLite honours it and referencing tables (tasks, prompt_history)
// are not cascaded when dropping the old table.
func (db *DB) rebuildAgentsTableWithoutUnique() error {
	var beforeCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM agents`).Scan(&beforeCount); err != nil {
		return fmt.Errorf("count agents before migration: %w", err)
	}

	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("disable foreign keys for agents migration: %w", err)
	}
	defer func() {
		_, _ = db.Exec(`PRAGMA foreign_keys = ON`)
	}()

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin agents migration tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DROP TABLE IF EXISTS agents_new`); err != nil {
		return fmt.Errorf("cleanup agents_new: %w", err)
	}

	createNewSQL := `CREATE TABLE agents_new (
		id                 INTEGER PRIMARY KEY AUTOINCREMENT,
		name               TEXT NOT NULL,
		gitea_username     TEXT NOT NULL DEFAULT '',
		gitea_token        TEXT NOT NULL DEFAULT '',
		avatar_url         TEXT DEFAULT '',
		provider           TEXT NOT NULL DEFAULT 'deepseek',
		model              TEXT NOT NULL DEFAULT 'deepseek-v4-flash',
		max_output_tokens  INTEGER DEFAULT 8192,
		max_input_tokens   INTEGER DEFAULT 115200,
		temperature        REAL DEFAULT 0.3,
		timeout            TEXT DEFAULT '5m',
		system_prompt      TEXT NOT NULL DEFAULT '',
		user_template      TEXT NOT NULL DEFAULT '',
		loop_config        TEXT DEFAULT '{}',
		repos              TEXT DEFAULT '[]',
		role               TEXT NOT NULL DEFAULT 'analyze',
		status             TEXT DEFAULT 'active',
		backend            TEXT DEFAULT 'builtin',
		backend_options    TEXT DEFAULT '{}',
		tool_pack          TEXT DEFAULT '',
		mcp_servers        TEXT DEFAULT '[]',
		managed_by_matea   INTEGER DEFAULT 0,
		created_at         DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at         DATETIME DEFAULT CURRENT_TIMESTAMP
	)`
	if _, err := tx.Exec(createNewSQL); err != nil {
		return fmt.Errorf("create agents_new: %w", err)
	}

	copySQL := `INSERT INTO agents_new (
		id, name, gitea_username, gitea_token, avatar_url, provider, model,
		max_output_tokens, max_input_tokens, temperature, timeout, system_prompt, user_template,
		loop_config, repos, role, status, backend, backend_options, tool_pack, mcp_servers,
		managed_by_matea, created_at, updated_at
	)
	SELECT
		id, name, COALESCE(gitea_username, ''), COALESCE(gitea_token, ''),
		COALESCE(avatar_url, ''), COALESCE(provider, 'deepseek'), COALESCE(model, 'deepseek-v4-flash'),
		COALESCE(max_output_tokens, 8192), COALESCE(max_input_tokens, 115200),
		COALESCE(temperature, 0.3), COALESCE(timeout, '5m'),
		COALESCE(system_prompt, ''), COALESCE(user_template, ''),
		COALESCE(loop_config, '{}'), COALESCE(repos, '[]'),
		COALESCE(role, 'analyze'), COALESCE(status, 'active'),
		COALESCE(backend, 'builtin'), COALESCE(backend_options, '{}'),
		COALESCE(tool_pack, ''), COALESCE(mcp_servers, '[]'),
		COALESCE(managed_by_matea, 0), created_at, updated_at
	FROM agents`
	if _, err := tx.Exec(copySQL); err != nil {
		return fmt.Errorf("copy agents into agents_new: %w", err)
	}

	var afterCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM agents_new`).Scan(&afterCount); err != nil {
		return fmt.Errorf("count agents_new: %w", err)
	}
	if afterCount != beforeCount {
		return fmt.Errorf("agents migration row count mismatch: before=%d after=%d", beforeCount, afterCount)
	}

	if _, err := tx.Exec(`DROP TABLE agents`); err != nil {
		return fmt.Errorf("drop legacy agents table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE agents_new RENAME TO agents`); err != nil {
		return fmt.Errorf("rename agents_new to agents: %w", err)
	}
	if _, err := tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_agents_gitea_username_nonempty ON agents(gitea_username) WHERE gitea_username != ''`); err != nil {
		return fmt.Errorf("create partial unique index on agents: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit agents migration: %w", err)
	}

	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("re-enable foreign keys after agents migration: %w", err)
	}

	// Verify foreign key integrity across all referencing tables.
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("foreign_key_check after agents migration: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		return fmt.Errorf("foreign_key_check failed after agents migration")
	}
	return rows.Err()
}

// migrateBackendIdentifiers rewrites legacy coding-backend identifiers to
// canonical names (task 1.2.6d): 'internal'/” → 'builtin', 'opencode_http' →
// 'hub-opencode'. Idempotent; safe to run on every startup. Read-side
// normalization (config.NormalizeBackend) also accepts legacy values, so this
// migration is a convergence step, not a requirement for correctness.
func (db *DB) migrateBackendIdentifiers() error {
	if _, err := db.Exec(`UPDATE agents SET backend='builtin' WHERE backend IN ('internal','')`); err != nil {
		return fmt.Errorf("migrate backend identifiers (builtin): %w", err)
	}
	if _, err := db.Exec(`UPDATE agents SET backend='hub-opencode' WHERE backend='opencode_http'`); err != nil {
		return fmt.Errorf("migrate backend identifiers (hub-opencode): %w", err)
	}
	return nil
}

// migrateAgentTokenBudget backfills max_output_tokens from legacy columns (idempotent).
// Must not nest Query/QueryRow while another rows cursor is open — SQLite MaxOpenConns=1 would deadlock.
func (db *DB) migrateAgentTokenBudget() error {
	hasLegacy, err := db.hasColumn("agents", "max_tokens")
	if err != nil {
		return err
	}

	query := `SELECT id, max_output_tokens, max_input_tokens, timeout, COALESCE(loop_config, '{}') FROM agents`
	if hasLegacy {
		query = `SELECT id, max_output_tokens, max_input_tokens, timeout, COALESCE(loop_config, '{}'), COALESCE(max_tokens, 0) FROM agents`
	}

	rows, err := db.Query(query)
	if err != nil {
		return fmt.Errorf("migrate agent budget query: %w", err)
	}

	type row struct {
		id       int64
		out      int
		in       int
		timeout  string
		loopJSON string
		legacy   int
	}
	var updates []row
	for rows.Next() {
		var r row
		if hasLegacy {
			err = rows.Scan(&r.id, &r.out, &r.in, &r.timeout, &r.loopJSON, &r.legacy)
		} else {
			err = rows.Scan(&r.id, &r.out, &r.in, &r.timeout, &r.loopJSON)
		}
		if err != nil {
			rows.Close()
			return err
		}
		updates = append(updates, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}

	for _, r := range updates {
		out := r.out
		if r.legacy > out {
			out = r.legacy
		}
		var loopCfg struct {
			MaxTokens int `json:"max_tokens"`
		}
		_ = json.Unmarshal([]byte(r.loopJSON), &loopCfg)
		if loopCfg.MaxTokens > out {
			out = loopCfg.MaxTokens
		}
		if out <= 0 {
			out = 8192
		}
		in := r.in
		if in <= 0 {
			in = 115200
		}
		timeout := r.timeout
		if timeout == "" {
			timeout = "5m"
		}

		// Strip deprecated loop_config keys
		cleaned := map[string]interface{}{}
		_ = json.Unmarshal([]byte(r.loopJSON), &cleaned)
		delete(cleaned, "max_tokens")
		delete(cleaned, "timeout")
		cleanedJSON, _ := json.Marshal(cleaned)
		if string(cleanedJSON) == "null" {
			cleanedJSON = []byte("{}")
		}

		_, err := db.Exec(`UPDATE agents SET max_output_tokens=?, max_input_tokens=?, timeout=?, loop_config=? WHERE id=?`,
			out, in, timeout, string(cleanedJSON), r.id)
		if err != nil {
			return fmt.Errorf("migrate agent %d: %w", r.id, err)
		}
	}
	return nil
}

func (db *DB) hasColumn(table, column string) (bool, error) {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, nil
}

// isDuplicateColumnError checks if the error is a "duplicate column" error.
func isDuplicateColumnError(err error) bool {
	if err == nil {
		return false
	}
	return contains(err.Error(), "duplicate column") || contains(err.Error(), "already exists")
}

// isNoSuchTableError checks if the error is a "no such table" error.
func isNoSuchTableError(err error) bool {
	if err == nil {
		return false
	}
	return contains(err.Error(), "no such table")
}

// contains checks if a string contains a substring.
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsSubstring(s, substr))
}

func containsSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
