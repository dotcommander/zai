package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type sessionFileFake struct{ reads int }

func (f *sessionFileFake) ReadFile(name string) ([]byte, error) {
	f.reads++
	return os.ReadFile(name)
}

func TestEfficiencySessionClientUsesInjectedReader(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "context.txt")
	if err := os.WriteFile(path, []byte("context data"), 0600); err != nil {
		t.Fatal(err)
	}
	fake := &sessionFileFake{}
	client := NewClientWithDeps(ClientConfig{}, DiscardLogger(), nil, &ClientDeps{FileReader: fake})
	client.EnableSessionFileReuse(path)
	for range 2 {
		content, err := client.buildContent(context.Background(), "prompt", path)
		if err != nil || !strings.Contains(content, "context data") {
			t.Fatalf("content = %q, err = %v", content, err)
		}
	}
	if fake.reads != 1 {
		t.Fatalf("injected reader used %d times, want 1", fake.reads)
	}
}

func TestSessionClientReusesAllSelectedLocalAttachments(t *testing.T) {
	paths := []string{filepath.Join(t.TempDir(), "first.txt"), filepath.Join(t.TempDir(), "second.txt")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte(path), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fake := &sessionFileFake{}
	client := NewClientWithDeps(ClientConfig{}, DiscardLogger(), nil, &ClientDeps{FileReader: fake})
	client.EnableSessionFileReuse(paths[0], paths[1], paths[0])
	for range 2 {
		if _, err := client.buildContent(context.Background(), "prompt", paths[0], paths[1], paths[0]); err != nil {
			t.Fatal(err)
		}
	}
	if fake.reads != 2 {
		t.Fatalf("reads = %d, want one per distinct local file", fake.reads)
	}
	if err := os.WriteFile(paths[1], []byte("updated content"), 0600); err != nil {
		t.Fatal(err)
	}
	content, err := client.buildContent(context.Background(), "prompt", paths...)
	if err != nil || !strings.Contains(content, "updated content") || fake.reads != 3 {
		t.Fatalf("reads = %d, content = %q, err = %v", fake.reads, content, err)
	}
}
