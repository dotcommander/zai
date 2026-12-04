Zai generates images using Z.AI's GLM-Image and CogView models. Give it a short description and it enhances your prompt with professional lighting, composition, and style directives before generating the image. The result auto-downloads to your current directory.

- [Creating an Image](#creating-an-image)
- [AI Prompt Enhancement](#ai-prompt-enhancement)
- [Disabling Enhancement](#disabling-enhancement)
- [Image Sizes](#image-sizes)
- [Additional Options](#additional-options)

<a name="creating-an-image"></a>
## Creating an Image

```bash
zai image "a wizard casting lightning in a crystal tower"
```

Zai enhances your prompt, sends it to the configured model, and downloads the result to `zai-image-{timestamp}.png` in the current directory. The terminal output shows both the original and enhanced prompts, the image URL, and the local file path.

<a name="ai-prompt-enhancement"></a>
## AI Prompt Enhancement

By default, zai transforms your prompt before sending it to the image model. A short description like "a wizard" becomes a detailed, cinematic prompt with lighting, composition, and style directives. The original and enhanced prompts are combined for best results.

You can see the enhanced prompt in the terminal output whenever enhancement is active.

<a name="disabling-enhancement"></a>
## Disabling Enhancement

If you want exact control over the prompt, disable enhancement:

```bash
zai image "minimalist black circle on white background" --no-enhance
```

This sends your prompt verbatim to the configured image model.

<a name="image-sizes"></a>
## Image Sizes

Set the output size with `-s`:

```bash
zai image "landscape" -s 1280x1280
zai image "portrait" -s 1056x1568
zai image "panorama" -s 1728x960
zai image "banner" -m cogview-4-250304 -s 1024x768
```

New configurations select `glm-image`, whose default size is `1280x1280`. The provider also lists widescreen presets `1728x960` and `960x1728`. For custom sizes, both dimensions must be between 1024 and 2048, divisible by 32, and the image may contain at most 4,194,304 pixels.

Existing `api.image_model` selections are honored. Other models keep the `1024x1024` default. Their dimensions must be between 512 and 2048, divisible by 16, and contain at most 2,097,152 pixels. For example, a CogView model can still use `512x512`.

The provider [image API reference](https://docs.z.ai/api-reference/image/generate-image) documents model-specific geometry. The lossless `--request-json` interface can supply other provider fields, and `--async` submits an asynchronous request.

<a name="additional-options"></a>
## Additional Options

```bash
zai image "sunset" -o sunset.png
zai image "sunset" --show
zai image "sunset" --copy
zai image "sunset" -q standard
zai image "sunset" -m cogview-4-250304
```

| Flag | Effect |
|------|--------|
| `-o <path>` | Custom output path instead of auto-generated filename |
| `--show` | Open the image in your default viewer after generation |
| `--copy` | Copy the image URL to the clipboard |
| `-q <quality>` | Set quality to `standard` or `hd` (default: `hd`) |
| `-m <model>` | Override the image model |

For model configuration defaults, see the [configuration documentation](/docs/configuration#api-settings).

Downloads default to a 512 MiB limit. Override with `--max-download-bytes <positive bytes>`, `ZAI_MEDIA_MAX_DOWNLOAD_BYTES`, or `media.max_download_bytes` in configuration. Failed downloads preserve an existing destination.
