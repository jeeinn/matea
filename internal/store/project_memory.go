package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Project Shared Memory 认知分区常量（L3 核心版图）。
const (
	MemoryTierCore       = "core"       // 架构/契约/核心语义事实（不衰减，靠替代链演进）
	MemoryTierProcedural = "procedural" // 构建命令、测试流程、踩坑指南与操作红线
	MemoryTierEpisodic   = "episodic"   // 需求变更、功能新增摘要与历史复盘
	MemoryTierArtifacts  = "artifacts"  // 构建产物、调研报告与 PPT 资料索引
)

// Project Shared Memory 状态与置信度护栏（借鉴 omem 单一置信度与可逆降权哲学）。
const (
	MemoryStatusActive   = "active"
	MemoryStatusStale    = "stale"
	MemoryStatusArchived = "archived"

	MemoryDefaultConfidence   = 0.55
	MemoryAutoCapConfidence   = 0.80 // 任何自动蒸馏/Agent 写入不得超过 0.80
	MemoryConfirmedConfidence = 0.90 // 人类在 Dash 审阅确认后提升至 0.90
)

// ErrPinnedMemoryProtected 表示尝试以非人工强制方式覆写已置顶的核心记忆。
var ErrPinnedMemoryProtected = errors.New("project memory is pinned and cannot be overwritten automatically")

// ProjectMemory 表示 Project 下的单条结构化共享记忆活文档。
type ProjectMemory struct {
	ID              int64      `json:"id"`
	ProjectID       int64      `json:"project_id"`
	PageKey         string     `json:"page_key"`
	Tier            string     `json:"tier"`
	Title           string     `json:"title"`
	Summary         string     `json:"summary"`
	ContentMD       string     `json:"content_md"`
	Tags            []string   `json:"tags"`
	SourceRefs      []string   `json:"source_refs"`
	SourceMissionID int64      `json:"source_mission_id"`
	Confidence      float64    `json:"confidence"`
	Status          string     `json:"status"`
	Pinned          bool       `json:"pinned"`
	Version         int        `json:"version"`
	ValidFrom       time.Time  `json:"valid_from"`
	ValidTo         *time.Time `json:"valid_to,omitempty"`
	SupersededBy    int64      `json:"superseded_by,omitempty"`
	LastConfirmedAt *time.Time `json:"last_confirmed_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// ProjectMemorySearchOptions 控制项目共享记忆检索行为。
type ProjectMemorySearchOptions struct {
	Query        string
	Tier         string // 可选按分区过滤
	IncludeStale bool   // 默认仅看 active；置 true 时纳入 stale（权重 ×0.5）
	Limit        int
}

// ProjectMemoryHit 是带综合排序分数的检索命中结果。
type ProjectMemoryHit struct {
	Memory *ProjectMemory `json:"memory"`
	Score  float64        `json:"score"`
}

// BuildSearchTokens 将输入文本中的连续中文拆为二元组并保留英文/数字词元，
// 供 SQLite FTS5 unicode61 分词器实现零外部依赖的中英混合子串检索。
func BuildSearchTokens(input string) string {
	var parts []string
	var asciiBuf strings.Builder
	var cjkRun []rune

	flushASCII := func() {
		if asciiBuf.Len() > 0 {
			parts = append(parts, strings.ToLower(asciiBuf.String()))
			asciiBuf.Reset()
		}
	}
	flushCJK := func() {
		if len(cjkRun) == 0 {
			return
		}
		if len(cjkRun) == 1 {
			parts = append(parts, string(cjkRun[0]))
		} else {
			for i := 0; i < len(cjkRun)-1; i++ {
				parts = append(parts, string(cjkRun[i:i+2]))
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range input {
		switch {
		case unicode.Is(unicode.Han, r):
			flushASCII()
			cjkRun = append(cjkRun, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			flushCJK()
			asciiBuf.WriteRune(r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return strings.Join(parts, " ")
}

const projectMemoryColumns = `id, project_id, page_key, tier, title, summary, content_md, tags, source_refs, source_mission_id, confidence, status, pinned, version, valid_from, valid_to, superseded_by, last_confirmed_at, created_at, updated_at`

func scanProjectMemory(scan func(dest ...any) error) (*ProjectMemory, error) {
	var m ProjectMemory
	var tagsJSON, refsJSON string
	var pinned int
	if err := scan(
		&m.ID, &m.ProjectID, &m.PageKey, &m.Tier, &m.Title, &m.Summary, &m.ContentMD,
		&tagsJSON, &refsJSON, &m.SourceMissionID, &m.Confidence, &m.Status, &pinned,
		&m.Version, &m.ValidFrom, &m.ValidTo, &m.SupersededBy, &m.LastConfirmedAt,
		&m.CreatedAt, &m.UpdatedAt,
	); err != nil {
		return nil, err
	}
	m.Pinned = pinned != 0
	if tagsJSON != "" {
		_ = json.Unmarshal([]byte(tagsJSON), &m.Tags)
	}
	if refsJSON != "" {
		_ = json.Unmarshal([]byte(refsJSON), &m.SourceRefs)
	}
	return &m, nil
}

// UpsertProjectMemory 以「时态替代链」方式写入或演进一条项目共享记忆：
//   - 若同 (project_id, page_key) 已存在现行记录（valid_to IS NULL）：
//   - 当旧记录已 pinned 且 allowOverridePinned == false 时拒绝自动覆盖；
//   - 否则写入 version+1 的新行，并将旧行标记 valid_to=now、superseded_by=newID。
//   - isHuman=false（自动蒸馏）时，confidence 自动钳制在 MemoryAutoCapConfidence (0.80) 以内。
func (db *DB) UpsertProjectMemory(m *ProjectMemory, isHuman, allowOverridePinned bool) error {
	if m.ProjectID <= 0 || strings.TrimSpace(m.PageKey) == "" || strings.TrimSpace(m.Tier) == "" || strings.TrimSpace(m.Title) == "" {
		return fmt.Errorf("project_id, page_key, tier and title are required")
	}
	if m.Status == "" {
		m.Status = MemoryStatusActive
	}
	if m.Confidence <= 0 {
		m.Confidence = MemoryDefaultConfidence
	}
	if !isHuman && m.Confidence > MemoryAutoCapConfidence {
		m.Confidence = MemoryAutoCapConfidence
	}

	tagsJSON, _ := json.Marshal(nonNilSlice(m.Tags))
	refsJSON, _ := json.Marshal(nonNilSlice(m.SourceRefs))
	searchTokens := BuildSearchTokens(m.Title + " " + m.Summary + " " + m.ContentMD + " " + strings.Join(m.Tags, " "))
	pinnedInt := 0
	if m.Pinned {
		pinnedInt = 1
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var prevID int64
	var prevVer int
	var prevPinned int
	err = tx.QueryRow(`SELECT id, version, pinned FROM project_memories WHERE project_id = ? AND page_key = ? AND valid_to IS NULL ORDER BY version DESC LIMIT 1`,
		m.ProjectID, m.PageKey).Scan(&prevID, &prevVer, &prevPinned)
	if err != nil && !isNoRows(err) {
		return fmt.Errorf("query existing project memory: %w", err)
	}
	hasPrev := err == nil
	if hasPrev && prevPinned != 0 && !allowOverridePinned {
		return ErrPinnedMemoryProtected
	}

	nextVer := 1
	if hasPrev {
		nextVer = prevVer + 1
	}

	var confirmedAt any
	if isHuman && m.Confidence >= MemoryConfirmedConfidence {
		now := time.Now()
		confirmedAt = now
		m.LastConfirmedAt = &now
	}

	res, err := tx.Exec(`INSERT INTO project_memories (
			project_id, page_key, tier, title, summary, content_md, tags, search_tokens,
			source_refs, source_mission_id, confidence, status, pinned, version, last_confirmed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ProjectID, m.PageKey, m.Tier, m.Title, m.Summary, m.ContentMD, string(tagsJSON), searchTokens,
		string(refsJSON), m.SourceMissionID, m.Confidence, m.Status, pinnedInt, nextVer, confirmedAt)
	if err != nil {
		return fmt.Errorf("insert project memory: %w", err)
	}
	newID, _ := res.LastInsertId()
	m.ID = newID
	m.Version = nextVer

	if hasPrev {
		if _, err := tx.Exec(`UPDATE project_memories SET valid_to = CURRENT_TIMESTAMP, superseded_by = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
			newID, prevID); err != nil {
			return fmt.Errorf("supersede previous project memory: %w", err)
		}
	}

	return tx.Commit()
}

// ConfirmProjectMemory 表示人类在 Dash 审阅过目后确认该条记忆，提升置信度至 0.90 并记录过目时间。
func (db *DB) ConfirmProjectMemory(id int64, pin bool) error {
	pinnedInt := 0
	if pin {
		pinnedInt = 1
	}
	_, err := db.Exec(`UPDATE project_memories
		SET confidence = CASE WHEN confidence < ? THEN ? ELSE confidence END,
		    pinned = CASE WHEN ? = 1 THEN 1 ELSE pinned END,
		    last_confirmed_at = CURRENT_TIMESTAMP,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`, MemoryConfirmedConfidence, MemoryConfirmedConfidence, pinnedInt, id)
	if err != nil {
		return fmt.Errorf("confirm project memory: %w", err)
	}
	return nil
}

// MarkProjectMemoryStatus 切换记忆状态（active / stale / archived），遵循可逆降权不物理删除原则。
func (db *DB) MarkProjectMemoryStatus(id int64, status string) error {
	_, err := db.Exec(`UPDATE project_memories SET status = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, status, id)
	if err != nil {
		return fmt.Errorf("mark project memory status: %w", err)
	}
	return nil
}

// GetActiveProjectMemory 获取指定 page_key 当前现行有效（valid_to IS NULL）的记忆条目。
func (db *DB) GetActiveProjectMemory(projectID int64, pageKey string) (*ProjectMemory, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM project_memories WHERE project_id = ? AND page_key = ? AND valid_to IS NULL ORDER BY version DESC LIMIT 1`, projectMemoryColumns),
		projectID, pageKey)
	m, err := scanProjectMemory(row.Scan)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get active project memory: %w", err)
	}
	return m, nil
}

// ListActiveProjectMemories 列出某项目当前现行有效（valid_to IS NULL）的共享记忆，供共享记忆 Wiki 页面浏览。
func (db *DB) ListActiveProjectMemories(projectID int64, tier string, includeStale bool) ([]*ProjectMemory, error) {
	where := `project_id = ? AND valid_to IS NULL`
	args := []any{projectID}
	if includeStale {
		where += ` AND status IN ('active', 'stale')`
	} else {
		where += ` AND status = 'active'`
	}
	if tier != "" {
		where += ` AND tier = ?`
		args = append(args, tier)
	}
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM project_memories WHERE %s ORDER BY pinned DESC, confidence DESC, updated_at DESC`, projectMemoryColumns, where), args...)
	if err != nil {
		return nil, fmt.Errorf("list active project memories: %w", err)
	}
	defer rows.Close()

	var list []*ProjectMemory
	for rows.Next() {
		m, err := scanProjectMemory(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan project memory: %w", err)
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

// GetProjectMemoryHistory 返回指定 page_key 的完整版本演进链（从新到旧）。
func (db *DB) GetProjectMemoryHistory(projectID int64, pageKey string) ([]*ProjectMemory, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM project_memories WHERE project_id = ? AND page_key = ? ORDER BY version DESC`, projectMemoryColumns),
		projectID, pageKey)
	if err != nil {
		return nil, fmt.Errorf("list project memory history: %w", err)
	}
	defer rows.Close()

	var list []*ProjectMemory
	for rows.Next() {
		m, err := scanProjectMemory(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan project memory history: %w", err)
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

// SearchProjectMemories 使用 SQLite FTS5 + bm25() 结合置信度与 stale 降权检索现行有效记忆。
func (db *DB) SearchProjectMemories(projectID int64, opts ProjectMemorySearchOptions) ([]ProjectMemoryHit, error) {
	tokens := BuildSearchTokens(opts.Query)
	if tokens == "" {
		return nil, nil
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 10
	}

	// 将空格拆词构造为安全 FTS5 查询（每词双引号转义，先尝试严格 AND，命中为空时退回 OR）。
	hits, err := db.runProjectMemoryFTS(projectID, tokens, false, opts, limit)
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 && strings.Contains(tokens, " ") {
		hits, err = db.runProjectMemoryFTS(projectID, tokens, true, opts, limit)
		if err != nil {
			return nil, err
		}
	}
	return hits, nil
}

func (db *DB) runProjectMemoryFTS(projectID int64, tokens string, useOR bool, opts ProjectMemorySearchOptions, limit int) ([]ProjectMemoryHit, error) {
	rawTerms := strings.Fields(tokens)
	quoted := make([]string, 0, len(rawTerms))
	for _, term := range rawTerms {
		clean := strings.ReplaceAll(term, `"`, "")
		if clean != "" {
			quoted = append(quoted, `"`+clean+`"`)
		}
	}
	if len(quoted) == 0 {
		return nil, nil
	}
	joiner := " "
	if useOR {
		joiner = " OR "
	}
	ftsExpr := strings.Join(quoted, joiner)

	where := `m.project_id = ? AND m.valid_to IS NULL`
	args := []any{ftsExpr, projectID}
	if opts.IncludeStale {
		where += ` AND m.status IN ('active', 'stale')`
	} else {
		where += ` AND m.status = 'active'`
	}
	if opts.Tier != "" {
		where += ` AND m.tier = ?`
		args = append(args, opts.Tier)
	}

	// 先多取候选再结合置信度与 stale×0.5 做确定性重排。
	candidateLimit := limit * 3
	if candidateLimit < 30 {
		candidateLimit = 30
	}
	args = append(args, candidateLimit)

	query := fmt.Sprintf(`
		SELECT m.id, m.project_id, m.page_key, m.tier, m.title, m.summary, m.content_md,
		       m.tags, m.source_refs, m.source_mission_id, m.confidence, m.status, m.pinned,
		       m.version, m.valid_from, m.valid_to, m.superseded_by, m.last_confirmed_at,
		       m.created_at, m.updated_at, bm25(project_memories_fts) AS rank_score
		FROM project_memories_fts
		JOIN project_memories m ON m.id = project_memories_fts.rowid
		WHERE project_memories_fts MATCH ? AND %s
		ORDER BY rank_score ASC
		LIMIT ?`, where)

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("search project memories: %w", err)
	}
	defer rows.Close()

	var hits []ProjectMemoryHit
	for rows.Next() {
		var m ProjectMemory
		var tagsJSON, refsJSON string
		var pinned int
		var bm25Val float64
		if err := rows.Scan(
			&m.ID, &m.ProjectID, &m.PageKey, &m.Tier, &m.Title, &m.Summary, &m.ContentMD,
			&tagsJSON, &refsJSON, &m.SourceMissionID, &m.Confidence, &m.Status, &pinned,
			&m.Version, &m.ValidFrom, &m.ValidTo, &m.SupersededBy, &m.LastConfirmedAt,
			&m.CreatedAt, &m.UpdatedAt, &bm25Val,
		); err != nil {
			return nil, fmt.Errorf("scan project memory hit: %w", err)
		}
		m.Pinned = pinned != 0
		if tagsJSON != "" {
			_ = json.Unmarshal([]byte(tagsJSON), &m.Tags)
		}
		if refsJSON != "" {
			_ = json.Unmarshal([]byte(refsJSON), &m.SourceRefs)
		}
		// SQLite bm25() 返回负值，绝对值越大相关性越高。
		relevance := math.Abs(bm25Val) + 0.1
		weight := math.Max(m.Confidence, 0.35)
		if m.Status == MemoryStatusStale {
			weight *= 0.5
		}
		if m.Pinned {
			weight *= 1.15
		}
		hits = append(hits, ProjectMemoryHit{
			Memory: &m,
			Score:  relevance * weight,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Memory.ID > hits[j].Memory.ID
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// BuildProjectMemoryL0Digest 按字符预算生成可常驻注入 Prompt 的 L0 项目核心摘要（仅含 active 现行记忆）。
func (db *DB) BuildProjectMemoryL0Digest(projectID int64, tiers []string, maxChars int) (string, error) {
	if maxChars <= 0 {
		maxChars = 4000
	}
	if len(tiers) == 0 {
		tiers = []string{MemoryTierCore, MemoryTierProcedural}
	}
	placeholders := make([]string, len(tiers))
	args := []any{projectID}
	for i, t := range tiers {
		placeholders[i] = "?"
		args = append(args, t)
	}

	query := fmt.Sprintf(`SELECT %s FROM project_memories
		WHERE project_id = ? AND valid_to IS NULL AND status = 'active' AND tier IN (%s)
		ORDER BY pinned DESC, confidence DESC, updated_at DESC`,
		projectMemoryColumns, strings.Join(placeholders, ","))
	rows, err := db.Query(query, args...)
	if err != nil {
		return "", fmt.Errorf("build project memory digest: %w", err)
	}
	defer rows.Close()

	var sb strings.Builder
	for rows.Next() {
		m, err := scanProjectMemory(rows.Scan)
		if err != nil {
			return "", fmt.Errorf("scan digest memory: %w", err)
		}
		summary := strings.TrimSpace(m.Summary)
		if summary == "" {
			summary = strings.TrimSpace(m.ContentMD)
		}
		line := fmt.Sprintf("- [%s] %s (%s): %s\n", m.Tier, m.Title, m.PageKey, summary)
		if sb.Len()+len(line) > maxChars {
			break
		}
		sb.WriteString(line)
	}
	return sb.String(), rows.Err()
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
