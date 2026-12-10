package agent

import (
	"fmt"
	"strings"

	"github.com/jeeinn/matea/internal/llm"
)

// ProjectMemoryItem 是框架无关的项目共享记忆只读视图，供 L1 工具返回给 LLM。
type ProjectMemoryItem struct {
	PageKey    string
	Tier       string
	Title      string
	Summary    string
	ContentMD  string
	Status     string
	Confidence float64
	Version    int
}

// ProjectMemoryReader 定义 L1 项目共享记忆只读工具所需的最小存储接口，
// 保持 internal/agent 对 internal/store 零强耦合。
type ProjectMemoryReader interface {
	Search(projectID int64, query, tier string, includeStale bool, limit int) ([]ProjectMemoryItem, error)
	Read(projectID int64, pageKey string) (*ProjectMemoryItem, error)
	History(projectID int64, pageKey string) ([]ProjectMemoryItem, error)
}

// RegisterProjectMemoryTools 向 ToolRegistry 注册 L1 项目共享记忆只读工具：
//   - project_memory_search：检索项目共享记忆（FTS5 + 中文二元组 + 置信度排序）
//   - project_memory_read：按 page_key 读取现行活文档正文
//   - project_memory_history：追溯某主题的历史替代链
func RegisterProjectMemoryTools(reg *ToolRegistry, reader ProjectMemoryReader, projectID int64) {
	if reg == nil || reader == nil || projectID <= 0 {
		return
	}

	reg.Register(&ToolDef{
		Name:        "project_memory_search",
		Description: "Search shared long-term project memories (architecture facts, build/test procedures, requirement changes, build artifacts). Use before making cross-repo judgments.",
		Parameters: llm.Parameters{
			Type: "object",
			Properties: map[string]llm.Property{
				"query": {
					Type:        "string",
					Description: "Keywords or Chinese/English phrase to search in project shared memory.",
				},
				"tier": {
					Type:        "string",
					Description: "Optional tier filter: core | procedural | episodic | artifacts.",
				},
				"include_stale": {
					Type:        "boolean",
					Description: "Whether to include stale (cooled) memories in results. Default false.",
				},
				"limit": {
					Type:        "integer",
					Description: "Maximum number of results to return (default 8, max 20).",
				},
			},
			Required: []string{"query"},
		},
		Fn: func(params map[string]interface{}) (string, error) {
			query, _ := params["query"].(string)
			query = strings.TrimSpace(query)
			if query == "" {
				return "", fmt.Errorf("query is required")
			}
			tier, _ := params["tier"].(string)
			includeStale, _ := params["include_stale"].(bool)
			limit := 8
			if v, ok := params["limit"].(float64); ok && int(v) > 0 {
				limit = int(v)
				if limit > 20 {
					limit = 20
				}
			}

			items, err := reader.Search(projectID, query, strings.TrimSpace(tier), includeStale, limit)
			if err != nil {
				return "", fmt.Errorf("search project memory: %w", err)
			}
			if len(items) == 0 {
				return "No matching project memories found.", nil
			}
			var sb strings.Builder
			for _, it := range items {
				summary := strings.TrimSpace(it.Summary)
				if summary == "" {
					summary = strings.TrimSpace(it.ContentMD)
					if len(summary) > 160 {
						summary = summary[:160] + "..."
					}
				}
				sb.WriteString(fmt.Sprintf("- [%s] `%s` (v%d, %s, conf=%.2f) **%s**: %s\n",
					it.Tier, it.PageKey, it.Version, it.Status, it.Confidence, it.Title, summary))
			}
			return sb.String(), nil
		},
	})

	reg.Register(&ToolDef{
		Name:        "project_memory_read",
		Description: "Read the full active Markdown content of a specific project shared memory page by page_key.",
		Parameters: llm.Parameters{
			Type: "object",
			Properties: map[string]llm.Property{
				"page_key": {
					Type:        "string",
					Description: "The page_key returned by project_memory_search or listed in the L0 project memory digest.",
				},
			},
			Required: []string{"page_key"},
		},
		Fn: func(params map[string]interface{}) (string, error) {
			pageKey, _ := params["page_key"].(string)
			pageKey = strings.TrimSpace(pageKey)
			if pageKey == "" {
				return "", fmt.Errorf("page_key is required")
			}
			item, err := reader.Read(projectID, pageKey)
			if err != nil {
				return "", fmt.Errorf("read project memory: %w", err)
			}
			if item == nil {
				return fmt.Sprintf("Project memory page %q not found.", pageKey), nil
			}
			return fmt.Sprintf("# %s\n\n- page_key: `%s`\n- tier: `%s`\n- version: v%d\n- status: `%s`\n- confidence: %.2f\n\n%s",
				item.Title, item.PageKey, item.Tier, item.Version, item.Status, item.Confidence, item.ContentMD), nil
		},
	})

	reg.Register(&ToolDef{
		Name:        "project_memory_history",
		Description: "Inspect the version history (superseding chain) of a project shared memory page_key to understand requirement or architecture changes over time.",
		Parameters: llm.Parameters{
			Type: "object",
			Properties: map[string]llm.Property{
				"page_key": {
					Type:        "string",
					Description: "The page_key whose historical versions should be listed.",
				},
			},
			Required: []string{"page_key"},
		},
		Fn: func(params map[string]interface{}) (string, error) {
			pageKey, _ := params["page_key"].(string)
			pageKey = strings.TrimSpace(pageKey)
			if pageKey == "" {
				return "", fmt.Errorf("page_key is required")
			}
			history, err := reader.History(projectID, pageKey)
			if err != nil {
				return "", fmt.Errorf("project memory history: %w", err)
			}
			if len(history) == 0 {
				return fmt.Sprintf("No history found for page_key %q.", pageKey), nil
			}
			var sb strings.Builder
			for _, it := range history {
				sb.WriteString(fmt.Sprintf("## v%d (%s, conf=%.2f) %s\n%s\n\n",
					it.Version, it.Status, it.Confidence, it.Title, it.ContentMD))
			}
			return sb.String(), nil
		},
	})
}
