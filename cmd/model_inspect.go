package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

func newModelInspectCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inspect <id>",
		Short: "Inspect one model in the bundled catalog",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonMode, _ := cmd.Flags().GetBool("json")
			return writeModelInspection(cmd.OutOrStdout(), args[0], jsonMode)
		},
	}
	cmd.Flags().Bool("json", false, "Output in JSON format")
	return cmd
}

func writeModelInspection(out io.Writer, id string, jsonMode bool) error {
	for _, model := range documentedModels() {
		if model.ID != id {
			continue
		}
		if jsonMode {
			return json.NewEncoder(out).Encode(model)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s  %s\n", model.ID, model.Role)
		for _, field := range [][2]string{
			{"Input", strings.Join(model.InputModalities, ", ")}, {"Output", model.OutputModality},
			{"Context window", model.ContextWindow}, {"Max output tokens", model.MaxOutputTokens},
			{"Reasoning efforts", strings.Join(model.ReasoningEfforts, ", ")},
			{"Thinking required", fmt.Sprint(model.ThinkingRequired)}, {"Coding Plan", model.CodingPlan},
		} {
			if field[1] != "" {
				fmt.Fprintf(&b, "  %-18s %s\n", field[0], field[1])
			}
		}
		if price := model.Price; price != nil {
			for _, rate := range []struct {
				name   string
				amount *float64
			}{
				{"Input price", price.Input}, {"Cached input price", price.Cached},
				{"Output price", price.Output}, {"Item price", price.PerItem},
			} {
				if rate.amount != nil {
					fmt.Fprintf(&b, "  %-18s %g %s %s\n", rate.name, *rate.amount, price.Currency, strings.ReplaceAll(price.Unit, "_", " "))
				}
			}
		}
		if model.Notes != "" {
			fmt.Fprintf(&b, "  %-18s %s\n", "Notes", model.Notes)
		}
		fmt.Fprintf(&b, "  %-18s %s\n", "Source", model.Source)
		_, err := io.WriteString(out, b.String())
		return err
	}
	return fmt.Errorf("unknown model %q; run zai model catalog for documented IDs", id)
}
