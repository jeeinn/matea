package store

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openWorkbenchTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "workbench.db"))
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestWorkbenchProjectAndReposLifecycle(t *testing.T) {
	db := openWorkbenchTestDB(t)

	provider := &VCSProviderRecord{
		Name:    "local-gitea",
		Driver:  "gitea",
		BaseURL: "http://127.0.0.1:3000",
	}
	require.NoError(t, db.CreateVCSProvider(provider))
	require.Greater(t, provider.ID, int64(0))

	proj := &Project{
		Name:        "商城核心系统",
		Slug:        "shop-core",
		Kind:        ProjectKindSoftware,
		Description: "前后端联合研发项目",
	}
	require.NoError(t, db.CreateProject(proj))

	require.NoError(t, db.SetProjectRepos(proj.ID, []ProjectRepo{
		{VCSProviderID: provider.ID, RepoFullName: "acme/be-api", RoleTag: "backend", DefaultBranch: "main", IsPrimary: true},
		{VCSProviderID: provider.ID, RepoFullName: "acme/fe-app", RoleTag: "frontend", DefaultBranch: "main"},
	}))

	repos, err := db.ListProjectRepos(proj.ID)
	require.NoError(t, err)
	require.Len(t, repos, 2)
	assert.Equal(t, "acme/be-api", repos[0].RepoFullName)
	assert.True(t, repos[0].IsPrimary)
	assert.Equal(t, "frontend", repos[1].RoleTag)

	// 支持无代码仓的纯知识/内容型项目
	generalProj := &Project{Name: "Q1 市场调研", Slug: "q1-market-research", Kind: ProjectKindGeneral}
	require.NoError(t, db.CreateProject(generalProj))
	emptyRepos, err := db.ListProjectRepos(generalProj.ID)
	require.NoError(t, err)
	assert.Empty(t, emptyRepos)
}

func TestWorkbenchMissionAndDocumentVersioning(t *testing.T) {
	db := openWorkbenchTestDB(t)

	proj := &Project{Name: "商城", Slug: "shop", Kind: ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))

	mission := &Mission{
		Title:     "用户中心改版（前后端联调）",
		ProjectID: proj.ID,
		Status:    MissionStatusDraft,
	}
	require.NoError(t, db.CreateMission(mission))

	// 保存 PRD v1 与 v2，验证版本递增与唯一活跃标记
	docV1 := &MissionDocument{
		MissionID:  mission.ID,
		DocKey:     "prd",
		DocType:    DocTypePRD,
		Title:      "用户中心改版 PRD",
		ContentMD:  "v1 初始需求",
		AuthorType: "human",
	}
	require.NoError(t, db.SaveMissionDocument(docV1))
	assert.Equal(t, 1, docV1.Version)

	docV2 := &MissionDocument{
		MissionID:  mission.ID,
		DocKey:     "prd",
		DocType:    DocTypePRD,
		Title:      "用户中心改版 PRD（增补 OIDC）",
		ContentMD:  "v2 补充需求",
		AuthorType: "agent",
	}
	require.NoError(t, db.SaveMissionDocument(docV2))
	assert.Equal(t, 2, docV2.Version)

	active, err := db.GetActiveMissionDocument(mission.ID, "prd")
	require.NoError(t, err)
	require.NotNil(t, active)
	assert.Equal(t, 2, active.Version)
	assert.Equal(t, "v2 补充需求", active.ContentMD)

	versions, err := db.ListMissionDocumentVersions(mission.ID, "prd")
	require.NoError(t, err)
	require.Len(t, versions, 2)
	assert.True(t, versions[0].IsActive)
	assert.False(t, versions[1].IsActive)

	require.NoError(t, db.UpdateMissionStatus(mission.ID, MissionStatusWaitingApproval, "human_gate_contract"))
	got, err := db.GetMission(mission.ID)
	require.NoError(t, err)
	assert.Equal(t, MissionStatusWaitingApproval, got.Status)
	assert.Equal(t, "human_gate_contract", got.CurrentNodeKey)
}

func TestProjectSharedMemoryLifecycleFTSAndGovernance(t *testing.T) {
	db := openWorkbenchTestDB(t)

	proj := &Project{Name: "支付平台", Slug: "pay", Kind: ProjectKindSoftware}
	require.NoError(t, db.CreateProject(proj))

	// 1. 自动蒸馏写入置信度应被钳制在 <= 0.80
	m1 := &ProjectMemory{
		ProjectID:  proj.ID,
		PageKey:    "arch/auth",
		Tier:       MemoryTierCore,
		Title:      "前后端鉴权契约",
		Summary:    "使用 JWT refresh token 与 Authorization Bearer",
		ContentMD:  "后端签发 JWT，前端统一在拦截器注入 Authorization Bearer 头",
		Tags:       []string{"auth", "jwt", "登录态"},
		Confidence: 0.99, // 超过自动上限，应被钳制
	}
	require.NoError(t, db.UpsertProjectMemory(m1, false, false))
	assert.InDelta(t, MemoryAutoCapConfidence, m1.Confidence, 1e-6)
	assert.Equal(t, 1, m1.Version)

	// 2. 写入 procedural 测试流程记忆
	mProc := &ProjectMemory{
		ProjectID: proj.ID,
		PageKey:   "proc/testing",
		Tier:      MemoryTierProcedural,
		Title:     "本地联调测试流程",
		Summary:   "运行 go test ./... 并校验接口契约",
		ContentMD: "修改接口后必须执行契约测试脚本与全量单测",
		Tags:      []string{"test", "契约测试"},
	}
	require.NoError(t, db.UpsertProjectMemory(mProc, true, false))

	// 3. 中英混合与 2 字中文 FTS5 检索
	hits, err := db.SearchProjectMemories(proj.ID, ProjectMemorySearchOptions{Query: "登录态 JWT"})
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, "arch/auth", hits[0].Memory.PageKey)

	hitsCN, err := db.SearchProjectMemories(proj.ID, ProjectMemorySearchOptions{Query: "测试流程", Tier: MemoryTierProcedural})
	require.NoError(t, err)
	require.Len(t, hitsCN, 1)
	assert.Equal(t, "proc/testing", hitsCN[0].Memory.PageKey)

	// 4. 人类审阅确认并置顶（pinned）：自动覆写必须被拦截
	require.NoError(t, db.ConfirmProjectMemory(m1.ID, true))
	err = db.UpsertProjectMemory(&ProjectMemory{
		ProjectID: proj.ID,
		PageKey:   "arch/auth",
		Tier:      MemoryTierCore,
		Title:     "企图自动覆盖置顶记忆",
		ContentMD: "unauthorized overwrite",
	}, false, false)
	assert.ErrorIs(t, err, ErrPinnedMemoryProtected)

	// 5. 需求变更后人类显式替代（superseding chain），旧词不再命中现行视图，但历史链可追溯
	m2 := &ProjectMemory{
		ProjectID:  proj.ID,
		PageKey:    "arch/auth",
		Tier:       MemoryTierCore,
		Title:      "前后端 OIDC 单点登录契约",
		Summary:    "全面切换至 OIDC 单点登录",
		ContentMD:  "全面改为统一 OIDC 网关鉴权，不再使用旧自研令牌刷新方案",
		Tags:       []string{"oidc", "单点登录"},
		Confidence: 0.90,
		Pinned:     true,
	}
	require.NoError(t, db.UpsertProjectMemory(m2, true, true))
	assert.Equal(t, 2, m2.Version)

	oldHits, err := db.SearchProjectMemories(proj.ID, ProjectMemorySearchOptions{Query: "JWT"})
	require.NoError(t, err)
	assert.Empty(t, oldHits, "superseded version must not appear in active search")

	newHits, err := db.SearchProjectMemories(proj.ID, ProjectMemorySearchOptions{Query: "单点登录 OIDC"})
	require.NoError(t, err)
	require.Len(t, newHits, 1)
	assert.Equal(t, 2, newHits[0].Memory.Version)

	history, err := db.GetProjectMemoryHistory(proj.ID, "arch/auth")
	require.NoError(t, err)
	require.Len(t, history, 2)
	assert.Nil(t, history[0].ValidTo)
	assert.NotNil(t, history[1].ValidTo)
	assert.Equal(t, m2.ID, history[1].SupersededBy)

	// 6. 可逆降权（stale）：默认搜不到，开启 IncludeStale 后可搜到
	require.NoError(t, db.MarkProjectMemoryStatus(mProc.ID, MemoryStatusStale))
	activeOnly, err := db.SearchProjectMemories(proj.ID, ProjectMemorySearchOptions{Query: "测试流程"})
	require.NoError(t, err)
	assert.Empty(t, activeOnly)

	withStale, err := db.SearchProjectMemories(proj.ID, ProjectMemorySearchOptions{Query: "测试流程", IncludeStale: true})
	require.NoError(t, err)
	require.Len(t, withStale, 1)
	assert.Equal(t, MemoryStatusStale, withStale[0].Memory.Status)

	// 7. L0 摘要注入遵循预算与活跃过滤
	digest, err := db.BuildProjectMemoryL0Digest(proj.ID, nil, 1000)
	require.NoError(t, err)
	assert.Contains(t, digest, "前后端 OIDC 单点登录契约")
	assert.NotContains(t, digest, "本地联调测试流程", "stale memory should be excluded from L0 digest")
}
