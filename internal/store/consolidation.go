package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// MemoryConsolidationRun 状态常量。
const (
	ConsolidationStatusPendingReview = "pending_review"
	ConsolidationStatusApplied       = "applied"
	ConsolidationStatusRejected      = "rejected"
	ConsolidationStatusFailed        = "failed"
)

// MemoryProposal 表示 MemoryConsolidator 产出的单条项目共享记忆变更提案。
type MemoryProposal struct {
	Op         string   `json:"op"` // ADD | SUPERSEDE
	PageKey    string   `json:"page_key"`
	Tier       string   `json:"tier"` // core | procedural | episodic | artifacts
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	ContentMD  string   `json:"content_md"`
	Tags       []string `json:"tags"`
	SourceRefs []string `json:"source_refs,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

// MemoryConsolidationRun 记录某次 Mission 触发的后台记忆整理提案批次与审核结果。
type MemoryConsolidationRun struct {
	ID         int64      `json:"id"`
	ProjectID  int64      `json:"project_id"`
	MissionID  int64      `json:"mission_id"`
	Status     string     `json:"status"`
	Proposals  string     `json:"proposals"` // JSON: []MemoryProposal
	ReviewedBy int64      `json:"reviewed_by"`
	CreatedAt  time.Time  `json:"created_at"`
	AppliedAt  *time.Time `json:"applied_at,omitempty"`
}

// ParseProposals 解析提案列表 JSON。
func (r *MemoryConsolidationRun) ParseProposals() ([]MemoryProposal, error) {
	var out []MemoryProposal
	raw := strings.TrimSpace(r.Proposals)
	if raw == "" || raw == "[]" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("parse consolidation proposals: %w", err)
	}
	return out, nil
}

const consolidationColumns = `id, project_id, mission_id, status, proposals, reviewed_by, created_at, applied_at`

func scanConsolidationRun(scan func(dest ...any) error) (*MemoryConsolidationRun, error) {
	var r MemoryConsolidationRun
	if err := scan(&r.ID, &r.ProjectID, &r.MissionID, &r.Status, &r.Proposals, &r.ReviewedBy, &r.CreatedAt, &r.AppliedAt); err != nil {
		return nil, err
	}
	return &r, nil
}

func (db *DB) CreateMemoryConsolidationRun(r *MemoryConsolidationRun) error {
	if r.ProjectID <= 0 || r.MissionID <= 0 {
		return fmt.Errorf("project_id and mission_id are required")
	}
	if r.Status == "" {
		r.Status = ConsolidationStatusPendingReview
	}
	if strings.TrimSpace(r.Proposals) == "" {
		r.Proposals = "[]"
	}
	res, err := db.Exec(`INSERT INTO memory_consolidation_runs (project_id, mission_id, status, proposals, reviewed_by)
		VALUES (?, ?, ?, ?, ?)`,
		r.ProjectID, r.MissionID, r.Status, r.Proposals, r.ReviewedBy)
	if err != nil {
		return fmt.Errorf("insert memory consolidation run: %w", err)
	}
	r.ID, _ = res.LastInsertId()
	return nil
}

func (db *DB) GetMemoryConsolidationRun(id int64) (*MemoryConsolidationRun, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM memory_consolidation_runs WHERE id = ?`, consolidationColumns), id)
	r, err := scanConsolidationRun(row.Scan)
	if err != nil {
		return nil, fmt.Errorf("get memory consolidation run: %w", err)
	}
	return r, nil
}

func (db *DB) ListMemoryConsolidationRuns(projectID int64, status string) ([]*MemoryConsolidationRun, error) {
	where := "project_id = ?"
	args := []any{projectID}
	if strings.TrimSpace(status) != "" {
		where += " AND status = ?"
		args = append(args, strings.TrimSpace(status))
	}
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM memory_consolidation_runs WHERE %s ORDER BY id DESC`, consolidationColumns, where), args...)
	if err != nil {
		return nil, fmt.Errorf("list memory consolidation runs: %w", err)
	}
	defer rows.Close()

	var list []*MemoryConsolidationRun
	for rows.Next() {
		r, err := scanConsolidationRun(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan memory consolidation run: %w", err)
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func (db *DB) ListMemoryConsolidationRunsByMission(missionID int64) ([]*MemoryConsolidationRun, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM memory_consolidation_runs WHERE mission_id = ? ORDER BY id DESC`, consolidationColumns), missionID)
	if err != nil {
		return nil, fmt.Errorf("list memory consolidation runs by mission: %w", err)
	}
	defer rows.Close()

	var list []*MemoryConsolidationRun
	for rows.Next() {
		r, err := scanConsolidationRun(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan memory consolidation run: %w", err)
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func (db *DB) UpdateMemoryConsolidationStatus(id int64, status string, reviewedBy int64) error {
	_, err := db.Exec(`UPDATE memory_consolidation_runs SET
		status = ?,
		reviewed_by = ?,
		applied_at = CASE WHEN ? = 'applied' THEN CURRENT_TIMESTAMP ELSE applied_at END
		WHERE id = ?`,
		status, reviewedBy, status, id)
	if err != nil {
		return fmt.Errorf("update memory consolidation status: %w", err)
	}
	return nil
}
