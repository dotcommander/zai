package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"

	"github.com/dotcommander/zai/internal/app"
)

func TestCurrentChatRawPreservesSessionReasoning(t *testing.T) {
	input, err := os.CreateTemp(t.TempDir(), "chat-input")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := input.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := input.WriteString("first\nsecond\n/quit\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := input.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	previous := os.Stdin
	os.Stdin = input
	defer func() { os.Stdin = previous }()
	var requests []app.ChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req app.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		requests = append(requests, req)
		if _, err := fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"private chain\",\"content\":\"visible reply\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n"); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	historyPath := filepath.Join(t.TempDir(), "history.jsonl")
	client := app.NewClient(app.ClientConfig{APIKey: "fixture", BaseURL: server.URL, Model: "glm-5.4"}, app.DiscardLogger(), app.NewFileHistoryStore(historyPath), nil)
	opts := app.ChatOptions{Model: "glm-5.4", PreserveThinking: true, WebEnabled: app.BoolPtr(false)}
	if err := runChatREPLRaw(client, opts, false); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 || len(requests[1].Messages) != 4 || requests[1].Messages[2].ReasoningContent != "private chain" {
		t.Fatalf("missing exact second turn context: %#v", requests)
	}
	// The history store persists prompt and visible reply, excluding the session's chain.
	history, err := os.ReadFile(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) == 0 {
		t.Fatal("history was empty")
	}
	for _, entry := range []string{"private chain", "reasoning_content"} {
		if strings.Contains(string(history), entry) {
			t.Fatalf("session reasoning persisted in history: %s", history)
		}
	}
}

func TestCurrentChatTUIReasoningContext(t *testing.T) {
	client := app.NewClient(app.ClientConfig{Model: "glm-5.4"}, app.DiscardLogger(), nil, nil)
	m := &chatModel{client: client, input: textarea.New(), viewport: viewport.New(), width: 80}
	m.streamBuf.WriteString("visible reply")
	m.finishStream(streamDoneMsg{input: "first", model: "glm-5.4", assistant: app.Message{Role: "assistant", Content: "visible reply", ReasoningContent: "private chain"}})
	if len(m.chatCtx) != 2 || m.chatCtx[1].ReasoningContent != "private chain" {
		t.Fatalf("missing session reasoning: %#v", m.chatCtx)
	}
	if len(m.messages) != 1 || m.messages[0].content != "visible reply" {
		t.Fatalf("reasoning leaked into transcript: %#v", m.messages)
	}
	m.handleUserInput("/clear")
	if len(m.chatCtx) != 0 {
		t.Fatalf("clear retained reasoning: %#v", m.chatCtx)
	}
}
