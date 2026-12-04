package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Vision analyzes an image using the configured multimodal model.
// imageBase64 should be a data URI like "data:image/jpeg;base64,<base64-data>" or a raw base64 string.
func (c *Client) Vision(ctx context.Context, prompt string, imageBase64 string, opts VisionOptions) (string, error) {
	if err := c.requireAPIKey(); err != nil {
		return "", err
	}

	// Validate prompt
	if prompt == "" {
		prompt = "What do you see in this image? Please describe it in detail."
	}

	// Validate image input
	if imageBase64 == "" {
		return "", errors.New("image data is required")
	}

	model := resolveModel(opts.Model, c.config.VisionModel, "glm-5.3-flash")

	// Build multimodal messages
	messages := []VisionMessage{
		{
			Role: "user",
			Content: []ContentPart{
				{
					Type: "text",
					Text: prompt,
				},
				{
					Type: "image_url",
					ImageURL: &ImageURLContent{
						URL: imageBase64,
					},
				},
			},
		},
	}

	// Use the ordinary chat policy so modern reasoning requirements also apply
	// to image analysis. Retain the older vision sampling defaults for other models.
	chatOpts := ChatOptions{
		Model: model, Temperature: opts.Temperature, MaxTokens: opts.MaxTokens,
		TopP: opts.TopP, Thinking: opts.Thinking, ReasoningEffort: opts.ReasoningEffort,
	}
	if !RequiresThinking(model) {
		if chatOpts.Temperature == nil {
			chatOpts.Temperature = Float64Ptr(0.3)
		}
		if chatOpts.MaxTokens == nil {
			chatOpts.MaxTokens = IntPtr(4096)
		}
	}
	if err := ValidateChatOptions(model, chatOpts); err != nil {
		return "", err
	}
	policy := ChatParameters(model, chatOpts)
	if !RequiresThinking(model) && opts.Thinking == nil && opts.ReasoningEffort == "" {
		policy.Thinking = nil
	}
	reqData := VisionRequest{
		Model: model, Messages: messages, Stream: false,
		Temperature: policy.Temperature, MaxTokens: policy.MaxTokens,
		TopP: policy.TopP, Thinking: policy.Thinking, ReasoningEffort: policy.ReasoningEffort,
	}

	var chatResp ChatResponse
	body, err := c.executeJSONRequest(ctx, "chat/completions", reqData)
	if err != nil {
		return "", fmt.Errorf("vision API error: %w", err)
	}
	if err := json.Unmarshal(body, &chatResp); err != nil {
		return "", fmt.Errorf("failed to unmarshal vision response: %w", err)
	}

	if len(chatResp.Choices) == 0 {
		return "", errors.New("no choices in vision response")
	}

	c.logger.DebugContext(ctx, "vision complete",
		"total_tokens", chatResp.Usage.TotalTokens,
		"prompt_tokens", chatResp.Usage.PromptTokens,
		"completion_tokens", chatResp.Usage.CompletionTokens)

	return chatResp.Choices[0].Message.Content, nil
}
