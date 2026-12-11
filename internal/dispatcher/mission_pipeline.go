package dispatcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/jeeinn/matea/internal/store"
)

const (
	msgMissionBusy      = "当前 Mission 正在执行或待审批，请先完成或重置"
	msgMissionCompleted = "当前 Mission 已完成，请先重置为草稿或传入 force=true 后再操作"
)

// MissionConflictError 表示 Mission 状态机拒绝了重复启动或对已完成任务的写操作。
// API 层将其映射为 HTTP 409。
type MissionConflictError struct {
	Message string
}

func (e *MissionConflictError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// IsMissionConflict 报告 err 是否为状态机冲突。
func IsMissionConflict(err error) bool {
	var target *MissionConflictError
	return errors.As(err, &target)
}

func missionStatusSealed(status string) bool {
	return status == store.MissionStatusCompleted || status == store.MissionStatusCanceled
}

func guardMissionStart(status string, force bool) error {
	switch status {
	case store.MissionStatusRunning, store.MissionStatusWaitingApproval:
		return &MissionConflictError{Message: msgMissionBusy}
	case store.MissionStatusCompleted:
		if force {
			return nil
		}
		return &MissionConflictError{Message: msgMissionCompleted}
	default:
		return nil
	}
}

func guardMissionCompleted(status string, force bool) error {
	if status == store.MissionStatusCompleted && !force {
		return &MissionConflictError{Message: msgMissionCompleted}
	}
	return nil
}

// TeamSnapshot 表示 Mission 启动瞬间固化的 Team 流程节点与项目仓库映射快照，
// 避免后续修改 Team 模板导致在途 Mission 状态漂移。
type TeamSnapshot struct {
	TeamID       int64                `json:"team_id"`
	TeamName     string               `json:"team_name"`
	Category     string               `json:"category"`
	Mode         string               `json:"mode"`
	Nodes        []store.WorkflowNode `json:"nodes"`
	RepoBindings map[string]string    `json:"repo_bindings,omitempty"`
}

// WorkItemSpec 表示派发分仓代码交付子任务时的输入规格。
type WorkItemSpec struct {
	Repo          string `json:"repo"`
	VCSProviderID int64  `json:"vcs_provider_id,omitempty"`
	AgentID       int64  `json:"agent_id,omitempty"`
	Intent        string `json:"intent,omitempty"`
}

func parseTeamSnapshot(raw string) (*TeamSnapshot, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return nil, nil
	}
	var snap TeamSnapshot
	if err := json.Unmarshal([]byte(trimmed), &snap); err != nil {
		return nil, fmt.Errorf("parse team snapshot: %w", err)
	}
	if len(snap.Nodes) == 0 {
		return nil, nil
	}
	return &snap, nil
}

func parseRepoBindings(raw string) map[string]string {
	out := make(map[string]string)
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return out
	}
	_ = json.Unmarshal([]byte(trimmed), &out)
	return out
}

// StartMission 启动指定 Mission：
//   - 若绑定了 TeamID > 0：固化不可变 team_snapshot，创建首个 mission_node_runs 并按节点类型驱动执行；
//   - 若 TeamID == 0：兼容 P0 自由模式，直接走 EnqueueMissionAnalyze。
func (d *Dispatcher) StartMission(missionID, overrideAgentID int64, extraPrompt string, force bool) (*store.Mission, *store.Task, error) {
	if d.db == nil || d.queue == nil {
		return nil, nil, fmt.Errorf("dispatcher not initialized")
	}
	mission, err := d.db.GetMission(missionID)
	if err != nil {
		return nil, nil, fmt.Errorf("load mission: %w", err)
	}
	if err := guardMissionStart(mission.Status, force); err != nil {
		return nil, nil, err
	}

	// P0 自由模式兼容
	if mission.TeamID <= 0 {
		agentID := overrideAgentID
		if agentID <= 0 {
			agentID = d.resolveAgentByRole(store.RoleAnalyze)
		}
		if agentID <= 0 {
			return nil, nil, fmt.Errorf("agent_id is required when mission has no bound team")
		}
		task, err := d.EnqueueMissionAnalyze(missionID, agentID, extraPrompt, force)
		if err != nil {
			return nil, nil, err
		}
		updated, _ := d.db.GetMission(missionID)
		return updated, task, nil
	}

	// P1 Team Pipeline 模式：加载 Team + project_teams 仓库绑定并固化不可变快照
	team, err := d.db.GetTeam(mission.TeamID)
	if err != nil {
		return nil, nil, fmt.Errorf("load team %d: %w", mission.TeamID, err)
	}
	spec, err := team.ParseWorkflowSpec()
	if err != nil {
		return nil, nil, err
	}
	if len(spec.Nodes) == 0 {
		spec = store.DefaultStandardRDWorkflowSpec()
	}

	var repoBindings map[string]string
	if binding, bErr := d.db.GetProjectTeamBinding(mission.ProjectID, team.ID); bErr == nil && binding != nil {
		repoBindings = parseRepoBindings(binding.RepoBindings)
	}

	snap := &TeamSnapshot{
		TeamID:       team.ID,
		TeamName:     team.Name,
		Category:     team.Category,
		Mode:         team.Mode,
		Nodes:        spec.Nodes,
		RepoBindings: repoBindings,
	}
	snapBytes, _ := json.Marshal(snap)
	if err := d.db.UpdateMissionSnapshot(mission.ID, team.ID, string(snapBytes)); err != nil {
		return nil, nil, err
	}
	mission.TeamSnapshot = string(snapBytes)

	task, _, err := d.startPipelineNode(mission, snap, 0, overrideAgentID, extraPrompt, nil)
	if err != nil {
		return nil, nil, err
	}
	updated, err := d.db.GetMission(missionID)
	if err != nil {
		return mission, task, nil
	}
	return updated, task, nil
}

// ApproveMissionNode 放行当前待审 human_gate 节点并推进至下一节点；
// 若下一节点为 parallel_work_items，按 workItems（或自动根据项目仓库与 repo_bindings 生成）派发分仓写 PR 任务。
// 兼容 P0 无 TeamSnapshot 场景：直接标记 completed 并异步触发记忆整理。
func (d *Dispatcher) ApproveMissionNode(missionID int64, workItems []WorkItemSpec, force bool) (*store.Mission, []*store.MissionWorkItem, error) {
	if d.db == nil {
		return nil, nil, fmt.Errorf("dispatcher not initialized")
	}
	mission, err := d.db.GetMission(missionID)
	if err != nil {
		return nil, nil, fmt.Errorf("load mission: %w", err)
	}
	if err := guardMissionCompleted(mission.Status, force); err != nil {
		return nil, nil, err
	}

	snap, _ := parseTeamSnapshot(mission.TeamSnapshot)
	if snap == nil {
		// P0 自由模式审批完成
		if err := d.db.UpdateMissionStatus(missionID, store.MissionStatusCompleted, "done"); err != nil {
			return nil, nil, err
		}
		d.TriggerAsyncMemoryConsolidation(missionID)
		updated, err := d.db.GetMission(missionID)
		return updated, nil, err
	}

	runs, err := d.db.ListMissionNodeRuns(missionID)
	if err != nil {
		return nil, nil, err
	}

	// 找到当前待审节点（优先 waiting_approval，否则按 current_node_key 匹配）
	var activeRun *store.MissionNodeRun
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Status == store.NodeRunStatusWaitingApproval {
			activeRun = runs[i]
			break
		}
	}
	if activeRun == nil && mission.CurrentNodeKey != "" {
		for i := len(runs) - 1; i >= 0; i-- {
			if runs[i].NodeKey == mission.CurrentNodeKey {
				activeRun = runs[i]
				break
			}
		}
	}

	nextIdx := -1
	if activeRun != nil {
		if err := d.db.UpdateMissionNodeRunStatus(activeRun.ID, store.NodeRunStatusSucceeded, "人工审批通过", ""); err != nil {
			return nil, nil, err
		}
		idx := findNodeIndex(snap.Nodes, activeRun.NodeKey)
		if idx >= 0 {
			nextIdx = idx + 1
		}
	} else {
		// 若尚未进入 gate，按 current_node_key 查找下一节点
		idx := findNodeIndex(snap.Nodes, mission.CurrentNodeKey)
		if idx >= 0 {
			nextIdx = idx + 1
		}
	}

	if nextIdx < 0 || nextIdx >= len(snap.Nodes) {
		if err := d.db.UpdateMissionStatus(missionID, store.MissionStatusCompleted, "done"); err != nil {
			return nil, nil, err
		}
		d.TriggerAsyncMemoryConsolidation(missionID)
		updated, err := d.db.GetMission(missionID)
		return updated, nil, err
	}

	_, dispatched, err := d.startPipelineNode(mission, snap, nextIdx, 0, "", workItems)
	if err != nil {
		return nil, nil, err
	}
	updated, err := d.db.GetMission(missionID)
	return updated, dispatched, err
}

// DispatchMissionWorkItems 显式为指定 Mission 派发分仓写 PR 子任务（可用于手工触发或重派）。
func (d *Dispatcher) DispatchMissionWorkItems(missionID int64, workItems []WorkItemSpec, force bool) ([]*store.MissionWorkItem, error) {
	if d.db == nil || d.queue == nil {
		return nil, fmt.Errorf("dispatcher not initialized")
	}
	mission, err := d.db.GetMission(missionID)
	if err != nil {
		return nil, fmt.Errorf("load mission: %w", err)
	}
	if err := guardMissionCompleted(mission.Status, force); err != nil {
		return nil, err
	}
	snap, _ := parseTeamSnapshot(mission.TeamSnapshot)

	nodeKey := "parallel_dev"
	var nodeDefaultAgentID int64
	var repoBindings map[string]string
	if snap != nil {
		repoBindings = snap.RepoBindings
		for _, n := range snap.Nodes {
			if n.Type == store.NodeTypeParallelWorkItems {
				nodeKey = n.Key
				nodeDefaultAgentID = n.AgentID
				break
			}
		}
	}

	nodeRun := &store.MissionNodeRun{
		MissionID: mission.ID,
		NodeKey:   nodeKey,
		NodeType:  store.NodeTypeParallelWorkItems,
		Status:    store.NodeRunStatusRunning,
		Summary:   "分仓并行开发任务已派发",
	}
	if err := d.db.CreateMissionNodeRun(nodeRun); err != nil {
		return nil, err
	}
	if err := d.db.UpdateMissionStatus(mission.ID, store.MissionStatusRunning, nodeKey); err != nil {
		return nil, err
	}

	dispatched, err := d.dispatchWorkItemsForNodeRun(mission, nodeRun, repoBindings, nodeDefaultAgentID, workItems)
	if err != nil {
		_ = d.db.UpdateMissionNodeRunStatus(nodeRun.ID, store.NodeRunStatusFailed, "", err.Error())
		_ = d.db.UpdateMissionStatus(mission.ID, store.MissionStatusBlocked, nodeKey)
		return nil, err
	}
	return dispatched, nil
}

// ResetMission 把 Mission 置回 draft，并把当前 node_runs 与 work_items 归档为 canceled。
// 已完成的 Mission 必须先重置（或显式 force=true）才能再次启动。
func (d *Dispatcher) ResetMission(missionID int64) (*store.Mission, error) {
	if d.db == nil {
		return nil, fmt.Errorf("dispatcher not initialized")
	}
	if _, err := d.db.GetMission(missionID); err != nil {
		return nil, fmt.Errorf("load mission: %w", err)
	}
	runs, err := d.db.ListMissionNodeRuns(missionID)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		if run == nil || run.Status == store.NodeRunStatusCanceled {
			continue
		}
		if err := d.db.UpdateMissionNodeRunStatus(run.ID, store.NodeRunStatusCanceled, "Mission 已重置，节点已归档", ""); err != nil {
			return nil, err
		}
	}
	items, err := d.db.ListMissionWorkItems(missionID)
	if err != nil {
		return nil, err
	}
	for _, wi := range items {
		if wi == nil || wi.Status == store.WorkItemStatusCanceled {
			continue
		}
		if err := d.db.UpdateMissionWorkItemStatus(wi.ID, store.WorkItemStatusCanceled, "", 0, ""); err != nil {
			return nil, err
		}
	}
	if err := d.db.UpdateMissionStatus(missionID, store.MissionStatusDraft, ""); err != nil {
		return nil, err
	}
	return d.db.GetMission(missionID)
}

func (d *Dispatcher) startPipelineNode(
	mission *store.Mission,
	snap *TeamSnapshot,
	idx int,
	overrideAgentID int64,
	extraPrompt string,
	workItems []WorkItemSpec,
) (*store.Task, []*store.MissionWorkItem, error) {
	if idx < 0 || idx >= len(snap.Nodes) {
		if err := d.db.UpdateMissionStatus(mission.ID, store.MissionStatusCompleted, "done"); err != nil {
			return nil, nil, err
		}
		d.TriggerAsyncMemoryConsolidation(mission.ID)
		return nil, nil, nil
	}

	node := snap.Nodes[idx]
	switch node.Type {
	case store.NodeTypeHumanGate:
		run := &store.MissionNodeRun{
			MissionID: mission.ID,
			NodeKey:   node.Key,
			NodeType:  store.NodeTypeHumanGate,
			Status:    store.NodeRunStatusWaitingApproval,
			Summary:   fmt.Sprintf("等待人工审批：%s", nonEmpty(node.Name, node.Key)),
		}
		if err := d.db.CreateMissionNodeRun(run); err != nil {
			return nil, nil, err
		}
		if err := d.db.UpdateMissionStatus(mission.ID, store.MissionStatusWaitingApproval, node.Key); err != nil {
			return nil, nil, err
		}
		return nil, nil, nil

	case store.NodeTypeParallelWorkItems:
		run := &store.MissionNodeRun{
			MissionID: mission.ID,
			NodeKey:   node.Key,
			NodeType:  store.NodeTypeParallelWorkItems,
			Status:    store.NodeRunStatusRunning,
			Summary:   fmt.Sprintf("执行分仓开发：%s", nonEmpty(node.Name, node.Key)),
		}
		if err := d.db.CreateMissionNodeRun(run); err != nil {
			return nil, nil, err
		}
		if err := d.db.UpdateMissionStatus(mission.ID, store.MissionStatusRunning, node.Key); err != nil {
			return nil, nil, err
		}
		dispatched, err := d.dispatchWorkItemsForNodeRun(mission, run, snap.RepoBindings, node.AgentID, workItems)
		if err != nil {
			_ = d.db.UpdateMissionNodeRunStatus(run.ID, store.NodeRunStatusFailed, "", err.Error())
			_ = d.db.UpdateMissionStatus(mission.ID, store.MissionStatusBlocked, node.Key)
			return nil, nil, err
		}
		if len(dispatched) == 0 {
			// 纯知识项目（0 仓库）自动跳过分仓写 PR 节点并推进后续节点
			_ = d.db.UpdateMissionNodeRunStatus(run.ID, store.NodeRunStatusSucceeded, "无关联代码仓库，已自动跳过分仓开发", "")
			return d.startPipelineNode(mission, snap, idx+1, 0, "", nil)
		}
		return nil, dispatched, nil

	default: // single_agent
		agentID := overrideAgentID
		if agentID <= 0 {
			agentID = node.AgentID
		}
		if agentID <= 0 {
			roleHint := node.RoleHint
			if roleHint == "" {
				roleHint = store.RoleAnalyze
			}
			agentID = d.resolveAgentByRole(roleHint)
		}
		if agentID <= 0 {
			return nil, nil, fmt.Errorf("no available agent for node %q", node.Key)
		}
		if _, err := d.db.GetAgent(agentID); err != nil {
			return nil, nil, fmt.Errorf("load agent %d for node %q: %w", agentID, node.Key, err)
		}

		staffing, _ := json.Marshal(map[string]any{"agent_id": agentID, "node_name": node.Name})
		run := &store.MissionNodeRun{
			MissionID:    mission.ID,
			NodeKey:      node.Key,
			NodeType:     store.NodeTypeSingleAgent,
			Status:       store.NodeRunStatusRunning,
			StaffingPlan: string(staffing),
			Summary:      fmt.Sprintf("已派发 Agent #%d 执行 %s", agentID, nonEmpty(node.Name, node.Key)),
		}
		if err := d.db.CreateMissionNodeRun(run); err != nil {
			return nil, nil, err
		}

		taskType := strings.TrimSpace(node.TaskType)
		if taskType == "" {
			taskType = "mission_analyze"
		}
		promptParts := make([]string, 0, 2)
		if strings.TrimSpace(node.PromptHint) != "" {
			promptParts = append(promptParts, strings.TrimSpace(node.PromptHint))
		}
		if strings.TrimSpace(extraPrompt) != "" {
			promptParts = append(promptParts, strings.TrimSpace(extraPrompt))
		}

		task := &store.Task{
			Event:      fmt.Sprintf("Mission #%d: %s", mission.ID, mission.Title),
			AgentID:    agentID,
			TaskType:   taskType,
			Context:    strings.Join(promptParts, "\n\n"),
			Status:     store.StatusPending,
			Role:       nonEmpty(node.RoleHint, store.RoleAnalyze),
			MissionID:  mission.ID,
			NodeRunID:  run.ID,
			OutputSink: store.OutputSinkMissionDoc,
		}
		if err := d.queue.Enqueue(task); err != nil {
			_ = d.db.UpdateMissionNodeRunStatus(run.ID, store.NodeRunStatusFailed, "", err.Error())
			return nil, nil, fmt.Errorf("enqueue node task: %w", err)
		}
		if err := d.db.UpdateMissionStatus(mission.ID, store.MissionStatusRunning, node.Key); err != nil {
			return nil, nil, err
		}
		return task, nil, nil
	}
}

func (d *Dispatcher) dispatchWorkItemsForNodeRun(
	mission *store.Mission,
	nodeRun *store.MissionNodeRun,
	repoBindings map[string]string,
	nodeDefaultAgentID int64,
	explicit []WorkItemSpec,
) ([]*store.MissionWorkItem, error) {
	projectRepos, _ := d.db.ListProjectRepos(mission.ProjectID)
	allAgents, _ := d.db.ListAgents()

	// 构建共享上下文：PRD + shared_brief
	prdDoc, _ := d.db.GetActiveMissionDocument(mission.ID, "prd")
	briefDoc, _ := d.db.GetActiveMissionDocument(mission.ID, "shared_brief")

	specs := explicit
	if len(specs) == 0 {
		for _, pr := range projectRepos {
			agentID := resolveAgentForRepo(pr, repoBindings, allAgents, nodeDefaultAgentID)
			intent := fmt.Sprintf("实现 Mission #%d（%s）在仓库 %s（%s）中的代码变更并提交 PR",
				mission.ID, mission.Title, pr.RepoFullName, nonEmpty(pr.RoleTag, "repo"))
			specs = append(specs, WorkItemSpec{
				Repo:          pr.RepoFullName,
				VCSProviderID: pr.VCSProviderID,
				AgentID:       agentID,
				Intent:        intent,
			})
		}
	}
	if len(specs) == 0 {
		return nil, nil
	}

	repoMetaByName := make(map[string]store.ProjectRepo, len(projectRepos))
	for _, pr := range projectRepos {
		repoMetaByName[pr.RepoFullName] = pr
	}

	var created []*store.MissionWorkItem
	for _, spec := range specs {
		repo := strings.TrimSpace(spec.Repo)
		if repo == "" {
			continue
		}
		vcsProviderID := spec.VCSProviderID
		if vcsProviderID == 0 {
			if pr, ok := repoMetaByName[repo]; ok {
				vcsProviderID = pr.VCSProviderID
			}
		}
		agentID := spec.AgentID
		if agentID <= 0 {
			pr := repoMetaByName[repo]
			if pr.RepoFullName == "" {
				pr.RepoFullName = repo
			}
			agentID = resolveAgentForRepo(pr, repoBindings, allAgents, nodeDefaultAgentID)
		}
		if agentID <= 0 {
			return nil, fmt.Errorf("no coder agent available for repo %s", repo)
		}

		intent := strings.TrimSpace(spec.Intent)
		if intent == "" {
			intent = fmt.Sprintf("实现 Mission #%d（%s）在 %s 仓库的代码修改并提交 PR", mission.ID, mission.Title, repo)
		}

		wi := &store.MissionWorkItem{
			MissionID:     mission.ID,
			NodeRunID:     nodeRun.ID,
			VCSProviderID: vcsProviderID,
			Repo:          repo,
			Intent:        intent,
			AgentID:       agentID,
			Status:        store.WorkItemStatusPending,
		}
		if err := d.db.CreateMissionWorkItem(wi); err != nil {
			return nil, err
		}

		taskCtx := buildWorkItemTaskContext(mission, wi, prdDoc, briefDoc)
		task := &store.Task{
			Event:      fmt.Sprintf("Mission #%d: %s", mission.ID, mission.Title),
			Repo:       repo,
			IssueID:    0,
			AgentID:    agentID,
			TaskType:   "solve_issue",
			Context:    taskCtx,
			Status:     store.StatusPending,
			Role:       store.RoleCoder,
			MissionID:  mission.ID,
			NodeRunID:  nodeRun.ID,
			WorkItemID: wi.ID,
			OutputSink: store.OutputSinkVCS,
		}
		if err := d.queue.Enqueue(task); err != nil {
			_ = d.db.UpdateMissionWorkItemStatus(wi.ID, store.WorkItemStatusFailed, "", 0, "")
			return nil, fmt.Errorf("enqueue work item task for %s: %w", repo, err)
		}
		_ = d.db.UpdateMissionWorkItemTaskID(wi.ID, task.ID)
		_ = d.db.UpdateMissionWorkItemStatus(wi.ID, store.WorkItemStatusRunning, "", 0, "")
		wi.TaskID = task.ID
		wi.Status = store.WorkItemStatusRunning
		created = append(created, wi)
	}

	return created, nil
}

// handleMissionTaskComplete 在 Executor onComplete 回调中同步推进 Mission 节点与分仓 WorkItem 状态。
func (d *Dispatcher) handleMissionTaskComplete(task *store.Task) {
	if d.db == nil || task == nil || task.MissionID <= 0 {
		return
	}

	// 1. 分仓 WorkItem 任务完成：回填 PR 编号/链接并聚合同一 NodeRun 下的全部子项
	if task.WorkItemID > 0 {
		wi, err := d.db.GetMissionWorkItem(task.WorkItemID)
		if err != nil {
			log.Printf("[WARN] Mission work item %d not found for task %d: %v", task.WorkItemID, task.ID, err)
			return
		}
		prURL := d.buildWorkItemPRURL(wi, task.PRID)
		if err := d.db.UpdateMissionWorkItemStatus(wi.ID, store.WorkItemStatusPROpened, task.BaseBranch, task.PRID, prURL); err != nil {
			log.Printf("[WARN] Update work item %d status failed: %v", wi.ID, err)
		}
		d.reconcileParallelNodeRun(task.MissionID, wi.NodeRunID)
		return
	}

	// 2. Pipeline single_agent 节点任务完成：标记 node_run succeeded 并推进至下一个节点
	if task.NodeRunID > 0 {
		nodeRun, err := d.db.GetMissionNodeRun(task.NodeRunID)
		if err != nil {
			log.Printf("[WARN] Mission node run %d not found for task %d: %v", task.NodeRunID, task.ID, err)
			return
		}
		summary := fmt.Sprintf("Task #%d 执行成功", task.ID)
		if err := d.db.UpdateMissionNodeRunStatus(nodeRun.ID, store.NodeRunStatusSucceeded, summary, ""); err != nil {
			log.Printf("[WARN] Update node run %d status failed: %v", nodeRun.ID, err)
		}
		d.advanceMissionAfterNodeRun(task.MissionID, nodeRun.NodeKey)
	}
}

// handleMissionTaskFailed 在 Executor onFailed 回调中同步标记失败的 WorkItem / NodeRun / Mission。
func (d *Dispatcher) handleMissionTaskFailed(task *store.Task) {
	if d.db == nil || task == nil || task.MissionID <= 0 {
		return
	}

	if task.WorkItemID > 0 {
		wi, err := d.db.GetMissionWorkItem(task.WorkItemID)
		if err != nil {
			log.Printf("[WARN] Mission work item %d not found on failure for task %d: %v", task.WorkItemID, task.ID, err)
			return
		}
		_ = d.db.UpdateMissionWorkItemStatus(wi.ID, store.WorkItemStatusFailed, task.BaseBranch, task.PRID, "")
		d.reconcileParallelNodeRun(task.MissionID, wi.NodeRunID)
		return
	}

	if task.NodeRunID > 0 {
		if m, mErr := d.db.GetMission(task.MissionID); mErr == nil && m != nil && missionStatusSealed(m.Status) {
			return
		}
		nodeRun, err := d.db.GetMissionNodeRun(task.NodeRunID)
		if err != nil {
			return
		}
		_ = d.db.UpdateMissionNodeRunStatus(nodeRun.ID, store.NodeRunStatusFailed, "", task.Error)
		_ = d.db.UpdateMissionStatus(task.MissionID, store.MissionStatusBlocked, nodeRun.NodeKey)
	}
}

func (d *Dispatcher) reconcileParallelNodeRun(missionID, nodeRunID int64) {
	items, err := d.db.ListMissionWorkItemsByNodeRun(nodeRunID)
	if err != nil || len(items) == 0 {
		return
	}

	var failedCount int
	var prRefs []string
	for _, it := range items {
		switch it.Status {
		case store.WorkItemStatusPROpened, store.WorkItemStatusMerged:
			if it.PRNumber > 0 {
				prRefs = append(prRefs, fmt.Sprintf("%s#%d", it.Repo, it.PRNumber))
			} else {
				prRefs = append(prRefs, it.Repo)
			}
		case store.WorkItemStatusFailed:
			failedCount++
		default:
			// 仍有 pending / running 的分仓任务未完成
			return
		}
	}

	nodeRun, err := d.db.GetMissionNodeRun(nodeRunID)
	if err != nil {
		return
	}

	if failedCount > 0 {
		errMsg := fmt.Sprintf("%d/%d 个分仓交付失败", failedCount, len(items))
		_ = d.db.UpdateMissionNodeRunStatus(nodeRunID, store.NodeRunStatusFailed, strings.Join(prRefs, ", "), errMsg)
		if m, mErr := d.db.GetMission(missionID); mErr == nil && m != nil && missionStatusSealed(m.Status) {
			return
		}
		_ = d.db.UpdateMissionStatus(missionID, store.MissionStatusBlocked, nodeRun.NodeKey)
		return
	}

	summary := fmt.Sprintf("全部分仓交付完成：%s", strings.Join(prRefs, ", "))
	_ = d.db.UpdateMissionNodeRunStatus(nodeRunID, store.NodeRunStatusSucceeded, summary, "")
	d.advanceMissionAfterNodeRun(missionID, nodeRun.NodeKey)
}

func (d *Dispatcher) advanceMissionAfterNodeRun(missionID int64, completedNodeKey string) {
	mission, err := d.db.GetMission(missionID)
	if err != nil {
		return
	}
	// 后到的节点结果不能把已完成 / 已取消的 Mission 重新推进（例如刷回 waiting_approval）。
	if missionStatusSealed(mission.Status) {
		return
	}
	snap, _ := parseTeamSnapshot(mission.TeamSnapshot)
	if snap == nil {
		// 无快照但走到了这里（例如手工派发分仓开发完成）→ 置 completed 并触发记忆整理
		_ = d.db.UpdateMissionStatus(missionID, store.MissionStatusCompleted, "done")
		d.TriggerAsyncMemoryConsolidation(missionID)
		return
	}

	idx := findNodeIndex(snap.Nodes, completedNodeKey)
	if idx < 0 || idx+1 >= len(snap.Nodes) {
		_ = d.db.UpdateMissionStatus(missionID, store.MissionStatusCompleted, "done")
		d.TriggerAsyncMemoryConsolidation(missionID)
		return
	}

	if _, _, err := d.startPipelineNode(mission, snap, idx+1, 0, "", nil); err != nil {
		log.Printf("[ERROR] Failed to advance mission %d after node %s: %v", missionID, completedNodeKey, err)
		_ = d.db.UpdateMissionStatus(missionID, store.MissionStatusBlocked, snap.Nodes[idx+1].Key)
	}
}

func (d *Dispatcher) buildWorkItemPRURL(wi *store.MissionWorkItem, prNumber int) string {
	if prNumber <= 0 || wi == nil || wi.Repo == "" {
		return ""
	}
	baseURL := ""
	if wi.VCSProviderID > 0 && d.db != nil {
		if vp, err := d.db.GetVCSProvider(wi.VCSProviderID); err == nil && vp != nil {
			baseURL = vp.BaseURL
		}
	}
	if baseURL == "" {
		if cfg := d.giteaCfg.Load(); cfg != nil {
			baseURL = cfg.URL
		}
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/%s/pulls/%d", baseURL, wi.Repo, prNumber)
}

func (d *Dispatcher) resolveAgentByRole(role string) int64 {
	if d.db == nil {
		return 0
	}
	agents, err := d.db.ListAgents()
	if err != nil || len(agents) == 0 {
		return 0
	}
	for _, a := range agents {
		if a.Status == "active" && a.Role == role {
			return a.ID
		}
	}
	for _, a := range agents {
		if a.Status == "active" {
			return a.ID
		}
	}
	return agents[0].ID
}

// resolveAgentForRepo 根据 project_teams.repo_bindings 映射与 Agent 角色解析目标仓的研发 Agent。
// 兼容两种绑定写法：
//   - {"acme/be-api": "3"} 或 {"acme/be-api": "be-coder"}（仓库 → Agent）
//   - {"be-coder": "acme/be-api"} 或 {"backend": "be-api"}（Agent/角色 → 仓库）
func resolveAgentForRepo(repo store.ProjectRepo, bindings map[string]string, agents []*store.Agent, nodeDefaultAgentID int64) int64 {
	matchAgentRef := func(ref string) int64 {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return 0
		}
		if id, err := strconv.ParseInt(ref, 10, 64); err == nil && id > 0 {
			for _, a := range agents {
				if a.ID == id {
					return a.ID
				}
			}
			return id
		}
		for _, a := range agents {
			if strings.EqualFold(a.Name, ref) || strings.EqualFold(a.GiteaUsername, ref) {
				return a.ID
			}
		}
		return 0
	}

	repoShort := repo.RepoFullName
	if idx := strings.LastIndex(repoShort, "/"); idx >= 0 {
		repoShort = repoShort[idx+1:]
	}

	// 1. 直接以 repo full name / short name / role_tag 为键查找 Agent
	for _, key := range []string{repo.RepoFullName, repoShort, repo.RoleTag} {
		if key == "" {
			continue
		}
		if val, ok := bindings[key]; ok {
			if id := matchAgentRef(val); id > 0 {
				return id
			}
		}
	}

	// 2. 反向查找：{"fe-coder": "acme/fe-app"} 或 {"fe-coder": "fe-app"}
	for k, v := range bindings {
		v = strings.TrimSpace(v)
		if v == repo.RepoFullName || (repoShort != "" && v == repoShort) || strings.HasSuffix(repo.RepoFullName, "/"+v) {
			if id := matchAgentRef(k); id > 0 {
				return id
			}
		}
	}

	if nodeDefaultAgentID > 0 {
		return nodeDefaultAgentID
	}

	// 3. 回落到具有该仓库权限的 active coder Agent
	for _, a := range agents {
		if a.Status != "active" || a.Role != store.RoleCoder {
			continue
		}
		if len(a.Repos) == 0 {
			return a.ID
		}
		for _, r := range a.Repos {
			if r == repo.RepoFullName {
				return a.ID
			}
		}
	}
	for _, a := range agents {
		if a.Status == "active" && a.Role == store.RoleCoder {
			return a.ID
		}
	}
	for _, a := range agents {
		if a.Status == "active" {
			return a.ID
		}
	}
	return 0
}

func buildWorkItemTaskContext(mission *store.Mission, wi *store.MissionWorkItem, prdDoc, briefDoc *store.MissionDocument) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# Mission #%d: %s\n\n", mission.ID, mission.Title))
	sb.WriteString(fmt.Sprintf("## 目标仓库与交付意图\n- 仓库：`%s`\n- 交付目标：%s\n\n", wi.Repo, wi.Intent))
	if prdDoc != nil && strings.TrimSpace(prdDoc.ContentMD) != "" {
		sb.WriteString("## 需求文档 (PRD)\n")
		sb.WriteString(truncateText(prdDoc.ContentMD, 6000))
		sb.WriteString("\n\n")
	}
	if briefDoc != nil && strings.TrimSpace(briefDoc.ContentMD) != "" {
		sb.WriteString("## 跨仓架构与接口契约（shared_brief）\n")
		sb.WriteString(truncateText(briefDoc.ContentMD, 6000))
		sb.WriteString("\n\n")
	}
	sb.WriteString("请在当前仓库中完成上述改动、运行必要校验并提交清晰的代码变更与 PR 说明。")
	return sb.String()
}

func findNodeIndex(nodes []store.WorkflowNode, key string) int {
	for i, n := range nodes {
		if n.Key == key {
			return i
		}
	}
	return -1
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func truncateText(s string, maxChars int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxChars {
		return string(r)
	}
	return string(r[:maxChars]) + "\n...(truncated)"
}
