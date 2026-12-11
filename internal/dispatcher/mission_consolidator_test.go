package dispatcher

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/jeeinn/matea/internal/llm"
	"github.com/jeeinn/matea/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractJSONArray(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "empty", raw: "", want: ""},
		{name: "whitespace", raw: "   \n\t", want: ""},
		{
			name: "pure array",
			raw:  `[{"op":"ADD","title":"t"}]`,
			want: `[{"op":"ADD","title":"t"}]`,
		},
		{
			name: "markdown fence",
			raw:  "```json\n[{\"op\":\"ADD\",\"title\":\"t\"}]\n```",
			want: `[{"op":"ADD","title":"t"}]`,
		},
		{
			name: "prose around array",
			raw:  "先给出提案：\n[{\"op\":\"ADD\",\"title\":\"t\"}]\n以上为全部变更。",
			want: `[{"op":"ADD","title":"t"}]`,
		},
		{
			name: "single object",
			raw:  `{"op":"ADD","title":"t"}`,
			want: `[{"op":"ADD","title":"t"}]`,
		},
		{
			name: "fenced single object",
			raw:  "说明如下\n```json\n{\"op\":\"ADD\",\"title\":\"t\"}\n```\n结束",
			want: `[{"op":"ADD","title":"t"}]`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, extractJSONArray(tc.raw))
		})
	}
}

func TestParseMemoryProposalsJSONIncludesRawPreview(t *testing.T) {
	_, err := parseMemoryProposalsJSON("")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "decode proposals JSON")
	assert.Contains(t, err.Error(), "unexpected end of JSON input")
	assert.Contains(t, err.Error(), `raw=""`)

	raw := strings.Repeat("不是合法JSON", 40)
	_, err = parseMemoryProposalsJSON(raw)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "decode proposals JSON")

	idx := strings.Index(err.Error(), "raw=")
	require.GreaterOrEqual(t, idx, 0)
	quoted := err.Error()[idx+len("raw="):]
	preview, uerr := strconv.Unquote(quoted)
	require.NoError(t, uerr)
	assert.LessOrEqual(t, len([]rune(preview)), 200)
	assert.True(t, strings.HasPrefix(raw, preview))
	assert.NotEqual(t, raw, preview)
}

func TestGenerateConsolidationProposalsOmitsResponseFormat(t *testing.T) {
	var saw *llm.ChatRequest
	provider := &countingLLMProvider{fn: func(ctx context.Context, req *llm.ChatRequest) (*llm.ChatResponse, error) {
		saw = req
		return &llm.ChatResponse{
			Content: "```json\n[{\"op\":\"ADD\",\"page_key\":\"episodic/mission-1\",\"tier\":\"episodic\",\"title\":\"t\",\"summary\":\"s\",\"content_md\":\"body\"}]\n```",
		}, nil
	}}

	got, err := generateConsolidationProposalsLLM(context.Background(), provider, "sensenova", &store.Mission{ID: 1, Title: "登录改造"}, nil, nil, "")
	require.NoError(t, err)
	require.NotNil(t, saw)
	assert.Nil(t, saw.ResponseFormat)
	require.Len(t, got, 1)
	assert.Equal(t, "ADD", got[0].Op)
	assert.Equal(t, "episodic/mission-1", got[0].PageKey)
}
