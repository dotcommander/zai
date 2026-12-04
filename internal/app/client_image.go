package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// GenerateImage creates an image using the Z.AI image generation API.
func (c *Client) GenerateImage(ctx context.Context, prompt string, opts ImageOptions) (*ImageResponse, error) {
	if err := c.requireAPIKey(); err != nil {
		return nil, err
	}

	opts.Model = resolveModel(opts.Model, c.config.ImageModel, "glm-image")

	// Validate options
	if err := validateImageOptions(opts); err != nil {
		return nil, fmt.Errorf("invalid image options: %w", err)
	}

	reqData := ImageGenerationRequest{
		Model:   opts.Model,
		Prompt:  prompt,
		Quality: opts.Quality,
		Size:    opts.Size,
		UserID:  opts.UserID,
	}

	// Set defaults
	if reqData.Quality == "" {
		reqData.Quality = "hd"
	}
	if reqData.Size == "" {
		reqData.Size = DefaultImageSize(opts.Model)
	}

	var imageResp ImageResponse
	body, err := c.executeJSONRequest(ctx, "images/generations", reqData)
	if err != nil {
		return nil, fmt.Errorf("image generation API error: %w", err)
	}
	if err := json.Unmarshal(body, &imageResp); err != nil {
		return nil, fmt.Errorf("failed to unmarshal image response: %w", err)
	}

	if len(imageResp.Data) == 0 {
		return nil, errors.New("no images in response")
	}

	c.logger.DebugContext(ctx, "generated image",
		"url", imageResp.Data[0].URL,
		"width", imageResp.Data[0].Width,
		"height", imageResp.Data[0].Height)

	return &imageResp, nil
}

// DefaultImageSize returns the provider's default size for the selected image model.
func DefaultImageSize(model string) string {
	if strings.EqualFold(model, "glm-image") {
		return "1280x1280"
	}
	return "1024x1024"
}

// validateImageOptions applies the provider's geometry constraints per model.
func validateImageOptions(opts ImageOptions) error {
	if opts.Quality != "" && opts.Quality != "hd" && opts.Quality != "standard" {
		return fmt.Errorf("invalid quality: %s (must be 'hd' or 'standard')", opts.Quality)
	}
	return ValidateImageSize(opts.Model, opts.Size)
}

// ValidateImageSize accepts published presets and model-specific custom dimensions.
func ValidateImageSize(model, size string) error {
	if size == "" {
		return nil
	}
	widthText, heightText, ok := strings.Cut(size, "x")
	width, widthErr := strconv.Atoi(widthText)
	height, heightErr := strconv.Atoi(heightText)
	if !ok || widthErr != nil || heightErr != nil {
		return fmt.Errorf("invalid size %q: use WIDTHxHEIGHT in pixels", size)
	}
	minimum, step, pixels := 512, 16, 1<<21
	if strings.EqualFold(model, "glm-image") {
		// The two named widescreen presets are exceptions to the custom size minimum.
		if size == "1728x960" || size == "960x1728" {
			return nil
		}
		minimum, step, pixels = 1024, 32, 1<<22
	}
	// Check dimension bounds before multiplying so malformed input cannot overflow.
	if width < minimum || height < minimum || width > 2048 || height > 2048 ||
		width%step != 0 || height%step != 0 || width*height > pixels {
		return fmt.Errorf("invalid size %q for %s: dimensions must be %d–2048, divisible by %d, with at most %d pixels",
			size, model, minimum, step, pixels)
	}
	return nil
}
