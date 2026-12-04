package app

import (
	"crypto/rand"
	"fmt"
	"os"
	"sort"
	"time"
)

// NewSessionID allocates an independent identifier for a chat conversation.
func NewSessionID() string {
	return "session-" + rand.Text()
}

// HistoryTurn is one saved user or assistant message.
type HistoryTurn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// HistorySession describes a replayable conversation and its ordered transcript.
type HistorySession struct {
	ID          string        `json:"id"`
	StartedAt   time.Time     `json:"start_time"`
	TurnCount   int           `json:"turn_count"`
	FirstPrompt string        `json:"first_prompt"`
	Turns       []HistoryTurn `json:"turns,omitempty"`
}

// Sessions reads chat records without mutating history. Newest sessions come first.
// A legacy record receives an ID based on its original byte offset in the file.
func (h *FileHistoryStore) Sessions(limit int) ([]HistorySession, error) {
	sessions := make([]HistorySession, 0)
	indices := make(map[string]int)
	err := h.walkChatEntries(func(entry HistoryEntry, id string) {
		index, exists := indices[id]
		if !exists {
			indices[id] = len(sessions)
			sessions = append(sessions, HistorySession{
				ID: id, StartedAt: entry.Timestamp,
				TurnCount: 1, FirstPrompt: entry.Prompt,
			})
			return
		}
		session := &sessions[index]
		session.TurnCount++
		if entry.Timestamp.Before(session.StartedAt) {
			session.StartedAt = entry.Timestamp
			session.FirstPrompt = entry.Prompt
		}
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		return sessions[i].StartedAt.After(sessions[j].StartedAt)
	})
	if limit > 0 && len(sessions) > limit {
		sessions = sessions[:limit]
	}
	return sessions, nil
}

// Replay returns one saved transcript and performs no provider or history writes.
func (h *FileHistoryStore) Replay(id string) (HistorySession, error) {
	var entries []HistoryEntry
	err := h.walkChatEntries(func(entry HistoryEntry, sessionID string) {
		if sessionID == id {
			entries = append(entries, entry)
		}
	})
	if err != nil {
		return HistorySession{}, err
	}
	if len(entries) == 0 {
		return HistorySession{}, fmt.Errorf("history session %q not found", id)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].Timestamp.Before(entries[j].Timestamp)
	})
	session := HistorySession{
		ID: id, StartedAt: entries[0].Timestamp,
		TurnCount: len(entries), FirstPrompt: entries[0].Prompt,
		Turns: make([]HistoryTurn, 0, 2*len(entries)),
	}
	for _, entry := range entries {
		session.Turns = append(session.Turns,
			HistoryTurn{Role: "user", Content: entry.Prompt},
			HistoryTurn{Role: "assistant", Content: entry.Response.(string)},
		)
	}
	return session, nil
}

// walkChatEntries keeps only the current bounded record in memory and assigns
// legacy IDs from the original JSONL offset for both listing and replay.
func (h *FileHistoryStore) walkChatEntries(visit func(HistoryEntry, string)) error {
	h.mu.RLock()
	defer h.mu.RUnlock()
	file, err := os.Open(h.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to open history file: %w", err)
	}
	defer closeFile(file)
	err = walkHistoryEntries(file, func(entry HistoryEntry, offset int64) {
		if entry.Type != "" && entry.Type != "chat" {
			return
		}
		if _, ok := entry.Response.(string); !ok {
			return
		}
		id := entry.SessionID
		if id == "" {
			id = fmt.Sprintf("legacy-%d", offset)
		}
		visit(entry, id)
	})
	if err != nil {
		return fmt.Errorf("error reading history file: %w", err)
	}
	return nil
}
