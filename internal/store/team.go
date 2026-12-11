package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Team 分类、模式、节点类型与状态常量。
const (
	TeamCategoryRDPipeline = "rd_pipeline"
	TeamCategoryBugfix     = "bugfix"
	TeamCategoryResearch   = "research"
	TeamCategoryContent    = "content"
	TeamCategoryCustom     = "custom"

	TeamModeWorkflow  = "workflow"
	TeamModePureSwarm = "pure_swarm"

	NodeTypeSingleAgent       = "single_agent"
	NodeTypeHumanGate         = "human_gate"
	NodeTypeParallelWorkItems = "parallel_work_items"
	NodeTypeSwarmGroup        = "swarm_group"

	NodeRunStatusPending         = "pending"
	NodeRunStatusRunning         = "running"
	NodeRunStatusWaitingApproval = "waiting_approval"
	NodeRunStatusSucceeded       = "succeeded"
	NodeRunStatusFailed          = "failed"
	NodeRunStatusRejected        = "rejected"
	NodeRunStatusCanceled        = "canceled"

	WorkItemStatusPending  = "pending"
	WorkItemStatusRunning  = "running"
	WorkItemStatusPROpened = "pr_opened"
	WorkItemStatusMerged   = "merged"
	WorkItemStatusFailed   = "failed"
	WorkItemStatusCanceled = "canceled"
)

// WorkflowNode 定义 Team 工作流中的单个编排节点。
type WorkflowNode struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Type       string `json:"type"`                  // single_agent | human_gate | parallel_work_items
	AgentID    int64  `json:"agent_id,omitempty"`    // 绑定的 Agent ID（可选）
	RoleHint   string `json:"role_hint,omitempty"`   // 角色提示，如 analyze / coder / review
	TaskType   string `json:"task_type,omitempty"`   // 如 mission_analyze / solve_issue
	OutputDoc  string `json:"output_doc,omitempty"`  // single_agent 写回文档键，默认 shared_brief
	PromptHint string `json:"prompt_hint,omitempty"` // 节点附加提示词
}

// WorkflowSpec 描述 Team 模板的有序节点流定义。
type WorkflowSpec struct {
	Nodes []WorkflowNode `json:"nodes"`
}

// DefaultStandardRDWorkflowSpec 返回内置「标准研发流」预设节点定义：
// 架构分析 → 契约审批 → 分仓并行开发提 PR。
func DefaultStandardRDWorkflowSpec() WorkflowSpec {
	return WorkflowSpec{
		Nodes: []WorkflowNode{
			{
				Key:        "architect_analyze",
				Name:       "架构与影响分析",
				Type:       NodeTypeSingleAgent,
				RoleHint:   RoleAnalyze,
				TaskType:   "mission_analyze",
				OutputDoc:  "shared_brief",
				PromptHint: "分析跨仓影响范围、接口契约变更与分仓实现清单。",
			},
			{
				Key:  "contract_approval",
				Name: "契约审批门禁",
				Type: NodeTypeHumanGate,
			},
			{
				Key:        "parallel_dev",
				Name:       "分仓并行开发提 PR",
				Type:       NodeTypeParallelWorkItems,
				RoleHint:   RoleCoder,
				TaskType:   "solve_issue",
				PromptHint: "按定稿契约完成目标仓库代码实现并提交 PR。",
			},
		},
	}
}

// Team 表示可复用的团队与研发/通用流程模板。
type Team struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Category     string    `json:"category"`
	Mode         string    `json:"mode"`
	Description  string    `json:"description"`
	WorkflowSpec string    `json:"workflow_spec"` // JSON: WorkflowSpec
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ParseWorkflowSpec 解析 Team 的 workflow_spec JSON。
func (t *Team) ParseWorkflowSpec() (WorkflowSpec, error) {
	var spec WorkflowSpec
	raw := strings.TrimSpace(t.WorkflowSpec)
	if raw == "" || raw == "{}" {
		return spec, nil
	}
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return spec, fmt.Errorf("parse workflow_spec: %w", err)
	}
	return spec, nil
}

// ProjectTeamBinding 表示 Project 与 Team 的多对多绑定及仓库映射覆写。
type ProjectTeamBinding struct {
	ID             int64     `json:"id"`
	ProjectID      int64     `json:"project_id"`
	TeamID         int64     `json:"team_id"`
	IsDefault      bool      `json:"is_default"`
	RepoBindings   string    `json:"repo_bindings"`   // JSON: 席位/节点/仓库映射
	PolicyOverride string    `json:"policy_override"` // JSON
	CreatedAt      time.Time `json:"created_at"`
}

// ProjectTeamDetail 携带关联 Team 完整信息的绑定视图，供前端展示与 Mission 创建下拉框使用。
type ProjectTeamDetail struct {
	ProjectTeamBinding
	Team *Team `json:"team"`
}

// MissionNodeRun 记录 Mission 某个流程节点的单次执行状态与产物摘要。
type MissionNodeRun struct {
	ID           int64      `json:"id"`
	MissionID    int64      `json:"mission_id"`
	NodeKey      string     `json:"node_key"`
	NodeType     string     `json:"node_type"`
	Status       string     `json:"status"`
	StaffingPlan string     `json:"staffing_plan"`
	Summary      string     `json:"summary"`
	Error        string     `json:"error"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
}

// MissionWorkItem 记录分仓代码交付子任务及其与 store.Task / PR 的映射。
type MissionWorkItem struct {
	ID            int64     `json:"id"`
	MissionID     int64     `json:"mission_id"`
	NodeRunID     int64     `json:"node_run_id"`
	VCSProviderID int64     `json:"vcs_provider_id"`
	Repo          string    `json:"repo"`
	Intent        string    `json:"intent"`
	AgentID       int64     `json:"agent_id"`
	TaskID        int64     `json:"task_id"`
	Branch        string    `json:"branch"`
	PRNumber      int       `json:"pr_number"`
	PRURL         string    `json:"pr_url"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// --- Team CRUD ---

const teamColumns = `id, name, category, mode, description, workflow_spec, created_at, updated_at`

func scanTeam(scan func(dest ...any) error) (*Team, error) {
	var t Team
	if err := scan(&t.ID, &t.Name, &t.Category, &t.Mode, &t.Description, &t.WorkflowSpec, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	return &t, nil
}

func (db *DB) CreateTeam(t *Team) error {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		return fmt.Errorf("team name is required")
	}
	if t.Category == "" {
		t.Category = TeamCategoryRDPipeline
	}
	if t.Mode == "" {
		t.Mode = TeamModeWorkflow
	}
	if strings.TrimSpace(t.WorkflowSpec) == "" {
		t.WorkflowSpec = "{}"
	}
	res, err := db.Exec(`INSERT INTO teams (name, category, mode, description, workflow_spec)
		VALUES (?, ?, ?, ?, ?)`, t.Name, t.Category, t.Mode, t.Description, t.WorkflowSpec)
	if err != nil {
		return fmt.Errorf("insert team: %w", err)
	}
	t.ID, _ = res.LastInsertId()
	return nil
}

func (db *DB) GetTeam(id int64) (*Team, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM teams WHERE id = ?`, teamColumns), id)
	t, err := scanTeam(row.Scan)
	if err != nil {
		return nil, fmt.Errorf("get team: %w", err)
	}
	return t, nil
}

func (db *DB) ListTeams() ([]*Team, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM teams ORDER BY updated_at DESC, id DESC`, teamColumns))
	if err != nil {
		return nil, fmt.Errorf("list teams: %w", err)
	}
	defer rows.Close()

	var list []*Team
	for rows.Next() {
		t, err := scanTeam(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan team: %w", err)
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

func (db *DB) UpdateTeam(t *Team) error {
	t.Name = strings.TrimSpace(t.Name)
	if t.ID <= 0 || t.Name == "" {
		return fmt.Errorf("team id and name are required")
	}
	if strings.TrimSpace(t.WorkflowSpec) == "" {
		t.WorkflowSpec = "{}"
	}
	_, err := db.Exec(`UPDATE teams SET name=?, category=?, mode=?, description=?, workflow_spec=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`,
		t.Name, t.Category, t.Mode, t.Description, t.WorkflowSpec, t.ID)
	if err != nil {
		return fmt.Errorf("update team: %w", err)
	}
	return nil
}

func (db *DB) DeleteTeam(id int64) error {
	if _, err := db.Exec(`DELETE FROM teams WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete team: %w", err)
	}
	return nil
}

// --- Project <-> Team Bindings ---

const projectTeamColumns = `id, project_id, team_id, is_default, repo_bindings, policy_override, created_at`

func scanProjectTeam(scan func(dest ...any) error) (ProjectTeamBinding, error) {
	var b ProjectTeamBinding
	var isDef int
	if err := scan(&b.ID, &b.ProjectID, &b.TeamID, &isDef, &b.RepoBindings, &b.PolicyOverride, &b.CreatedAt); err != nil {
		return b, err
	}
	b.IsDefault = isDef != 0
	return b, nil
}

// SetProjectTeams 在事务内整体替换项目关联的 Team 绑定（保证最多一个默认 Team）。
func (db *DB) SetProjectTeams(projectID int64, bindings []ProjectTeamBinding) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM project_teams WHERE project_id = ?`, projectID); err != nil {
		return fmt.Errorf("clear project teams: %w", err)
	}

	defaultAssigned := false
	for _, b := range bindings {
		if b.TeamID <= 0 {
			continue
		}
		isDef := 0
		if b.IsDefault && !defaultAssigned {
			isDef = 1
			defaultAssigned = true
		}
		repoBindings := strings.TrimSpace(b.RepoBindings)
		if repoBindings == "" {
			repoBindings = "{}"
		}
		policyOverride := strings.TrimSpace(b.PolicyOverride)
		if policyOverride == "" {
			policyOverride = "{}"
		}
		if _, err := tx.Exec(`INSERT INTO project_teams (project_id, team_id, is_default, repo_bindings, policy_override)
			VALUES (?, ?, ?, ?, ?)`,
			projectID, b.TeamID, isDef, repoBindings, policyOverride); err != nil {
			return fmt.Errorf("insert project team %d: %w", b.TeamID, err)
		}
	}
	return tx.Commit()
}

func (db *DB) ListProjectTeams(projectID int64) ([]ProjectTeamBinding, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM project_teams WHERE project_id = ? ORDER BY is_default DESC, id ASC`, projectTeamColumns), projectID)
	if err != nil {
		return nil, fmt.Errorf("list project teams: %w", err)
	}
	defer rows.Close()

	var out []ProjectTeamBinding
	for rows.Next() {
		b, err := scanProjectTeam(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan project team: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (db *DB) GetProjectTeamBinding(projectID, teamID int64) (*ProjectTeamBinding, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM project_teams WHERE project_id = ? AND team_id = ?`, projectTeamColumns), projectID, teamID)
	b, err := scanProjectTeam(row.Scan)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get project team binding: %w", err)
	}
	return &b, nil
}

// ListProjectTeamsWithDetails 返回项目绑定的全部 Team 及其完整模板信息（默认 Team 优先）。
func (db *DB) ListProjectTeamsWithDetails(projectID int64) ([]ProjectTeamDetail, error) {
	rows, err := db.Query(`
		SELECT pt.id, pt.project_id, pt.team_id, pt.is_default, pt.repo_bindings, pt.policy_override, pt.created_at,
		       t.id, t.name, t.category, t.mode, t.description, t.workflow_spec, t.created_at, t.updated_at
		FROM project_teams pt
		JOIN teams t ON t.id = pt.team_id
		WHERE pt.project_id = ?
		ORDER BY pt.is_default DESC, pt.id ASC`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list project teams with details: %w", err)
	}
	defer rows.Close()

	var out []ProjectTeamDetail
	for rows.Next() {
		var d ProjectTeamDetail
		var isDef int
		var t Team
		if err := rows.Scan(
			&d.ID, &d.ProjectID, &d.TeamID, &isDef, &d.RepoBindings, &d.PolicyOverride, &d.CreatedAt,
			&t.ID, &t.Name, &t.Category, &t.Mode, &t.Description, &t.WorkflowSpec, &t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan project team detail: %w", err)
		}
		d.IsDefault = isDef != 0
		d.Team = &t
		out = append(out, d)
	}
	return out, rows.Err()
}

// --- Mission Node Runs ---

const missionNodeRunColumns = `id, mission_id, node_key, node_type, status, staffing_plan, summary, error, started_at, finished_at`

func scanMissionNodeRun(scan func(dest ...any) error) (*MissionNodeRun, error) {
	var r MissionNodeRun
	if err := scan(&r.ID, &r.MissionID, &r.NodeKey, &r.NodeType, &r.Status, &r.StaffingPlan, &r.Summary, &r.Error, &r.StartedAt, &r.FinishedAt); err != nil {
		return nil, err
	}
	return &r, nil
}

func (db *DB) CreateMissionNodeRun(r *MissionNodeRun) error {
	if r.MissionID <= 0 || strings.TrimSpace(r.NodeKey) == "" || strings.TrimSpace(r.NodeType) == "" {
		return fmt.Errorf("mission_id, node_key and node_type are required")
	}
	if r.Status == "" {
		r.Status = NodeRunStatusPending
	}
	if strings.TrimSpace(r.StaffingPlan) == "" {
		r.StaffingPlan = "{}"
	}
	var startedAt any
	if r.Status == NodeRunStatusRunning || r.Status == NodeRunStatusWaitingApproval {
		now := time.Now()
		startedAt = now
		r.StartedAt = &now
	}
	res, err := db.Exec(`INSERT INTO mission_node_runs (mission_id, node_key, node_type, status, staffing_plan, summary, error, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		r.MissionID, r.NodeKey, r.NodeType, r.Status, r.StaffingPlan, r.Summary, r.Error, startedAt)
	if err != nil {
		return fmt.Errorf("insert mission node run: %w", err)
	}
	r.ID, _ = res.LastInsertId()
	return nil
}

func (db *DB) GetMissionNodeRun(id int64) (*MissionNodeRun, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM mission_node_runs WHERE id = ?`, missionNodeRunColumns), id)
	r, err := scanMissionNodeRun(row.Scan)
	if err != nil {
		return nil, fmt.Errorf("get mission node run: %w", err)
	}
	return r, nil
}

func (db *DB) ListMissionNodeRuns(missionID int64) ([]*MissionNodeRun, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM mission_node_runs WHERE mission_id = ? ORDER BY id ASC`, missionNodeRunColumns), missionID)
	if err != nil {
		return nil, fmt.Errorf("list mission node runs: %w", err)
	}
	defer rows.Close()

	var list []*MissionNodeRun
	for rows.Next() {
		r, err := scanMissionNodeRun(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan mission node run: %w", err)
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func (db *DB) UpdateMissionNodeRunStatus(id int64, status, summary, errMsg string) error {
	_, err := db.Exec(`UPDATE mission_node_runs SET
		status = ?,
		summary = CASE WHEN ? != '' THEN ? ELSE summary END,
		error = ?,
		started_at = CASE WHEN ? IN ('running', 'waiting_approval') AND started_at IS NULL THEN CURRENT_TIMESTAMP ELSE started_at END,
		finished_at = CASE WHEN ? IN ('succeeded', 'failed', 'rejected', 'canceled') THEN CURRENT_TIMESTAMP ELSE finished_at END
		WHERE id = ?`,
		status, summary, summary, errMsg, status, status, id)
	if err != nil {
		return fmt.Errorf("update mission node run status: %w", err)
	}
	return nil
}

// --- Mission Work Items ---

const missionWorkItemColumns = `id, mission_id, node_run_id, vcs_provider_id, repo, intent, agent_id, task_id, branch, pr_number, pr_url, status, created_at, updated_at`

func scanMissionWorkItem(scan func(dest ...any) error) (*MissionWorkItem, error) {
	var wi MissionWorkItem
	if err := scan(&wi.ID, &wi.MissionID, &wi.NodeRunID, &wi.VCSProviderID, &wi.Repo, &wi.Intent, &wi.AgentID, &wi.TaskID, &wi.Branch, &wi.PRNumber, &wi.PRURL, &wi.Status, &wi.CreatedAt, &wi.UpdatedAt); err != nil {
		return nil, err
	}
	return &wi, nil
}

func (db *DB) CreateMissionWorkItem(wi *MissionWorkItem) error {
	if wi.MissionID <= 0 || strings.TrimSpace(wi.Repo) == "" || wi.AgentID <= 0 {
		return fmt.Errorf("mission_id, repo and agent_id are required")
	}
	if wi.Status == "" {
		wi.Status = WorkItemStatusPending
	}
	res, err := db.Exec(`INSERT INTO mission_work_items (mission_id, node_run_id, vcs_provider_id, repo, intent, agent_id, task_id, branch, pr_number, pr_url, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		wi.MissionID, wi.NodeRunID, wi.VCSProviderID, wi.Repo, wi.Intent, wi.AgentID, wi.TaskID, wi.Branch, wi.PRNumber, wi.PRURL, wi.Status)
	if err != nil {
		return fmt.Errorf("insert mission work item: %w", err)
	}
	wi.ID, _ = res.LastInsertId()
	return nil
}

func (db *DB) GetMissionWorkItem(id int64) (*MissionWorkItem, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM mission_work_items WHERE id = ?`, missionWorkItemColumns), id)
	wi, err := scanMissionWorkItem(row.Scan)
	if err != nil {
		return nil, fmt.Errorf("get mission work item: %w", err)
	}
	return wi, nil
}

func (db *DB) GetMissionWorkItemByTaskID(taskID int64) (*MissionWorkItem, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM mission_work_items WHERE task_id = ? LIMIT 1`, missionWorkItemColumns), taskID)
	wi, err := scanMissionWorkItem(row.Scan)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get mission work item by task id: %w", err)
	}
	return wi, nil
}

func (db *DB) ListMissionWorkItems(missionID int64) ([]*MissionWorkItem, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM mission_work_items WHERE mission_id = ? ORDER BY id ASC`, missionWorkItemColumns), missionID)
	if err != nil {
		return nil, fmt.Errorf("list mission work items: %w", err)
	}
	defer rows.Close()

	var list []*MissionWorkItem
	for rows.Next() {
		wi, err := scanMissionWorkItem(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan mission work item: %w", err)
		}
		list = append(list, wi)
	}
	return list, rows.Err()
}

func (db *DB) ListMissionWorkItemsByNodeRun(nodeRunID int64) ([]*MissionWorkItem, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM mission_work_items WHERE node_run_id = ? ORDER BY id ASC`, missionWorkItemColumns), nodeRunID)
	if err != nil {
		return nil, fmt.Errorf("list mission work items by node run: %w", err)
	}
	defer rows.Close()

	var list []*MissionWorkItem
	for rows.Next() {
		wi, err := scanMissionWorkItem(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan mission work item: %w", err)
		}
		list = append(list, wi)
	}
	return list, rows.Err()
}

func (db *DB) UpdateMissionWorkItemTaskID(id, taskID int64) error {
	_, err := db.Exec(`UPDATE mission_work_items SET task_id = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, taskID, id)
	if err != nil {
		return fmt.Errorf("update mission work item task id: %w", err)
	}
	return nil
}

func (db *DB) UpdateMissionWorkItemStatus(id int64, status, branch string, prNumber int, prURL string) error {
	_, err := db.Exec(`UPDATE mission_work_items SET
		status = ?,
		branch = CASE WHEN ? != '' THEN ? ELSE branch END,
		pr_number = CASE WHEN ? > 0 THEN ? ELSE pr_number END,
		pr_url = CASE WHEN ? != '' THEN ? ELSE pr_url END,
		updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`,
		status, branch, branch, prNumber, prNumber, prURL, prURL, id)
	if err != nil {
		return fmt.Errorf("update mission work item status: %w", err)
	}
	return nil
}
