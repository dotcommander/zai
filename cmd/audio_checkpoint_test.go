package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dotcommander/zai/internal/app"
)

func TestAuditAudioCheckpointProcessLock(t *testing.T) {
	if os.Getenv("ZAI_TEST_AUDIO_LOCK") != "" {
		lock, err := lockAudioCheckpoint(os.Getenv("ZAI_TEST_AUDIO_LOCK"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		defer lock.Close()
		fmt.Println("locked")
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	path := filepath.Join(t.TempDir(), "audio.json")
	child := exec.Command(os.Args[0], "-test.run=^TestAuditAudioCheckpointProcessLock$")
	child.Env = append(os.Environ(), "ZAI_TEST_AUDIO_LOCK="+path)
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	})
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "locked\n" {
		t.Fatalf("child lock: %q, %v", line, err)
	}
	if lock, err := lockAudioCheckpoint(path); err == nil {
		lock.Close()
		t.Fatal("second process acquired active checkpoint")
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	lock, err := lockAudioCheckpoint(path)
	if err != nil {
		t.Fatalf("lock survived crashed owner: %v", err)
	}
	lock.Close()
}

func TestAuditAudioCheckpointIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.wav"), filepath.Join(dir, "second.wav")
	for path, body := range map[string]string{first: "first", second: "second"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	opts := app.TranscriptionOptions{Model: "model-a", Prompt: "English", Hotwords: []string{"term"}}
	base, err := audioCheckpointPath([]string{first, second}, opts, true, false, "https://api.example")
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func() (string, error){
		"model": func() (string, error) {
			changed := opts
			changed.Model = "model-b"
			return audioCheckpointPath([]string{first, second}, changed, true, false, "https://api.example")
		},
		"prompt": func() (string, error) {
			changed := opts
			changed.Prompt = "French"
			return audioCheckpointPath([]string{first, second}, changed, true, false, "https://api.example")
		},
		"hotwords": func() (string, error) {
			changed := opts
			changed.Hotwords = []string{"other"}
			return audioCheckpointPath([]string{first, second}, changed, true, false, "https://api.example")
		},
		"vad": func() (string, error) {
			return audioCheckpointPath([]string{first, second}, opts, true, true, "https://api.example")
		},
		"preprocess": func() (string, error) {
			return audioCheckpointPath([]string{first, second}, opts, false, false, "https://api.example")
		},
		"endpoint": func() (string, error) {
			return audioCheckpointPath([]string{first, second}, opts, true, false, "https://other.example")
		},
		"layout": func() (string, error) {
			return audioCheckpointPath([]string{second, first}, opts, true, false, "https://api.example")
		},
	} {
		t.Run(name, func(t *testing.T) {
			path, err := change()
			if err != nil || path == base {
				t.Fatalf("identity=%q, base=%q, error=%v", path, base, err)
			}
		})
	}
}

func TestAuditAudioCheckpointFreshResumeAndUncertainty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audio.json")
	if err := appendAudioChunk(path, 0, "saved"); err != nil {
		t.Fatal(err)
	}
	cache, err := prepareAudioCheckpoint(path, true, false, false)
	if err != nil || cache.Chunks[0] != "saved" {
		t.Fatalf("resume=%#v, %v", cache, err)
	}
	cache, err = prepareAudioCheckpoint(path, false, false, false)
	if err != nil || len(cache.Chunks) != 0 {
		t.Fatalf("fresh=%#v, %v", cache, err)
	}
	if err := appendAudioRecord(path, audioChunkRecord{Index: 1, Pending: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareAudioCheckpoint(path, true, false, false); err == nil || !strings.Contains(err.Error(), "chunk 2") {
		t.Fatalf("ambiguous resume: %v", err)
	}
	retry, err := prepareAudioCheckpoint(path, true, false, true)
	if err != nil || !retry.Uncertain[1] {
		t.Fatalf("explicit retry lost pending evidence: %#v, %v", retry, err)
	}
	if _, err := prepareAudioCheckpoint(path, true, false, false); err == nil {
		t.Fatal("retry authorization cleared persisted uncertainty")
	}
	if _, err := prepareAudioCheckpoint(path, true, true, false); err != nil {
		t.Fatalf("explicit reset: %v", err)
	}
}

type auditAudioClient struct {
	calls atomic.Int32
}

func (c *auditAudioClient) TranscribeAudio(context.Context, string, app.TranscriptionOptions) (*app.TranscriptionResponse, error) {
	c.calls.Add(1)
	return nil, errors.New("accepted response was lost")
}

func TestAuditAudioChunkDoesNotRetry(t *testing.T) {
	t.Parallel()
	client := &auditAudioClient{}
	results := transcribeParallelWithOptions(t.Context(), client, []string{"chunk.wav"}, []int{0}, app.TranscriptionOptions{}, nil)
	var count int
	for result := range results {
		count++
		if result.err == nil || !strings.Contains(result.err.Error(), "unknown") {
			t.Fatalf("result=%+v", result)
		}
	}
	if client.calls.Load() != 1 || count != 1 {
		t.Fatalf("calls=%d, results=%d", client.calls.Load(), count)
	}
}

func TestAuditAudioSubmissionClassification(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		err       error
		uncertain bool
	}{
		{"local input", &app.AudioRequestError{Err: os.ErrNotExist}, false},
		{"missing key", &app.AudioRequestError{Err: errors.New("missing key")}, false},
		{"unauthorized", &app.APIError{StatusCode: 401}, false},
		{"rate limited", &app.APIError{StatusCode: 429}, false},
		{"request timeout", &app.APIError{StatusCode: 408}, true},
		{"conflict", &app.APIError{StatusCode: 409}, true},
		{"server failure", &app.APIError{StatusCode: 500}, true},
		{"lost response", io.ErrUnexpectedEOF, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := audioSubmissionUncertain(fmt.Errorf("wrapped: %w", test.err)); got != test.uncertain {
				t.Fatalf("uncertain=%v want=%v", got, test.uncertain)
			}
		})
	}
}

func TestAuditAudioDrainsSuccessAndPreservesUncertainRetry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	model, prompt, resume, clear, retry, preprocess, vad := audioModel, audioPrompt, audioResume, audioClearCache, audioRetryUncertain, audioPreprocess, audioVAD
	defer func() {
		audioModel, audioPrompt, audioResume, audioClearCache, audioRetryUncertain, audioPreprocess, audioVAD = model, prompt, resume, clear, retry, preprocess, vad
	}()
	audioModel, audioPrompt, audioResume, audioClearCache, audioRetryUncertain, audioPreprocess, audioVAD = "model-a", "", false, false, false, false, false
	dir := t.TempDir()
	chunks := []string{filepath.Join(dir, "first.wav"), filepath.Join(dir, "second.wav")}
	for _, path := range chunks {
		if err := os.WriteFile(path, []byte(filepath.Base(path)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	started := make(chan struct{})
	releaseSuccess := make(chan struct{})
	var mode atomic.Int32
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			http.Error(w, "bad multipart", http.StatusBadRequest)
			return
		}
		file.Close()
		if mode.Load() == 0 {
			if header.Filename == "first.wav" {
				select {
				case <-started:
				case <-r.Context().Done():
					return
				}
				http.Error(w, "ambiguous", http.StatusInternalServerError)
				close(releaseSuccess)
				return
			}
			close(started)
			select {
			case <-releaseSuccess:
			case <-r.Context().Done():
				t.Error("submitted sibling was canceled after another failed")
				return
			}
		} else if mode.Load() == 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(app.TranscriptionResponse{Text: "completed " + header.Filename})
	}))
	defer server.Close()
	client := app.NewClient(app.ClientConfig{BaseURL: server.URL, APIKey: "test"}, app.NewLogger(false), nil, server.Client())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := transcribeChunks(ctx, client, chunks); err == nil {
		t.Fatal("ambiguous request reported success")
	}
	opts := buildTranscriptionOptions()
	opts.Stream = false
	path, err := audioCheckpointPath(chunks, opts, false, false, client.AudioEndpoint())
	if err != nil {
		t.Fatal(err)
	}
	cache, err := loadCache(path)
	if err != nil || cache.Chunks[1] != "completed second.wav" || !cache.Uncertain[0] {
		t.Fatalf("drained cache=%#v, error=%v", cache, err)
	}
	audioResume = true
	if err := transcribeChunks(ctx, client, chunks); err == nil || calls.Load() != 2 {
		t.Fatalf("plain resume replayed unknown submission: calls=%d error=%v", calls.Load(), err)
	}
	audioRetryUncertain = true
	mode.Store(1)
	if err := transcribeChunks(ctx, client, chunks); err == nil || calls.Load() != 3 {
		t.Fatalf("rejected explicit retry: calls=%d error=%v", calls.Load(), err)
	}
	audioRetryUncertain = false
	if err := transcribeChunks(ctx, client, chunks); err == nil || calls.Load() != 3 {
		t.Fatalf("rejected retry settled prior uncertainty: calls=%d error=%v", calls.Load(), err)
	}
	audioRetryUncertain = true
	mode.Store(2)
	if err := transcribeChunks(ctx, client, chunks); err != nil || calls.Load() != 4 {
		t.Fatalf("explicit recovery: calls=%d error=%v", calls.Load(), err)
	}
	cache, err = loadCache(path)
	if err != nil || len(cache.Chunks) != 2 || len(cache.Uncertain) != 0 {
		t.Fatalf("recovered cache=%#v, error=%v", cache, err)
	}
}

func TestAuditAudioChunkEntrypointResume(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	model, prompt, resume, clear, preprocess, vad, jsonOutput := audioModel, audioPrompt, audioResume, audioClearCache, audioPreprocess, audioVAD, audioJSON
	defer func() {
		audioModel, audioPrompt, audioResume, audioClearCache, audioPreprocess, audioVAD, audioJSON = model, prompt, resume, clear, preprocess, vad, jsonOutput
	}()
	audioModel, audioPrompt, audioResume, audioClearCache, audioPreprocess, audioVAD, audioJSON = "model-a", "", false, false, false, false, false
	chunk := filepath.Join(t.TempDir(), "chunk.wav")
	if err := os.WriteFile(chunk, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	var reject atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if reject.Load() {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(app.TranscriptionResponse{Text: "complete"})
	}))
	defer server.Close()
	client := app.NewClient(app.ClientConfig{BaseURL: server.URL, APIKey: "test"}, app.NewLogger(false), nil, server.Client())
	for _, test := range []struct {
		resume bool
		model  string
		calls  int32
	}{{false, "model-a", 1}, {true, "model-a", 1}, {false, "model-a", 2}, {true, "model-b", 3}} {
		audioResume, audioModel = test.resume, test.model
		if err := transcribeChunks(t.Context(), client, []string{chunk}); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != test.calls {
			t.Fatalf("resume=%v model=%s calls=%d want=%d", test.resume, test.model, calls.Load(), test.calls)
		}
	}
	audioResume, audioModel = false, "model-c"
	reject.Store(true)
	if err := transcribeChunks(t.Context(), client, []string{chunk}); err == nil {
		t.Fatal("rejection reported success")
	}
	audioResume = true
	reject.Store(false)
	if err := transcribeChunks(t.Context(), client, []string{chunk}); err != nil || calls.Load() != 5 {
		t.Fatalf("definitive rejection fenced resume: calls=%d, error=%v", calls.Load(), err)
	}
}
