package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Project kind constants.
const (
	ProjectKindSoftware = "software" // 软件研发项目（可绑定 0..N 个跨平台仓库）
	ProjectKindGeneral  = "general"  // 纯知识/内容型项目（如市场调研、PPT 制作，repos 可为空）
)

// VCSProviderRecord 表示已注册的可插拔 Git 托管提供方。
type VCSProviderRecord struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Driver       string    `json:"driver"` // gitea | github | gitee | gitlab
	BaseURL      string    `json:"base_url"`
	AuthConfig   string    `json:"auth_config"`  // JSON（凭据/引用）
	Capabilities string    `json:"capabilities"` // JSON
	Status       string    `json:"status"`       // active | inactive
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Project 表示业务或产品边界，可包含 0..N 个跨平台代码仓库。
type Project struct {
	ID                int64     `json:"id"`
	Name              string    `json:"name"`
	Slug              string    `json:"slug"`
	Kind              string    `json:"kind"` // software | general
	Description       string    `json:"description"`
	RepoLinks         string    `json:"repo_links"`          // JSON: [{from,to,relation}]
	SpecArchiveConfig string    `json:"spec_archive_config"` // JSON: P3 可选 Git 归档配置
	DefaultPolicy     string    `json:"default_policy"`      // JSON
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// ProjectRepo 表示 Project 关联的单个代码仓库及其角色标签。
type ProjectRepo struct {
	ID            int64  `json:"id"`
	ProjectID     int64  `json:"project_id"`
	VCSProviderID int64  `json:"vcs_provider_id"`
	RepoFullName  string `json:"repo_full_name"` // owner/repo
	RoleTag       string `json:"role_tag"`       // frontend | backend | proto | docs
	DefaultBranch string `json:"default_branch"`
	IsPrimary     bool   `json:"is_primary"`
}

const vcsProviderColumns = `id, name, driver, base_url, auth_config, capabilities, status, created_at, updated_at`

func scanVCSProvider(scan func(dest ...any) error) (*VCSProviderRecord, error) {
	var p VCSProviderRecord
	if err := scan(&p.ID, &p.Name, &p.Driver, &p.BaseURL, &p.AuthConfig, &p.Capabilities, &p.Status, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	return &p, nil
}

func (db *DB) CreateVCSProvider(p *VCSProviderRecord) error {
	if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Driver) == "" || strings.TrimSpace(p.BaseURL) == "" {
		return fmt.Errorf("vcs provider name, driver and base_url are required")
	}
	if p.AuthConfig == "" {
		p.AuthConfig = "{}"
	}
	if p.Capabilities == "" {
		p.Capabilities = "{}"
	}
	if p.Status == "" {
		p.Status = "active"
	}
	res, err := db.Exec(`INSERT INTO vcs_providers (name, driver, base_url, auth_config, capabilities, status)
		VALUES (?, ?, ?, ?, ?, ?)`, p.Name, p.Driver, p.BaseURL, p.AuthConfig, p.Capabilities, p.Status)
	if err != nil {
		return fmt.Errorf("insert vcs provider: %w", err)
	}
	p.ID, _ = res.LastInsertId()
	return nil
}

func (db *DB) GetVCSProvider(id int64) (*VCSProviderRecord, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM vcs_providers WHERE id = ?`, vcsProviderColumns), id)
	p, err := scanVCSProvider(row.Scan)
	if err != nil {
		return nil, fmt.Errorf("get vcs provider: %w", err)
	}
	return p, nil
}

func (db *DB) ListVCSProviders() ([]*VCSProviderRecord, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM vcs_providers ORDER BY id ASC`, vcsProviderColumns))
	if err != nil {
		return nil, fmt.Errorf("list vcs providers: %w", err)
	}
	defer rows.Close()

	var list []*VCSProviderRecord
	for rows.Next() {
		p, err := scanVCSProvider(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan vcs provider: %w", err)
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

func (db *DB) DeleteVCSProvider(id int64) error {
	if _, err := db.Exec(`DELETE FROM vcs_providers WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete vcs provider: %w", err)
	}
	return nil
}

const projectColumns = `id, name, slug, kind, description, repo_links, spec_archive_config, default_policy, created_at, updated_at`

func scanProject(scan func(dest ...any) error) (*Project, error) {
	var p Project
	if err := scan(&p.ID, &p.Name, &p.Slug, &p.Kind, &p.Description, &p.RepoLinks, &p.SpecArchiveConfig, &p.DefaultPolicy, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	return &p, nil
}

func (db *DB) CreateProject(p *Project) error {
	if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Slug) == "" {
		return fmt.Errorf("project name and slug are required")
	}
	if p.Kind == "" {
		p.Kind = ProjectKindSoftware
	}
	if p.RepoLinks == "" {
		p.RepoLinks = "[]"
	}
	if p.SpecArchiveConfig == "" {
		p.SpecArchiveConfig = "{}"
	}
	if p.DefaultPolicy == "" {
		p.DefaultPolicy = "{}"
	}
	res, err := db.Exec(`INSERT INTO projects (name, slug, kind, description, repo_links, spec_archive_config, default_policy)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.Slug, p.Kind, p.Description, p.RepoLinks, p.SpecArchiveConfig, p.DefaultPolicy)
	if err != nil {
		return fmt.Errorf("insert project: %w", err)
	}
	p.ID, _ = res.LastInsertId()
	return nil
}

func (db *DB) GetProject(id int64) (*Project, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM projects WHERE id = ?`, projectColumns), id)
	p, err := scanProject(row.Scan)
	if err != nil {
		return nil, fmt.Errorf("get project: %w", err)
	}
	return p, nil
}

func (db *DB) GetProjectBySlug(slug string) (*Project, error) {
	row := db.QueryRow(fmt.Sprintf(`SELECT %s FROM projects WHERE slug = ?`, projectColumns), slug)
	p, err := scanProject(row.Scan)
	if err != nil {
		return nil, fmt.Errorf("get project by slug: %w", err)
	}
	return p, nil
}

func (db *DB) ListProjects() ([]*Project, error) {
	rows, err := db.Query(fmt.Sprintf(`SELECT %s FROM projects ORDER BY updated_at DESC, id DESC`, projectColumns))
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()

	var list []*Project
	for rows.Next() {
		p, err := scanProject(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan project: %w", err)
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

func (db *DB) UpdateProject(p *Project) error {
	_, err := db.Exec(`UPDATE projects SET name=?, kind=?, description=?, repo_links=?, spec_archive_config=?, default_policy=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`,
		p.Name, p.Kind, p.Description, p.RepoLinks, p.SpecArchiveConfig, p.DefaultPolicy, p.ID)
	if err != nil {
		return fmt.Errorf("update project: %w", err)
	}
	return nil
}

func (db *DB) DeleteProject(id int64) error {
	if _, err := db.Exec(`DELETE FROM projects WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	return nil
}

// SetProjectRepos 在事务内整体替换指定 Project 绑定的仓库列表（支持空列表）。
func (db *DB) SetProjectRepos(projectID int64, repos []ProjectRepo) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM project_repos WHERE project_id = ?`, projectID); err != nil {
		return fmt.Errorf("clear project repos: %w", err)
	}
	for _, r := range repos {
		isPrimary := 0
		if r.IsPrimary {
			isPrimary = 1
		}
		if _, err := tx.Exec(`INSERT INTO project_repos (project_id, vcs_provider_id, repo_full_name, role_tag, default_branch, is_primary)
			VALUES (?, ?, ?, ?, ?, ?)`,
			projectID, r.VCSProviderID, r.RepoFullName, r.RoleTag, r.DefaultBranch, isPrimary); err != nil {
			return fmt.Errorf("insert project repo %s: %w", r.RepoFullName, err)
		}
	}
	return tx.Commit()
}

// ListProjectRepos 返回项目关联的全部代码仓库（主仓优先）。
func (db *DB) ListProjectRepos(projectID int64) ([]ProjectRepo, error) {
	rows, err := db.Query(`SELECT id, project_id, vcs_provider_id, repo_full_name, role_tag, default_branch, is_primary
		FROM project_repos WHERE project_id = ? ORDER BY is_primary DESC, id ASC`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list project repos: %w", err)
	}
	defer rows.Close()

	var out []ProjectRepo
	for rows.Next() {
		var r ProjectRepo
		var primary int
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.VCSProviderID, &r.RepoFullName, &r.RoleTag, &r.DefaultBranch, &primary); err != nil {
			return nil, fmt.Errorf("scan project repo: %w", err)
		}
		r.IsPrimary = primary != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// helper to distinguish sql.ErrNoRows cleanly when needed by callers.
func isNoRows(err error) bool {
	return err == sql.ErrNoRows
}
