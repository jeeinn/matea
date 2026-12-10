package vcs

import (
	"context"
	"errors"
	"fmt"

	"github.com/jeeinn/matea/internal/gitea"
)

// GiteaProvider 是基于现有 internal/gitea.Client 的最小 VCSProvider 适配器，
// 在不改动存量 Gitea 调用链的前提下为跨仓工作台提供统一接口。
type GiteaProvider struct {
	client *gitea.Client
}

// 确保 GiteaProvider 在编译期满足 Provider 契约。
var _ Provider = (*GiteaProvider)(nil)

// NewGiteaProvider 使用既有 gitea.Client 构造 GiteaProvider。
func NewGiteaProvider(client *gitea.Client) *GiteaProvider {
	return &GiteaProvider{client: client}
}

// RawClient 返回底层 *gitea.Client，便于渐进迁移期间访问 Gitea 专有接口。
func (p *GiteaProvider) RawClient() *gitea.Client {
	if p == nil {
		return nil
	}
	return p.client
}

func (p *GiteaProvider) check(ctx context.Context) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if p == nil || p.client == nil {
		return errors.New("gitea provider: nil client")
	}
	return nil
}

func (p *GiteaProvider) Driver() string {
	return DriverGitea
}

func (p *GiteaProvider) Capabilities() Capabilities {
	return Capabilities{
		DeployKey:         true,
		AutoProvisionUser: true,
		DraftPR:           false,
	}
}

func (p *GiteaProvider) ListRepos(ctx context.Context) ([]RepoSummary, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	items, err := p.client.ListRepos()
	if err != nil {
		return nil, err
	}
	out := make([]RepoSummary, len(items))
	for i, it := range items {
		out[i] = RepoSummary{
			FullName:      it.FullName,
			Name:          it.Name,
			DefaultBranch: it.DefaultBranch,
		}
	}
	return out, nil
}

func (p *GiteaProvider) GetRepo(ctx context.Context, owner, repo string) (*RepoInfo, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	info, err := p.client.GetRepo(owner, repo)
	if err != nil {
		return nil, err
	}
	return &RepoInfo{
		FullName:      fmt.Sprintf("%s/%s", owner, repo),
		DefaultBranch: info.DefaultBranch,
		Language:      info.Language,
		CloneURL:      info.CloneURL,
		SSHURL:        info.SSHURL,
	}, nil
}

func (p *GiteaProvider) GetBranch(ctx context.Context, owner, repo, branch string) (*BranchInfo, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	info, err := p.client.GetBranch(owner, repo, branch)
	if err != nil {
		return nil, err
	}
	return &BranchInfo{
		Name:    info.Name,
		HeadSHA: info.Commit.ID,
	}, nil
}

func (p *GiteaProvider) GetFileContent(ctx context.Context, owner, repo, ref, filePath string) (string, error) {
	if err := p.check(ctx); err != nil {
		return "", err
	}
	return p.client.GetFileContent(owner, repo, ref, filePath)
}

func (p *GiteaProvider) FindOpenPRByHead(ctx context.Context, owner, repo, headBranch string) (*PullRequest, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	pr, err := p.client.FindOpenPRByHead(owner, repo, headBranch)
	if err != nil || pr == nil {
		return nil, err
	}
	return &PullRequest{
		ID:      pr.ID,
		Number:  pr.Number,
		Title:   pr.Title,
		State:   "open",
		HeadRef: headBranch,
		HTMLURL: pr.HTMLURL,
	}, nil
}

func (p *GiteaProvider) CreatePR(ctx context.Context, owner, repo string, req CreatePRRequest) (*PullRequest, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	pr, err := p.client.CreatePR(owner, repo, gitea.CreatePRRequest{
		Title: req.Title,
		Body:  req.Body,
		Head:  req.Head,
		Base:  req.Base,
	})
	if err != nil {
		return nil, err
	}
	return &PullRequest{
		ID:      pr.ID,
		Number:  pr.Number,
		Title:   pr.Title,
		State:   "open",
		HeadRef: req.Head,
		BaseRef: req.Base,
		HTMLURL: pr.HTMLURL,
	}, nil
}

func (p *GiteaProvider) GetPR(ctx context.Context, owner, repo string, prNumber int) (*PullRequest, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	raw, err := p.client.PRGet(owner, repo, prNumber)
	if err != nil {
		return nil, err
	}
	pr := &PullRequest{Number: prNumber}
	if id, ok := raw["id"].(float64); ok {
		pr.ID = int(id)
	}
	if num, ok := raw["number"].(float64); ok && num > 0 {
		pr.Number = int(num)
	}
	if title, ok := raw["title"].(string); ok {
		pr.Title = title
	}
	if url, ok := raw["html_url"].(string); ok {
		pr.HTMLURL = url
	}
	if state, err := gitea.PRState(raw); err == nil {
		pr.State = state
	}
	if headRef, err := gitea.PRHeadRef(raw); err == nil {
		pr.HeadRef = headRef
	}
	if headSHA, err := gitea.PRHeadSHA(raw); err == nil {
		pr.HeadSHA = headSHA
	}
	if baseRef, err := gitea.PRBaseRef(raw); err == nil {
		pr.BaseRef = baseRef
	}
	return pr, nil
}

func (p *GiteaProvider) GetPRDiff(ctx context.Context, owner, repo string, prNumber int) (string, error) {
	if err := p.check(ctx); err != nil {
		return "", err
	}
	return p.client.PRDiff(owner, repo, prNumber)
}

func (p *GiteaProvider) GetPRFiles(ctx context.Context, owner, repo string, prNumber int) ([]PRFile, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	files, err := p.client.PRFiles(owner, repo, prNumber)
	if err != nil {
		return nil, err
	}
	out := make([]PRFile, len(files))
	for i, f := range files {
		out[i] = PRFile{
			Filename:  f.Filename,
			Status:    f.Status,
			Additions: f.Additions,
			Deletions: f.Deletions,
			Changes:   f.Changes,
			Patch:     f.Patch,
		}
	}
	return out, nil
}

func (p *GiteaProvider) ListComments(ctx context.Context, owner, repo string, targetID int) ([]Comment, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	comments, err := p.client.IssueComments(owner, repo, targetID)
	if err != nil {
		return nil, err
	}
	out := make([]Comment, len(comments))
	for i, c := range comments {
		out[i] = Comment{
			ID:        c.ID,
			Body:      c.Body,
			Author:    c.User.Login,
			CreatedAt: c.Created,
			UpdatedAt: c.Updated,
		}
	}
	return out, nil
}

func (p *GiteaProvider) PostComment(ctx context.Context, owner, repo string, targetID int, body string) (*Comment, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	c, err := p.client.CreateIssueComment(owner, repo, targetID, body)
	if err != nil {
		return nil, err
	}
	return &Comment{
		ID:        c.ID,
		Body:      c.Body,
		Author:    c.User.Login,
		CreatedAt: c.Created,
		UpdatedAt: c.Updated,
	}, nil
}

func (p *GiteaProvider) EditComment(ctx context.Context, owner, repo string, commentID int, body string) error {
	if err := p.check(ctx); err != nil {
		return err
	}
	return p.client.EditIssueComment(owner, repo, commentID, body)
}

func (p *GiteaProvider) CreateDeployKey(ctx context.Context, owner, repo, title, publicKey string, readOnly bool) (*DeployKey, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	k, err := p.client.CreateDeployKey(owner, repo, title, publicKey, readOnly)
	if err != nil {
		return nil, err
	}
	return &DeployKey{
		ID:          k.ID,
		Title:       k.Title,
		Fingerprint: k.Fingerprint,
		ReadOnly:    k.ReadOnly,
		CreatedAt:   k.CreatedAt,
	}, nil
}

func (p *GiteaProvider) DeleteDeployKey(ctx context.Context, owner, repo string, keyID int64) error {
	if err := p.check(ctx); err != nil {
		return err
	}
	return p.client.DeleteDeployKey(owner, repo, keyID)
}

func (p *GiteaProvider) ListDeployKeys(ctx context.Context, owner, repo string) ([]DeployKey, error) {
	if err := p.check(ctx); err != nil {
		return nil, err
	}
	keys, err := p.client.ListDeployKeys(owner, repo)
	if err != nil {
		return nil, err
	}
	out := make([]DeployKey, len(keys))
	for i, k := range keys {
		out[i] = DeployKey{
			ID:          k.ID,
			Title:       k.Title,
			Fingerprint: k.Fingerprint,
			ReadOnly:    k.ReadOnly,
			CreatedAt:   k.CreatedAt,
		}
	}
	return out, nil
}
