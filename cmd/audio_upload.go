package cmd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// The provider gives a multipart file precedence over file_base64.
func advancedAudioNeedsChunks(ctx context.Context, upload string, body json.RawMessage) (bool, error) {
	if upload != "" {
		return preparedAudioNeedsChunks(ctx, upload)
	}
	var input struct {
		Audio string `json:"file_base64"`
	}
	if err := json.Unmarshal(body, &input); err != nil {
		return false, fmt.Errorf("read audio request: %w", err)
	}
	if input.Audio == "" {
		return false, nil
	}

	// Probe the same bytes that will be submitted. Keep only a bounded
	// temporary file even if the JSON contains a much larger recording.
	encoded := input.Audio
	if strings.HasPrefix(encoded, "data:") {
		header, payload, ok := strings.Cut(encoded, ",")
		if !ok || !strings.HasSuffix(header, ";base64") {
			return false, fmt.Errorf("invalid audio data URI")
		}
		encoded = payload
	}
	encoding := base64.StdEncoding
	if len(encoded)%4 != 0 && !strings.ContainsAny(encoded, "\r\n=") {
		encoding = base64.RawStdEncoding
	}
	audio, err := os.CreateTemp("", "zai-upload-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(audio.Name()) //nolint:errcheck // Temporary validation copy.
	reader := base64.NewDecoder(encoding, strings.NewReader(encoded))
	n, copyErr := io.Copy(audio, io.LimitReader(reader, AudioFileSize+1))
	closeErr := audio.Close()
	if copyErr != nil {
		return false, fmt.Errorf("decode audio file_base64: %w", copyErr)
	}
	if closeErr != nil {
		return false, closeErr
	}
	if n > AudioFileSize {
		return true, nil
	}
	return preparedAudioNeedsChunks(ctx, audio.Name())
}
