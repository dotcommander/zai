package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestHistorySessionsInterleavedAndLegacyOffsets(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "history.jsonl")
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	legacy := HistoryEntry{Timestamp: start, Prompt: "same", Response: "reply", Type: "chat"}
	encoded, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	// Duplicated legacy records retain distinct IDs even with malformed lines.
	prefix := string(encoded) + "\ninvalid\n"
	if err := os.WriteFile(path, []byte(prefix+string(encoded)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := NewFileHistoryStore(path)
	entries := []HistoryEntry{
		{SessionID: "a", Timestamp: start.Add(time.Minute), Prompt: "first a", Response: "answer a", Type: "chat"},
		{SessionID: "b", Timestamp: start.Add(2 * time.Minute), Prompt: "first b", Response: "answer b", Type: "chat"},
		{Timestamp: start.Add(3 * time.Minute), Prompt: "media", Response: "image", Type: "image"},
		{SessionID: "a", Timestamp: start.Add(4 * time.Minute), Prompt: "second a", Response: "second answer", Type: "chat"},
	}
	for _, entry := range entries {
		if err := store.Save(entry); err != nil {
			t.Fatal(err)
		}
	}
	sessions, err := store.Sessions(0)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{"b", "a", "legacy-0", fmt.Sprintf("legacy-%d", len(prefix))}
	var ids []string
	for _, session := range sessions {
		ids = append(ids, session.ID)
	}
	if !reflect.DeepEqual(ids, wantIDs) {
		t.Fatalf("session IDs = %v, want %v", ids, wantIDs)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.Replay("a")
	if err != nil {
		t.Fatal(err)
	}
	wantTurns := []HistoryTurn{
		{Role: "user", Content: "first a"}, {Role: "assistant", Content: "answer a"},
		{Role: "user", Content: "second a"}, {Role: "assistant", Content: "second answer"},
	}
	if session.TurnCount != 2 || !reflect.DeepEqual(session.Turns, wantTurns) {
		t.Fatalf("replay = %#v", session)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("replay mutated history")
	}
	limited, err := store.Sessions(1)
	if err != nil || len(limited) != 1 || limited[0].ID != "b" {
		t.Fatalf("limited sessions = %#v, %v", limited, err)
	}
	if err := store.Save(HistoryEntry{SessionID: "c", Timestamp: start.Add(5 * time.Minute), Response: "new", Type: "chat"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range wantIDs[2:] {
		if _, err := store.Replay(id); err != nil {
			t.Fatalf("legacy ID changed after append: %v", err)
		}
	}
}

func TestHistorySessionsBoundedMalformedRecordsAndMissingID(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "history.jsonl")
	oversized := strings.Repeat("x", maxHistoryRecordBytes+1) + "\n"
	valid := `{"type":"chat","prompt":"valid","response":"reply"}`
	if err := os.WriteFile(path, []byte(oversized+"bad\n"+valid), 0600); err != nil {
		t.Fatal(err)
	}
	store := NewFileHistoryStore(path)
	sessions, err := store.Sessions(0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions = %#v, %v", sessions, err)
	}
	if want := fmt.Sprintf("legacy-%d", len(oversized)+len("bad\n")); sessions[0].ID != want {
		t.Fatalf("ID = %q, want %q", sessions[0].ID, want)
	}
	if _, err := store.Replay("missing"); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing ID error = %v", err)
	}
	missing := NewFileHistoryStore(filepath.Join(t.TempDir(), "absent", "history.jsonl"))
	if _, err := missing.Replay("missing"); err == nil {
		t.Fatal("missing history replay succeeded")
	}
	if _, err := os.Stat(filepath.Dir(missing.Path())); !os.IsNotExist(err) {
		t.Fatalf("read created history directory: %v", err)
	}
}

func TestHistorySessionSummaryUsesEarliestExchangeAndOmitsTurns(t *testing.T) {
	t.Parallel()
	store := NewFileHistoryStore(filepath.Join(t.TempDir(), "history.jsonl"))
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	entries := []HistoryEntry{
		{SessionID: "selected", Timestamp: start.Add(time.Minute), Prompt: "later", Response: "later answer", Type: "chat"},
		{SessionID: "other", Timestamp: start, Prompt: "unrelated", Response: strings.Repeat("large response", 10000), Type: "chat"},
		{SessionID: "selected", Timestamp: start, Prompt: "earliest", Response: "earliest answer", Type: "chat"},
		{SessionID: "selected", Timestamp: start, Prompt: "same timestamp", Response: "same timestamp answer", Type: "chat"},
	}
	for _, entry := range entries {
		if err := store.Save(entry); err != nil {
			t.Fatal(err)
		}
	}
	summaries, err := store.Sessions(0)
	if err != nil || len(summaries) != 2 {
		t.Fatalf("summaries = %#v, %v", summaries, err)
	}
	if summaries[0].ID != "selected" || summaries[0].FirstPrompt != "earliest" || summaries[0].TurnCount != 3 || !summaries[0].StartedAt.Equal(start) {
		t.Fatalf("selected summary = %#v", summaries[0])
	}
	for _, summary := range summaries {
		if summary.Turns != nil {
			t.Fatal("session summary retained transcript turns")
		}
	}
	replay, err := store.Replay("selected")
	if err != nil {
		t.Fatal(err)
	}
	if len(replay.Turns) != 6 || replay.Turns[0].Content != "earliest" || replay.Turns[2].Content != "same timestamp" || replay.Turns[4].Content != "later" {
		t.Fatalf("replay chronology = %#v", replay.Turns)
	}
}
