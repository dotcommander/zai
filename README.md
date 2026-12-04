# ZAI

Use ZAI to work with [Z.AI](https://z.ai) GLM models from the command line.

![ZAI help with commands, flags, and examples](docs/screenshot.png)

## Installation

You need Go 1.26.0 or later to install ZAI with Go.

```bash
go install github.com/dotcommander/zai@latest
```

To build ZAI from its source code, run these commands.

```bash
git clone https://github.com/dotcommander/zai.git
cd zai
go build -o bin/zai .
```

The build puts the program in `bin/zai`. Use that path for the examples below if you build from source.

## Configuration

You need a Z.AI API key for requests to the provider. To set the key in your shell, replace `your_api_key` with your key.

```bash
export ZAI_API_KEY="your_api_key"
```

You can also store the key in a configuration file. Create `~/.config/zai/config.yaml` with your key and model settings.

```yaml
api:
  key: "your-api-key"
  model: "glm-5.4"
  coding_plan: false
```

### Models and account access

A new configuration uses these models.

| Task | Default model |
|------|---------------|
| Chat | GLM-5.4 |
| Image analysis | GLM-5.3-Flash |
| Image generation | GLM-Image |

An existing configuration keeps your model settings. To try GLM-5.4 for one request, run `zai --model glm-5.4 "Explain this change"`.

Use `zai model catalog` to see model features, prices, and plan details offline.
Use `zai model list --json` to list models from your account, your configuration, and the documentation.

```bash
zai model catalog
zai model list --json
```

Use a Standard API key for standalone API access. Personal and Team Coding Plan keys follow the rules of each plan in supported tools.
The `--coding` flag selects the Coding API endpoint for chat. For older Compatible keys, the endpoint can affect the cost. [API key and billing rules](https://docs.z.ai/devpack/notice/api-key-management) · [Coding Plan usage policy](https://docs.z.ai/devpack/usage-policy)

### Account quota

Use `zai usage` to see your Coding Plan usage for each time period. Add `--json` for use in a script.

```bash
zai usage
zai usage --json
```

ZAI sends your configured API key only to an approved HTTPS address for the provider. The command reads usage data without a chat request.
To see your quota, your account must have access and the provider must supply the data.

## Chat

```bash
# Ask one question
zai "What is the meaning of life?"

# Ask about a file
zai -f main.go "Review this code"

# Start a chat session
zai chat

# Set the reasoning effort and the response length
zai --reasoning-effort low --max-tokens 4096 "Explain this algorithm"

# Use earlier reasoning in this chat session
zai chat --preserve-thinking

# Use web search to answer a question
zai --search "Latest news on AI"
```

During a chat session, ZAI keeps a copy of each local file you add with `-f`.
ZAI reads the file again if its identity, size, modification time, or permissions change.
If you edit the file and all four properties stay the same, restart the session to read your changes.
ZAI does not keep a copy of content from a URL in this file cache.

### Input from another command

Use a pipe (`|`) to send text from another command to ZAI. Scripts can read the answer from standard output.

```bash
cat error.log | zai "What's wrong?"
git diff | zai "Write a commit message"
pbpaste | zai "Summarize this"
```

## Web search and web pages

Use `zai search` to list search results. Use `zai --search` to get an answer based on those results.
Use `zai reader` to read a web page. ZAI also recognizes a URL in a prompt.

```bash
# Search the web
zai search "golang best practices"
zai search "AI news" -c 5 -r oneWeek

# Read web pages
zai reader https://example.com
zai "Summarize https://example.com/article"
```

## Images

By default, ZAI adds photography details to your prompt and saves the image on your computer.
Use `--no-enhance` to keep your original prompt.

```bash
zai image "a wizard in a library"
zai image "sunset" --size 1280x1280
zai image "logo" -o logo.png --no-enhance
```

### Image analysis

Use `zai vision` to describe an image or read text from it.

```bash
zai vision -f photo.jpg
zai vision -f screenshot.png "What text is here?"
zai vision -f chart.png "Explain the trends"
```

## Audio

Use `zai audio` to convert speech from a file or YouTube video to text.

```bash
zai audio -f recording.wav
zai audio -f podcast.mp3 --vad              # Remove silence
zai audio --video https://youtu.be/xxx      # Transcribe a YouTube video
zai audio -f lecture.wav --hotwords "k8s,docker"
```

ZAI accepts files with the extensions `.wav`, `.mp3`, `.mp4`, `.m4a`, `.flac`, `.aac`, and `.ogg`.

- FFmpeg prepares the audio and splits long files.
- `ffprobe` measures the length of files in formats other than PCM WAV.
- `yt-dlp` downloads the audio from YouTube.

### Text to speech

Use `zai tts` to convert text to speech. The default voice is `tongtong`.
Other voices include `xiaochen`, `chuichui`, `jam`, `kazi`, `douji`, and `luodo`.

```bash
zai tts "Hello, world!"
zai tts "Welcome" --voice xiaochen
echo "text" | zai tts --output out.wav
```

## Text embeddings

Use `zai embed` to convert text to a list of numbers called an embedding. The command always returns embeddings in JSON.

```bash
zai embed "Hello, world!"
zai embed "sentence one" "sentence two"
echo "text" | zai embed
```

## Video

Use a text prompt or an image to make a video. For each image, supply a full HTTP or HTTPS URL.
Video generation takes about 1 to 3 minutes. ZAI saves the video as `zai-video-{timestamp}.mp4`.

```bash
zai video "A cat playing"
zai video -f https://example.com/image.jpg "Animate this"
zai video -f https://example.com/first.jpg -f https://example.com/last.jpg "transition"
```

## JSON output

Use `--json` to get output that a script can read.

```bash
zai "What is 2+2?" --json
zai search "query" --json
zai history --json
```

## Full API requests

The `chat`, `vision`, `image`, `video`, `audio`, `search`, and `reader` commands accept a full JSON request.
Use `--request-json FILE` to read all request fields from a file. Use `--request-json -` to read them from standard input.

If you set a flag, its value replaces the matching JSON field. Default flag values do not change the request.
A prompt on the command line replaces the prompt or messages in the request.

Use `--json` to get the full JSON response. The usual output contains the text, URL, or task ID.

```bash
zai chat --request-json chat.json --json
cat chat.json | zai chat --request-json - --events
zai image --async --request-json image.json --wait --wait-timeout 3m --poll-interval 2s
zai task get TASK_ID
zai tokenize --request-json tokenizer.json
zai files upload document.pdf --purpose user_data
```

Use `--events` to read server-sent events. ZAI writes one JSON object per line (NDJSON).
Each object contains `event` and `data`. Some objects also contain `id`.

The API reference lists the routes, operations, and request fields. It also explains multipart requests, background tasks, and protocol limits. [Global API reference](docs/global-api.md)

ZAI also has commands for text to speech, text embeddings, and models. The global OpenAPI specification omits these commands.

### MCP tools

Use `zai mcp search tools` to list the available search tools. Replace `TOOL` with a name from the list.

```bash
zai mcp search call TOOL --request-json arguments.json
```

For all four MCP products and the software you need for local Vision tools, see the [MCP command guide](docs/mcp.md).
In chat, use `--tool-stream` to stream tool calls.

## Commands

| Command | Task |
|---------|------|
| `chat` | Start a chat session |
| `search` | Search the web |
| `reader` | Read a web page |
| `image` | Make an image from text |
| `video` | Make a video from text or images |
| `vision` | Analyze an image |
| `audio` | Convert speech to text |
| `tts` | Convert text to speech |
| `embed` | Generate text embeddings |
| `history` | Read past chat sessions |
| `model` | List models or set the default model |
| `usage` | Read your account quota |
| `task get` | Get the status or result of an image or video task |
| `tokenize` | Count tokens |
| `layout` | Read the layout of a document |
| `files upload` | Upload a file |
| `agent run/result/conversation` | Send an agent request or read its results |
| `responses` / `messages` | Send a JSON request in the corresponding API format |
| `api` | Run a registered API operation |
| `mcp vision/search/reader/zread tools/call` | List or call Coding Plan MCP tools |

## Flags

| Flag | Task |
|------|------|
| `-f, --file` | Add a file or URL to the prompt |
| `--search` | Use web search to answer a question |
| `--think` | Enable reasoning on models that make it optional |
| `--reasoning-effort` | Set the reasoning effort to `low`, `high`, or `max` on GLM-5.4 and GLM-5.3 models |
| `--max-tokens` | Set the maximum number of tokens in the response |
| `--preserve-thinking` | Keep earlier reasoning for use in the same chat session |
| `-C, --coding` | Use the Coding API endpoint for chat |
| `--json` | Write the output as JSON |
| `--system` | Set the system prompt |
| `-v, --verbose` | Show debug information |

## Shell completion

Run the command for your shell to install command completion.

```bash
# Bash
zai completion bash > ~/.local/share/bash-completion/completions/zai

# Zsh
zai completion zsh > "${fpath[1]}/_zai"

# Fish
zai completion fish > ~/.config/fish/completions/zai.fish
```

## Documentation

For more examples and command details, see the [documentation index](docs/documentation.md).

## License

MIT
