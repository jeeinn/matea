package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChatCompletionOmitsResponseFormatUnlessRequested(t *testing.T) {
	var got map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(body, &got))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":[{"type":"text","text":"[{\"op\":\"ADD\"}]"}]},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	p := NewOpenAICompatibleProvider(srv.URL+"/v1", "test-key")
	resp, err := p.ChatCompletion(context.Background(), &ChatRequest{
		Model:    "sensenova",
		Messages: []Message{{Role: "user", Content: "hi"}},
	})
	require.NoError(t, err)
	_, hasFormat := got["response_format"]
	assert.False(t, hasFormat)
	assert.Equal(t, `[{"op":"ADD"}]`, resp.Content)
}

func TestChatCompletionSendsResponseFormatWhenSet(t *testing.T) {
	var got struct {
		ResponseFormat *ResponseFormat `json:"response_format"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(body, &got))
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""},"reasoning_content":"from-reasoning","finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	p := NewOpenAICompatibleProvider(srv.URL+"/v1", "test-key")
	resp, err := p.ChatCompletion(context.Background(), &ChatRequest{
		Model:          "gpt",
		Messages:       []Message{{Role: "user", Content: "hi"}},
		ResponseFormat: &ResponseFormat{Type: "json_object"},
	})
	require.NoError(t, err)
	require.NotNil(t, got.ResponseFormat)
	assert.Equal(t, "json_object", got.ResponseFormat.Type)
	assert.Equal(t, "from-reasoning", resp.Content)
}

func TestChatCompletionEmptyBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	p := NewOpenAICompatibleProvider(srv.URL+"/v1", "test-key")
	_, err := p.ChatCompletion(context.Background(), &ChatRequest{
		Model:    "sensenova",
		Messages: []Message{{Role: "user", Content: "hi"}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty response body")
}
