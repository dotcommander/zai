package cmd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

func TestAdvancedAudioDurationLimit(t *testing.T) {
	path := writePCMWAVFixture(t, 31)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]string{"file_base64": base64.StdEncoding.EncodeToString(data)})
	if err != nil {
		t.Fatal(err)
	}

	short := writePCMWAVFixture(t, 1)
	for _, tc := range []struct {
		name string
		path string
		want bool
	}{
		{"long upload", path, true},
		{"inline recording", "", true},
		{"local file takes precedence", short, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			needsChunks, err := advancedAudioNeedsChunks(context.Background(), tc.path, body)
			if err != nil || needsChunks != tc.want {
				t.Fatalf("needsChunks=%v err=%v", needsChunks, err)
			}
		})
	}
}
