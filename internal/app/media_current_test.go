package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCurrentImageModelGeometry(t *testing.T) {
	tests := []struct {
		model, size string
		valid       bool
	}{
		{"glm-image", "1280x1280", true},
		{"glm-image", "1728x960", true},
		{"glm-image", "960x1728", true},
		{"glm-image", "960x1696", false},
		{"glm-image", "1568x1056", true},
		{"glm-image", "2048x2048", true},
		{"glm-image", "512x512", false},
		{"glm-image", "1040x1280", false},
		{"glm-image", "4096x1024", false},
		{"cogview-4-250304", "512x512", true},
		{"cogview-4-250304", "1024x768", true},
		{"cogview-4-250304", "1008x1008", true},
		{"cogview-4-250304", "2048x2048", false},
		{"glm-image", "0x1280", false},
		{"glm-image", "1280x1280x1", false},
		{"glm-image", "999999999999999999999x1280", false},
	}
	for _, tt := range tests {
		t.Run(tt.model+"/"+tt.size, func(t *testing.T) {
			err := validateImageOptions(ImageOptions{Model: tt.model, Size: tt.size})
			if (err == nil) != tt.valid {
				t.Fatalf("valid=%v, error=%v", tt.valid, err)
			}
		})
	}
}

func TestCurrentImageDefaultsFollowResolvedModel(t *testing.T) {
	for _, tt := range []struct{ model, expectedModel, size string }{
		{"", "glm-image", "1280x1280"},
		{"cogview-4-250304", "cogview-4-250304", "1024x1024"},
	} {
		t.Run(tt.expectedModel, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request ImageGenerationRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if request.Model != tt.expectedModel || request.Size != tt.size {
					t.Errorf("model=%s size=%s", request.Model, request.Size)
				}
				_, _ = w.Write([]byte(`{"data":[{"url":"https://example.com/image.png"}]}`))
			}))
			defer server.Close()
			client := NewClient(ClientConfig{APIKey: "fixture", BaseURL: server.URL, ImageModel: tt.model}, DiscardLogger(), nil, nil)
			if _, err := client.GenerateImage(context.Background(), "landscape", ImageOptions{}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCurrentVisionUsesReasoningPolicy(t *testing.T) {
	tests := []struct {
		model, effort string
		limit         int
		mandatory     bool
	}{
		{"glm-5.3-flash", "low", 16384, true},
		{"glm-5.4", "high", 32768, true},
		{"glm-4.6v", "", 4096, false},
	}
	for _, tt := range tests {
		t.Run(tt.model, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request VisionRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if request.Model != tt.model || request.MaxTokens != tt.limit || request.ReasoningEffort != tt.effort {
					t.Errorf("unexpected request: %+v", request)
				}
				if tt.mandatory && (request.Thinking == nil || request.Thinking.Type != "enabled") {
					t.Errorf("required thinking missing: %+v", request.Thinking)
				}
				if len(request.Messages) != 1 || len(request.Messages[0].Content) != 2 {
					t.Errorf("multimodal input lost: %+v", request.Messages)
				}
				_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"A diagram"}}]}`))
			}))
			defer server.Close()
			client := NewClient(ClientConfig{APIKey: "fixture", BaseURL: server.URL}, DiscardLogger(), nil, nil)
			opts := VisionOptions{Model: tt.model, ReasoningEffort: tt.effort}
			if tt.mandatory {
				opts.MaxTokens = IntPtr(tt.limit)
			}
			got, err := client.Vision(context.Background(), "Explain", "https://example.com/img.png", opts)
			if err != nil || got != "A diagram" {
				t.Fatalf("output=%q error=%v", got, err)
			}
		})
	}
}

func TestCurrentVisionRejectsIncompatibleOptionsBeforeRequest(t *testing.T) {
	disabled := false
	client := NewClient(ClientConfig{APIKey: "fixture", BaseURL: "http://127.0.0.1:1"}, DiscardLogger(), nil, nil)
	_, err := client.Vision(context.Background(), "Explain", "https://example.com/img.png", VisionOptions{
		Model: "glm-5.4", Thinking: &disabled,
	})
	if err == nil {
		t.Fatal("required thinking was disabled")
	}
}
