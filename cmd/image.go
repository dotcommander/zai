package cmd

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/dotcommander/zai/internal/app"
)

var (
	imageQuality   string
	imageSize      string
	imageOutput    string
	imageShow      bool
	imageCopy      bool
	imageModel     string
	imageUserID    string
	imageEnhance   bool
	imageNoEnhance bool
)

var imageCmd = &cobra.Command{
	Use:   "image \"description\"",
	Short: "Generate images using Z.AI's image generation API",
	Long: `Generate images with Z.AI's GLM-Image or CogView models.
The default size follows the selected model.

Examples:
  zai image "a cat wearing sunglasses"
  zai image "sunset on mars" --quality hd --size 1280x1280
  zai image "abstract art" --output my-art.png
  zai image "logo" --copy --model cogview-4-250304 --size 512x512
  zai image "sunset" --no-enhance    # Skip prompt enhancement`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		limit, err := mediaDownloadLimit(cmd)
		if err != nil {
			return err
		}
		return runImageGeneration(args[0], limit)
	},
}

var imageListCmd = &cobra.Command{
	Use:   "list",
	Short: "List available image generation models",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runImageModelList()
	},
}

func registerImageCmd() {
	// Main image command
	imageCmd.Flags().StringVarP(&imageQuality, "quality", "q", "hd", "Image quality: hd or standard (default: hd)")
	imageCmd.Flags().StringVarP(&imageSize, "size", "s", "", "Image size (default: 1280x1280 for GLM-Image, 1024x1024 for other models)")
	imageCmd.Flags().StringVarP(&imageOutput, "output", "o", "", "Save image to file path")
	imageCmd.Flags().BoolVarP(&imageShow, "show", "S", false, "Open image with default viewer after generation")
	imageCmd.Flags().BoolVarP(&imageCopy, "copy", "c", false, "Copy image to clipboard (macOS, Linux, Windows)")
	imageCmd.Flags().StringVarP(&imageModel, "model", "m", "", "Override default image model")
	imageCmd.Flags().StringVar(&imageUserID, "user-id", "", "User ID for analytics")
	imageCmd.Flags().BoolVarP(&imageEnhance, "enhance", "e", true, "Enhance prompt with AI before generation")
	imageCmd.Flags().BoolVar(&imageNoEnhance, "no-enhance", false, "Disable prompt enhancement")

	imageCmd.Flags().Int64("max-download-bytes", app.DefaultMaxDownloadBytes, "Maximum downloaded image size in bytes (must be positive)")

	// Mark mutually exclusive flags
	imageCmd.MarkFlagsMutuallyExclusive("enhance", "no-enhance")

	// Add subcommands
	imageCmd.AddCommand(imageListCmd)

	// Register with root
	rootCmd.AddCommand(imageCmd)
}

// shouldEnhancePrompt determines if prompt enhancement should be used.
// --no-enhance explicitly disables, otherwise --enhance (default true) controls.
func shouldEnhancePrompt() bool {
	if imageNoEnhance {
		return false
	}
	return imageEnhance
}

// enhanceImagePromptWithCtx is the context-aware version of enhanceImagePrompt.
func enhanceImagePromptWithCtx(ctx context.Context, client *app.Client, prompt string) (string, error) {
	systemPrompt := `You are an expert at creating detailed, evocative prompts for AI image generation.

## YOUR TASK
Transform the user's simple prompt into a rich, detailed image generation prompt.

## STYLE GUIDE
Use this framework: [Subject + Action] + [Environment/Setting] + [Lighting/Atmosphere] + [Technical Specs]

## EXAMPLES
Input: "a wizard"
Output: "An elderly wizard with a flowing silver beard stands atop a crystalline tower, arms raised to channel crackling blue energy, surrounded by ancient runes glowing softly on stone walls. Dramatic moonlight beams through arched windows, illuminating floating dust motes. Cinematic wide shot, photorealistic, 8K resolution, volumetric lighting."

Input: "cat in a garden"
Output: "A fluffy ginger cat lounging on a weathered wooden bench in a sun-drenched cottage garden, surrounded by cascading ivy and blooming roses. Golden hour sunlight filters through oak leaves, creating dappled patterns on fur. Macro photography style, shallow depth of field, warm color palette."

## OUTPUT RULES
- Write as vivid natural language sentences, NOT keyword lists
- Be specific and evocative - paint a picture with words
- 150-300 characters ideal for CogView
- Output ONLY the enhanced prompt - no explanations, no quotes, no prefixes`

	opts := app.ChatOptions{
		Temperature: app.Float64Ptr(0.8),
		MaxTokens:   app.IntPtr(250),
		Context: []app.Message{
			{Role: "system", Content: systemPrompt},
		},
	}

	userPrompt := fmt.Sprintf("Transform this into a cinematic image prompt: %s", prompt)
	enhanced, err := client.Chat(ctx, userPrompt, opts)
	if err != nil {
		return "", err // Return error, let caller handle fallback
	}

	// Clean up any quotes or prefixes the model might add
	result := strings.TrimSpace(enhanced)
	result = strings.Trim(result, "\"'")
	result = strings.TrimPrefix(result, "Enhanced prompt: ")
	result = strings.TrimPrefix(result, "Prompt: ")

	return result, nil
}

func enhanceImagePrompt(client *app.Client, prompt string) (string, error) {
	ctx, cancel := createContext(2 * time.Minute)
	defer cancel()
	return enhanceImagePromptWithCtx(ctx, client, prompt)
}

func runImageGeneration(prompt string, maxBytes ...int64) error {
	limit, err := mediaDownloadLimit(nil, maxBytes...)
	if err != nil {
		return err
	}
	client := newClient()
	ctx, cancel := createContext(5 * time.Minute)
	defer cancel()

	// Build options and enhance prompt
	opts := buildImageOptions()
	finalPrompt := buildFinalPrompt(client, prompt)

	// Generate image
	fmt.Printf("\n🖼️  Generating image...\n")
	response, err := client.GenerateImage(ctx, finalPrompt, opts)
	if err != nil {
		return fmt.Errorf("failed to generate image: %w", err)
	}

	imageData := response.Data[0]

	// Save to history (non-blocking)
	saveToHistory(prompt, imageData, opts.Model)

	// Display and handle the result
	return displayImageResult(ctx, imageData, finalPrompt, opts.Size, limit)
}

// buildImageOptions creates image options from command line flags and config.
func buildImageOptions() app.ImageOptions {
	opts := app.ImageOptions{
		Quality: imageQuality,
		Size:    imageSize,
		UserID:  imageUserID,
		Model:   imageModel,
	}

	// Use configured model if not overridden
	if opts.Model == "" {
		opts.Model = getModelWithDefault("api.image_model", "glm-image")
	}

	if opts.Size == "" {
		opts.Size = app.DefaultImageSize(opts.Model)
	}
	return opts
}

// buildFinalPrompt creates the final prompt by optionally enhancing the original.
func buildFinalPrompt(client *app.Client, originalPrompt string) string {
	if !shouldEnhancePrompt() {
		fmt.Printf("🎨 Generating image: %s\n", originalPrompt)
		return originalPrompt
	}

	fmt.Printf("🎨 Original: %s\n", originalPrompt)
	fmt.Printf("✨ Enhancing prompt...\n")

	enhanced, err := enhanceImagePrompt(client, originalPrompt)
	if err != nil {
		fmt.Printf("⚠️  Enhancement failed, using original: %v\n", err)
		return originalPrompt
	}

	// Combine original + enhanced for best results
	finalPrompt := originalPrompt + ". " + enhanced
	fmt.Printf("✨ Enhanced: %s\n", enhanced)
	return finalPrompt
}

// ImageResult represents the structured result of image generation.
type ImageResult struct {
	Data       app.ImageData
	Prompt     string
	Size       string
	OutputPath string
	SaveError  error
}

// ImageOutputHandler handles output operations for image results.
type ImageOutputHandler interface {
	PrintSuccess(result *ImageResult)
	PrintSaveError(err error)
	PrintCopyError(err error)
	PrintViewerError(err error)
	PrintSaveSuccess(path string)
	PrintCopySuccess()
}

// DefaultImageOutputHandler prints to stdout/stderr.
type DefaultImageOutputHandler struct{}

// PrintSuccess prints the successful image generation result.
func (h *DefaultImageOutputHandler) PrintSuccess(result *ImageResult) {
	fmt.Printf("\n✅ Image generated successfully!\n")
	if result.Data.Width > 0 && result.Data.Height > 0 {
		fmt.Printf("📐 Size: %dx%d\n", result.Data.Width, result.Data.Height)
	} else {
		fmt.Printf("📐 Size: %s\n", result.Size)
	}
	fmt.Printf("🔗 URL: %s\n", result.Data.URL)
	fmt.Printf("⏰ Expires: 30 days from now\n")
}

// PrintSaveError prints a warning when saving the image fails.
func (h *DefaultImageOutputHandler) PrintSaveError(err error) {
	fmt.Printf("⚠️  Warning: Failed to save image: %v\n", err)
}

// PrintCopyError prints a warning when copying to clipboard fails.
func (h *DefaultImageOutputHandler) PrintCopyError(err error) {
	fmt.Printf("⚠️  Warning: Failed to copy to clipboard: %v\n", err)
}

// PrintViewerError prints a warning when opening the image viewer fails.
func (h *DefaultImageOutputHandler) PrintViewerError(err error) {
	fmt.Printf("⚠️  Warning: Failed to open image viewer: %v\n", err)
}

// PrintSaveSuccess prints the path where the image was saved.
func (h *DefaultImageOutputHandler) PrintSaveSuccess(path string) {
	fmt.Printf("💾 Saved to: %s\n", path)
}

// PrintCopySuccess prints a confirmation that the URL was copied to clipboard.
func (h *DefaultImageOutputHandler) PrintCopySuccess() {
	fmt.Printf("📋 Copied URL to clipboard\n")
}

// ImageOutputConfig holds configuration for image output operations.
type ImageOutputConfig struct {
	Copy   bool
	Show   bool
	Output string
}

// ProcessImageResult processes the image result and handles all output operations.
func ProcessImageResult(ctx context.Context, result *ImageResult, cfg ImageOutputConfig, handler ImageOutputHandler, saver *ImageSaver) error {
	// Print success message
	handler.PrintSuccess(result)

	// Determine output path
	outputPath := cfg.Output
	if outputPath == "" {
		timestamp := time.Now().Format("20060102-150405")
		outputPath = fmt.Sprintf("zai-image-%s.png", timestamp)
	}

	// Save to disk
	saveResult := saver.Save(ctx, result.Data.URL, outputPath)
	if saveResult.Error != nil {
		handler.PrintSaveError(saveResult.Error)
		return fmt.Errorf("failed to save image: %w", saveResult.Error)
	}
	handler.PrintSaveSuccess(outputPath)

	// Copy to clipboard
	if cfg.Copy {
		if err := copyToClipboard(result.Data.URL); err != nil {
			handler.PrintCopyError(err)
		} else {
			handler.PrintCopySuccess()
		}
	}

	// Open in viewer
	if cfg.Show {
		if err := openImageViewer(ctx, result.Data.URL); err != nil {
			handler.PrintViewerError(err)
		}
	}

	return nil
}

// displayImageResult handles displaying, saving, and opening the generated image.
func displayImageResult(ctx context.Context, imageData app.ImageData, prompt, size string, maxBytes ...int64) error {
	result := &ImageResult{
		Data:   imageData,
		Prompt: prompt,
		Size:   size,
	}

	cfg := ImageOutputConfig{
		Copy:   imageCopy,
		Show:   imageShow,
		Output: imageOutput,
	}

	handler := &DefaultImageOutputHandler{}
	limit, err := mediaDownloadLimit(nil, maxBytes...)
	if err != nil {
		return err
	}
	saver := NewImageSaver(nil, limit)

	return ProcessImageResult(ctx, result, cfg, handler, saver)
}

// saveToHistory saves the image to history store.
func saveToHistory(prompt string, imageData app.ImageData, model string) {
	historyStore := app.NewFileHistoryStore("")
	historyEntry := app.NewImageHistoryEntry(prompt, imageData, model)
	if err := historyStore.Save(historyEntry); err != nil {
		fmt.Printf("⚠️  Warning: Failed to save to history: %v\n", err)
	}
}

func runImageModelList() error {
	client := newClient()

	ctx, cancel := createContext(30 * time.Second)
	defer cancel()

	// Note: Using the same ListModels method as chat for now
	// In a real implementation, this might be a separate endpoint
	models, err := client.ListModels(ctx)
	if err != nil {
		return fmt.Errorf("failed to list models: %w", err)
	}

	fmt.Println("Available Models:")
	fmt.Println("─────────────────")

	// Show the image generation model specifically
	imageModel := viper.GetString("api.image_model")
	if imageModel == "" {
		imageModel = "glm-image"
	}

	fmt.Printf("  %s  (image generation)\n", imageModel)

	// Show other models that might support images
	for _, m := range models {
		if strings.Contains(strings.ToLower(m.ID), "image") ||
			strings.Contains(strings.ToLower(m.ID), "glm-image") ||
			strings.Contains(strings.ToLower(m.ID), "dall-e") {
			fmt.Printf("  %s  (image capable)\n", m.ID)
		}
	}

	return nil
}

// ImageSaver handles saving images to disk.
type ImageSaver struct {
	downloader *app.MediaDownloader
}

// NewImageSaver creates an ImageSaver with the provided HTTP client.
func NewImageSaver(httpClient app.HTTPDoer, maxBytes ...int64) *ImageSaver {
	return &ImageSaver{downloader: app.NewMediaDownloader(httpClient, maxBytes...)}
}

// ImageSaveResult contains the result of saving an image.
type ImageSaveResult struct {
	FilePath string
	URL      string
	Size     int64
	Error    error
}

// Save downloads an image from URL and saves to file.
func (s *ImageSaver) Save(ctx context.Context, url, filePath string) *ImageSaveResult {
	result := s.downloader.Download(ctx, url, filePath)
	return &ImageSaveResult{
		FilePath: result.FilePath,
		URL:      url,
		Size:     result.Size,
		Error:    result.Error,
	}
}

// copyToClipboard copies URL to clipboard (macOS, Linux, Windows)
func copyToClipboard(url string) error {
	var cmd *exec.Cmd
	var err error

	ctx := context.Background()

	// Platform-specific commands
	if _, err = exec.LookPath("pbcopy"); err == nil { //nolint:nestif // platform detection requires chained lookups
		cmd = exec.CommandContext(ctx, "pbcopy")
	} else if _, err = exec.LookPath("xclip"); err == nil { // Linux
		cmd = exec.CommandContext(ctx, "xclip", "-selection", "clipboard")
	} else if _, err = exec.LookPath("xsel"); err == nil { // Linux (alternative)
		cmd = exec.CommandContext(ctx, "xsel", "--clipboard", "--input")
	} else if _, err = exec.LookPath("clip"); err == nil { // Windows
		cmd = exec.CommandContext(ctx, "clip")
	} else {
		return errors.New("no suitable clipboard tool found (requires: pbcopy/macOS, xclip/xsel/Linux, or clip/Windows)")
	}

	cmd.Stdin = strings.NewReader(url)
	return cmd.Run()
}

// openImageViewer opens URL with default viewer
func openImageViewer(ctx context.Context, url string) error {
	return app.OpenWith(ctx, url)
}
