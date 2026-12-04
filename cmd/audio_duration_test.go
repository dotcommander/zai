package cmd

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func audioDurationProbeFixture(t *testing.T, seconds string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell executable fixture")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' '" + seconds + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "ffprobe"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestAudioDurationRoutesSmallLongRecordings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "minute.wav")
	if err := os.WriteFile(path, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		seconds string
		want    bool
	}{
		{"short", "12.5", false},
		{"boundary", "30", false},
		{"long", "60", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			audioDurationProbeFixture(t, test.seconds)
			got, err := preparedAudioNeedsChunks(context.Background(), path)
			if err != nil || got != test.want {
				t.Fatalf("needs chunks = %v, error = %v", got, err)
			}
		})
	}
}

func TestAudioDurationStreamEntryPointRejectsLongRecording(t *testing.T) {
	resetAudioFlags(t)
	t.Setenv("PATH", t.TempDir())
	audioStream = true
	audioFile = writePCMWAVFixture(t, 60)
	err := runAudioTranscription(audioCmd, nil)
	if err == nil || !strings.Contains(err.Error(), "without --stream") {
		t.Fatalf("long streaming recording error = %v", err)
	}
}

func writePCMWAVFixture(t *testing.T, seconds int) string {
	t.Helper()
	const sampleRate = 16000
	const byteRate = sampleRate * 2
	dataSize := uint32(seconds * byteRate)
	header := make([]byte, 44)
	copy(header, "RIFF")
	binary.LittleEndian.PutUint32(header[4:], dataSize+36)
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], 1)
	binary.LittleEndian.PutUint32(header[24:], sampleRate)
	binary.LittleEndian.PutUint32(header[28:], byteRate)
	binary.LittleEndian.PutUint16(header[32:], 2)
	binary.LittleEndian.PutUint16(header[34:], 16)
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[40:], dataSize)
	path := filepath.Join(t.TempDir(), "audio.wav")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(header); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Truncate(int64(len(header)) + int64(dataSize)); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAudioDurationPCMWAVWithoutProbe(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, seconds := range []int{12, 30, 60} {
		path := writePCMWAVFixture(t, seconds)
		got, err := preparedAudioNeedsChunks(context.Background(), path)
		if err != nil || got != (seconds > 30) {
			t.Fatalf("%d second WAV needs chunks = %v, error = %v", seconds, got, err)
		}
	}
}

func TestAudioDurationRejectsNonRegularInput(t *testing.T) {
	if _, err := preparedAudioNeedsChunks(context.Background(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("directory input error = %v", err)
	}
}

func TestAudioDurationPipedWAVFallsBackToProbe(t *testing.T) {
	audioDurationProbeFixture(t, "12")
	path := writePCMWAVFixture(t, 12)
	file, err := os.OpenFile(path, os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt([]byte{255, 255, 255, 255}, 4); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if needsChunks, err := preparedAudioNeedsChunks(context.Background(), path); err != nil || needsChunks {
		t.Fatalf("piped WAV needs chunks = %v, error = %v", needsChunks, err)
	}
}

func TestAudioDurationRejectsInvalidProbe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audio.mp3")
	if err := os.WriteFile(path, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, seconds := range []string{"N/A", "NaN", "+Inf", "-1", "0"} {
		t.Run(seconds, func(t *testing.T) {
			audioDurationProbeFixture(t, seconds)
			if _, err := preparedAudioNeedsChunks(context.Background(), path); err == nil {
				t.Fatal("invalid duration accepted")
			}
		})
	}
}

func TestAudioDurationValidatesGeneratedChunks(t *testing.T) {
	audioDurationProbeFixture(t, "31")
	path := filepath.Join(t.TempDir(), "source.wav")
	if err := os.WriteFile(path, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("PATH")
	// The script writes into the command's unique output directory.
	// Use parameter expansion so the fixture requires no external commands.
	script := "#!/bin/sh\nfor arg do output=\"$arg\"; done\nprefix=\"${output%chunk-*}\"\nprintf audio > \"${prefix}chunk-000000000.wav\"\n"
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := splitValidatedAudio(context.Background(), path, 25); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("invalid generated chunk error = %v", err)
	}
}
