package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/dotcommander/zai/internal/app"
)

// closeFile closes a file and logs any error.
func closeFile(file *os.File) {
	if err := file.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to close file: %v\n", err)
	}
} //nolint:errcheck // error is already handled in the function

var (
	audioFile     string
	audioModel    string
	audioPrompt   string
	audioLanguage string
	audioHotwords string
	audioStream   bool
	audioJSON     bool
	audioUserID   string
	// Preprocessing options
	audioVAD        bool   // Voice Activity Detection - remove silence
	audioVideo      string // YouTube video URL to transcribe
	audioPreprocess bool   // Auto-convert to optimal format (16kHz mono WAV)
	// Cache options
	audioResume         bool // Resume from previous partial transcription
	audioClearCache     bool // Clear cached transcription and start fresh
	audioRetryUncertain bool // Explicitly resubmit chunks with an unknown outcome
)

var audioCmd = &cobra.Command{
	Use:   "audio",
	Short: "Transcribe audio files to text",
	Long: `Transcribe audio files to text using Z.AI's GLM-ASR-2512 model.

Examples:
  zai audio -f recording.wav
  zai audio -f speech.mp3 --model glm-asr-2512
  zai audio -f interview.wav --prompt "Previous context"
  zai audio -f lecture.wav --hotwords "kubernetes,docker"
  zai audio --video https://youtu.be/abc123  # YouTube support
  zai audio -f recording.wav --vad  # Remove silence
  zai audio -f recording.wav --resume  # Resume partial transcription
  cat audio.wav | zai audio  # From stdin

Supported formats: .wav, .mp3, .mp4, .m4a, .flac, .aac, .ogg
Streaming limits: 25 MiB and 30 seconds. Longer or larger recordings are split for nonstreaming transcription.`,
	Args: cobra.NoArgs,
	RunE: runAudioTranscription,
}

func registerAudioCmd() {
	rootCmd.AddCommand(audioCmd)

	audioCmd.Flags().StringVarP(&audioFile, "file", "f", "", "Audio file path")
	audioCmd.Flags().StringVarP(&audioModel, "model", "m", "", "ASR model to use (default: config api.audio_model)")
	audioCmd.Flags().StringVarP(&audioPrompt, "prompt", "p", "", "Context from prior transcriptions (max 8000 chars)")
	audioCmd.Flags().StringVarP(&audioLanguage, "language", "l", "", "Language code (e.g., en, zh, ja)")
	audioCmd.Flags().StringVar(&audioHotwords, "hotwords", "", "Comma-separated domain vocabulary (max 100 items)")
	audioCmd.Flags().BoolVar(&audioStream, "stream", false, "Enable streaming transcription")
	audioCmd.Flags().BoolVar(&audioJSON, "json", false, "Output in JSON format")
	audioCmd.Flags().StringVar(&audioUserID, "user-id", "", "User ID for analytics (6-128 characters)")
	// Preprocessing flags
	audioCmd.Flags().BoolVar(&audioVAD, "vad", false, "Apply Voice Activity Detection to remove silence (reduces API costs)")
	audioCmd.Flags().StringVar(&audioVideo, "video", "", "YouTube video URL to transcribe")
	audioCmd.Flags().BoolVar(&audioPreprocess, "preprocess", true, "Auto-convert audio to optimal format (16kHz mono WAV)")
	// Cache flags
	audioCmd.Flags().BoolVar(&audioResume, "resume", false, "Resume from previous partial transcription")
	audioCmd.Flags().BoolVar(&audioRetryUncertain, "retry-uncertain", false, "With --resume, resubmit chunks whose previous outcome is unknown")
	audioCmd.Flags().BoolVar(&audioClearCache, "clear-cache", false, "Clear cached transcription and start fresh")
}

// sanitizePath validates and cleans a file path to prevent command injection.
func sanitizePath(path string) (string, error) {
	// Clean the path to remove any . and .. components
	cleanPath := filepath.Clean(path)

	// Check if the path exists and is a regular file
	info, err := os.Stat(cleanPath)
	if err != nil {
		return "", fmt.Errorf("invalid file path: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("path is not a regular file: %s", cleanPath)
	}

	// Check for suspicious patterns that could indicate command injection
	const suspiciousChars = "|;&$()`><{}*?'\"\\"
	if strings.ContainsAny(cleanPath, suspiciousChars) {
		return "", fmt.Errorf("path contains invalid characters: %s", cleanPath)
	}

	return cleanPath, nil
}

// checkFFmpeg verifies ffmpeg is installed before audio processing.
func checkFFmpeg() error {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return errors.New("ffmpeg required for audio processing\n  Install: brew install ffmpeg (macOS) | apt install ffmpeg (Linux) | choco install ffmpeg (Windows)")
	}
	return nil
}

func validateAudioResumeOptions() error {
	if audioRetryUncertain && (!audioResume || audioClearCache) {
		return errors.New("--retry-uncertain requires --resume and cannot be combined with --clear-cache")
	}
	return nil
}

func runAudioTranscription(cmd *cobra.Command, args []string) error { //nolint:gocognit,gocyclo // TODO: decompose into smaller functions
	if err := validateAudioResumeOptions(); err != nil {
		return err
	}
	if audioStream && audioJSON {
		return errors.New("--stream and --json cannot be combined")
	}
	// Use extended timeout for large audio files (10 min for long recordings)
	ctx, cancel := createContext(10 * time.Minute)
	defer cancel()

	// Setup temporary file management
	tempMgr := &TempFileManager{}
	defer tempMgr.Cleanup()

	// Determine audio source and get audio path
	source, err := determineAudioSource(ctx)
	if err != nil {
		return err
	}
	audioPath := source.Path
	if source.Owned {
		tempMgr.Add(audioPath)
	}

	if audioStream && shouldChunkFile(audioPath) {
		return errors.New("streaming audio exceeds 25 MiB; rerun without --stream for chunk processing")
	}

	// Preprocess audio if needed
	audioPath, err = preprocessAudioIfNeeded(ctx, audioPath, tempMgr)
	if err != nil {
		return err
	}

	needsChunks, err := preparedAudioNeedsChunks(ctx, audioPath)
	if err != nil {
		return err
	}
	if needsChunks {
		if audioStream {
			return errors.New("streaming audio exceeds 25 MiB or 30 seconds; rerun without --stream for chunk processing")
		}
		return handleLargeAudioFile(ctx, audioPath, tempMgr)
	}

	// Perform regular transcription for normal-sized files
	return performRegularTranscription(ctx, audioPath)
}

// determineAudioSource determines the audio source (YouTube, file, or stdin) and returns the path.
type audioSource struct {
	Path  string
	Owned bool
}

func determineAudioSource(ctx context.Context) (audioSource, error) {
	switch {
	case audioVideo != "":
		// YouTube source
		ytPath, err := downloadYouTubeAudio(ctx, audioVideo)
		if err != nil {
			return audioSource{}, fmt.Errorf("YouTube download failed: %w", err)
		}
		return audioSource{Path: ytPath, Owned: true}, nil
	case audioFile == "-" || (audioFile == "" && hasStdinData()):
		// Explicit -f - or auto-detected stdin
		// Read from stdin and write to temp file
		stdinPath, _, err := createTempAudioFile()
		if err != nil {
			return audioSource{}, fmt.Errorf("failed to create temp file: %w", err)
		}
		return audioSource{Path: stdinPath, Owned: true}, nil
	case audioFile != "":
		path, err := sanitizePath(audioFile)
		if err != nil {
			return audioSource{}, err
		}
		return audioSource{Path: path}, nil
	default:
		return audioSource{}, errors.New("audio file required: use -f <file> or --video <youtube_url>, or pipe via stdin")
	}
}

// preprocessAudioIfNeeded preprocesses audio if needed and returns the final audio path.
func preprocessAudioIfNeeded(ctx context.Context, audioPath string, tempMgr *TempFileManager) (string, error) {
	// Check ffmpeg before any processing that requires it
	needsFFmpeg := audioPreprocess || audioVAD
	if needsFFmpeg {
		if err := checkFFmpeg(); err != nil {
			return "", err
		}
	}

	// Preprocessing: convert to optimal format if needed
	if audioPreprocess || audioVAD {
		processedPath, err := preprocessAudio(ctx, audioPath, audioVAD)
		if err != nil {
			return "", fmt.Errorf("audio preprocessing failed: %w", err)
		}
		if processedPath != audioPath {
			tempMgr.Add(processedPath)
			return processedPath, nil
		}
	}

	return audioPath, nil
}

// shouldChunkFile checks if the audio file should be chunked based on size.
func shouldChunkFile(audioPath string) bool {
	info, err := os.Stat(audioPath)
	if err != nil {
		return false
	}
	return info.Size() > AudioFileSize
}

// handleLargeAudioFile handles large audio files by chunking them.
func handleLargeAudioFile(ctx context.Context, audioPath string, tempMgr *TempFileManager) error {
	// Check ffmpeg for splitting (required even if preprocessing was skipped)
	if err := checkFFmpeg(); err != nil {
		return err
	}

	fmt.Fprintln(os.Stderr, "Splitting audio into 25-second chunks...")
	chunks, err := splitValidatedAudio(ctx, audioPath, 25)
	if err != nil {
		return fmt.Errorf("failed to chunk audio: %w", err)
	}
	tempMgr.AddAll(chunks)
	tempMgr.Add(filepath.Dir(chunks[0]))

	// Create client once for all chunk processing
	client := newClientWithoutHistory()

	// Transcribe each chunk and combine
	return transcribeChunks(ctx, client, chunks)
}

// performRegularTranscription performs transcription for normal-sized audio files.
func performRegularTranscription(ctx context.Context, audioPath string) error {
	// Create client
	client := newClientWithoutHistory()

	// Build transcription options
	opts := buildTranscriptionOptions()

	// Perform transcription
	var resp *app.TranscriptionResponse
	var err error
	if audioStream {
		resp, err = client.TranscribeAudioStream(ctx, audioPath, opts, func(delta string) {
			fmt.Print(delta)
		})
		fmt.Println()
	} else {
		resp, err = client.TranscribeAudio(ctx, audioPath, opts)
	}
	if err != nil {
		return fmt.Errorf("transcription failed: %w", err)
	}

	// Output results
	if !audioStream {
		outputTranscriptionResult(resp)
	}

	// Save to history (non-blocking)
	saveAudioToHistory(resp)

	return nil
}

// buildTranscriptionOptions builds the transcription options from command flags.
func buildTranscriptionOptions() app.TranscriptionOptions {
	model := audioModel
	if model == "" {
		model = getModelWithDefault("api.audio_model", "glm-asr-2512")
	}
	opts := app.TranscriptionOptions{
		Model:    model,
		Prompt:   audioPrompt,
		Stream:   audioStream,
		UserID:   audioUserID,
		Hotwords: parseHotwords(audioHotwords),
	}

	// Handle language via prompt if provided
	if audioLanguage != "" {
		if opts.Prompt != "" {
			opts.Prompt = "Language: " + audioLanguage + ". " + opts.Prompt
		} else {
			opts.Prompt = "Language: " + audioLanguage
		}
	}

	return opts
}

// outputTranscriptionResult outputs the transcription result in the requested format.
func outputTranscriptionResult(resp *app.TranscriptionResponse) {
	if audioJSON {
		output := map[string]interface{}{
			"id":      resp.ID,
			"model":   resp.Model,
			"text":    resp.Text,
			"created": resp.Created,
		}
		data, err := json.MarshalIndent(output, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to marshal JSON: %v\n", err)
			return
		}
		fmt.Println(string(data))
	} else {
		fmt.Println(resp.Text)
	}
}

// saveAudioToHistory saves the transcription result to history.
func saveAudioToHistory(resp *app.TranscriptionResponse) {
	history := app.NewFileHistoryStore("")
	entry := app.NewAudioHistoryEntry(resp.Text, resp.Model)
	if err := history.Save(entry); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: Failed to save to history: %v\n", err)
	}
}

// chunkResult holds the result of transcribing a single chunk.
type chunkResult struct {
	index     int
	text      string
	err       error
	uncertain bool
}

// transcribeChunks owns its checkpoint until every worker has stopped and every
// successful response has been saved, including responses arriving after failure.
func transcribeChunks(ctx context.Context, client *app.Client, chunks []string) error {
	opts := buildTranscriptionOptions()
	opts.Stream = false
	cachePath, err := audioCheckpointPath(chunks, opts, audioPreprocess, audioVAD, client.AudioEndpoint())
	if err != nil {
		return fmt.Errorf("prepare audio checkpoint: %w", err)
	}
	lock, err := lockAudioCheckpoint(cachePath)
	if err != nil {
		return err
	}
	defer closeFile(lock)
	cache, err := prepareAudioCheckpoint(cachePath, audioResume, audioClearCache, audioRetryUncertain)
	if err != nil {
		return err
	}

	pending := []int{}
	for i := range chunks {
		if _, ok := cache.Chunks[i]; !ok {
			pending = append(pending, i)
		}
	}
	if len(pending) == 0 {
		fmt.Fprintf(os.Stderr, "All %d chunks already transcribed (from cache)\n", len(chunks))
	} else {
		fmt.Fprintf(os.Stderr, "Processing %d chunks in parallel...\n", len(pending))
	}

	previousUncertain := maps.Clone(cache.Uncertain)
	var checkpointMu sync.Mutex
	before := func(index int) error {
		checkpointMu.Lock()
		defer checkpointMu.Unlock()
		if err := appendAudioRecord(cachePath, audioChunkRecord{Index: index, Pending: true}); err != nil {
			return fmt.Errorf("record chunk submission: %w", err)
		}
		cache.Uncertain[index] = true
		return nil
	}
	var firstErr error
	for res := range transcribeParallelWithOptions(ctx, client, chunks, pending, opts, before) {
		if res.err != nil {
			checkpointMu.Lock()
			if !res.uncertain && !previousUncertain[res.index] {
				delete(cache.Uncertain, res.index)
				if err := appendAudioRecord(cachePath, audioChunkRecord{Index: res.index, Rejected: true}); err != nil {
					firstErr = errors.Join(firstErr, fmt.Errorf("save rejected chunk %d: %w", res.index+1, err))
				}
			}
			checkpointMu.Unlock()
			if firstErr == nil {
				firstErr = fmt.Errorf("chunk %d failed: %w", res.index+1, res.err)
			}
			continue
		}
		checkpointMu.Lock()
		cache.Chunks[res.index] = res.text
		delete(cache.Uncertain, res.index)
		err := appendAudioChunk(cachePath, res.index, res.text)
		checkpointMu.Unlock()
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("save chunk %d checkpoint: %w", res.index+1, err)
		}
	}
	if len(pending) > 0 {
		if err := compactAudioCache(cachePath, cache); err != nil {
			firstErr = errors.Join(firstErr, fmt.Errorf("save audio checkpoint: %w", err))
		}
	}
	if firstErr != nil {
		return firstErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	var fullText strings.Builder
	for i := range chunks {
		text, ok := cache.Chunks[i]
		if !ok {
			return fmt.Errorf("chunk %d has no completed transcription", i+1)
		}
		if i != 0 {
			fullText.WriteByte('\n')
		}
		fullText.WriteString(text)
	}
	if audioJSON {
		data, err := json.MarshalIndent(map[string]string{"model": opts.Model, "text": fullText.String()}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
	} else {
		fmt.Println(fullText.String())
	}
	return nil
}

// Each chunk is submitted once. Any response error may follow an accepted request,
// so the worker reports the ambiguity and stops dispatching further work.
func transcribeParallelWithOptions(ctx context.Context, client app.AudioClient, chunks []string, pendingIndices []int, opts app.TranscriptionOptions, before func(int) error) <-chan chunkResult {
	workerCtx, cancel := context.WithCancel(ctx)
	results := make(chan chunkResult, len(pendingIndices))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if workerCtx.Err() != nil {
					return
				}
				if before != nil {
					if err := before(idx); err != nil {
						results <- chunkResult{index: idx, err: err}
						cancel()
						return
					}
				}
				resp, err := client.TranscribeAudio(ctx, chunks[idx], opts)
				if err != nil {
					uncertain := audioSubmissionUncertain(err)
					if uncertain {
						err = fmt.Errorf("submission outcome may be unknown; no automatic retry: %w", err)
					}
					results <- chunkResult{index: idx, err: err, uncertain: uncertain}
					cancel()
					return
				}
				results <- chunkResult{index: idx, text: resp.Text}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, idx := range pendingIndices {
			select {
			case jobs <- idx:
			case <-workerCtx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		cancel()
		close(results)
	}()
	return results
}

// preprocessAudio converts audio to optimal format and optionally applies VAD.
func preprocessAudio(ctx context.Context, inputPath string, applyVAD bool) (string, error) {
	// Sanitize input path to prevent command injection
	sanitizedPath, err := sanitizePath(inputPath)
	if err != nil {
		return "", fmt.Errorf("input path validation failed: %w", err)
	}

	// Check if already optimal WAV
	ext := strings.ToLower(filepath.Ext(sanitizedPath))
	if ext == ".wav" && !applyVAD {
		return sanitizedPath, nil
	}

	tempDir := os.TempDir()
	outputPath := filepath.Join(tempDir, fmt.Sprintf("zai-audio-processed-%d.wav", time.Now().UnixNano()))

	args := []string{
		"-hide_banner",
		"-loglevel", "error",
		"-y", "-i", inputPath,
		"-vn",                  // No video
		"-acodec", "pcm_s16le", // 16-bit PCM
		"-ar", "16000", // 16kHz sample rate (optimal for speech)
		"-ac", "1", // Mono
	}

	// Apply VAD filter if requested
	if applyVAD {
		args = append(args, "-af", "silenceremove=start_periods=1:start_duration=1:start_threshold=-50dB:detection=peak,aformat=dblp,areverse,silenceremove=start_periods=1:start_duration=1:start_threshold=-50dB:detection=peak,aformat=dblp,areverse")
	}

	args = append(args, outputPath)

	cmd := exec.CommandContext(ctx, "ffmpeg", args...) //nolint:gosec // G204: ffmpeg binary is hardcoded, args are controlled
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("ffmpeg failed: %w (is ffmpeg installed?)", err)
	}

	return outputPath, nil
}

// downloadYouTubeAudio downloads audio from a YouTube video using yt-dlp.
func downloadYouTubeAudio(ctx context.Context, url string) (string, error) {
	// Check if yt-dlp is available
	if _, err := exec.LookPath("yt-dlp"); err != nil {
		return "", fmt.Errorf("yt-dlp not found (required for YouTube): %w", err)
	}

	tempDir := os.TempDir()
	outputPath := filepath.Join(tempDir, fmt.Sprintf("zai-yt-audio-%d.%%(ext)s", time.Now().UnixNano()))

	args := []string{
		"-x",                    // Extract audio
		"--audio-format", "wav", // Convert to WAV
		"--audio-quality", "0", // Best quality
		"-o", outputPath,
		url,
	}

	cmd := exec.CommandContext(ctx, "yt-dlp", args...) //nolint:gosec // G204: yt-dlp binary is hardcoded, args are controlled
	cmd.Stdout = os.Stderr                             // yt-dlp progress to stderr
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("yt-dlp failed: %w", err)
	}

	// Find the downloaded file (replace %(ext)s with actual extension)
	globPattern := strings.Replace(outputPath, "%(ext)s", "*", 1)
	matches, err := filepath.Glob(globPattern)
	if err != nil || len(matches) == 0 {
		return "", errors.New("yt-dlp did not produce any audio file")
	}

	return matches[0], nil
}

// createTempAudioFile reads stdin and writes to a temp file.
func createTempAudioFile() (string, func(), error) {
	limitedReader := io.LimitReader(os.Stdin, AudioFileSize+1)
	data, err := io.ReadAll(limitedReader)
	if err != nil {
		return "", nil, fmt.Errorf("failed to read stdin: %w", err)
	}
	if len(data) == 0 {
		return "", nil, errors.New("no audio data in stdin")
	}
	if len(data) > AudioFileSize {
		return "", nil, fmt.Errorf("audio data exceeds maximum size of %d bytes", AudioFileSize)
	}

	// Create temp file with .wav extension
	tempDir := os.TempDir()
	tempFile := filepath.Join(tempDir, fmt.Sprintf("zai-audio-stdin-%d.wav", time.Now().UnixNano()))

	if err := os.WriteFile(tempFile, data, 0600); err != nil {
		return "", nil, fmt.Errorf("failed to write temp file: %w", err)
	}

	cleanup := func() {
		_ = os.Remove(tempFile)
	}

	return tempFile, cleanup, nil
}

// TempFileManager tracks temporary files for cleanup.
type TempFileManager struct {
	files []string
}

// Add registers a file for cleanup.
func (m *TempFileManager) Add(path string) {
	m.files = append(m.files, path)
}

// AddAll registers multiple files for cleanup.
func (m *TempFileManager) AddAll(paths []string) {
	m.files = append(m.files, paths...)
}

// Cleanup removes all registered files.
func (m *TempFileManager) Cleanup() {
	for _, f := range m.files {
		_ = os.Remove(f)
	}
}

// parseHotwords parses comma-separated hotwords into a slice.
func parseHotwords(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	hotwords := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			hotwords = append(hotwords, p)
		}
	}
	// Limit to 100 items
	if len(hotwords) > 100 {
		hotwords = hotwords[:100]
	}
	return hotwords
}
