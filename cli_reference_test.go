package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dotcommander/zai/internal/app"
)

// Each CLI invocation starts main in a fresh process, including Viper startup.
func TestReferenceCLIProcess(t *testing.T) {
	// Serial because this helper changes process arguments before entering main.
	if os.Getenv("ZAI_REFERENCE_PROCESS") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Args = append([]string{"zai"}, os.Args[i+1:]...)
			main()
			os.Exit(0)
		}
	}
	os.Exit(2)
}

type referenceRequest struct {
	Path string
	Body map[string]interface{}
}

type referenceCLI struct {
	t        *testing.T
	home     string
	config   string
	server   *httptest.Server
	mu       sync.Mutex
	requests []referenceRequest
}

func newReferenceCLI(t *testing.T) *referenceCLI {
	t.Helper()
	c := &referenceCLI{t: t, home: t.TempDir()}
	c.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode provider request: %v", err)
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		c.mu.Lock()
		c.requests = append(c.requests, referenceRequest{r.URL.Path, body})
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/reader"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"reader_result": map[string]interface{}{"title": "fixture page", "content": "URL_BODY", "url": body["url"]}})
		case strings.HasSuffix(r.URL.Path, "/web_search"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"search_result": []map[string]string{{"title": "fixture search", "content": "SEARCH_BODY", "link": "https://example.test/source"}}})
		case strings.HasSuffix(r.URL.Path, "/images/generations"), strings.HasSuffix(r.URL.Path, "/videos/generations"):
			// Stop after inspecting the submitted media request, before downloads/polling.
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"error": map[string]string{"code": "fixture", "message": "fixture media stop"}})
		case body["stream"] == true:
			w.Header().Set("Content-Type", "text/event-stream")
			chunk := map[string]interface{}{"choices": []map[string]interface{}{{"delta": map[string]string{"content": "fixture answer"}, "finish_reason": "stop"}}}
			data, _ := json.Marshal(chunk)
			_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", data)
		default:
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"choices": []map[string]interface{}{{"message": map[string]string{"role": "assistant", "content": "fixture answer"}}}})
		}
	}))
	t.Cleanup(c.server.Close)
	c.config = filepath.Join(c.home, "config.yaml")
	c.write(c.config, fmt.Sprintf("# fixture configuration\napi:\n  key: fixture-key\n  model: configured-model # keep model comment\n  base_url: %q\n  coding_base_url: %q\n  retry:\n    max_attempts: 1\nweb_reader:\n  auto_detect: false\nunrelated: keep-me # keep comment\n", c.server.URL+"/standard", c.server.URL+"/coding"))
	return c
}

func (c *referenceCLI) write(path, content string) {
	c.t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		c.t.Fatal(err)
	}
}

func (c *referenceCLI) run(input string, env map[string]string, args ...string) (string, string, error) {
	c.t.Helper()
	executable, err := os.Executable()
	if err != nil {
		c.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, append([]string{"-test.run=^TestReferenceCLIProcess$", "--"}, args...)...)
	command.Dir = c.home
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		if name != "HOME" && name != "NO_COLOR" && name != "TERM" && !strings.HasPrefix(name, "ZAI_") {
			command.Env = append(command.Env, item)
		}
	}
	values := map[string]string{"HOME": c.home, "NO_COLOR": "", "TERM": "dumb", "ZAI_REFERENCE_PROCESS": "1"}
	for name, value := range env {
		values[name] = value
	}
	for name, value := range values {
		command.Env = append(command.Env, name+"="+value)
	}
	command.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err = command.Run()
	if ctx.Err() != nil {
		c.t.Fatalf("CLI timed out for %q: %s", args, stderr.String())
	}
	return stdout.String(), stderr.String(), err
}

func (c *referenceCLI) ok(input string, env map[string]string, args ...string) string {
	c.t.Helper()
	out, stderr, err := c.run(input, env, args...)
	if err != nil {
		c.t.Fatalf("CLI %q failed: %v\n%s\n%s", args, err, out, stderr)
	}
	return out
}

func (c *referenceCLI) captured(suffix string) []referenceRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	var result []referenceRequest
	for _, request := range c.requests {
		if strings.HasSuffix(request.Path, suffix) {
			result = append(result, request)
		}
	}
	return result
}

func referencePrompt(request referenceRequest) string {
	messages := request.Body["messages"].([]interface{})
	return messages[len(messages)-1].(map[string]interface{})["content"].(string)
}

func TestReferenceCLIExamplesAndAliases(t *testing.T) {
	t.Parallel()
	c := newReferenceCLI(t)
	c.write(filepath.Join(c.home, "main.go"), "FILE_BODY")
	c.ok("", nil, "--config", c.config, "explain quantum computing")
	c.ok("", nil, "--config", c.config, "-f", "main.go", "review this")
	c.ok("", nil, "--config", c.config, "-s", "latest AI news")
	c.ok("diff --git a/a b/a\n+new line", nil, "--config", c.config, "-C", "write a commit message")
	requests := c.captured("/chat/completions")
	if len(requests) != 4 || referencePrompt(requests[0]) != "explain quantum computing" || !strings.Contains(referencePrompt(requests[1]), "FILE_BODY") || !strings.Contains(referencePrompt(requests[2]), "SEARCH_BODY") || !strings.Contains(referencePrompt(requests[3]), "<stdin>\ndiff --git") || requests[3].Path != "/coding/chat/completions" {
		t.Fatalf("displayed examples did not reach expected requests: %#v", requests)
	}
	if len(c.captured("/web_search")) != 1 {
		t.Fatal("-s did not perform one web search")
	}
	env := map[string]string{"ZAI_MODEL": "new-env-model", "ZAI_API_MODEL": "old-env-model"}
	c.ok("", env, "--config", c.config, "-t", "-m", "explicit-model", "quoted prompt with spaces")
	last := c.captured("/chat/completions")[4]
	if last.Body["model"] != "explicit-model" || last.Body["thinking"].(map[string]interface{})["type"] != "enabled" || referencePrompt(last) != "quoted prompt with spaces" {
		t.Fatalf("root aliases lost parser semantics: %#v", last)
	}
	c.ok("", env, "--config", c.config, "--", "--flag-looking prompt")
	last = c.captured("/chat/completions")[5]
	if last.Body["model"] != "new-env-model" || referencePrompt(last) != "--flag-looking prompt" {
		t.Fatalf("environment precedence or -- failed: %#v", last)
	}
	c.ok("", map[string]string{"ZAI_API_MODEL": "old-env-model"}, "--config", c.config, "legacy environment")
	if c.captured("/chat/completions")[6].Body["model"] != "old-env-model" {
		t.Fatal("legacy model environment stopped working")
	}
	if got, want := c.ok("", nil, "-V"), c.ok("", nil, "--version"); got != want {
		t.Fatalf("version alias mismatch: %q / %q", got, want)
	}
	_, stderr, err := c.run("", nil, "--config", c.config, "-v", "verbose prompt")
	if err != nil || !strings.Contains(stderr, "Prompt: verbose prompt") {
		t.Fatalf("-v lost verbose behavior: %v %s", err, stderr)
	}
	if _, _, err := c.run("", nil, "--config", c.config, "--missing-flag"); err == nil {
		t.Fatal("unknown flag succeeded")
	}
	c.ok("hello\nquit\n", env, "--config", c.config, "chat", "-m", "interactive-explicit")
	requests = c.captured("/chat/completions")
	if requests[len(requests)-1].Body["model"] != "interactive-explicit" {
		t.Fatal("interactive explicit model lost precedence")
	}
}

func TestReferenceCLIAttachments(t *testing.T) {
	t.Parallel()
	c := newReferenceCLI(t)
	first := filepath.Join(c.home, "first,comma.txt")
	last := filepath.Join(c.home, "last.txt")
	c.write(first, "FIRST_BODY")
	c.write(last, "LAST_BODY")
	url := "https://example.test/page,a"
	out := c.ok("", nil, "--config", c.config, "--json", "-f", first, "-f", url, "-f", last, "review this")
	var result map[string]interface{}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if _, singular := result["file"]; singular || !reflect.DeepEqual(result["files"], []interface{}{first, url, last}) {
		t.Fatalf("multiple-file JSON contract: %s", out)
	}
	prompt := referencePrompt(c.captured("/chat/completions")[0])
	a, b, d := strings.Index(prompt, "FIRST_BODY"), strings.Index(prompt, "URL_BODY"), strings.Index(prompt, "LAST_BODY")
	if a < 0 || b <= a || d <= b {
		t.Fatalf("attachment request order: %s", prompt)
	}
	out = c.ok("", nil, "--config", c.config, "--json", "-f", first, "review this")
	result = nil
	_ = json.Unmarshal([]byte(out), &result)
	if result["file"] != first || result["files"] != nil {
		t.Fatalf("single-file JSON contract: %s", out)
	}
	c.ok("", nil, "--config", c.config, "-f", first, "-f", first, "duplicates")
	if strings.Count(referencePrompt(c.captured("/chat/completions")[2]), "FIRST_BODY") != 2 {
		t.Fatal("duplicate attachments were removed")
	}
	missing := filepath.Join(c.home, "missing.txt")
	_, stderr, err := c.run("", nil, "--config", c.config, "-f", first, "-f", missing, "-f", last, "failure")
	if err == nil || !strings.Contains(stderr, missing) || len(c.captured("/chat/completions")) != 3 {
		t.Fatalf("second attachment failure submitted chat or lost input: %v %s", err, stderr)
	}
	out = c.ok("/context\nquit\n", nil, "--config", c.config, "chat", "-f", first, "-f", url, "-f", last)
	for _, path := range []string{first, url, last} {
		if !strings.Contains(out, path) {
			t.Fatalf("chat context omitted attachment %q: %s", path, out)
		}
	}
	scalarConfig, err := os.ReadFile(c.config)
	if err != nil {
		t.Fatal(err)
	}
	c.write(c.config, string(scalarConfig)+fmt.Sprintf("file: %q\n", first))
	out = c.ok("", nil, "--config", c.config, "--json", "scalar configuration")
	result = nil
	_ = json.Unmarshal([]byte(out), &result)
	if result["file"] != first {
		t.Fatalf("scalar file configuration changed: %s", out)
	}
}

func TestReferenceCLIHelpEntryPoints(t *testing.T) {
	t.Parallel()
	c := newReferenceCLI(t)
	want := c.ok("", nil, "--help")
	for _, args := range [][]string{{"-h"}, {"help"}, {}} {
		if got := c.ok("", nil, args...); got != want {
			t.Fatalf("help entry %q differs: %q / %q", args, got, want)
		}
	}
	if got := c.ok("piped input must be ignored", nil, "--help"); got != want {
		t.Fatalf("piped help differs: %q", got)
	}
	if !strings.Contains(c.ok("", nil, "help", "all"), "DEVELOPER API") {
		t.Fatal("complete help topic missing directory")
	}
	if !strings.Contains(c.ok("", nil, "help", "model", "catalog"), "catalog") {
		t.Fatal("nested help path failed")
	}
	if _, err := os.Stat(filepath.Join(c.home, ".config")); !os.IsNotExist(err) {
		t.Fatalf("help created configuration or history: %v", err)
	}
	if len(c.captured("/chat/completions")) != 0 {
		t.Fatal("help contacted provider")
	}
}

func TestReferenceCLIMediaShorthands(t *testing.T) {
	t.Parallel()
	c := newReferenceCLI(t)
	_, stderr, err := c.run("", nil, "--config", c.config, "image", "-s", "512x512", "-m", "cogview-4-250304", "--no-enhance", "fixture")
	if err == nil || !strings.Contains(stderr, "fixture media stop") {
		t.Fatalf("image did not reach fixture: %v %s", err, stderr)
	}
	image := c.captured("/images/generations")[0].Body
	if image["size"] != "512x512" || image["model"] != "cogview-4-250304" {
		t.Fatalf("image local flags collided: %#v", image)
	}
	_, stderr, err = c.run("", nil, "--config", c.config, "video", "-s", "1280x720", "-m", "cogvideox-3", "fixture")
	if err == nil || !strings.Contains(stderr, "fixture media stop") {
		t.Fatalf("video did not reach fixture: %v %s", err, stderr)
	}
	video := c.captured("/videos/generations")[0].Body
	if video["size"] != "1280x720" || video["model"] != "cogvideox-3" {
		t.Fatalf("video local flags collided: %#v", video)
	}
	c.ok("", nil, "--config", c.config, "vision", "-t", "0.4", "-m", "glm-4.6v", "-f", "https://example.test/image.png", "describe")
	vision := c.captured("/chat/completions")[0].Body
	if vision["temperature"] != 0.4 || vision["model"] != "glm-4.6v" {
		t.Fatalf("vision local flags collided: %#v", vision)
	}
}

func TestReferenceCLIModelPersistence(t *testing.T) {
	t.Parallel()
	c := newReferenceCLI(t)
	out := c.ok("", nil, "model", "inspect", "glm-5.4", "--json")
	var model map[string]interface{}
	if err := json.Unmarshal([]byte(out), &model); err != nil || model["id"] != "glm-5.4" {
		t.Fatalf("offline inspection: %v %s", err, out)
	}
	_, stderr, err := c.run("", nil, "model", "inspect", "unknown-model")
	if err == nil || !strings.Contains(stderr, "model catalog") {
		t.Fatalf("unknown model contract: %v %s", err, stderr)
	}
	c.ok("", nil, "--config", c.config, "model", "set-default", "custom-provider-model")
	saved, err := os.ReadFile(c.config)
	if err != nil || !strings.Contains(string(saved), "# keep model comment") || !strings.Contains(string(saved), "unrelated: keep-me # keep comment") {
		t.Fatalf("unrelated YAML changed: %v %s", err, saved)
	}
	info, err := os.Stat(c.config)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("configuration permissions: %v %v", info, err)
	}
	c.ok("", nil, "--config", c.config, "fresh process")
	if c.captured("/chat/completions")[0].Body["model"] != "custom-provider-model" {
		t.Fatal("fresh process did not read saved model")
	}
	out = c.ok("", map[string]string{"ZAI_MODEL": "override"}, "--config", c.config, "model", "set-default", "custom-provider-model")
	if !strings.Contains(out, "ZAI_MODEL still takes precedence") {
		t.Fatalf("missing environment override notice: %s", out)
	}
}

func TestReferenceCLISessions(t *testing.T) {
	t.Parallel()
	c := newReferenceCLI(t)
	c.ok("", nil, "--config", c.config, "--json", "-s", "original question")
	c.ok("first\nsecond\n/clear\nthird\nquit\n", map[string]string{"ZAI_MODEL": "interactive-env", "ZAI_API_MODEL": "legacy-env"}, "--config", c.config, "chat")
	history := filepath.Join(c.home, ".config", "zai", "history.jsonl")
	store := app.NewFileHistoryStore(history)
	entries, err := store.GetRecent(0)
	if err != nil {
		t.Fatal(err)
	}
	var chats []app.HistoryEntry
	for _, entry := range entries {
		if entry.Type == "chat" {
			chats = append(chats, entry)
		}
	}
	if len(chats) != 4 || chats[0].Prompt != "original question" || chats[1].Prompt != "first" || chats[2].Prompt != "second" || chats[3].Prompt != "third" || chats[0].SessionID == "" || chats[1].SessionID == "" || chats[3].SessionID == "" || chats[1].SessionID != chats[2].SessionID || chats[0].SessionID == chats[1].SessionID || chats[3].SessionID == chats[1].SessionID || chats[3].SessionID == chats[0].SessionID {
		t.Fatalf("sessions, clear, original prompt, or exactly-once writes failed: %#v", chats)
	}
	for _, request := range c.captured("/chat/completions")[1:] {
		if request.Body["model"] != "interactive-env" {
			t.Fatalf("interactive environment precedence: %#v", request)
		}
	}
	before, err := os.ReadFile(history)
	if err != nil {
		t.Fatal(err)
	}
	out := c.ok("", nil, "history", "replay", chats[1].SessionID, "--json")
	var replay struct {
		ID    string            `json:"session_id"`
		Turns []app.HistoryTurn `json:"turns"`
	}
	if err := json.Unmarshal([]byte(out), &replay); err != nil || replay.ID != chats[1].SessionID || len(replay.Turns) != 4 || replay.Turns[0].Content != "first" || replay.Turns[2].Content != "second" {
		t.Fatalf("offline chronological replay: %v %s", err, out)
	}
	c.ok("", nil, "history", "sessions", "--limit", "2", "--json")
	_, stderr, err := c.run("", nil, "history", "replay", "missing-session")
	if err == nil || !strings.Contains(stderr, "missing-session") {
		t.Fatalf("missing session: %v %s", err, stderr)
	}
	after, err := os.ReadFile(history)
	if err != nil || !bytes.Equal(before, after) || len(c.captured("/chat/completions")) != 4 {
		t.Fatalf("history reads changed state or called provider: %v", err)
	}
}
