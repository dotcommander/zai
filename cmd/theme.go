package cmd

import "github.com/charmbracelet/lipgloss"

// Theme holds all lipgloss styles for consistent UI across commands.
// Centralizes color definitions and style configuration.
type Theme struct {
	// Colors
	Primary lipgloss.TerminalColor
	Success lipgloss.TerminalColor
	Error   lipgloss.TerminalColor
	Subtle  lipgloss.TerminalColor
	Accent  lipgloss.TerminalColor
	White   lipgloss.TerminalColor
	Gold    lipgloss.TerminalColor
	Dark    lipgloss.TerminalColor

	// Common styles
	Title     lipgloss.Style
	Section   lipgloss.Style
	Divider   lipgloss.Style
	Dim       lipgloss.Style
	Info      lipgloss.Style
	ErrorText lipgloss.Style
	HelpText  lipgloss.Style

	// Chat-specific styles
	Prompt  lipgloss.Style
	AILabel lipgloss.Style

	// Command/flag styles (for help)
	Command     lipgloss.Style
	Flag        lipgloss.Style
	Description lipgloss.Style
	Example     lipgloss.Style

	// Search result styles
	ResultTitle lipgloss.Style
	ResultLink  lipgloss.Style
	ResultDate  lipgloss.Style
}

// DefaultTheme returns the default theme with Z.AI colors.
func DefaultTheme() *Theme {
	t := &Theme{
		Primary: lipgloss.AdaptiveColor{Light: "#126458", Dark: "#83DCC6"},
		Success: lipgloss.AdaptiveColor{Light: "#126458", Dark: "#83DCC6"},
		Error:   lipgloss.AdaptiveColor{Light: "#A03128", Dark: "#FFA59A"},
		Subtle:  lipgloss.AdaptiveColor{Light: "#535F65", Dark: "#A0ACB3"},
		Accent:  lipgloss.AdaptiveColor{Light: "#315E85", Dark: "#9CCAF0"},
		White:   lipgloss.NoColor{},
		Gold:    lipgloss.AdaptiveColor{Light: "#825414", Dark: "#EAC084"},
		Dark:    lipgloss.AdaptiveColor{Light: "#8D9D9B", Dark: "#526765"},
	}

	// Build styles from colors
	t.Title = lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#102824"}).
		Background(t.Primary).
		Padding(0, 1)

	t.Section = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Primary)

	t.Divider = lipgloss.NewStyle().
		Foreground(t.Dark)

	t.Dim = lipgloss.NewStyle().
		Foreground(t.Subtle)

	t.Info = lipgloss.NewStyle().
		Foreground(t.Accent)

	t.ErrorText = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Error)

	t.HelpText = lipgloss.NewStyle().
		Italic(true).
		Foreground(t.Subtle)

	// Chat styles
	t.Prompt = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Success)

	t.AILabel = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Primary)

	// Help styles
	t.Command = lipgloss.NewStyle().
		Foreground(t.Success)

	t.Flag = lipgloss.NewStyle().
		Foreground(t.Accent)

	t.Description = lipgloss.NewStyle().
		Foreground(t.White)

	t.Example = lipgloss.NewStyle().
		Foreground(t.Gold)

	// Search result styles
	t.ResultTitle = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.White)

	t.ResultLink = lipgloss.NewStyle().
		Foreground(t.Accent)

	t.ResultDate = lipgloss.NewStyle().
		Foreground(t.Subtle)

	return t
}

// SpinnerStyle returns a style for the thinking spinner.
func (t *Theme) SpinnerStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(t.Primary)
}

// theme is the default theme instance used by all commands.
var theme = DefaultTheme()

// SpinnerFrames contains the Braille animation frames for loading spinners.
// Used consistently across chat.go and video.go for visual feedback.
var SpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
