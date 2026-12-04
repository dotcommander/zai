package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

const modelCatalogDate = "2026-12-03"
const modelPricingSource = "https://docs.z.ai/guides/overview/pricing"

// documentedModel describes public documentation, independent of API account access.
type documentedModel struct {
	ID               string        `json:"id"`
	Role             string        `json:"role"`
	InputModalities  []string      `json:"input_modalities,omitempty"`
	OutputModality   string        `json:"output_modality"`
	ContextWindow    string        `json:"context_window,omitempty"`
	MaxOutputTokens  string        `json:"max_output_tokens,omitempty"`
	ReasoningEfforts []string      `json:"reasoning_efforts,omitempty"`
	ThinkingRequired bool          `json:"thinking_required"`
	CodingPlan       string        `json:"coding_plan"`
	Price            *catalogPrice `json:"price,omitempty"`
	Source           string        `json:"source"`
	Notes            string        `json:"notes,omitempty"`
}

type catalogPrice struct {
	Currency string   `json:"currency"`
	Unit     string   `json:"unit"`
	Input    *float64 `json:"input,omitempty"`
	Cached   *float64 `json:"cached_input,omitempty"`
	Output   *float64 `json:"output,omitempty"`
	PerItem  *float64 `json:"per_item,omitempty"`
}

type catalogMetadata struct {
	DocumentedAsOf string `json:"documented_as_of"`
	PricingSource  string `json:"pricing_source"`
	Availability   string `json:"availability"`
}

func documentedCatalogMetadata() catalogMetadata {
	return catalogMetadata{
		DocumentedAsOf: modelCatalogDate,
		PricingSource:  modelPricingSource,
		Availability:   "Public documentation; account, region, endpoint and plan entitlement require separate verification.",
	}
}

func catalogTokenPrice(input, cached, output float64) *catalogPrice {
	return &catalogPrice{Currency: "USD", Unit: "per_1M_tokens", Input: &input, Cached: &cached, Output: &output}
}

func catalogItemPrice(value float64, unit string) *catalogPrice {
	return &catalogPrice{Currency: "USD", Unit: unit, PerItem: &value}
}

func documentedModels() []documentedModel {
	flagshipSource := "https://docs.z.ai/guides/llm/glm-5.4"
	flashSource := "https://docs.z.ai/guides/vlm/glm-5.3-flash"
	catalog := []documentedModel{
		{ID: "glm-5.4", Role: "chat / vision", InputModalities: []string{"text", "image", "video", "file"}, OutputModality: "text", ContextWindow: "1M", MaxOutputTokens: "128K", ReasoningEfforts: []string{"low", "high", "max"}, ThinkingRequired: true, CodingPlan: "Listed for all Personal Coding Plan tiers", Price: catalogTokenPrice(1.4, .26, 4.4), Source: flagshipSource, Notes: "Current flagship. Preserved thinking requires complete historical reasoning_content."},
		{ID: "glm-5.3-flash", Role: "chat / vision", InputModalities: []string{"text", "image", "video", "file"}, OutputModality: "text", ContextWindow: "1M", MaxOutputTokens: "128K", ReasoningEfforts: []string{"low", "high", "max"}, ThinkingRequired: true, CodingPlan: "Listed for all Personal Coding Plan tiers", Price: catalogTokenPrice(.15, .03, .5), Source: flashSource, Notes: "Economical multimodal option."},
		{ID: "glm-5.3-flashx", Role: "chat / vision", InputModalities: []string{"text", "image", "video", "file"}, OutputModality: "text", ContextWindow: "1M", MaxOutputTokens: "128K", ReasoningEfforts: []string{"low", "high", "max"}, ThinkingRequired: true, CodingPlan: "Model guide says unavailable on Coding Plan", Price: catalogTokenPrice(.37, .075, 1.25), Source: flashSource, Notes: "Higher-speed Flash variant."},
		{ID: "glm-5.3-flashx-legal", Role: "specialized chat", OutputModality: "text", ThinkingRequired: true, ReasoningEfforts: []string{"low", "high", "max"}, CodingPlan: "Verify with provider", Price: catalogTokenPrice(.37, .075, 1.25), Source: flashSource, Notes: "Legal variant listed in the chat schema and pricing."},
		{ID: "glm-5.3", Role: "chat", InputModalities: []string{"text"}, OutputModality: "text", ContextWindow: "1M", MaxOutputTokens: "128K", ThinkingRequired: true, ReasoningEfforts: []string{"low", "high", "max"}, CodingPlan: "Listed for all Personal Coding Plan tiers", Price: catalogTokenPrice(1.4, .26, 4.4), Source: "https://docs.z.ai/guides/llm/glm-5.3"},
		{ID: "glm-5.2", Role: "chat", OutputModality: "text", CodingPlan: "Verify with provider", Price: catalogTokenPrice(1.4, .26, 4.4), Source: modelPricingSource},
		{ID: "glm-5.1", Role: "chat", OutputModality: "text", CodingPlan: "Verify with provider", Price: catalogTokenPrice(1.4, .26, 4.4), Source: modelPricingSource},
		{ID: "glm-5", Role: "chat", OutputModality: "text", CodingPlan: "Verify with provider", Price: catalogTokenPrice(1, .2, 3.2), Source: modelPricingSource},
		{ID: "glm-4.7", Role: "chat", OutputModality: "text", CodingPlan: "Verify with provider", Price: catalogTokenPrice(.6, .11, 2.2), Source: modelPricingSource},
		{ID: "glm-4.6", Role: "chat", OutputModality: "text", CodingPlan: "Verify with provider", Price: catalogTokenPrice(.6, .11, 2.2), Source: modelPricingSource},
		{ID: "glm-4.6v", Role: "vision", OutputModality: "text", CodingPlan: "Verify with provider", Price: catalogTokenPrice(.3, .05, .9), Source: modelPricingSource},
		{ID: "glm-image", Role: "image generation", InputModalities: []string{"text"}, OutputModality: "image", CodingPlan: "Verify with provider", Price: catalogItemPrice(.015, "per_image"), Source: "https://docs.z.ai/api-reference/image/generate-image", Notes: "Default size 1280x1280; supports synchronous and asynchronous generation."},
		{ID: "cogview-4-250304", Role: "image generation", OutputModality: "image", CodingPlan: "Verify with provider", Price: catalogItemPrice(.01, "per_image"), Source: modelPricingSource, Notes: "CogView-4 pricing; legacy convenience model ID."},
		{ID: "cogvideox-3", Role: "video generation", OutputModality: "video", CodingPlan: "Verify with provider", Price: catalogItemPrice(.2, "per_video"), Source: modelPricingSource},
		{ID: "glm-asr-2512", Role: "transcription", InputModalities: []string{"audio"}, OutputModality: "text", CodingPlan: "Verify with provider", Source: modelPricingSource, Notes: "Published rate $0.03/MTok, approximately $0.0024/minute."},
		{ID: "glm-ocr", Role: "document layout / OCR", InputModalities: []string{"image", "file"}, OutputModality: "text / layout", CodingPlan: "Verify with provider", Source: "https://docs.z.ai/api-reference/tools/layout-parsing", Notes: "Published input/output rate $0.03/MTok."},
		{ID: "glm-tts", Role: "text-to-speech", OutputModality: "audio", CodingPlan: "Unverified", Source: "https://docs.z.ai/llms.txt", Notes: "Existing CLI compatibility integration; endpoint and model availability omitted from current global OpenAPI."},
		{ID: "embedding-3", Role: "embedding", OutputModality: "vectors", CodingPlan: "Unverified", Source: "https://docs.z.ai/llms.txt", Notes: "Existing CLI compatibility integration; endpoint and model availability omitted from current global OpenAPI."},
	}
	return catalog
}

func newModelCatalogCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "catalog", Short: "Browse documented models and capabilities offline",
		Long: "Browse bundled Z.AI model documentation, pricing and Coding Plan notes. Account access must be verified separately. No API key or network request is needed.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonMode, _ := cmd.Flags().GetBool("json")
			return writeModelCatalog(cmd.OutOrStdout(), jsonMode)
		},
	}
	cmd.Flags().Bool("json", false, "Output documented catalog in JSON format")
	return cmd
}

func writeModelCatalog(out io.Writer, jsonMode bool) error {
	models := documentedModels()
	metadata := documentedCatalogMetadata()
	if jsonMode {
		return json.NewEncoder(out).Encode(struct {
			catalogMetadata
			Models []documentedModel `json:"models"`
		}{metadata, models})
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Documented models · %s\n", metadata.DocumentedAsOf)
	fmt.Fprintln(&b, "Run zai model list to fetch models reported by your account.")
	for _, model := range models {
		fmt.Fprintf(&b, "\n%s  %s\n", model.ID, model.Role)
		if model.ContextWindow != "" {
			fmt.Fprintf(&b, "  %s context · %s output · input %s\n", model.ContextWindow, model.MaxOutputTokens, strings.Join(model.InputModalities, ", "))
		}
		if model.ThinkingRequired {
			fmt.Fprintf(&b, "  Thinking required · effort %s\n", strings.Join(model.ReasoningEfforts, "/"))
		}
		if model.Price != nil {
			if model.Price.PerItem != nil {
				fmt.Fprintf(&b, "  $%g %s\n", *model.Price.PerItem, strings.ReplaceAll(model.Price.Unit, "_", " "))
			} else {
				fmt.Fprintf(&b, "  USD/1M tokens · input %g · cached %g · output %g\n", *model.Price.Input, *model.Price.Cached, *model.Price.Output)
			}
		}
		fmt.Fprintf(&b, "  Coding Plan · %s\n", model.CodingPlan)
		if model.Notes != "" {
			fmt.Fprintf(&b, "  %s\n", model.Notes)
		}
		fmt.Fprintf(&b, "  %s\n", model.Source)
	}
	fmt.Fprintf(&b, "\n%s\nPricing source %s\n", metadata.Availability, metadata.PricingSource)
	_, err := io.WriteString(out, b.String())
	return err
}
