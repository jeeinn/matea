package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jeeinn/matea/internal/dispatcher"
	"github.com/jeeinn/matea/internal/store"
)

// MissionController 定义工作台触发跨仓 Mission 执行、研发流推进与记忆整理所需的窄接口，由 dispatcher.Dispatcher 实现。
type MissionController interface {
	EnqueueMissionAnalyze(missionID, agentID int64, extraPrompt string, force bool) (*store.Task, error)
	StartMission(missionID, overrideAgentID int64, extraPrompt string, force bool) (*store.Mission, *store.Task, error)
	ApproveMissionNode(missionID int64, workItems []dispatcher.WorkItemSpec, force bool) (*store.Mission, []*store.MissionWorkItem, error)
	DispatchMissionWorkItems(missionID int64, workItems []dispatcher.WorkItemSpec, force bool) ([]*store.MissionWorkItem, error)
	ResetMission(missionID int64) (*store.Mission, error)
	ConsolidateMissionMemories(ctx context.Context, missionID int64) (*store.MemoryConsolidationRun, error)
	ApproveMemoryConsolidation(runID, reviewerID int64) (*store.MemoryConsolidationRun, error)
	RejectMemoryConsolidation(runID, reviewerID int64) (*store.MemoryConsolidationRun, error)
}

func writeMissionCtrlError(w http.ResponseWriter, err error) {
	if dispatcher.IsMissionConflict(err) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

// --- VCS Providers ---

func (h *Handler) listVCSProviders(w http.ResponseWriter, r *http.Request) {
	list, err := h.db.ListVCSProviders()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []*store.VCSProviderRecord{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) createVCSProvider(w http.ResponseWriter, r *http.Request) {
	var req store.VCSProviderRecord
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if err := h.db.CreateVCSProvider(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (h *Handler) deleteVCSProvider(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid provider id")
		return
	}
	if err := h.db.DeleteVCSProvider(id); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// --- Projects & Project Repos ---

type projectView struct {
	*store.Project
	Repos []store.ProjectRepo `json:"repos"`
}

func (h *Handler) listProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := h.db.ListProjects()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	views := make([]projectView, 0, len(projects))
	for _, p := range projects {
		repos, err := h.db.ListProjectRepos(p.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if repos == nil {
			repos = []store.ProjectRepo{}
		}
		views = append(views, projectView{Project: p, Repos: repos})
	}
	writeJSON(w, http.StatusOK, views)
}

func (h *Handler) createProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name              string              `json:"name"`
		Slug              string              `json:"slug"`
		Kind              string              `json:"kind"`
		Description       string              `json:"description"`
		RepoLinks         string              `json:"repo_links"`
		SpecArchiveConfig string              `json:"spec_archive_config"`
		DefaultPolicy     string              `json:"default_policy"`
		Repos             []store.ProjectRepo `json:"repos"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	p := &store.Project{
		Name:              strings.TrimSpace(req.Name),
		Slug:              strings.TrimSpace(req.Slug),
		Kind:              req.Kind,
		Description:       req.Description,
		RepoLinks:         req.RepoLinks,
		SpecArchiveConfig: req.SpecArchiveConfig,
		DefaultPolicy:     req.DefaultPolicy,
	}
	if err := h.db.CreateProject(p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Repos) > 0 {
		if err := h.db.SetProjectRepos(p.ID, req.Repos); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	repos, _ := h.db.ListProjectRepos(p.ID)
	if repos == nil {
		repos = []store.ProjectRepo{}
	}
	writeJSON(w, http.StatusCreated, projectView{Project: p, Repos: repos})
}

func (h *Handler) getProject(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	p, err := h.db.GetProject(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	repos, err := h.db.ListProjectRepos(p.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if repos == nil {
		repos = []store.ProjectRepo{}
	}
	writeJSON(w, http.StatusOK, projectView{Project: p, Repos: repos})
}

func (h *Handler) updateProject(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	existing, err := h.db.GetProject(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	var req store.Project
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if req.Name != "" {
		existing.Name = req.Name
	}
	if req.Kind != "" {
		existing.Kind = req.Kind
	}
	existing.Description = req.Description
	if req.RepoLinks != "" {
		existing.RepoLinks = req.RepoLinks
	}
	if req.SpecArchiveConfig != "" {
		existing.SpecArchiveConfig = req.SpecArchiveConfig
	}
	if req.DefaultPolicy != "" {
		existing.DefaultPolicy = req.DefaultPolicy
	}
	if err := h.db.UpdateProject(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, existing)
}

func (h *Handler) deleteProject(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	if err := h.db.DeleteProject(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Handler) setProjectRepos(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var req struct {
		Repos []store.ProjectRepo `json:"repos"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if err := h.db.SetProjectRepos(id, req.Repos); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	repos, err := h.db.ListProjectRepos(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if repos == nil {
		repos = []store.ProjectRepo{}
	}
	writeJSON(w, http.StatusOK, repos)
}

// --- Project Shared Memory (L3 Wiki) ---

func (h *Handler) listProjectMemories(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	tier := strings.TrimSpace(r.URL.Query().Get("tier"))
	includeStale := r.URL.Query().Get("include_stale") == "true"
	list, err := h.db.ListActiveProjectMemories(projectID, tier, includeStale)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []*store.ProjectMemory{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) upsertProjectMemory(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	var req struct {
		PageKey             string   `json:"page_key"`
		Tier                string   `json:"tier"`
		Title               string   `json:"title"`
		Summary             string   `json:"summary"`
		ContentMD           string   `json:"content_md"`
		Tags                []string `json:"tags"`
		SourceRefs          []string `json:"source_refs"`
		SourceMissionID     int64    `json:"source_mission_id"`
		Confidence          float64  `json:"confidence"`
		Pinned              bool     `json:"pinned"`
		AllowOverridePinned bool     `json:"allow_override_pinned"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	mem := &store.ProjectMemory{
		ProjectID:       projectID,
		PageKey:         strings.TrimSpace(req.PageKey),
		Tier:            strings.TrimSpace(req.Tier),
		Title:           strings.TrimSpace(req.Title),
		Summary:         req.Summary,
		ContentMD:       req.ContentMD,
		Tags:            req.Tags,
		SourceRefs:      req.SourceRefs,
		SourceMissionID: req.SourceMissionID,
		Confidence:      req.Confidence,
		Pinned:          req.Pinned,
	}
	if mem.Confidence <= 0 {
		mem.Confidence = store.MemoryConfirmedConfidence
	}
	// API 由人类工作台调用，默认 isHuman=true；若要覆盖已置顶条目需显式传 allow_override_pinned=true
	if err := h.db.UpsertProjectMemory(mem, true, req.AllowOverridePinned); err != nil {
		if errors.Is(err, store.ErrPinnedMemoryProtected) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, mem)
}

func (h *Handler) searchProjectMemories(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	hits, err := h.db.SearchProjectMemories(projectID, store.ProjectMemorySearchOptions{
		Query:        r.URL.Query().Get("q"),
		Tier:         strings.TrimSpace(r.URL.Query().Get("tier")),
		IncludeStale: r.URL.Query().Get("include_stale") == "true",
		Limit:        limit,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if hits == nil {
		hits = []store.ProjectMemoryHit{}
	}
	writeJSON(w, http.StatusOK, hits)
}

func (h *Handler) getProjectMemoryHistory(w http.ResponseWriter, r *http.Request) {
	projectID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	pageKey := strings.TrimSpace(r.URL.Query().Get("page_key"))
	if pageKey == "" {
		writeError(w, http.StatusBadRequest, "page_key query parameter is required")
		return
	}
	history, err := h.db.GetProjectMemoryHistory(projectID, pageKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if history == nil {
		history = []*store.ProjectMemory{}
	}
	writeJSON(w, http.StatusOK, history)
}

func (h *Handler) confirmProjectMemory(w http.ResponseWriter, r *http.Request) {
	memID, err := parseID(r, "memId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid memory id")
		return
	}
	var req struct {
		Pin bool `json:"pin"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := h.db.ConfirmProjectMemory(memID, req.Pin); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "confirmed"})
}

func (h *Handler) updateProjectMemoryStatus(w http.ResponseWriter, r *http.Request) {
	memID, err := parseID(r, "memId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid memory id")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Status == "" {
		writeError(w, http.StatusBadRequest, "status is required")
		return
	}
	switch req.Status {
	case store.MemoryStatusActive, store.MemoryStatusStale, store.MemoryStatusArchived:
	default:
		writeError(w, http.StatusBadRequest, "invalid status: expected active, stale, or archived")
		return
	}
	if err := h.db.MarkProjectMemoryStatus(memID, req.Status); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": req.Status})
}

// --- Missions & Documents ---

type missionCardView struct {
	*store.Mission
	ProjectName   string `json:"project_name"`
	ProjectKind   string `json:"project_kind"`
	TeamName      string `json:"team_name,omitempty"`
	RepoCount     int    `json:"repo_count"`
	DocCount      int    `json:"doc_count"`
	WorkItemCount int    `json:"work_item_count"`
}

func (h *Handler) listMissions(w http.ResponseWriter, r *http.Request) {
	var projectID int64
	if raw := strings.TrimSpace(r.URL.Query().Get("project_id")); raw != "" {
		projectID, _ = strconv.ParseInt(raw, 10, 64)
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	missions, err := h.db.ListMissions(projectID, status, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	projCache := make(map[int64]*store.Project)
	teamCache := make(map[int64]*store.Team)
	repoCountCache := make(map[int64]int)
	cards := make([]missionCardView, 0, len(missions))
	for _, m := range missions {
		proj, ok := projCache[m.ProjectID]
		if !ok {
			proj, _ = h.db.GetProject(m.ProjectID)
			projCache[m.ProjectID] = proj
			if repos, err := h.db.ListProjectRepos(m.ProjectID); err == nil {
				repoCountCache[m.ProjectID] = len(repos)
			}
		}
		docs, _ := h.db.ListActiveMissionDocuments(m.ID)
		workItems, _ := h.db.ListMissionWorkItems(m.ID)
		card := missionCardView{
			Mission:       m,
			RepoCount:     repoCountCache[m.ProjectID],
			DocCount:      len(docs),
			WorkItemCount: len(workItems),
		}
		if proj != nil {
			card.ProjectName = proj.Name
			card.ProjectKind = proj.Kind
		}
		if m.TeamID > 0 {
			team, ok := teamCache[m.TeamID]
			if !ok {
				team, _ = h.db.GetTeam(m.TeamID)
				teamCache[m.TeamID] = team
			}
			if team != nil {
				card.TeamName = team.Name
			}
		}
		cards = append(cards, card)
	}
	writeJSON(w, http.StatusOK, cards)
}

func (h *Handler) createMission(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title          string `json:"title"`
		ProjectID      int64  `json:"project_id"`
		TeamID         int64  `json:"team_id"`
		Difficulty     string `json:"difficulty"`
		ExternalAnchor string `json:"external_anchor"`
		PRDTitle       string `json:"prd_title"`
		PRDContent     string `json:"prd_content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	m := &store.Mission{
		Title:          strings.TrimSpace(req.Title),
		ProjectID:      req.ProjectID,
		TeamID:         req.TeamID,
		Status:         store.MissionStatusDraft,
		Difficulty:     strings.TrimSpace(req.Difficulty),
		ExternalAnchor: strings.TrimSpace(req.ExternalAnchor),
	}
	if err := h.db.CreateMission(m); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.PRDContent) != "" {
		prdTitle := strings.TrimSpace(req.PRDTitle)
		if prdTitle == "" {
			prdTitle = m.Title + " - PRD"
		}
		_ = h.db.SaveMissionDocument(&store.MissionDocument{
			MissionID:  m.ID,
			DocKey:     "prd",
			DocType:    store.DocTypePRD,
			Title:      prdTitle,
			ContentMD:  req.PRDContent,
			AuthorType: "human",
		})
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) getMission(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid mission id")
		return
	}
	m, err := h.db.GetMission(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	proj, _ := h.db.GetProject(m.ProjectID)
	repos, _ := h.db.ListProjectRepos(m.ProjectID)
	docs, _ := h.db.ListActiveMissionDocuments(m.ID)
	tasks, _ := h.db.ListTasksByMissionID(m.ID)
	nodeRuns, _ := h.db.ListMissionNodeRuns(m.ID)
	workItems, _ := h.db.ListMissionWorkItems(m.ID)
	consolidations, _ := h.db.ListMemoryConsolidationRunsByMission(m.ID)
	if repos == nil {
		repos = []store.ProjectRepo{}
	}
	if docs == nil {
		docs = []*store.MissionDocument{}
	}
	if tasks == nil {
		tasks = []*store.Task{}
	}
	if nodeRuns == nil {
		nodeRuns = []*store.MissionNodeRun{}
	}
	if workItems == nil {
		workItems = []*store.MissionWorkItem{}
	}
	if consolidations == nil {
		consolidations = []*store.MemoryConsolidationRun{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mission":        m,
		"project":        proj,
		"repos":          repos,
		"documents":      docs,
		"tasks":          tasks,
		"node_runs":      nodeRuns,
		"work_items":     workItems,
		"consolidations": consolidations,
	})
}

func (h *Handler) startMission(w http.ResponseWriter, r *http.Request) {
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
		AgentID     int64  `json:"agent_id"`
		ExtraPrompt string `json:"extra_prompt"`
		Force       bool   `json:"force"`
	}
	// Team Pipeline 模式允许空 body 启动（节点已内置 Agent / Role），自由模式若无 agent_id 则由 StartMission 报错。
	_ = json.NewDecoder(r.Body).Decode(&req)

	mission, task, err := h.missionCtrl.StartMission(id, req.AgentID, req.ExtraPrompt, req.Force)
	if err != nil {
		writeMissionCtrlError(w, err)
		return
	}
	status := store.MissionStatusRunning
	if mission != nil && mission.Status != "" {
		status = mission.Status
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":  status,
		"mission": mission,
		"task":    task,
	})
}

func (h *Handler) approveMission(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid mission id")
		return
	}
	var req struct {
		Status    string                    `json:"status"`
		NodeKey   string                    `json:"current_node_key"`
		WorkItems []dispatcher.WorkItemSpec `json:"work_items"`
		Force     bool                      `json:"force"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	// 若调用方显式指定取消/阻塞等非审批放行状态，直接更新 Mission 状态
	explicitStatus := strings.TrimSpace(req.Status)
	if explicitStatus != "" && explicitStatus != store.MissionStatusCompleted {
		if err := h.db.UpdateMissionStatus(id, explicitStatus, strings.TrimSpace(req.NodeKey)); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		m, err := h.db.GetMission(id)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, m)
		return
	}

	if h.missionCtrl != nil {
		m, workItems, err := h.missionCtrl.ApproveMissionNode(id, req.WorkItems, req.Force)
		if err != nil {
			writeMissionCtrlError(w, err)
			return
		}
		if workItems == nil {
			workItems = []*store.MissionWorkItem{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"mission":    m,
			"status":     m.Status,
			"work_items": workItems,
		})
		return
	}

	nextNode := strings.TrimSpace(req.NodeKey)
	if nextNode == "" {
		nextNode = "done"
	}
	if err := h.db.UpdateMissionStatus(id, store.MissionStatusCompleted, nextNode); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	m, err := h.db.GetMission(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) resetMission(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid mission id")
		return
	}
	if h.missionCtrl == nil {
		writeError(w, http.StatusServiceUnavailable, "mission controller not wired")
		return
	}
	mission, err := h.missionCtrl.ResetMission(id)
	if err != nil {
		writeMissionCtrlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mission)
}

func (h *Handler) saveMissionDocument(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid mission id")
		return
	}
	var req struct {
		DocKey       string `json:"doc_key"`
		DocType      string `json:"doc_type"`
		Title        string `json:"title"`
		ContentMD    string `json:"content_md"`
		ArtifactPath string `json:"artifact_path"`
		ArtifactMIME string `json:"artifact_mime"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	doc := &store.MissionDocument{
		MissionID:    id,
		DocKey:       strings.TrimSpace(req.DocKey),
		DocType:      strings.TrimSpace(req.DocType),
		Title:        strings.TrimSpace(req.Title),
		ContentMD:    req.ContentMD,
		ArtifactPath: req.ArtifactPath,
		ArtifactMIME: req.ArtifactMIME,
		AuthorType:   "human",
	}
	if err := h.db.SaveMissionDocument(doc); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, doc)
}

func (h *Handler) listMissionDocumentVersions(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid mission id")
		return
	}
	docKey := strings.TrimSpace(r.URL.Query().Get("doc_key"))
	if docKey == "" {
		writeError(w, http.StatusBadRequest, "doc_key query parameter is required")
		return
	}
	versions, err := h.db.ListMissionDocumentVersions(id, docKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if versions == nil {
		versions = []*store.MissionDocument{}
	}
	writeJSON(w, http.StatusOK, versions)
}
