package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCurrentChatModelDefaults(t *testing.T) {
	t.Parallel()
	for _, model := range []string{"glm-5.4", "glm-5.3", "glm-5.3-flash", "glm-5.3-flashx", "glm-5.3-flashx-legal", "glm-4.7", "custom-model"} {
		t.Run(model, func(t *testing.T) {
			client := &Client{config: ClientConfig{Model: model}}
			opts := DefaultChatOptions()
			if err := ValidateChatOptions(model, opts); err != nil {
				t.Fatal(err)
			}
			req := client.buildChatRequest(nil, opts, true)
			if req.Model != model {
				t.Fatalf("invalid ordinary defaults: %#v", req)
			}
			if RequiresThinking(model) {
				if req.Thinking.ClearThinking == nil || !*req.Thinking.ClearThinking || req.Thinking.Type != "enabled" || req.ReasoningEffort != "max" || req.Temperature != 1 || req.TopP != 0.95 || req.MaxTokens != 32768 {
					t.Fatalf("invalid current model defaults: %#v", req)
				}
			} else if req.Thinking.ClearThinking != nil || req.Thinking.Type != "disabled" || req.Temperature != 0.6 || req.TopP != 0.9 || req.MaxTokens != 8192 {
				t.Fatalf("legacy defaults changed: %#v", req)
			}
			opts.MaxTokens, opts.Temperature, opts.TopP = IntPtr(12000), Float64Ptr(0.4), Float64Ptr(0.7)
			req = client.buildChatRequest(nil, opts, false)
			if req.MaxTokens != 12000 || req.Temperature != 0.4 || req.TopP != 0.7 {
				t.Fatalf("explicit overrides lost: %#v", req)
			}
		})
	}
}

func TestChatOptionsRejectIncompatibleRequests(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		model string
		opts  ChatOptions
	}{
		{"glm-5.4", ChatOptions{Thinking: BoolPtr(false)}},
		{"glm-5.3-flash", ChatOptions{ReasoningEffort: "medium"}},
		{"glm-4.7", ChatOptions{ReasoningEffort: "max"}},
		{"glm-5.4", ChatOptions{MaxTokens: IntPtr(0)}},
		{"glm-5.4", ChatOptions{MaxTokens: IntPtr(131073)}},
		{"custom-model", ChatOptions{PreserveThinking: true, Thinking: BoolPtr(false)}},
	} {
		if err := ValidateChatOptions(tc.model, tc.opts); err == nil {
			t.Fatalf("accepted incompatible %s options %#v", tc.model, tc.opts)
		}
	}
	// Unrecognized provider models keep their own reasoning vocabulary.
	if err := ValidateChatOptions("custom-model", ChatOptions{ReasoningEffort: "adaptive"}); err != nil {
		t.Fatal(err)
	}
}

func TestCurrentChatThinkingTwoTurnRequests(t *testing.T) {
	t.Parallel()
	for _, preserve := range []bool{false, true} {
		t.Run(fmt.Sprint(preserve), func(t *testing.T) {
			var requests []ChatRequest
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req ChatRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				requests = append(requests, req)
				w.Header().Set("Content-Type", "text/event-stream")
				_, err := io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"private reasoning\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"public reply\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
				if err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			client := NewClient(ClientConfig{APIKey: "fixture", BaseURL: server.URL, Model: "glm-5.4"}, DiscardLogger(), nil, nil)
			opts := ChatOptions{PreserveThinking: preserve, WebEnabled: BoolPtr(false)}
			for _, prompt := range []string{"first", "second"} {
				reader, err := client.StreamChat(context.Background(), prompt, opts)
				if err != nil {
					t.Fatal(err)
				}
				var output strings.Builder
				for {
					token, err := reader.Next()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
					output.WriteString(token)
				}
				if err := reader.Close(); err != nil {
					t.Fatal(err)
				}
				if output.String() != "public reply" {
					t.Fatalf("reasoning leaked to output: %q", output.String())
				}
				reply := reader.AssistantMessage()
				if preserve && reply.ReasoningContent != "private reasoning" {
					t.Fatalf("reasoning changed: %#v", reply)
				}
				if !preserve && reply.ReasoningContent != "" {
					t.Fatalf("reasoning retained without opt in: %#v", reply)
				}
				opts.Context = append(opts.Context, Message{Role: "user", Content: prompt}, reply)
			}
			if len(requests) != 2 || len(requests[1].Messages) != 4 {
				t.Fatalf("missing second turn: %#v", requests)
			}
			for _, req := range requests {
				if req.Thinking.Type != "enabled" || req.Thinking.ClearThinking == nil || *req.Thinking.ClearThinking == preserve {
					t.Fatalf("invalid thinking policy: %#v", req)
				}
			}
			expected := ""
			if preserve {
				expected = "private reasoning"
			}
			if requests[1].Messages[2].ReasoningContent != expected {
				t.Fatalf("second turn reasoning = %q", requests[1].Messages[2].ReasoningContent)
			}
		})
	}
}

func TestChatClearsReasoningWithoutMutatingContext(t *testing.T) {
	t.Parallel()
	context := []Message{{Role: "assistant", Content: "visible", ReasoningContent: "private"}}
	req := (&Client{}).buildChatRequest(context, ChatOptions{}, false)
	if req.Messages[0].ReasoningContent != "" || context[0].ReasoningContent != "private" {
		t.Fatalf("context ownership or clearing failed: %#v %#v", context, req.Messages)
	}
}

func TestCurrentChatBufferedRequest(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Stream || req.Thinking.Type != "enabled" || req.ReasoningEffort != "low" || req.MaxTokens != 4000 {
			t.Errorf("bad request %#v", req)
		}
		_, err := io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"visible","reasoning_content":"private"}}]}`)
		if err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	client := NewClient(ClientConfig{APIKey: "fixture", BaseURL: server.URL, Model: "glm-5.4"}, DiscardLogger(), nil, nil)
	result, err := client.Chat(context.Background(), "first", ChatOptions{ReasoningEffort: "low", MaxTokens: IntPtr(4000), WebEnabled: BoolPtr(false)})
	if err != nil || result != "visible" {
		t.Fatalf("response %q, error %v", result, err)
	}
}
