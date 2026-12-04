package app

import (
	"fmt"
	"strings"
)

// RequiresThinking reports models whose published contract rejects disabled thinking.
func RequiresThinking(model string) bool {
	model = strings.ToLower(model)
	return model == "glm-5.4" || model == "glm-5.3" || model == "glm-5.3-flash" || model == "glm-5.3-flashx" || model == "glm-5.3-flashx-legal"
}

// ValidateChatOptions rejects incompatible explicit options before external work.
// Arbitrary provider model IDs remain supported without a fixed model allowlist.
func ValidateChatOptions(model string, opts ChatOptions) error {
	required := RequiresThinking(model)
	if required && opts.Thinking != nil && !*opts.Thinking {
		return fmt.Errorf("%s requires thinking; select --reasoning-effort low, high or max", model)
	}
	if opts.PreserveThinking && opts.Thinking != nil && !*opts.Thinking {
		return fmt.Errorf("preserved thinking requires thinking to be enabled")
	}
	if opts.ReasoningEffort != "" {
		switch {
		case required:
			if opts.ReasoningEffort != "low" && opts.ReasoningEffort != "high" && opts.ReasoningEffort != "max" {
				return fmt.Errorf("%s supports reasoning effort low, high or max", model)
			}
		case strings.HasPrefix(strings.ToLower(model), "glm-4."):
			return fmt.Errorf("%s does not support reasoning_effort", model)
		}
		if opts.Thinking != nil && !*opts.Thinking {
			return fmt.Errorf("reasoning effort requires thinking to be enabled")
		}
	}
	if opts.MaxTokens != nil {
		if *opts.MaxTokens <= 0 {
			return fmt.Errorf("max tokens must be positive")
		}
		if required && *opts.MaxTokens > 131072 {
			return fmt.Errorf("%s supports at most 131072 output tokens", model)
		}
	}
	return nil
}

// buildChatRequest applies model defaults while preserving explicit caller options.
func (c *Client) buildChatRequest(messages []Message, opts ChatOptions, stream bool) ChatRequest {
	model := resolveModel(opts.Model, c.config.Model, "glm-5.4")
	req := ChatParameters(model, opts)
	req.Messages, req.Stream = messages, stream
	if !opts.PreserveThinking {
		req.Messages = append([]Message(nil), messages...)
		for i := range req.Messages {
			req.Messages[i].ReasoningContent = ""
		}
	}
	return req
}

// ChatParameters resolves the sampling, budget and reasoning settings shared by chat transports.
func ChatParameters(model string, opts ChatOptions) ChatRequest {
	required := RequiresThinking(model)
	enabled := required || opts.Think || opts.PreserveThinking || opts.ReasoningEffort != ""
	if opts.Thinking != nil {
		enabled = *opts.Thinking
	}
	kind := "disabled"
	if enabled {
		kind = "enabled"
	}
	clear := !opts.PreserveThinking
	req := ChatRequest{Model: model,
		Thinking: &Thinking{Type: kind}, ReasoningEffort: opts.ReasoningEffort,
		Temperature: 0.6, TopP: 0.9, MaxTokens: 8192}
	if required || opts.PreserveThinking {
		req.Thinking.ClearThinking = &clear
	}
	if required {
		req.Temperature, req.TopP, req.MaxTokens = 1, 0.95, 32768
		if req.ReasoningEffort == "" {
			req.ReasoningEffort = "max"
		}
	}
	if opts.Temperature != nil {
		req.Temperature = *opts.Temperature
	}
	if opts.TopP != nil {
		req.TopP = *opts.TopP
	}
	if opts.MaxTokens != nil {
		req.MaxTokens = *opts.MaxTokens
	}
	return req
}
