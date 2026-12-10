package agent

import (
	"testing"

	"github.com/jeeinn/matea/internal/llm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeProjectMemoryReader struct {
	items map[string][]ProjectMemoryItem
}

func (f *fakeProjectMemoryReader) Search(_ int64, query, tier string, _ bool, _ int) ([]ProjectMemoryItem, error) {
	var out []ProjectMemoryItem
	for _, list := range f.items {
		if len(list) == 0 {
			continue
		}
		latest := list[0]
		if tier != "" && latest.Tier != tier {
			continue
		}
		out = append(out, latest)
	}
	return out, nil
}

func (f *fakeProjectMemoryReader) Read(_ int64, pageKey string) (*ProjectMemoryItem, error) {
	list := f.items[pageKey]
	if len(list) == 0 {
		return nil, nil
	}
	cp := list[0]
	return &cp, nil
}

func (f *fakeProjectMemoryReader) History(_ int64, pageKey string) ([]ProjectMemoryItem, error) {
	return f.items[pageKey], nil
}

func TestProjectMemoryTools(t *testing.T) {
	reg := NewToolRegistry()
	reader := &fakeProjectMemoryReader{
		items: map[string][]ProjectMemoryItem{
			"arch/auth": {
				{PageKey: "arch/auth", Tier: "core", Title: "OIDC 鉴权契约", Summary: "统一 OIDC", ContentMD: "使用 OIDC 网关", Status: "active", Confidence: 0.90, Version: 2},
				{PageKey: "arch/auth", Tier: "core", Title: "旧 JWT 契约", ContentMD: "旧 JWT 方案", Status: "active", Confidence: 0.80, Version: 1},
			},
		},
	}

	RegisterProjectMemoryTools(reg, reader, 1)

	out, err := reg.ExecuteTool(llm.ToolCall{
		ID:       "1",
		Function: llm.FuncCall{Name: "project_memory_search", Arguments: `{"query":"OIDC","tier":"core"}`},
	})
	require.NoError(t, err)
	assert.Contains(t, out, "arch/auth")
	assert.Contains(t, out, "OIDC 鉴权契约")

	readOut, err := reg.ExecuteTool(llm.ToolCall{
		ID:       "2",
		Function: llm.FuncCall{Name: "project_memory_read", Arguments: `{"page_key":"arch/auth"}`},
	})
	require.NoError(t, err)
	assert.Contains(t, readOut, "使用 OIDC 网关")

	histOut, err := reg.ExecuteTool(llm.ToolCall{
		ID:       "3",
		Function: llm.FuncCall{Name: "project_memory_history", Arguments: `{"page_key":"arch/auth"}`},
	})
	require.NoError(t, err)
	assert.Contains(t, histOut, "v2")
	assert.Contains(t, histOut, "v1")
}
