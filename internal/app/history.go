package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// closeFile closes a file and prints any error to stderr.
func closeFile(file *os.File) {
	if file != nil {
		if err := file.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "failed to close file: %v\n", err)
		}
	}
}

// HistoryEntry represents a single chat, image generation, or web reader history entry.
type HistoryEntry struct {
	ID         string      `json:"id,omitempty"`
	SessionID  string      `json:"session_id,omitempty"`
	Timestamp  time.Time   `json:"timestamp"`
	Prompt     string      `json:"prompt"`
	Response   interface{} `json:"response"` // Support string or complex response
	Model      string      `json:"model"`
	TokenUsage Usage       `json:"token_usage,omitempty"`

	// Image generation fields
	ImageURL    string `json:"image_url,omitempty"`
	ImageSize   string `json:"image_size,omitempty"`
	ImageFormat string `json:"image_format,omitempty"`
	Type        string `json:"type"` // "chat", "image", or "web"

	// Web reader fields
	WebSources []string `json:"web_sources,omitempty"`
}

const maxHistoryRecordBytes = 1 << 20 // Includes the JSONL newline.

// FileHistoryStore implements HistoryStore with JSONL file storage.
type FileHistoryStore struct {
	path string
	mu   sync.RWMutex
}

// NewFileHistoryStore creates a history store at the given path.
// If path is empty, uses default XDG location.
func NewFileHistoryStore(path string) *FileHistoryStore {
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			path = "history.jsonl"
		} else {
			path = filepath.Join(home, ".config", "zai", "history.jsonl")
		}
	}
	return &FileHistoryStore{path: path}
}

// Save appends an entry to the history file.
func (h *FileHistoryStore) Save(entry HistoryEntry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Ensure directory exists
	dir := filepath.Dir(h.path)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return fmt.Errorf("failed to create history directory: %w", err)
	}

	// Handle response conversion for compatibility
	if _, ok := entry.Response.(string); !ok {
		// Response is complex type, convert to JSON string for storage
		data, err := json.Marshal(entry.Response)
		if err != nil {
			return fmt.Errorf("failed to marshal response: %w", err)
		}
		entry.Response = string(data)
	}

	data, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("failed to marshal history entry: %w", err)
	}

	if len(data)+1 > maxHistoryRecordBytes {
		return fmt.Errorf("history entry exceeds the %d-byte record limit", maxHistoryRecordBytes)
	}

	file, err := os.OpenFile(h.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("failed to open history file: %w", err)
	}
	defer closeFile(file)

	if _, err := file.WriteString(string(data) + "\n"); err != nil {
		return fmt.Errorf("failed to write history entry: %w", err)
	}

	return nil
}

// GetRecent returns the most recent history entries.
func (h *FileHistoryStore) GetRecent(limit int) ([]HistoryEntry, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	file, err := os.Open(h.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []HistoryEntry{}, nil
		}
		return nil, fmt.Errorf("failed to open history file: %w", err)
	}
	defer closeFile(file)

	if limit > 0 {
		entries, err := readRecentHistoryEntries(file, limit)
		if err != nil {
			return nil, fmt.Errorf("error reading history file: %w", err)
		}
		return entries, nil
	}

	entries, err := readHistoryEntries(file)
	if err != nil {
		return nil, fmt.Errorf("error reading history file: %w", err)
	}
	return entries, nil
}

// readHistoryEntries bounds each record while allowing later valid records.
func readHistoryEntries(input io.Reader) ([]HistoryEntry, error) {
	var entries []HistoryEntry
	err := walkHistoryEntries(input, func(entry HistoryEntry, _ int64) {
		entries = append(entries, entry)
	})
	return entries, err
}

// walkHistoryEntries shares bounded, malformed-record handling with session reads.
// The offset points to the first byte of the original JSONL record.
func walkHistoryEntries(input io.Reader, visit func(HistoryEntry, int64)) error {
	reader := bufio.NewReaderSize(input, 64*1024)
	var record []byte
	var offset, recordStart int64
	oversized := false
	for {
		fragment, err := reader.ReadSlice('\n')
		offset += int64(len(fragment))
		if !oversized {
			if len(record)+len(fragment) > maxHistoryRecordBytes {
				oversized = true
				record = nil
			} else {
				record = append(record, fragment...)
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil && err != io.EOF {
			return err
		}
		if !oversized {
			line := strings.TrimSpace(string(record))
			var entry HistoryEntry
			if line != "" && json.Unmarshal([]byte(line), &entry) == nil {
				visit(entry, recordStart)
			}
		}
		if err == io.EOF {
			return nil
		}
		record = record[:0]
		oversized = false
		recordStart = offset
	}
}

// Path returns the history file path.
func (h *FileHistoryStore) Path() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.path
}

// NewImageHistoryEntry creates a history entry for image generation.
func NewImageHistoryEntry(prompt string, imageData ImageData, model string) HistoryEntry {
	return HistoryEntry{
		Timestamp:   time.Now(),
		Prompt:      prompt,
		Response:    fmt.Sprintf("Generated image: %s", imageData.URL),
		Model:       model,
		ImageURL:    imageData.URL,
		ImageSize:   fmt.Sprintf("%dx%d", imageData.Width, imageData.Height),
		ImageFormat: imageData.Format,
		Type:        "image",
	}
}

// NewChatHistoryEntry creates a history entry for chat (sets type to "chat").
func NewChatHistoryEntry(timestamp time.Time, prompt, response, model string, usage Usage) HistoryEntry {
	return HistoryEntry{
		Timestamp:  timestamp,
		Prompt:     prompt,
		Response:   response,
		Model:      model,
		TokenUsage: usage,
		Type:       "chat",
	}
}

// NewWebHistoryEntry creates a history entry for web content fetching.
func NewWebHistoryEntry(id, prompt string, resp *WebReaderResponse, sources []string) HistoryEntry {
	return HistoryEntry{
		ID:        id,
		Timestamp: time.Now(),
		Prompt:    prompt,
		Response: map[string]interface{}{
			"url":         resp.ReaderResult.URL,
			"title":       resp.ReaderResult.Title,
			"description": resp.ReaderResult.Description,
			"content":     resp.ReaderResult.Content,
		},
		Model:      "web-reader",
		Type:       "web",
		WebSources: sources,
	}
}

// NewSearchHistoryEntry creates a history entry for web search.
func NewSearchHistoryEntry(timestamp time.Time, query string, resp *WebSearchResponse) HistoryEntry {
	return HistoryEntry{
		Timestamp: timestamp,
		Prompt:    fmt.Sprintf("search: %s", query),
		Response: map[string]interface{}{
			"query":        query,
			"result_count": len(resp.SearchResult),
			"results":      resp.SearchResult,
		},
		Model: "web-search",
		Type:  "web_search",
	}
}

// NewAudioHistoryEntry creates a history entry for audio transcription.
func NewAudioHistoryEntry(text string, model string) HistoryEntry {
	return HistoryEntry{
		Timestamp: time.Now(),
		Prompt:    "audio transcription",
		Response:  text,
		Model:     model,
		Type:      "audio",
	}
}

// NewTTSHistoryEntry creates a history entry for text-to-speech.
func NewTTSHistoryEntry(text string, voice string, model string) HistoryEntry {
	return HistoryEntry{
		Timestamp: time.Now(),
		Prompt:    text,
		Response:  fmt.Sprintf("TTS generated with voice: %s", voice),
		Model:     model,
		Type:      "tts",
	}
}

// NewEmbeddingHistoryEntry creates a history entry for embedding generation.
func NewEmbeddingHistoryEntry(text string, model string, dimensions int) HistoryEntry {
	return HistoryEntry{
		Timestamp: time.Now(),
		Prompt:    text,
		Response:  fmt.Sprintf("Embedding generated: %d dimensions", dimensions),
		Model:     model,
		Type:      "embedding",
	}
}
