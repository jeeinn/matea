package dispatcher

import (
	"fmt"
	"strings"

	"github.com/jeeinn/matea/internal/store"
)

// MissionDocSink 将无外部 Gitea Issue 的 Mission 任务结果写回 mission_documents
// 版本化文档库，并同步推进 Mission 状态（供 Dash 卡片实时展示）。
// 若 Mission 已是 completed 或 canceled，只追加文档版本，不再把状态刷回 waiting_approval。
type MissionDocSink struct {
	db *store.DB
}

var _ OutputSink = (*MissionDocSink)(nil)

// NewMissionDocSink 构造 MissionDocSink。
func NewMissionDocSink(db *store.DB) *MissionDocSink {
	return &MissionDocSink{db: db}
}

func (s *MissionDocSink) Name() string {
	return store.OutputSinkMissionDoc
}

func (s *MissionDocSink) WriteResult(task *store.Task) error {
	if s.db == nil {
		return fmt.Errorf("mission doc sink: nil db")
	}
	if task == nil || task.MissionID <= 0 {
		return fmt.Errorf("mission doc sink: missing mission_id")
	}
	if strings.TrimSpace(task.Result) == "" {
		return fmt.Errorf("mission doc sink: empty result")
	}

	docKey := "shared_brief"
	docType := store.DocTypeArchitecture
	title := "跨仓分析与技术方案"
	if task.TaskType != "" && task.TaskType != "mission_analyze" {
		docKey = task.TaskType
		title = fmt.Sprintf("任务产出（%s）", task.TaskType)
	}
	// P1 Pipeline 节点：按固化快照中的 output_doc / 节点名称写回文档
	if task.NodeRunID > 0 {
		if nr, err := s.db.GetMissionNodeRun(task.NodeRunID); err == nil && nr != nil {
			if m, mErr := s.db.GetMission(task.MissionID); mErr == nil && m != nil {
				if snap, sErr := parseTeamSnapshot(m.TeamSnapshot); sErr == nil && snap != nil {
					if idx := findNodeIndex(snap.Nodes, nr.NodeKey); idx >= 0 {
						node := snap.Nodes[idx]
						if strings.TrimSpace(node.OutputDoc) != "" {
							docKey = strings.TrimSpace(node.OutputDoc)
						}
						if strings.TrimSpace(node.Name) != "" {
							title = strings.TrimSpace(node.Name)
						}
					}
				}
			}
		}
	}

	doc := &store.MissionDocument{
		MissionID:  task.MissionID,
		DocKey:     docKey,
		DocType:    docType,
		Title:      title,
		ContentMD:  task.Result,
		AuthorType: "agent",
		AuthorID:   task.AgentID,
		NodeRunID:  task.NodeRunID,
	}
	if err := s.db.SaveMissionDocument(doc); err != nil {
		return fmt.Errorf("save mission document: %w", err)
	}
	// P0 自由模式（NodeRunID == 0）：直接推入待人类审阅状态；
	// P1 Pipeline 模式（NodeRunID > 0）：由 Executor onComplete → Dispatcher 推进至下一个流程节点。
	// 已完成 / 已取消的 Mission 只保留新文档版本，避免后到的任务结果把状态刷回 waiting_approval。
	if task.NodeRunID == 0 && !s.missionSealed(task.MissionID) {
		if err := s.db.UpdateMissionStatus(task.MissionID, store.MissionStatusWaitingApproval, "review_brief"); err != nil {
			return fmt.Errorf("advance mission status: %w", err)
		}
	}
	return nil
}

func (s *MissionDocSink) missionSealed(missionID int64) bool {
	if s.db == nil || missionID <= 0 {
		return false
	}
	mission, err := s.db.GetMission(missionID)
	if err != nil || mission == nil {
		return false
	}
	return missionStatusSealed(mission.Status)
}

func (s *MissionDocSink) WriteFailure(task *store.Task, taskErr error) error {
	if s.db == nil || task == nil || task.MissionID <= 0 || s.missionSealed(task.MissionID) {
		return nil
	}
	return s.db.UpdateMissionStatus(task.MissionID, store.MissionStatusBlocked, "analyze_failed")
}

func (s *MissionDocSink) WritePartialFailure(task *store.Task, wbErr error) error {
	if s.db == nil || task == nil || task.MissionID <= 0 || s.missionSealed(task.MissionID) {
		return nil
	}
	return s.db.UpdateMissionStatus(task.MissionID, store.MissionStatusBlocked, "writeback_failed")
}

// EnqueueMissionAnalyze 将指定 Mission 的跨仓只读分析任务入队执行，
// 同步把 Mission 状态推进至 running / analyze。
func (d *Dispatcher) EnqueueMissionAnalyze(missionID, agentID int64, extraPrompt string, force bool) (*store.Task, error) {
	if d.db == nil || d.queue == nil {
		return nil, fmt.Errorf("dispatcher not initialized")
	}
	mission, err := d.db.GetMission(missionID)
	if err != nil {
		return nil, fmt.Errorf("load mission: %w", err)
	}
	if err := guardMissionStart(mission.Status, force); err != nil {
		return nil, err
	}
	if _, err := d.db.GetAgent(agentID); err != nil {
		return nil, fmt.Errorf("load agent %d: %w", agentID, err)
	}

	task := &store.Task{
		Event:      "mission_analyze",
		Repo:       "",
		IssueID:    0,
		AgentID:    agentID,
		TaskType:   "mission_analyze",
		Context:    strings.TrimSpace(extraPrompt),
		Status:     store.StatusPending,
		Role:       store.RoleAnalyze,
		MissionID:  mission.ID,
		OutputSink: store.OutputSinkMissionDoc,
	}
	if err := d.queue.Enqueue(task); err != nil {
		return nil, fmt.Errorf("enqueue mission analyze task: %w", err)
	}
	if err := d.db.UpdateMissionStatus(mission.ID, store.MissionStatusRunning, "analyze"); err != nil {
		return nil, fmt.Errorf("update mission status: %w", err)
	}
	return task, nil
}
