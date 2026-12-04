package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestAdvancedArtifactDownload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte("artifact")); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	target := filepath.Join(t.TempDir(), "report.pdf")
	cmd := newAdvancedCommand("conversation", "agent_conversation")
	_ = cmd.Flags().Set("download", target)
	result, _ := json.Marshal(map[string]any{"results": []any{map[string]string{"pdf_url": server.URL + "/report"}}})
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("media.max_download_bytes", 3)
	limit, err := advancedDownloadLimit(cmd, "agent_conversation", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := downloadAdvancedResult(context.Background(), target, limit, &fakeAdvancedAPI{}, result); err == nil {
		t.Fatal("configured limit was ignored")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("failed transfer published an artifact: %v", err)
	}
	if err := cmd.Flags().Set("max-download-bytes", "8"); err != nil {
		t.Fatal(err)
	}
	limit, err = advancedDownloadLimit(cmd, "agent_conversation", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := downloadAdvancedResult(context.Background(), target, limit, &fakeAdvancedAPI{}, result); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "artifact" {
		t.Fatalf("artifact: %q %v", got, err)
	}
	_ = cmd.Flags().Set("max-download-bytes", "2")
	limit, err = advancedDownloadLimit(cmd, "agent_conversation", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := downloadAdvancedResult(context.Background(), target, limit, &fakeAdvancedAPI{}, result); err == nil {
		t.Fatal("unbounded download")
	}
	if got, _ := os.ReadFile(target); string(got) != "artifact" {
		t.Fatal("failed download replaced prior artifact")
	}
	if _, err := advancedDownloadLimit(cmd, "videos", false, false); err == nil {
		t.Fatal("submitted download without wait")
	}
	if _, err := advancedDownloadLimit(cmd, "agent_conversation", false, true); err == nil {
		t.Fatal("event download accepted")
	}
}

func TestAdvancedArtifactDownloadRejectsInvalidConfigBeforeSubmission(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("media.max_download_bytes", -1)
	previous := advancedClientFactory
	advancedClientFactory = func() advancedAPI {
		t.Fatal("created a provider client despite invalid download configuration")
		return nil
	}
	t.Cleanup(func() { advancedClientFactory = previous })
	cmd := newAdvancedCommand("image", "images")
	cmd.SetContext(t.Context())
	if err := cmd.Flags().Set("download", filepath.Join(t.TempDir(), "artifact.png")); err != nil {
		t.Fatal(err)
	}
	if err := cmd.RunE(cmd, []string{"sample"}); err == nil || !strings.Contains(err.Error(), "must be positive") {
		t.Fatalf("invalid download limit error = %v", err)
	}
}
