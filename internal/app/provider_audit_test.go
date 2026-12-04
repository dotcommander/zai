package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAuditProviderChatCompletion(t *testing.T) {
	t.Parallel()
	const delta = "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"
	const finish = "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"
	const usage = "data: {\"choices\":[],\"usage\":{\"total_tokens\":17}}\n\n"
	for _, tc := range []struct {
		name, wire, wantError string
		wantUsage             int
	}{
		{name: "empty", wantError: "unexpected EOF"},
		{name: "truncated", wire: delta, wantError: "unexpected EOF"},
		{name: "done", wire: delta + "data:[DONE]\n\n"},
		{name: "finished with trailing usage", wire: delta + finish + usage, wantUsage: 17},
		{name: "malformed", wire: delta + "data: invalid\n\n", wantError: "malformed"},
		{name: "provider error", wire: delta + "data: {\"error\":{\"message\":\"failed\"}}\n\n", wantError: "failed"},
		{name: "named error", wire: delta + "event: error\ndata: {\"message\":\"failed\"}\n\n", wantError: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := &bufferedBody{reader: strings.NewReader(tc.wire)}
			client := NewClientWithDeps(ClientConfig{APIKey: "test", BaseURL: "https://example.com"}, DiscardLogger(), nil, &ClientDeps{
				StreamHTTPClient: bufferedDoer(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
				}),
			})
			reader, err := client.StreamChat(context.Background(), "hello", ChatOptions{})
			if err != nil {
				t.Fatal(err)
			}
			var got strings.Builder
			for {
				token, nextErr := reader.Next()
				if nextErr != nil {
					err = nextErr
					break
				}
				got.WriteString(token)
			}
			if tc.wantError != "" {
				if err == nil || errors.Is(err, io.EOF) || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("stream error = %v, want %q", err, tc.wantError)
				}
				if _, repeated := reader.Next(); repeated != err {
					t.Fatalf("subsequent Next changed failure: %v", repeated)
				}
			} else if !errors.Is(err, io.EOF) {
				t.Fatalf("completion error = %v", err)
			}
			if reader.StreamUsage().TotalTokens != tc.wantUsage {
				t.Fatalf("usage = %+v", reader.StreamUsage())
			}
			if tc.wire != "" && got.String() != "partial" {
				t.Fatalf("text = %q", got.String())
			}
			if err := reader.Close(); err != nil || body.closes != 1 {
				t.Fatalf("close = %v, closes = %d", err, body.closes)
			}
		})
	}
}

type auditResponseReader struct {
	read int
}

func (r *auditResponseReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	r.read += len(p)
	return len(p), nil
}

func TestAuditProviderBufferedLimits(t *testing.T) {
	// Keep the large bounded reads serial to limit peak test memory.
	for _, operation := range []string{"chat", "models", "operation"} {
		t.Run(operation, func(t *testing.T) {
			source := &auditResponseReader{}
			body := &bufferedBody{reader: source}
			client := NewClient(ClientConfig{APIKey: "test", BaseURL: "https://example.com"}, DiscardLogger(), nil,
				bufferedDoer(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
				}))
			var err error
			switch operation {
			case "chat":
				_, err = client.Chat(context.Background(), "hello", ChatOptions{})
			case "models":
				_, err = client.ListModels(context.Background())
			case "operation":
				_, err = client.ExecuteOperation(context.Background(), OperationRequest{Operation: "chat", JSON: []byte("{}")})
			}
			if err == nil || !strings.Contains(err.Error(), "exceeds 64 MiB") {
				t.Fatalf("error = %v", err)
			}
			if source.read != maxOperationResponse+1 || body.closes != 1 {
				t.Fatalf("read = %d, closes = %d", source.read, body.closes)
			}
		})
	}
}

func TestAuditProviderEventLimits(t *testing.T) {
	t.Parallel()
	line := "data: " + strings.Repeat("x", 64<<10) + "\n"
	emitted := 0
	err := readOperationEvents(context.Background(), strings.NewReader(strings.Repeat(line, 129)), "chat", func(Event) error {
		emitted++
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "event exceeds 8 MiB") || emitted != 0 {
		t.Fatalf("oversized frame error = %v, emitted = %d", err, emitted)
	}
	frame := strings.Repeat(line, 65) + "\n"
	emitted = 0
	err = readOperationEvents(context.Background(), strings.NewReader(frame+frame+"data: [DONE]\n\n"), "chat", func(Event) error {
		emitted++
		return nil
	})
	if err != nil || emitted != 3 {
		t.Fatalf("separate frames error = %v, emitted = %d", err, emitted)
	}
}
