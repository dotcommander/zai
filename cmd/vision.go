package cmd

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/dotcommander/zai/internal/app"
	"github.com/dotcommander/zai/internal/app/fileutil"
)

var (
	visionFile   string
	visionPrompt string
	visionModel  string
	visionTemp   float64
)

var visionCmd = &cobra.Command{
	Use:   "vision [prompt]",
	Short: "Analyze images with AI vision",
	Long: `Analyze images using Z.AI's multimodal models, including glm-5.4 and glm-5.3-flash.
New configurations use glm-5.3-flash; existing vision model settings are honored.

Supports local files and HTTP/HTTPS URLs via -f flag.

Examples:
  zai vision -f photo.jpg                     # Describe image
  zai vision -f screenshot.png "What text?"   # Extract text
  zai vision -f https://example.com/img.jpg   # Analyze URL
  zai vision -f chart.png -p "Explain trends" # With prompt flag`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if visionFile == "" {
			return errors.New("image required: use -f <image-path-or-url>")
		}
		prompt := ""
		if len(args) > 0 {
			prompt = args[0]
		}
		return runVision(visionFile, prompt, cmd.Flags().Changed("temperature"))
	},
}

// ImageSource represents the type of image source (URL or local file)
type ImageSource int

const (
	// ImageSourceURL indicates the image is referenced by a remote URL.
	ImageSourceURL ImageSource = iota
	// ImageSourceFile indicates the image is a local file path.
	ImageSourceFile
)

// detectImageSource determines if the image source is a URL or local file
func detectImageSource(source string) ImageSource {
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		return ImageSourceURL
	}
	return ImageSourceFile
}

// buildVisionPrompt builds the vision prompt from user inputs
func buildVisionPrompt(userPrompt, flagPrompt, defaultPrompt string) string {
	if flagPrompt != "" {
		return flagPrompt
	}
	if userPrompt != "" {
		return userPrompt
	}
	return defaultPrompt
}

// encodeLocalImage reads and encodes a local image file to base64 data URI
func encodeLocalImage(imagePath string, fileReader fileutil.FileReader) (string, error) {
	data, err := fileReader.ReadFile(imagePath)
	if err != nil {
		return "", fmt.Errorf("failed to read image file: %w", err)
	}

	mimeType, err := fileutil.DetectImageMimeType(imagePath)
	if err != nil {
		return "", err
	}

	return fileutil.EncodeBytesToDataURI(data, mimeType), nil
}

func registerVisionCmd() {
	visionCmd.Flags().StringVarP(&visionFile, "file", "f", "", "Image file path or URL (required)")
	visionCmd.Flags().StringVarP(&visionPrompt, "prompt", "p", "", "Analysis prompt (default: describe the image)")
	visionCmd.Flags().StringVarP(&visionModel, "model", "m", "", "Override vision model (default: config api.vision_model)")
	visionCmd.Flags().Float64VarP(&visionTemp, "temperature", "t", 0.3, "Sampling temperature (model default when omitted)")

	// Register with root
	rootCmd.AddCommand(visionCmd)
}

func runVision(imageSource, prompt string, temperatureSet bool) error {
	client := newClient()

	ctx, cancel := createContext(5 * time.Minute)
	defer cancel()

	// Build the prompt using pure function
	prompt = buildVisionPrompt(prompt, visionPrompt, "What do you see in this image? Please provide a detailed description.")

	// Determine image source type and handle accordingly
	imageBase64, err := processImageSource(imageSource)
	if err != nil {
		return fmt.Errorf("failed to process image: %w", err)
	}

	// Shared chat flags apply to ordinary vision requests as well as JSON requests.
	chatOpts := app.ChatOptions{}
	applyChatSettings(&chatOpts)
	opts := app.VisionOptions{
		Model:           visionModel,
		MaxTokens:       chatOpts.MaxTokens,
		Thinking:        chatOpts.Thinking,
		ReasoningEffort: chatOpts.ReasoningEffort,
	}
	if temperatureSet {
		opts.Temperature = app.Float64Ptr(visionTemp)
	}

	fmt.Printf("🔍 Analyzing with prompt: %s\n", prompt)
	fmt.Println()

	// Call vision API
	response, err := client.Vision(ctx, prompt, imageBase64, opts)
	if err != nil {
		return fmt.Errorf("vision analysis failed: %w", err)
	}

	// Output response
	fmt.Println("📝 Analysis:")
	fmt.Println(strings.Repeat("─", 50))
	fmt.Println(response)
	fmt.Println(strings.Repeat("─", 50))

	return nil
}

// processImageSource handles URL and local image sources appropriately
func processImageSource(imageSource string) (string, error) {
	sourceType := detectImageSource(imageSource)

	switch sourceType {
	case ImageSourceURL:
		fmt.Printf("🌐 Fetching image from URL: %s\n", imageSource)
		return imageSource, nil
	case ImageSourceFile:
		fmt.Printf("📁 Analyzing image: %s\n", imageSource)
		fileReader := fileutil.OSFileReader{}
		return encodeLocalImage(imageSource, fileReader)
	default:
		return "", fmt.Errorf("unsupported image source: %s", imageSource)
	}
}
