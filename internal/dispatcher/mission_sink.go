package dispatcher

import (
	"fmt"
	"strings"

	"github.com/jeeinn/matea/internal/store"
)

// MissionDocSink 将无外部 Gitea Issue 的 Mission 任务结果写回 mission_documents
// 版本化文档库，并同步推进 Mission 状态（供 Dash 卡片实时展示）。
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
	// 分析结论落库后，将 Mission 推入待人类在 Dash 审阅确认状态。
	if err := s.db.UpdateMissionStatus(task.MissionID, store.MissionStatusWaitingApproval, "review_brief"); err != nil {
		return fmt.Errorf("advance mission status: %w", err)
	}
	return nil
}

func (s *MissionDocSink) WriteFailure(task *store.Task, taskErr error) error {
	if s.db == nil || task == nil || task.MissionID <= 0 {
		return nil
	}
	return s.db.UpdateMissionStatus(task.MissionID, store.MissionStatusBlocked, "analyze_failed")
}

func (s *MissionDocSink) WritePartialFailure(task *store.Task, wbErr error) error {
	if s.db == nil || task == nil || task.MissionID <= 0 {
		return nil
	}
	return s.db.UpdateMissionStatus(task.MissionID, store.MissionStatusBlocked, "writeback_failed")
}

// EnqueueMissionAnalyze 将指定 Mission 的跨仓只读分析任务入队执行，
// 同步把 Mission 状态推进至 running / analyze。
func (d *Dispatcher) EnqueueMissionAnalyze(missionID, agentID int64, extraPrompt string) (*store.Task, error) {
	if d.db == nil || d.queue == nil {
		return nil, fmt.Errorf("dispatcher not initialized")
	}
	mission, err := d.db.GetMission(missionID)
	if err != nil {
		return nil, fmt.Errorf("load mission: %w", err)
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
