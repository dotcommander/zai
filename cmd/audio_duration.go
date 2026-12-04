package cmd

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const maxTranscriptionAudioSeconds = 30

// Allow local media containers while excluding playlist and script demuxers.
const transcriptionDemuxers = "wav,mp3,mov,mp4,m4a,3gp,3g2,mj2,flac,aac,ogg,matroska,webm"

// Probe the prepared file because conversion and silence removal change duration.
func preparedAudioNeedsChunks(ctx context.Context, path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, fmt.Errorf("inspect prepared audio: %w", err)
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("prepared audio must be a regular file")
	}
	if info.Size() > AudioFileSize {
		return true, nil
	}
	seconds, err := probeAudioDuration(ctx, path)
	if err != nil {
		return false, err
	}
	return seconds > maxTranscriptionAudioSeconds, nil
}

func probeAudioDuration(ctx context.Context, path string) (float64, error) {
	if seconds, supported, err := pcmWAVDuration(path); supported || err != nil {
		return seconds, err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return 0, fmt.Errorf("resolve audio path: %w", err)
	}
	command := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", transcriptionDemuxers, "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", absolute) //nolint:gosec // Executable and flags are fixed; the selected audio path is a separate argument.
	output, err := command.Output()
	if err != nil {
		return 0, fmt.Errorf("inspect audio duration with ffprobe (installed with ffmpeg): %w", err)
	}
	seconds, err := strconv.ParseFloat(strings.TrimSpace(string(output)), 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 {
		return 0, errors.New("ffprobe returned an invalid audio duration")
	}
	return seconds, nil
}

// PCM WAV carries an exact byte rate, so ordinary WAV uploads need no probe tool.
func pcmWAVDuration(path string) (float64, bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, false, err
	}
	defer closeFile(file)
	info, err := file.Stat()
	if err != nil {
		return 0, false, err
	}
	var header [12]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return 0, false, nil
	}
	if string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE" {
		return 0, false, nil
	}
	riffSize := binary.LittleEndian.Uint32(header[4:8])
	if riffSize == 0xffffffff {
		return 0, false, nil // ffmpeg may use an unknown length when WAV is piped.
	}
	end := int64(riffSize) + 8
	if end > info.Size() || end < 12 {
		return 0, true, errors.New("invalid WAV length")
	}
	var byteRate uint32
	var dataBytes int64
	for offset := int64(12); offset+8 <= end; {
		var chunk [8]byte
		if _, err := file.ReadAt(chunk[:], offset); err != nil {
			return 0, true, fmt.Errorf("read WAV chunk: %w", err)
		}
		size := int64(binary.LittleEndian.Uint32(chunk[4:]))
		offset += 8
		if size > end-offset {
			return 0, true, errors.New("invalid WAV chunk length")
		}
		switch string(chunk[:4]) {
		case "fmt ":
			if size < 16 {
				return 0, true, errors.New("invalid WAV format chunk")
			}
			var format [16]byte
			if _, err := file.ReadAt(format[:], offset); err != nil {
				return 0, true, fmt.Errorf("read WAV format: %w", err)
			}
			if binary.LittleEndian.Uint16(format[:2]) != 1 {
				return 0, false, nil
			}
			byteRate = binary.LittleEndian.Uint32(format[8:12])
			sampleRate := uint64(binary.LittleEndian.Uint32(format[4:8]))
			blockAlign := uint64(binary.LittleEndian.Uint16(format[12:14]))
			if byteRate == 0 || uint64(byteRate) != sampleRate*blockAlign {
				return 0, true, errors.New("invalid PCM WAV byte rate")
			}
		case "data":
			dataBytes += size
		}
		offset += size + size%2
	}
	if byteRate == 0 || dataBytes == 0 {
		return 0, true, errors.New("WAV has no PCM audio data")
	}
	return float64(dataBytes) / float64(byteRate), true, nil
}

// Normalize the split output so high-bitrate input also fits the byte limit.
// The caller owns successful output files and their enclosing directory.
func splitValidatedAudio(ctx context.Context, inputPath string, chunkDuration int) ([]string, error) {
	if chunkDuration <= 0 || chunkDuration > maxTranscriptionAudioSeconds {
		return nil, errors.New("audio chunk duration must be between 1 and 30 seconds")
	}
	absolute, err := filepath.Abs(inputPath)
	if err != nil {
		return nil, fmt.Errorf("resolve audio path: %w", err)
	}
	dir, err := os.MkdirTemp("", "zai-chunks-*")
	if err != nil {
		return nil, err
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(dir)
		}
	}()
	pattern := filepath.Join(dir, "chunk-%09d.wav")
	command := exec.CommandContext(ctx, "ffmpeg",
		"-hide_banner", "-loglevel", "error", "-protocol_whitelist", "file", "-format_whitelist", transcriptionDemuxers, "-i", absolute,
		"-map", "0:a:0", "-vn", "-acodec", "pcm_s16le", "-ar", "16000", "-ac", "1",
		"-f", "segment", "-segment_time", strconv.Itoa(chunkDuration), "-reset_timestamps", "1", pattern) //nolint:gosec // Executable and flags are fixed; input and owned output paths are separate arguments.
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("split audio with ffmpeg: %w", err)
	}
	chunks, err := filepath.Glob(filepath.Join(dir, "chunk-*.wav"))
	if err != nil {
		return nil, err
	}
	if len(chunks) == 0 {
		return nil, errors.New("no audio chunks generated")
	}
	for _, chunk := range chunks {
		tooLarge, err := preparedAudioNeedsChunks(ctx, chunk)
		if err != nil {
			return nil, fmt.Errorf("validate generated chunk: %w", err)
		}
		if tooLarge {
			return nil, errors.New("generated audio chunk exceeds the 25 MiB or 30 second limit")
		}
	}
	complete = true
	return chunks, nil
}
