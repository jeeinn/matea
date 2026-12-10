package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Mission lifecycle status constants.
const (
	MissionStatusDraft           = "draft"
	MissionStatusRunning         = "running"
	MissionStatusWaitingApproval = "waiting_approval"
	MissionStatusBlocked         = "blocked"
	MissionStatusCompleted       = "completed"
	MissionStatusFailed          = "failed"
	MissionStatusCanceled        = "canceled"
)

// MissionDocument type constants.
const (
	DocTypePRD          = "prd"
	DocTypeArchitecture = "architecture"
	DocTypeContract     = "contract"
	DocTypeReport       = "report"
	DocTypeOutline      = "outline"
	DocTypeAcceptance   = "acceptance"
	DocTypeArtifact     = "artifact"
)

// Mission 表示独立于外部 Git 平台的跨仓/通用任务真相。
type Mission struct {
	ID             int64     `json:"id"`
	Title          string    `json:"title"`
	ProjectID      int64     `json:"project_id"`
	TeamID         int64     `json:"team_id"`
	TeamSnapshot   string    `json:"team_snapshot"` // 启动时固化的 Team 快照 JSON
	Status         string    `json:"status"`
	CurrentNodeKey string    `json:"current_node_key"`
	Difficulty     string    `json:"difficulty"`      // S | M | L | XL | ""
	ExternalAnchor string    `json:"external_anchor"` // 可选外部 Issue 锚点
	WorkflowRunID  string    `json:"workflow_run_id"` // 预留给 Durable Workflow ID
	CreatedBy      int64     `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// MissionDocument 表示 Mission 下的版本化活文档或附件记录。
type MissionDocument struct {
	ID           int64     `json:"id"`
	MissionID    int64     `json:"mission_id"`
	DocKey       string    `json:"doc_key"`
	DocType      string    `json:"doc_type"`
	Title        string    `json:"title"`
	ContentMD    string    `json:"content_md"`
	ArtifactPath string    `json:"artifact_path"`
	ArtifactMIME string    `json:"artifact_mime"`
	Version      int       `json:"version"`
	IsActive     bool      `json:"is_active"`
	AuthorType   string    `json:"author_type"` // human | agent
	AuthorID     int64     `json:"author_id"`
	NodeRunID    int64     `json:"node_run_id"`
	CreatedAt    time.Time `json:"created_at"`
}

const missionColumns = `id, title, project_id, team_id, team_snapshot, status, current_node_key, difficulty, external_anchor, workflow_run_id, created_by, created_at, updated_at`

func scanMission(scan func(dest ...any) error) (*Mission, error) {
	var m Mission
	if err := scan(&m.ID, &m.Title, &m.ProjectID, &m.TeamID, &m.TeamSnapshot, &m.Status, &m.CurrentNodeKey, &m.Difficulty, &m.ExternalAnchor, &m.WorkflowRunID, &m.CreatedBy, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}
	return &m, nil
}

func (db *DB) CreateMission(m *Mission) error {
	if strings.TrimSpace(m.Title) == "" || m.ProjectID <= 0 {
		return fmt.Errorf("mission title and project_id are required")
	}
	if m.Status == "" {
		m.Status = MissionStatusDraft
	}
	if m.TeamSnapshot == "" {
		m.TeamSnapshot = "{}"
	}
	res, err := db.Exec(`INSERT INTO missions (title, project_id, team_id, team_snapshot, status, current_node_key, difficulty, external_anchor, workflow_run_id, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.Title, m.ProjectID, m.TeamID, m.TeamSnapshot, m.Status, m.CurrentNodeKey, m.Difficulty, m.ExternalAnchor, m.WorkflowRunID, m.CreatedBy)
	if err != nil {
		return fmt.Errorf("insert mission: %w", err)
	}
	m.ID, _ = res.LastInsertId()
	return nil
}

func (db *DB) GetMission(id int64) (*Mission, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM missions WHERE id = ?`, missionColumns), id)
	m, err := scanMission(row.Scan)
	if err != nil {
		return nil, fmt.Errorf("get mission: %w", err)
	}
	return m, nil
}

// ListMissions 支持按 projectID 与 status 筛选，供 Dash Mission 监控卡片消费。
func (db *DB) ListMissions(projectID int64, status string, limit int) ([]*Mission, error) {
	where := "1=1"
	var args []any
	if projectID > 0 {
		where += " AND project_id = ?"
		args = append(args, projectID)
	}
	if status != "" {
		where += " AND status = ?"
		args = append(args, status)
	}
	if limit <= 0 {
		limit = 50
	}
	args = append(args, limit)

	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM missions WHERE %s ORDER BY updated_at DESC, id DESC LIMIT ?`, missionColumns, where), args...)
	if err != nil {
		return nil, fmt.Errorf("list missions: %w", err)
	}
	defer rows.Close()

	var list []*Mission
	for rows.Next() {
		m, err := scanMission(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan mission: %w", err)
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

func (db *DB) UpdateMissionStatus(id int64, status, currentNodeKey string) error {
	_, err := db.Exec(`UPDATE missions SET status = ?, current_node_key = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		status, currentNodeKey, id)
	if err != nil {
		return fmt.Errorf("update mission status: %w", err)
	}
	return nil
}

// UpdateMissionSnapshot 固化 Mission 启动瞬间的 Team 模板与仓库绑定快照，防止后续修改模板影响在途任务。
func (db *DB) UpdateMissionSnapshot(id, teamID int64, snapshot string) error {
	if snapshot == "" {
		snapshot = "{}"
	}
	_, err := db.Exec(`UPDATE missions SET team_id = ?, team_snapshot = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		teamID, snapshot, id)
	if err != nil {
		return fmt.Errorf("update mission snapshot: %w", err)
	}
	return nil
}

const missionDocColumns = `id, mission_id, doc_key, doc_type, title, content_md, artifact_path, artifact_mime, version, is_active, author_type, author_id, node_run_id, created_at`

func scanMissionDoc(scan func(dest ...any) error) (*MissionDocument, error) {
	var d MissionDocument
	var active int
	if err := scan(&d.ID, &d.MissionID, &d.DocKey, &d.DocType, &d.Title, &d.ContentMD, &d.ArtifactPath, &d.ArtifactMIME, &d.Version, &active, &d.AuthorType, &d.AuthorID, &d.NodeRunID, &d.CreatedAt); err != nil {
		return nil, err
	}
	d.IsActive = active != 0
	return &d, nil
}

// SaveMissionDocument 在事务中写入新版本活文档：自动递增版本号并将旧活跃版本置为 is_active=0。
func (db *DB) SaveMissionDocument(doc *MissionDocument) error {
	if doc.MissionID <= 0 || strings.TrimSpace(doc.DocKey) == "" || strings.TrimSpace(doc.DocType) == "" {
		return fmt.Errorf("mission_id, doc_key and doc_type are required")
	}
	if doc.AuthorType == "" {
		doc.AuthorType = "human"
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var maxVer sql.NullInt64
	if err := tx.QueryRow(`SELECT MAX(version) FROM mission_documents WHERE mission_id = ? AND doc_key = ?`,
		doc.MissionID, doc.DocKey).Scan(&maxVer); err != nil {
		return fmt.Errorf("query max doc version: %w", err)
	}
	nextVer := int(maxVer.Int64) + 1

	if _, err := tx.Exec(`UPDATE mission_documents SET is_active = 0 WHERE mission_id = ? AND doc_key = ? AND is_active = 1`,
		doc.MissionID, doc.DocKey); err != nil {
		return fmt.Errorf("deactivate prior doc version: %w", err)
	}

	res, err := tx.Exec(`INSERT INTO mission_documents (mission_id, doc_key, doc_type, title, content_md, artifact_path, artifact_mime, version, is_active, author_type, author_id, node_run_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`,
		doc.MissionID, doc.DocKey, doc.DocType, doc.Title, doc.ContentMD, doc.ArtifactPath, doc.ArtifactMIME, nextVer, doc.AuthorType, doc.AuthorID, doc.NodeRunID)
	if err != nil {
		return fmt.Errorf("insert mission document: %w", err)
	}
	doc.ID, _ = res.LastInsertId()
	doc.Version = nextVer
	doc.IsActive = true

	if _, err := tx.Exec(`UPDATE missions SET updated_at = CURRENT_TIMESTAMP WHERE id = ?`, doc.MissionID); err != nil {
		return fmt.Errorf("touch mission updated_at: %w", err)
	}
	return tx.Commit()
}

func (db *DB) GetActiveMissionDocument(missionID int64, docKey string) (*MissionDocument, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM mission_documents WHERE mission_id = ? AND doc_key = ? AND is_active = 1 LIMIT 1`, missionDocColumns), missionID, docKey)
	d, err := scanMissionDoc(row.Scan)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get active mission document: %w", err)
	}
	return d, nil
}

func (db *DB) ListActiveMissionDocuments(missionID int64) ([]*MissionDocument, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM mission_documents WHERE mission_id = ? AND is_active = 1 ORDER BY id ASC`, missionDocColumns), missionID)
	if err != nil {
		return nil, fmt.Errorf("list active mission documents: %w", err)
	}
	defer rows.Close()

	var docs []*MissionDocument
	for rows.Next() {
		d, err := scanMissionDoc(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan mission document: %w", err)
		}
		docs = append(docs, d)
	}
	return docs, rows.Err()
}

func (db *DB) ListMissionDocumentVersions(missionID int64, docKey string) ([]*MissionDocument, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM mission_documents WHERE mission_id = ? AND doc_key = ? ORDER BY version DESC`, missionDocColumns), missionID, docKey)
	if err != nil {
		return nil, fmt.Errorf("list mission document versions: %w", err)
	}
	defer rows.Close()

	var docs []*MissionDocument
	for rows.Next() {
		d, err := scanMissionDoc(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan mission document version: %w", err)
		}
		docs = append(docs, d)
	}
	return docs, rows.Err()
}
