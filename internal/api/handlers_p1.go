package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jeeinn/matea/internal/dispatcher"
	"github.com/jeeinn/matea/internal/store"
)

// teamPresetView 描述内置 Team 流程预设，供前端一键生成。
type teamPresetView struct {
	Key          string             `json:"key"`
	Name         string             `json:"name"`
	Category     string             `json:"category"`
	Mode         string             `json:"mode"`
	Description  string             `json:"description"`
	WorkflowSpec store.WorkflowSpec `json:"workflow_spec"`
}

func builtinTeamPresets() []teamPresetView {
	return []teamPresetView{
		{
			Key:          "standard_rd",
			Name:         "标准研发流",
			Category:     store.TeamCategoryRDPipeline,
			Mode:         store.TeamModeWorkflow,
			Description:  "架构与影响分析 → 契约审批门禁 → 分仓并行开发提 PR → 自动记忆沉淀",
			WorkflowSpec: store.DefaultStandardRDWorkflowSpec(),
		},
		{
			Key:         "fast_bugfix",
			Name:        "轻量快修流",
			Category:    store.TeamCategoryBugfix,
			Mode:        store.TeamModeWorkflow,
			Description: "根因分析 → 直接分仓并行修复提 PR",
			WorkflowSpec: store.WorkflowSpec{
				Nodes: []store.WorkflowNode{
					{
						Key:        "root_cause",
						Name:       "根因定位与影响评估",
						Type:       store.NodeTypeSingleAgent,
						RoleHint:   store.RoleAnalyze,
						TaskType:   "mission_analyze",
						OutputDoc:  "shared_brief",
						PromptHint: "定位根因、列出受影响文件与最小修复方案。",
					},
					{
						Key:        "fix_pr",
						Name:       "分仓修复提 PR",
						Type:       store.NodeTypeParallelWorkItems,
						RoleHint:   store.RoleCoder,
						TaskType:   "solve_issue",
						PromptHint: "完成最小修复并补充回归单测后提交 PR。",
					},
				},
			},
		},
	}
}

func (h *Handler) listTeamPresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, builtinTeamPresets())
}

// normalizeJSONText 兼容前端直接传 JSON 字符串或对象/数组，统一落库为合法 JSON 字符串。
func normalizeJSONText(raw json.RawMessage, fallback string) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return fallback
	}
	// 如果本身是 JSON 字符串（例如 "{\"nodes\":[]}"），先解包一层再校验
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			s = strings.TrimSpace(s)
			if s == "" {
				return fallback
			}
			return s
		}
	}
	return trimmed
}

// --- Teams CRUD ---

func (h *Handler) listTeams(w http.ResponseWriter, r *http.Request) {
	teams, err := h.db.ListTeams()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if teams == nil {
		teams = []*store.Team{}
	}
	writeJSON(w, http.StatusOK, teams)
}

func (h *Handler) getTeam(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid team id")
		return
	}
	team, err := h.db.GetTeam(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, team)
}

func (h *Handler) createTeam(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Preset       string          `json:"preset"`
		Name         string          `json:"name"`
		Category     string          `json:"category"`
		Mode         string          `json:"mode"`
		Description  string          `json:"description"`
		WorkflowSpec json.RawMessage `json:"workflow_spec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	team := &store.Team{
		Name:        strings.TrimSpace(req.Name),
		Category:    strings.TrimSpace(req.Category),
		Mode:        strings.TrimSpace(req.Mode),
		Description: req.Description,
	}

	// 支持按内置 preset 一键生成
	if presetKey := strings.TrimSpace(req.Preset); presetKey != "" {
		for _, p := range builtinTeamPresets() {
			if p.Key == presetKey {
				if team.Name == "" {
					team.Name = p.Name
				}
				if team.Category == "" {
					team.Category = p.Category
				}
				if team.Mode == "" {
					team.Mode = p.Mode
				}
				if team.Description == "" {
					team.Description = p.Description
				}
				if len(req.WorkflowSpec) == 0 {
					specBytes, _ := json.Marshal(p.WorkflowSpec)
					team.WorkflowSpec = string(specBytes)
				}
				break
			}
		}
	}

	if team.WorkflowSpec == "" {
		team.WorkflowSpec = normalizeJSONText(req.WorkflowSpec, "{}")
	}

	if err := h.db.CreateTeam(team); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, team)
}

func (h *Handler) updateTeam(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid team id")
		return
	}
	existing, err := h.db.GetTeam(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	var req struct {
		Name         string          `json:"name"`
		Category     string          `json:"category"`
		Mode         string          `json:"mode"`
		Description  string          `json:"description"`
		WorkflowSpec json.RawMessage `json:"workflow_spec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		existing.Name = strings.TrimSpace(req.Name)
	}
	if strings.TrimSpace(req.Category) != "" {
		existing.Category = strings.TrimSpace(req.Category)
	}
	if strings.TrimSpace(req.Mode) != "" {
		existing.Mode = strings.TrimSpace(req.Mode)
	}
	existing.Description = req.Description
	if len(req.WorkflowSpec) > 0 {
		existing.WorkflowSpec = normalizeJSONText(req.WorkflowSpec, existing.WorkflowSpec)
	}

	if err := h.db.UpdateTeam(existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, existing)
}

func (h *Handler) deleteTeam(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid team id")
		return
	}
	if err := h.db.DeleteTeam(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// --- Project <-> Team Bindings ---

func (h *Handler) listProjectTeams(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	details, err := h.db.ListProjectTeamsWithDetails(projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if details == nil {
		details = []store.ProjectTeamDetail{}
	}
	writeJSON(w, http.StatusOK, details)
}

func (h *Handler) setProjectTeams(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	if _, err := h.db.GetProject(projectID); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}

	var req struct {
		Teams []struct {
			TeamID         int64           `json:"team_id"`
			IsDefault      bool            `json:"is_default"`
			RepoBindings   json.RawMessage `json:"repo_bindings"`
			PolicyOverride json.RawMessage `json:"policy_override"`
		} `json:"teams"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	bindings := make([]store.ProjectTeamBinding, 0, len(req.Teams))
	for _, item := range req.Teams {
		bindings = append(bindings, store.ProjectTeamBinding{
			ProjectID:      projectID,
			TeamID:         item.TeamID,
			IsDefault:      item.IsDefault,
			RepoBindings:   normalizeJSONText(item.RepoBindings, "{}"),
			PolicyOverride: normalizeJSONText(item.PolicyOverride, "{}"),
		})
	}
	if err := h.db.SetProjectTeams(projectID, bindings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	details, err := h.db.ListProjectTeamsWithDetails(projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if details == nil {
		details = []store.ProjectTeamDetail{}
	}
	writeJSON(w, http.StatusOK, details)
}

// --- Mission Work Items Dispatch & Manual Consolidation ---

func (h *Handler) dispatchMissionWorkItems(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid mission id")
		return
	}
	if h.missionCtrl == nil {
		writeError(w, http.StatusServiceUnavailable, "mission controller not wired")
		return
	}
	var req struct {
		WorkItems []dispatcher.WorkItemSpec `json:"work_items"`
		Force     bool                      `json:"force"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	items, err := h.missionCtrl.DispatchMissionWorkItems(id, req.WorkItems, req.Force)
	if err != nil {
		writeMissionCtrlError(w, err)
		return
	}
	if items == nil {
		items = []*store.MissionWorkItem{}
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":     "dispatched",
		"work_items": items,
	})
}

func (h *Handler) triggerMissionConsolidation(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid mission id")
		return
	}
	if h.missionCtrl == nil {
		writeError(w, http.StatusServiceUnavailable, "mission controller not wired")
		return
	}
	run, err := h.missionCtrl.ConsolidateMissionMemories(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

// --- Project Memory Consolidation Review ---

func (h *Handler) listProjectMemoryConsolidations(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	runs, err := h.db.ListMemoryConsolidationRuns(projectID, status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if runs == nil {
		runs = []*store.MemoryConsolidationRun{}
	}
	writeJSON(w, http.StatusOK, runs)
}

func (h *Handler) approveProjectMemoryConsolidation(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	runID, err := parseID(r, "runId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid consolidation run id")
		return
	}
	if h.missionCtrl == nil {
		writeError(w, http.StatusServiceUnavailable, "mission controller not wired")
		return
	}
	existing, err := h.db.GetMemoryConsolidationRun(runID)
	if err != nil || existing.ProjectID != projectID {
		writeError(w, http.StatusNotFound, "consolidation run not found")
		return
	}
	var reviewerID int64
	if claims, ok := ClaimsFromContext(r.Context()); ok && claims != nil {
		reviewerID = claims.UserID
	}
	updated, err := h.missionCtrl.ApproveMemoryConsolidation(runID, reviewerID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *Handler) rejectProjectMemoryConsolidation(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	runID, err := parseID(r, "runId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid consolidation run id")
		return
	}
	if h.missionCtrl == nil {
		writeError(w, http.StatusServiceUnavailable, "mission controller not wired")
		return
	}
	existing, err := h.db.GetMemoryConsolidationRun(runID)
	if err != nil || existing.ProjectID != projectID {
		writeError(w, http.StatusNotFound, "consolidation run not found")
		return
	}
	var reviewerID int64
	if claims, ok := ClaimsFromContext(r.Context()); ok && claims != nil {
		reviewerID = claims.UserID
	}
	updated, err := h.missionCtrl.RejectMemoryConsolidation(runID, reviewerID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}
