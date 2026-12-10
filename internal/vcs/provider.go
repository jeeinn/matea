package vcs

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// 支持的 VCS 托管驱动标识。阶段 0 内置 gitea，其余驱动按需在后续阶段接入。
const (
	DriverGitea  = "gitea"
	DriverGitHub = "github"
	DriverGitee  = "gitee"
	DriverGitLab = "gitlab"
)

// Capabilities 描述某个 VCS 托管提供方支持的可选能力边界。
type Capabilities struct {
	DeployKey         bool `json:"deploy_key"`
	AutoProvisionUser bool `json:"auto_provision_user"`
	DraftPR           bool `json:"draft_pr"`
}

// RepoInfo 表示单个仓库的元数据（跨平台归一化视图）。
type RepoInfo struct {
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	Language      string `json:"language"`
	CloneURL      string `json:"clone_url"`
	SSHURL        string `json:"ssh_url"`
}

// RepoSummary 表示仓库列表中的轻量摘要项。
type RepoSummary struct {
	FullName      string `json:"full_name"`
	Name          string `json:"name"`
	DefaultBranch string `json:"default_branch"`
}

// BranchInfo 表示分支头部的提交锚点。
type BranchInfo struct {
	Name    string `json:"name"`
	HeadSHA string `json:"head_sha"`
}

// CreatePRRequest 定义跨平台创建 Pull Request / Merge Request 的最小请求体。
type CreatePRRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Head  string `json:"head"`
	Base  string `json:"base"`
}

// PullRequest 表示跨平台归一化的 PR 元数据。
type PullRequest struct {
	ID      int    `json:"id"`
	Number  int    `json:"number"`
	Title   string `json:"title"`
	State   string `json:"state"`
	HeadRef string `json:"head_ref"`
	HeadSHA string `json:"head_sha"`
	BaseRef string `json:"base_ref"`
	HTMLURL string `json:"html_url"`
}

// PRFile 表示 PR 中的单文件变更摘要。
type PRFile struct {
	Filename  string `json:"filename"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Changes   int    `json:"changes"`
	Patch     string `json:"patch,omitempty"`
}

// Comment 表示 Issue 或 PR 上的一条评论。
type Comment struct {
	ID        int    `json:"id"`
	Body      string `json:"body"`
	Author    string `json:"author"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// DeployKey 表示仓库级部署密钥（供 git_sync 信任模型签发与回收）。
type DeployKey struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Fingerprint string    `json:"fingerprint"`
	ReadOnly    bool      `json:"read_only"`
	CreatedAt   time.Time `json:"created_at"`
}

// Provider 定义 Matea 工作台对外部 Git 托管系统的最小公共契约。
//
// 仅抽象跨仓只读、PR 交付、评论写回与 DeployKey 管理所需的公共能力，
// 不要求所有第三方平台具备 Gitea 特有的 Admin 自动建号或 Assign 状态机能力。
type Provider interface {
	Driver() string
	Capabilities() Capabilities

	// 仓库与只读上下文
	ListRepos(ctx context.Context) ([]RepoSummary, error)
	GetRepo(ctx context.Context, owner, repo string) (*RepoInfo, error)
	GetBranch(ctx context.Context, owner, repo, branch string) (*BranchInfo, error)
	GetFileContent(ctx context.Context, owner, repo, ref, filePath string) (string, error)

	// PR 与审查
	FindOpenPRByHead(ctx context.Context, owner, repo, headBranch string) (*PullRequest, error)
	CreatePR(ctx context.Context, owner, repo string, req CreatePRRequest) (*PullRequest, error)
	GetPR(ctx context.Context, owner, repo string, prNumber int) (*PullRequest, error)
	GetPRDiff(ctx context.Context, owner, repo string, prNumber int) (string, error)
	GetPRFiles(ctx context.Context, owner, repo string, prNumber int) ([]PRFile, error)

	// 评论写回
	ListComments(ctx context.Context, owner, repo string, targetID int) ([]Comment, error)
	PostComment(ctx context.Context, owner, repo string, targetID int, body string) (*Comment, error)
	EditComment(ctx context.Context, owner, repo string, commentID int, body string) error

	// DeployKey（服务 git_sync 任务级密钥生命周期）
	CreateDeployKey(ctx context.Context, owner, repo, title, publicKey string, readOnly bool) (*DeployKey, error)
	DeleteDeployKey(ctx context.Context, owner, repo string, keyID int64) error
	ListDeployKeys(ctx context.Context, owner, repo string) ([]DeployKey, error)
}

// ParseRepoFullName 将 "owner/repo" 拆分为 owner 与 repo，校验非空。
func ParseRepoFullName(fullName string) (owner, repo string, err error) {
	parts := strings.SplitN(strings.TrimSpace(fullName), "/", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("invalid repo full name %q: expected owner/repo", fullName)
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
}
