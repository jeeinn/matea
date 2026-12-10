package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jeeinn/matea/internal/llm"
	"github.com/jeeinn/matea/internal/store"
)

// TriggerAsyncMemoryConsolidation 在 Mission 完成后异步触发后台记忆整理（不阻塞主回调）。
func (d *Dispatcher) TriggerAsyncMemoryConsolidation(missionID int64) {
	if d == nil || d.db == nil || missionID <= 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if existing, err := d.db.ListMemoryConsolidationRunsByMission(missionID); err == nil {
			for _, run := range existing {
				if run.Status == store.ConsolidationStatusPendingReview || run.Status == store.ConsolidationStatusApplied {
					return
				}
			}
		}
		if _, err := d.ConsolidateMissionMemories(ctx, missionID); err != nil {
			log.Printf("[WARN] Async memory consolidation for mission %d failed: %v", missionID, err)
		}
	}()
}

// ConsolidateMissionMemories 收集 Mission 活文档、分仓 PR 交付与项目 L0 记忆摘要，
// 优先调用 LLM 生成结构化项目记忆变更提案；无可用 LLM 或解析失败时退回确定性 episodic 兜底提案。
func (d *Dispatcher) ConsolidateMissionMemories(ctx context.Context, missionID int64) (*store.MemoryConsolidationRun, error) {
	if d.db == nil {
		return nil, fmt.Errorf("dispatcher db not initialized")
	}
	mission, err := d.db.GetMission(missionID)
	if err != nil {
		return nil, fmt.Errorf("load mission %d: %w", missionID, err)
	}

	docs, _ := d.db.ListActiveMissionDocuments(missionID)
	workItems, _ := d.db.ListMissionWorkItems(missionID)
	l0Digest, _ := d.db.BuildProjectMemoryL0Digest(mission.ProjectID, nil, 3000)

	var proposals []store.MemoryProposal
	if provider, model := d.resolveConsolidatorLLM(); provider != nil && model != "" {
		if llmProposals, llmErr := generateConsolidationProposalsLLM(ctx, provider, model, mission, docs, workItems, l0Digest); llmErr == nil && len(llmProposals) > 0 {
			proposals = llmProposals
		} else if llmErr != nil {
			log.Printf("[WARN] MemoryConsolidator LLM call failed for mission %d (%v); using deterministic fallback", missionID, llmErr)
		}
	}

	if len(proposals) == 0 {
		proposals = buildFallbackConsolidationProposals(mission, docs, workItems)
	}

	proposals = normalizeMemoryProposals(proposals, mission)
	rawJSON, err := json.Marshal(proposals)
	if err != nil {
		return nil, fmt.Errorf("marshal consolidation proposals: %w", err)
	}

	run := &store.MemoryConsolidationRun{
		ProjectID: mission.ProjectID,
		MissionID: mission.ID,
		Status:    store.ConsolidationStatusPendingReview,
		Proposals: string(rawJSON),
	}
	if err := d.db.CreateMemoryConsolidationRun(run); err != nil {
		return nil, err
	}
	return run, nil
}

// ApproveMemoryConsolidation 逐条应用提案至项目共享记忆（人工批准置信度 0.90，尊重 pinned 保护），
// 并将该批次标记为 applied。
func (d *Dispatcher) ApproveMemoryConsolidation(runID, reviewerID int64) (*store.MemoryConsolidationRun, error) {
	if d.db == nil {
		return nil, fmt.Errorf("dispatcher db not initialized")
	}
	run, err := d.db.GetMemoryConsolidationRun(runID)
	if err != nil {
		return nil, err
	}
	if run.Status != store.ConsolidationStatusPendingReview {
		return nil, fmt.Errorf("consolidation run %d is in status %q, expected pending_review", runID, run.Status)
	}

	proposals, err := run.ParseProposals()
	if err != nil {
		return nil, err
	}

	for _, p := range proposals {
		mem := &store.ProjectMemory{
			ProjectID:       run.ProjectID,
			PageKey:         strings.TrimSpace(p.PageKey),
			Tier:            normalizeMemoryTier(p.Tier),
			Title:           strings.TrimSpace(p.Title),
			Summary:         strings.TrimSpace(p.Summary),
			ContentMD:       strings.TrimSpace(p.ContentMD),
			Tags:            p.Tags,
			SourceRefs:      p.SourceRefs,
			SourceMissionID: run.MissionID,
			Confidence:      store.MemoryConfirmedConfidence,
		}
		if mem.PageKey == "" || mem.Title == "" {
			continue
		}
		if err := d.db.UpsertProjectMemory(mem, true, false); err != nil {
			if errors.Is(err, store.ErrPinnedMemoryProtected) {
				log.Printf("[INFO] MemoryConsolidation run %d skipped pinned memory %q", runID, mem.PageKey)
				continue
			}
			return nil, fmt.Errorf("apply proposal %q: %w", mem.PageKey, err)
		}
	}

	if err := d.db.UpdateMemoryConsolidationStatus(runID, store.ConsolidationStatusApplied, reviewerID); err != nil {
		return nil, err
	}
	return d.db.GetMemoryConsolidationRun(runID)
}

// RejectMemoryConsolidation 驳回指定的记忆整理提案批次。
func (d *Dispatcher) RejectMemoryConsolidation(runID, reviewerID int64) (*store.MemoryConsolidationRun, error) {
	if d.db == nil {
		return nil, fmt.Errorf("dispatcher db not initialized")
	}
	run, err := d.db.GetMemoryConsolidationRun(runID)
	if err != nil {
		return nil, err
	}
	if run.Status != store.ConsolidationStatusPendingReview {
		return nil, fmt.Errorf("consolidation run %d is in status %q, expected pending_review", runID, run.Status)
	}
	if err := d.db.UpdateMemoryConsolidationStatus(runID, store.ConsolidationStatusRejected, reviewerID); err != nil {
		return nil, err
	}
	return d.db.GetMemoryConsolidationRun(runID)
}

func (d *Dispatcher) resolveConsolidatorLLM() (llm.Provider, string) {
	if d.llmRegistry == nil || d.db == nil {
		return nil, ""
	}
	agents, err := d.db.ListAgents()
	if err != nil {
		return nil, ""
	}
	for _, a := range agents {
		if a.Status != "active" || a.Provider == "" || a.Model == "" {
			continue
		}
		if p, err := d.llmRegistry.Get(a.Provider); err == nil && p != nil {
			return p, a.Model
		}
	}
	return nil, ""
}

func generateConsolidationProposalsLLM(
	ctx context.Context,
	provider llm.Provider,
	model string,
	mission *store.Mission,
	docs []*store.MissionDocument,
	workItems []*store.MissionWorkItem,
	l0Digest string,
) ([]store.MemoryProposal, error) {
	var userPrompt strings.Builder
	userPrompt.WriteString(fmt.Sprintf("Mission #%d: %s\n\n", mission.ID, mission.Title))
	if l0Digest != "" {
		userPrompt.WriteString("### 当前项目已有 L0 共享记忆摘要\n")
		userPrompt.WriteString(l0Digest)
		userPrompt.WriteString("\n")
	}
	if len(docs) > 0 {
		userPrompt.WriteString("### Mission 活跃文档\n")
		for _, doc := range docs {
			userPrompt.WriteString(fmt.Sprintf("#### [%s] %s (%s v%d)\n%s\n\n", doc.DocType, doc.Title, doc.DocKey, doc.Version, truncateText(doc.ContentMD, 2500)))
		}
	}
	if len(workItems) > 0 {
		userPrompt.WriteString("### 分仓代码交付与 PR\n")
		for _, wi := range workItems {
			userPrompt.WriteString(fmt.Sprintf("- 仓库 `%s` | 状态 `%s` | PR #%d | 意图：%s\n", wi.Repo, wi.Status, wi.PRNumber, wi.Intent))
		}
		userPrompt.WriteString("\n")
	}
	userPrompt.WriteString(`请输出严格 JSON 数组（不要输出额外解释），每项格式：
[{"op":"ADD|SUPERSEDE","page_key":"如 episodic/mission-1 或 core/auth","tier":"core|procedural|episodic|artifacts","title":"标题","summary":"一句话L0摘要","content_md":"Markdown正文","tags":["标签1","标签2"],"source_refs":["repo#PR"],"reason":"为何需要沉淀"}]`)

	resp, err := provider.ChatCompletion(ctx, &llm.ChatRequest{
		Model: model,
		Messages: []llm.Message{
			{Role: "system", Content: "你是 Matea 项目记忆整理员（MemoryConsolidator）。负责将已完成 Mission 的架构结论、接口契约变更、测试流程与交付记录蒸馏为精炼、可复用的项目共享记忆 JSON 提案数组。"},
			{Role: "user", Content: userPrompt.String()},
		},
		MaxTokens:   2048,
		Temperature: 0.2,
	})
	if err != nil {
		return nil, err
	}
	return parseMemoryProposalsJSON(resp.Content)
}

func parseMemoryProposalsJSON(raw string) ([]store.MemoryProposal, error) {
	s := strings.TrimSpace(raw)
	// Strip optional markdown code fences
	if idx := strings.Index(s, "```"); idx >= 0 {
		s = s[idx+3:]
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	if start := strings.IndexByte(s, '['); start >= 0 {
		if end := strings.LastIndexByte(s, ']'); end > start {
			s = s[start : end+1]
		}
	}
	var proposals []store.MemoryProposal
	if err := json.Unmarshal([]byte(s), &proposals); err != nil {
		return nil, fmt.Errorf("decode proposals JSON: %w", err)
	}
	return proposals, nil
}

func buildFallbackConsolidationProposals(mission *store.Mission, docs []*store.MissionDocument, workItems []*store.MissionWorkItem) []store.MemoryProposal {
	var body strings.Builder
	body.WriteString(fmt.Sprintf("## Mission #%d：%s\n\n", mission.ID, mission.Title))

	var refs []string
	if len(workItems) > 0 {
		body.WriteString("### 分仓交付清单\n")
		for _, wi := range workItems {
			prPart := ""
			if wi.PRNumber > 0 {
				prPart = fmt.Sprintf("（PR #%d）", wi.PRNumber)
				refs = append(refs, fmt.Sprintf("%s#%d", wi.Repo, wi.PRNumber))
			} else {
				refs = append(refs, wi.Repo)
			}
			body.WriteString(fmt.Sprintf("- `%s` [%s]%s：%s\n", wi.Repo, wi.Status, prPart, wi.Intent))
		}
		body.WriteString("\n")
	}

	var docNames []string
	if len(docs) > 0 {
		body.WriteString("### 关键文档摘要\n")
		for _, doc := range docs {
			docNames = append(docNames, doc.DocKey)
			body.WriteString(fmt.Sprintf("#### %s (`%s` v%d)\n%s\n\n", doc.Title, doc.DocKey, doc.Version, truncateText(doc.ContentMD, 1200)))
		}
	}

	summary := fmt.Sprintf("Mission #%d「%s」交付记录", mission.ID, mission.Title)
	if len(refs) > 0 {
		summary += "，涉及 " + strings.Join(refs, ", ")
	} else if len(docNames) > 0 {
		summary += "，产出文档 " + strings.Join(docNames, ", ")
	}

	return []store.MemoryProposal{
		{
			Op:         "ADD",
			PageKey:    fmt.Sprintf("episodic/mission-%d", mission.ID),
			Tier:       store.MemoryTierEpisodic,
			Title:      fmt.Sprintf("Mission #%d：%s 变更沉淀", mission.ID, mission.Title),
			Summary:    summary,
			ContentMD:  strings.TrimSpace(body.String()),
			Tags:       []string{"mission", "变更记录", fmt.Sprintf("mission-%d", mission.ID)},
			SourceRefs: refs,
			Reason:     "由 MemoryConsolidator 自动沉淀本次 Mission 结论",
		},
	}
}

func normalizeMemoryProposals(in []store.MemoryProposal, mission *store.Mission) []store.MemoryProposal {
	out := make([]store.MemoryProposal, 0, len(in))
	for i, p := range in {
		op := strings.ToUpper(strings.TrimSpace(p.Op))
		if op != "ADD" && op != "SUPERSEDE" {
			op = "ADD"
		}
		p.Op = op
		p.Tier = normalizeMemoryTier(p.Tier)
		p.PageKey = strings.TrimSpace(p.PageKey)
		if p.PageKey == "" {
			p.PageKey = fmt.Sprintf("episodic/mission-%d-%d", mission.ID, i+1)
		}
		p.Title = strings.TrimSpace(p.Title)
		if p.Title == "" {
			p.Title = fmt.Sprintf("Mission #%d 记忆沉淀 #%d", mission.ID, i+1)
		}
		if p.Tags == nil {
			p.Tags = []string{}
		}
		if p.SourceRefs == nil {
			p.SourceRefs = []string{}
		}
		out = append(out, p)
	}
	return out
}

func normalizeMemoryTier(tier string) string {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case store.MemoryTierCore:
		return store.MemoryTierCore
	case store.MemoryTierProcedural:
		return store.MemoryTierProcedural
	case store.MemoryTierArtifacts:
		return store.MemoryTierArtifacts
	default:
		return store.MemoryTierEpisodic
	}
}
