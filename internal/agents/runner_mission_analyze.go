package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	agentpkg "github.com/jeeinn/matea/internal/agent"
	"github.com/jeeinn/matea/internal/config"
	"github.com/jeeinn/matea/internal/gitea"
	"github.com/jeeinn/matea/internal/llm"
	"github.com/jeeinn/matea/internal/sandbox"
	"github.com/jeeinn/matea/internal/store"
	"github.com/jeeinn/matea/internal/vcs"
)

// storeProjectMemoryReader 将 *store.DB 适配为 internal/agent 的框架无关只读接口。
type storeProjectMemoryReader struct {
	db *store.DB
}

func (r *storeProjectMemoryReader) Search(projectID int64, query, tier string, includeStale bool, limit int) ([]agentpkg.ProjectMemoryItem, error) {
	hits, err := r.db.SearchProjectMemories(projectID, store.ProjectMemorySearchOptions{
		Query:        query,
		Tier:         tier,
		IncludeStale: includeStale,
		Limit:        limit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]agentpkg.ProjectMemoryItem, len(hits))
	for i, h := range hits {
		out[i] = toAgentMemoryItem(h.Memory)
	}
	return out, nil
}

func (r *storeProjectMemoryReader) Read(projectID int64, pageKey string) (*agentpkg.ProjectMemoryItem, error) {
	m, err := r.db.GetActiveProjectMemory(projectID, pageKey)
	if err != nil || m == nil {
		return nil, err
	}
	item := toAgentMemoryItem(m)
	return &item, nil
}

func (r *storeProjectMemoryReader) History(projectID int64, pageKey string) ([]agentpkg.ProjectMemoryItem, error) {
	list, err := r.db.GetProjectMemoryHistory(projectID, pageKey)
	if err != nil {
		return nil, err
	}
	out := make([]agentpkg.ProjectMemoryItem, len(list))
	for i, m := range list {
		out[i] = toAgentMemoryItem(m)
	}
	return out, nil
}

func toAgentMemoryItem(m *store.ProjectMemory) agentpkg.ProjectMemoryItem {
	return agentpkg.ProjectMemoryItem{
		PageKey:    m.PageKey,
		Tier:       m.Tier,
		Title:      m.Title,
		Summary:    m.Summary,
		ContentMD:  m.ContentMD,
		Status:     m.Status,
		Confidence: m.Confidence,
		Version:    m.Version,
	}
}

// MissionAnalyzeRunner 执行跨仓（或纯知识型）Mission 的只读分析任务：
//   - 读取 Mission、Project、关联仓库清单、活文档（PRD 等）以及 Project Shared Memory L0 摘要；
//   - 在沙箱工作区按需只读浅 clone 多个代码仓到 repos/<dir>（零仓库项目自动跳过）；
//   - 注册 analyze-readonly 工具包 + L1 project_memory_* 只读检索工具；
//   - 产出统一技术方案/跨仓影响面评估，经 MissionDocSink 写回 mission_documents。
type MissionAnalyzeRunner struct {
	factory *RunnerFactory
}

// NewMissionAnalyzeRunner 构造 MissionAnalyzeRunner。
func NewMissionAnalyzeRunner(factory *RunnerFactory) *MissionAnalyzeRunner {
	return &MissionAnalyzeRunner{factory: factory}
}

func (r *MissionAnalyzeRunner) Run(ctx context.Context, task *store.Task, agent *store.Agent) (*Result, error) {
	if r.factory.db == nil {
		return nil, fmt.Errorf("mission analyze runner: nil db")
	}
	if task.MissionID <= 0 {
		return nil, fmt.Errorf("mission analyze runner: task %d has no mission_id", task.ID)
	}

	mission, err := r.factory.db.GetMission(task.MissionID)
	if err != nil {
		return nil, fmt.Errorf("load mission %d: %w", task.MissionID, err)
	}
	project, err := r.factory.db.GetProject(mission.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("load project %d: %w", mission.ProjectID, err)
	}
	repos, err := r.factory.db.ListProjectRepos(project.ID)
	if err != nil {
		return nil, fmt.Errorf("list project repos: %w", err)
	}
	docs, err := r.factory.db.ListActiveMissionDocuments(mission.ID)
	if err != nil {
		return nil, fmt.Errorf("list mission documents: %w", err)
	}
	l0Digest, err := r.factory.db.BuildProjectMemoryL0Digest(project.ID, nil, 3000)
	if err != nil {
		log.Printf("[WARN] Mission %d: failed to build L0 project memory digest: %v", mission.ID, err)
	}

	provider, err := r.factory.llmRegistry.Get(agent.Provider)
	if err != nil {
		return nil, fmt.Errorf("get provider: %w", err)
	}

	// 准备跨仓只读工作区（即使没有代码仓，也会创建干净沙箱目录供工具安全执行）
	sb := sandbox.New(r.factory.sandboxCfg, task.ID)
	if err := os.MkdirAll(sb.WorkDir, 0755); err != nil {
		return nil, fmt.Errorf("prepare mission workspace: %w", err)
	}
	defer sb.Cleanup()

	clonedRepos, cloneWarnings := r.cloneProjectReposReadOnly(ctx, sb, repos, agent)
	userPrompt := buildMissionAnalyzeUserPrompt(mission, project, repos, docs, l0Digest, clonedRepos, cloneWarnings, task.Context)

	maxInput := r.factory.resolveMaxInputTokens(agent.MaxInputTokens, agent.Provider, agent.Model)
	maxOutput := r.factory.resolveMaxOutputTokens(agent.MaxOutputTokens, agent.Provider, agent.Model)
	sampling := r.factory.resolveSamplingParams(agent.Temperature, agent.Provider, agent.Model)
	modelMeta := r.factory.getModelMeta(agent.Provider, agent.Model)

	// 遵循 origin/fix/sensenova-model-tools-gate 原则：仅拒绝已知 supports_tools=false，
	// 不误杀稀疏/未知元数据；不可用时直接降级单轮分析并关闭工具提示词，避免伪工具调用。
	if !llm.SupportsTools(provider) || config.ModelToolsDenied(modelMeta) {
		if !llm.SupportsTools(provider) {
			log.Printf("[WARN] Task %d provider %q lacks tool support; falling back to single-shot mission analyze", task.ID, agent.Provider)
		} else {
			log.Printf("[WARN] Task %d model %q/%q does not support tool calls (supports_tools=false); falling back to single-shot mission analyze", task.ID, agent.Provider, agent.Model)
		}
		systemPrompt := buildMissionAnalyzeSystemPrompt(agent, sb.WorkDir, len(clonedRepos) > 0, false)
		return r.runSingleShot(ctx, task, agent, provider, systemPrompt, userPrompt, maxInput, maxOutput, sampling)
	}
	systemPrompt := buildMissionAnalyzeSystemPrompt(agent, sb.WorkDir, len(clonedRepos) > 0, true)

	packID := r.factory.resolveToolPack(task.TaskType)
	packCfg, ok := r.factory.toolPacks.Packs[packID]
	if !ok {
		return nil, fmt.Errorf("tool pack %q not found", packID)
	}
	toolRegistry, err := agentpkg.AssembleToolRegistry(packCfg.Tools, sb)
	if err != nil {
		return nil, fmt.Errorf("assemble tool registry: %w", err)
	}
	// 注入 L1 项目共享记忆只读工具（与代码仓无关，纯知识项目同样可用）
	agentpkg.RegisterProjectMemoryTools(toolRegistry, &storeProjectMemoryReader{db: r.factory.db}, project.ID)

	if len(agent.McpServers) > 0 && r.factory.mcpRegistry != nil {
		if err := toolRegistry.RegisterMCPTools(ctx, r.factory.mcpRegistry, agent.McpServers); err != nil {
			return nil, fmt.Errorf("register mcp tools: %w", err)
		}
	}
	skillReg := agentpkg.NewSkillRegistry(sb, r.factory.gatewayDir)
	toolRegistry.Register(agentpkg.NewListSkillsTool(skillReg))
	toolRegistry.Register(agentpkg.NewLoadSkillTool(skillReg, toolRegistry, false))

	loop := agentpkg.NewAgentLoopWithConfig(
		provider,
		toolRegistry,
		agent.Model,
		maxOutput,
		maxInput,
		sampling.Temperature,
		r.factory.defaultLoop,
	)
	loop.SetMaxIterations(8)
	loop.SetSamplingParams(sampling.TopP, sampling.FrequencyPenalty, sampling.PresencePenalty)
	loop.SetModelMeta(r.factory.getModelMeta(agent.Provider, agent.Model))
	loop.SetProviderName(agent.Provider)
	loop.SetUsageRecorder(func(p, m string, usage llm.Usage) {
		r.factory.recordTaskUsage(task.ID, p, m, usage)
	})
	if r.factory.getDebugConfig != nil {
		debugCfg := r.factory.getDebugConfig()
		if debugCfg.ConversationLog.Enabled {
			loop.SetConversationRecorder(
				newConversationRecorder(r.factory.db, debugCfg.ConversationLog.MaxContentChars),
				task.ID,
			)
		}
	}

	messages := []llm.Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}
	messages, err = agentpkg.TruncateMessages(messages, toolRegistry.ToLLMTools(), maxInput, r.factory.getModelMeta(agent.Provider, agent.Model))
	if err != nil {
		return nil, fmt.Errorf("truncate messages: %w", err)
	}

	output, err := loop.Run(ctx, messages)
	if err != nil {
		return nil, fmt.Errorf("mission analyze loop: %w", err)
	}

	res := &Result{
		Content: output,
		Action:  "mission_doc",
	}
	r.factory.emitBuiltinDeliver(task, res)
	return res, nil
}

func (r *MissionAnalyzeRunner) runSingleShot(
	ctx context.Context,
	task *store.Task,
	agent *store.Agent,
	provider llm.Provider,
	systemPrompt, userPrompt string,
	maxInput, maxOutput int,
	sampling SamplingParams,
) (*Result, error) {
	messages := []llm.Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}
	messages, err := agentpkg.TruncateMessages(messages, nil, maxInput, r.factory.getModelMeta(agent.Provider, agent.Model))
	if err != nil {
		return nil, fmt.Errorf("truncate messages: %w", err)
	}
	req := &llm.ChatRequest{
		Model:     agent.Model,
		Messages:  messages,
		MaxTokens: maxOutput,
	}
	sampling.ApplyTo(req)
	resp, err := provider.ChatCompletion(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("LLM call: %w", err)
	}
	r.factory.recordTaskUsage(task.ID, agent.Provider, agent.Model, resp.Usage)
	res := &Result{Content: resp.Content, Action: "mission_doc"}
	r.factory.emitBuiltinDeliver(task, res)
	return res, nil
}

// cloneProjectReposReadOnly 将项目关联仓库浅 clone 至工作区 repos/<safe_name> 目录。
// 单个仓库失败不会阻断整个分析，只记录告警供模型与人类知晓。
func (r *MissionAnalyzeRunner) cloneProjectReposReadOnly(
	ctx context.Context,
	sb *sandbox.Sandbox,
	repos []store.ProjectRepo,
	agent *store.Agent,
) (cloned map[string]string, warnings []string) {
	cloned = make(map[string]string)
	if len(repos) == 0 {
		return cloned, nil
	}

	reposRoot := filepath.Join(sb.WorkDir, "repos")
	if err := os.MkdirAll(reposRoot, 0755); err != nil {
		return cloned, []string{fmt.Sprintf("创建 repos 目录失败: %v", err)}
	}

	for _, pr := range repos {
		if ctx.Err() != nil {
			warnings = append(warnings, "任务上下文已取消，跳过剩余仓库克隆")
			break
		}
		cloneURL, err := r.resolveRepoCloneURL(pr, agent)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: 解析克隆地址失败 (%v)", pr.RepoFullName, err))
			continue
		}
		safeDir := safeRepoDirName(pr.RepoFullName)
		relTarget := filepath.ToSlash(filepath.Join("repos", safeDir))
		args := []string{"clone", "--depth", "1"}
		if pr.DefaultBranch != "" {
			args = append(args, "--branch", pr.DefaultBranch)
		}
		args = append(args, cloneURL, relTarget)
		res := sb.Execute("git", args...)
		if res.Error != nil {
			warnings = append(warnings, fmt.Sprintf("%s: 浅克隆失败 (%v)", pr.RepoFullName, res.Error))
			continue
		}
		cloned[pr.RepoFullName] = relTarget
	}
	return cloned, warnings
}

func (r *MissionAnalyzeRunner) resolveRepoCloneURL(pr store.ProjectRepo, agent *store.Agent) (string, error) {
	owner, repo, err := vcs.ParseRepoFullName(pr.RepoFullName)
	if err != nil {
		return "", err
	}

	// 优先读取 vcs_providers 表中绑定的托管提供方
	if pr.VCSProviderID > 0 && r.factory.db != nil {
		if prov, err := r.factory.db.GetVCSProvider(pr.VCSProviderID); err == nil && prov != nil {
			var authCfg struct {
				Token    string `json:"token"`
				Username string `json:"username"`
			}
			_ = json.Unmarshal([]byte(prov.AuthConfig), &authCfg)
			token := authCfg.Token
			if token == "" && agent != nil {
				token = agent.GiteaToken
			}
			rawURL := strings.TrimRight(prov.BaseURL, "/") + "/" + owner + "/" + repo + ".git"
			return gitea.AuthenticatedCloneURL(rawURL, authCfg.Username, token)
		}
	}

	// 兼容回退：通过现有 giteaFactory 查询仓库 CloneURL
	if r.factory.giteaFactory != nil {
		client := r.factory.giteaFactory.GetAdminGiteaClient()
		if client == nil && agent != nil && agent.GiteaToken != "" {
			client = r.factory.giteaFactory.GetGiteaClient(agent.GiteaToken)
		}
		if client != nil {
			info, err := client.GetRepo(owner, repo)
			if err == nil && info.CloneURL != "" {
				return gitea.AuthenticatedCloneURL(info.CloneURL, "", client.Token)
			}
		}
	}
	return "", fmt.Errorf("no VCS provider or Gitea client configured")
}

func safeRepoDirName(fullName string) string {
	s := strings.ReplaceAll(strings.TrimSpace(fullName), "/", "__")
	s = strings.ReplaceAll(s, "\\", "__")
	s = strings.ReplaceAll(s, "..", "_")
	if s == "" {
		return "repo"
	}
	return s
}

func buildMissionAnalyzeSystemPrompt(agent *store.Agent, workDir string, hasClonedRepos bool, toolsEnabled bool) string {
	var sb strings.Builder
	sb.WriteString("你是 Matea 工作台的跨仓架构师与需求分析专家。你的职责是基于 Mission 文档、项目共享记忆以及多仓只读代码（若有），输出结构化、可执行的技术方案与影响面判断。\n\n")
	sb.WriteString("输出请使用清晰的 Markdown，包含：\n")
	sb.WriteString("1. **核心结论与背景对齐**\n")
	sb.WriteString("2. **涉及仓库与边界判断**（若为多仓项目，逐仓列出需改动的模块/接口契约；若为非代码项目则列出交付物拆解）\n")
	sb.WriteString("3. **风险、依赖与待人工确认项**\n")
	sb.WriteString("4. **建议下一步分仓子任务（WorkItems）与验收标准**\n\n")
	if toolsEnabled {
		sb.WriteString("可用工具提示：请优先使用 `project_memory_search` / `project_memory_read` 查询项目已有契约、构建与测试流程；不要臆造未读取的文件路径。\n")
		if hasClonedRepos {
			sb.WriteString(fmt.Sprintf("\n## 只读多仓工作区\n\n工作目录为 `%s`，各仓库位于 `repos/<owner>__<repo>` 下，所有文件路径请使用相对路径。\n", workDir))
		} else {
			sb.WriteString("\n## 工作区说明\n\n本次任务未挂载本地代码仓（纯知识项目或仓库未克隆），请基于 Mission 文档与项目共享记忆进行分析。\n")
		}
	} else {
		sb.WriteString("## 工作区与工具说明\n\n当前 Provider 或模型不支持工具调用，本次任务以单轮模式执行。请仅依据提供的 Mission 文档与 L0 项目共享记忆摘要进行分析，不要臆造文件路径，也不要输出工具调用标记。\n")
	}
	if agent != nil && strings.TrimSpace(agent.SystemPrompt) != "" {
		sb.WriteString("\n## Agent 角色补充设定\n\n")
		sb.WriteString(agent.SystemPrompt)
	}
	return sb.String()
}

func buildMissionAnalyzeUserPrompt(
	mission *store.Mission,
	project *store.Project,
	repos []store.ProjectRepo,
	docs []*store.MissionDocument,
	l0Digest string,
	cloned map[string]string,
	warnings []string,
	extraContext string,
) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# Mission #%d: %s\n\n", mission.ID, mission.Title))
	sb.WriteString(fmt.Sprintf("- **Project**: %s (`%s`, kind=%s)\n", project.Name, project.Slug, project.Kind))
	if project.Description != "" {
		sb.WriteString(fmt.Sprintf("- **Project Description**: %s\n", project.Description))
	}
	if project.RepoLinks != "" && project.RepoLinks != "[]" {
		sb.WriteString(fmt.Sprintf("- **Repo Links**: `%s`\n", project.RepoLinks))
	}

	if len(repos) > 0 {
		sb.WriteString("\n## 关联代码仓库\n")
		for _, pr := range repos {
			dir := cloned[pr.RepoFullName]
			if dir != "" {
				sb.WriteString(fmt.Sprintf("- `%s` (role=%s, primary=%v) → 本地只读路径: `%s`\n", pr.RepoFullName, pr.RoleTag, pr.IsPrimary, dir))
			} else {
				sb.WriteString(fmt.Sprintf("- `%s` (role=%s, primary=%v) → 未克隆（仅元数据可见）\n", pr.RepoFullName, pr.RoleTag, pr.IsPrimary))
			}
		}
	}
	if len(warnings) > 0 {
		sb.WriteString("\n## 仓库拉取提示\n")
		for _, w := range warnings {
			sb.WriteString("- " + w + "\n")
		}
	}

	if strings.TrimSpace(l0Digest) != "" {
		sb.WriteString("\n## Project 共享记忆摘要（L0）\n")
		sb.WriteString("（如需细节请调用 `project_memory_read` 或 `project_memory_search`）\n\n")
		sb.WriteString(l0Digest)
	}

	if len(docs) > 0 {
		sb.WriteString("\n## Mission 现有文档\n")
		for _, d := range docs {
			sb.WriteString(fmt.Sprintf("\n### [%s] %s (doc_key=`%s`, v%d)\n\n%s\n", d.DocType, d.Title, d.DocKey, d.Version, d.ContentMD))
		}
	}

	if strings.TrimSpace(extraContext) != "" {
		sb.WriteString("\n## 附加指令\n\n")
		sb.WriteString(extraContext)
		sb.WriteString("\n")
	}

	return sb.String()
}
