package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/dotcommander/zai/internal/app"
)

// Hash effective options and every prepared chunk so a checkpoint can only be
// resumed for the exact request and layout that produced it. The v2 namespace
// deliberately excludes older checkpoints whose options were never recorded.
func audioCheckpointPath(chunks []string, opts app.TranscriptionOptions, preprocess, vad bool, endpoint string) (string, error) {
	hash := sha256.New()
	metadata, err := json.Marshal(struct {
		Options    app.TranscriptionOptions
		Preprocess bool
		VAD        bool
		Endpoint   string
	}{opts, preprocess, vad, endpoint})
	if err != nil {
		return "", err
	}
	_, _ = hash.Write(metadata)
	for _, path := range chunks {
		file, err := os.Open(path)
		if err != nil {
			return "", err
		}
		chunkHash := sha256.New()
		_, readErr := io.Copy(chunkHash, file)
		closeErr := file.Close()
		if readErr != nil {
			return "", readErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		_, _ = hash.Write(chunkHash.Sum(nil))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".cache", "zai", "audio")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "v2-"+hex.EncodeToString(hash.Sum(nil))+".json"), nil
}

func prepareAudioCheckpoint(path string, resume, clear, retryUncertain bool) (*AudioCache, error) {
	if !resume || clear {
		if err := clearAudioCache(path); err != nil {
			return nil, fmt.Errorf("reset audio checkpoint: %w", err)
		}
		return &AudioCache{Chunks: make(map[int]string), Uncertain: make(map[int]bool)}, nil
	}
	cache, err := loadCache(path)
	if err != nil {
		return nil, fmt.Errorf("read audio checkpoint: %w", err)
	}
	for index, uncertain := range cache.Uncertain {
		if uncertain && !retryUncertain {
			return nil, fmt.Errorf("chunk %d has an unknown submission outcome; resume cannot resubmit it; use --resume --retry-uncertain after deciding to submit these chunks again", index+1)
		}
	}
	if cache.Uncertain == nil {
		cache.Uncertain = make(map[int]bool)
	}
	return cache, nil
}

// The lock inode is retained across invocations. Removing it would allow two
// processes to lock different inodes for the same checkpoint.
func lockAudioCheckpoint(path string) (*os.File, error) {
	file, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockAudioFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("audio checkpoint is active in another process: %w", err)
	}
	return file, nil
}

func audioSubmissionUncertain(err error) bool {
	var requestErr *app.AudioRequestError
	if errors.As(err, &requestErr) {
		return false
	}
	var apiErr *app.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 {
		return apiErr.StatusCode == 408 || apiErr.StatusCode == 409
	}
	return true
}
