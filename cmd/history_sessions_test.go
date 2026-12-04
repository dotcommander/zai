package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dotcommander/zai/internal/app"
	"github.com/spf13/cobra"
)

func TestHistorySessionsOutputAndReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	store := app.NewFileHistoryStore(path)
	entry := app.NewChatHistoryEntry(time.Now(), "original prompt", "final response", "model", app.Usage{})
	entry.SessionID = "session-example"
	if err := store.Save(entry); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	command := &cobra.Command{}
	command.SetOut(&out)
	if err := showHistorySessions(command, store, 10, true); err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Sessions []app.HistorySession `json:"sessions"`
		Count    int                  `json:"count"`
	}
	if err := json.Unmarshal(out.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Count != 1 || listed.Sessions[0].ID != entry.SessionID || listed.Sessions[0].TurnCount != 1 {
		t.Fatalf("listed sessions = %#v", listed)
	}
	out.Reset()
	if err := replayHistorySession(command, store, entry.SessionID, true); err != nil {
		t.Fatal(err)
	}
	var replay struct {
		SessionID string            `json:"session_id"`
		Turns     []app.HistoryTurn `json:"turns"`
	}
	if err := json.Unmarshal(out.Bytes(), &replay); err != nil {
		t.Fatal(err)
	}
	if replay.SessionID != entry.SessionID || len(replay.Turns) != 2 || replay.Turns[0].Content != entry.Prompt || replay.Turns[1].Content != "final response" {
		t.Fatalf("replay = %#v", replay)
	}
	out.Reset()
	if err := replayHistorySession(command, store, entry.SessionID, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "user\noriginal prompt\n\nassistant\nfinal response\n") {
		t.Fatalf("transcript = %q", out.String())
	}
	if err := replayHistorySession(command, store, "missing", false); err == nil {
		t.Fatal("missing replay succeeded")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("replay changed history, read error %v", err)
	}
}
