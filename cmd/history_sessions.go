package cmd

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/dotcommander/zai/internal/app"
	"github.com/spf13/cobra"
)

func newHistorySessionsCommand() *cobra.Command {
	var limit int
	var outputJSON bool
	command := &cobra.Command{
		Use:   "sessions",
		Short: "List replayable chat sessions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return showHistorySessions(cmd, app.NewFileHistoryStore(""), limit, outputJSON)
		},
	}
	command.Flags().IntVarP(&limit, "limit", "l", 10, "number of sessions (0 for all)")
	command.Flags().BoolVar(&outputJSON, "json", false, "Output in JSON format")
	return command
}

func showHistorySessions(cmd *cobra.Command, store *app.FileHistoryStore, limit int, outputJSON bool) error {
	sessions, err := store.Sessions(limit)
	if err != nil {
		return err
	}
	if outputJSON {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
			Sessions []app.HistorySession `json:"sessions"`
			Count    int                  `json:"count"`
			Limit    int                  `json:"limit"`
		}{sessions, len(sessions), limit})
	}
	if len(sessions) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No chat sessions found.")
		return err
	}
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SESSION ID\tSTART TIME\tTURNS\tFIRST PROMPT")
	for _, session := range sessions {
		preview := strings.Join(strings.Fields(session.FirstPrompt), " ")
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\n", session.ID, session.StartedAt.Format(time.RFC3339), session.TurnCount, truncate(preview, 60))
	}
	return w.Flush()
}

func newHistoryReplayCommand() *cobra.Command {
	var outputJSON bool
	command := &cobra.Command{
		Use:   "replay <id>",
		Short: "Display a saved chat transcript offline",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return replayHistorySession(cmd, app.NewFileHistoryStore(""), args[0], outputJSON)
		},
	}
	command.Flags().BoolVar(&outputJSON, "json", false, "Output in JSON format")
	return command
}

func replayHistorySession(cmd *cobra.Command, store *app.FileHistoryStore, id string, outputJSON bool) error {
	session, err := store.Replay(id)
	if err != nil {
		return err
	}
	if outputJSON {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
			SessionID string            `json:"session_id"`
			Turns     []app.HistoryTurn `json:"turns"`
		}{session.ID, session.Turns})
	}
	for i, turn := range session.Turns {
		if i > 0 {
			fmt.Fprintln(cmd.OutOrStdout())
		}
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\n%s\n", turn.Role, turn.Content); err != nil {
			return err
		}
	}
	return nil
}
