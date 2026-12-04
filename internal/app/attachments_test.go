package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

type attachmentReader struct {
	paths []string
}

func (r *attachmentReader) ReadFile(path string) ([]byte, error) {
	r.paths = append(r.paths, path)
	return []byte("fixture " + path), nil
}

func TestChatAttachmentsReachProviderInOrder(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", streaming), func(t *testing.T) {
			file := &attachmentReader{}
			var received ChatRequest
			url := "https://example.test/a,b"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/reader" {
					var req WebReaderRequest
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Error(err)
					}
					if req.URL != url {
						t.Errorf("reader URL = %q, want %q", req.URL, url)
					}
					fmt.Fprint(w, `{"reader_result":{"title":"fixture","content":"URL fixture"}}`)
					return
				}
				if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
					t.Error(err)
				}
				if streaming {
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"reply\"}}]}\n\ndata: [DONE]\n\n")
					return
				}
				fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"reply"}}]}`)
			}))
			defer server.Close()
			client := NewClientWithDeps(ClientConfig{APIKey: "fixture", BaseURL: server.URL}, DiscardLogger(), nil, &ClientDeps{FileReader: file})
			opts := ChatOptions{FilePaths: []string{"a,b.txt", url, "a,b.txt"}, WebEnabled: BoolPtr(false)}
			if streaming {
				reader, err := client.StreamChat(context.Background(), "prompt", opts)
				if err != nil {
					t.Fatal(err)
				}
				defer reader.Close()
				for {
					_, err := reader.Next()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
				}
			} else if _, err := client.Chat(context.Background(), "prompt", opts); err != nil {
				t.Fatal(err)
			}
			want := "prompt\n\nFile contents (a,b.txt):\n```\nfixture a,b.txt\n```\n\n<web_content url=\"" + url + "\" title=\"fixture\">\nURL fixture\n</web_content>\n\nFile contents (a,b.txt):\n```\nfixture a,b.txt\n```"
			if len(received.Messages) != 2 || received.Messages[1].Content != want {
				t.Fatalf("outgoing messages = %#v, want user content %q", received.Messages, want)
			}
			if !reflect.DeepEqual(file.paths, []string{"a,b.txt", "a,b.txt"}) {
				t.Fatalf("local reads = %#v", file.paths)
			}
		})
	}
}

func TestAttachmentFailureStopsBeforeChat(t *testing.T) {
	file := &attachmentReader{}
	chatRequests := 0
	url := "https://example.test/broken,a"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/reader" {
			http.Error(w, "fixture failed", http.StatusBadRequest)
			return
		}
		chatRequests++
	}))
	defer server.Close()
	client := NewClientWithDeps(ClientConfig{APIKey: "fixture", BaseURL: server.URL}, DiscardLogger(), nil, &ClientDeps{FileReader: file})
	_, err := client.Chat(context.Background(), "prompt", ChatOptions{FilePaths: []string{"first", url, "third"}})
	if err == nil || !strings.Contains(err.Error(), url) {
		t.Fatalf("error = %v, want failed input", err)
	}
	if chatRequests != 0 || !reflect.DeepEqual(file.paths, []string{"first"}) {
		t.Fatalf("chat requests = %d, local reads = %#v", chatRequests, file.paths)
	}
}

func TestAttachmentScalarCompatibility(t *testing.T) {
	client := NewClientWithDeps(ClientConfig{}, DiscardLogger(), nil, &ClientDeps{FileReader: &attachmentReader{}})
	opts := ChatOptions{FilePath: "a,b.txt"}
	content, err := client.buildContent(context.Background(), "prompt", opts.AttachmentPaths()...)
	want := "prompt\n\nFile contents (a,b.txt):\n```\nfixture a,b.txt\n```"
	if err != nil || content != want {
		t.Fatalf("content = %q, err = %v", content, err)
	}
	if paths := (ChatOptions{FilePath: "old", FilePaths: []string{"new"}}).AttachmentPaths(); !reflect.DeepEqual(paths, []string{"new"}) {
		t.Fatalf("paths = %#v", paths)
	}
}
