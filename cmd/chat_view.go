package cmd

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/dotcommander/zai/internal/app"
)

func (m *chatModel) resize(width, height int) {
	width, height = max(1, width), max(1, height)
	atBottom := m.viewport.AtBottom()
	if width != m.width {
		m.glamRenderer, _ = glamour.NewTermRenderer(glamour.WithStandardStyle(m.markdownStyle), glamour.WithWordWrap(max(1, width-4)))
		for i := range m.messages {
			if m.messages[i].role == "assistant" {
				m.messages[i].rendered = m.renderMarkdown(m.messages[i].content)
			}
		}
	}
	m.width, m.height = width, height
	m.input.SetWidth(width)
	m.viewport.SetWidth(width)
	m.viewport.SetHeight(max(0, height-m.chromeHeight()))
	m.rebuildViewport()
	if atBottom && len(m.messages) > 0 {
		m.viewport.GotoBottom()
	}
	m.ready = true
}

// The composer takes priority when the terminal loses rows during a resize.
func (m *chatModel) chromeHeight() int {
	if m.height < 4 {
		return 1
	}
	if m.height < 7 {
		return 2
	}
	return 4 // masthead, composer rule, input and key hints
}

func (m *chatModel) header() string {
	header := masthead("Chat")
	var details []string
	if m.opts.Model != "" {
		details = append(details, m.opts.Model)
	}
	if m.opts.ReasoningEffort != "" {
		details = append(details, "reasoning "+m.opts.ReasoningEffort)
	} else if m.opts.Think || m.opts.PreserveThinking || app.RequiresThinking(m.opts.Model) {
		details = append(details, "reasoning")
	}
	if m.searchEnabled {
		details = append(details, "web search")
	}
	if len(details) != 0 {
		meta := strings.Join(details, " · ")
		gap := max(2, m.width-lipgloss.Width(header)-lipgloss.Width(meta)-1)
		header += strings.Repeat(" ", gap) + theme.Dim.Render(meta)
	}
	return ansi.Truncate(header, m.width, "…")
}

func (m *chatModel) welcomeText() string {
	const heading = "Start a conversation"
	lines := []string{theme.Section.Render(heading),
		detailRow(theme.Command.Render("/search <query>"), "Search the web", 18, m.width),
		detailRow(theme.Command.Render("/web <url>"), "Read a page", 18, m.width)}
	if m.width >= 52 && m.height >= 12 {
		// A three-line Z shares the baseline of the two command suggestions.
		for i, mark := range []string{"▀▀▀█▀", " ▄▀  ", "█▄▄▄▄"} {
			lines[i] = "  " + theme.Section.Render(mark) + "   " + lines[i]
		}
	}
	for _, path := range m.opts.AttachmentPaths() {
		lines = append(lines, detailRow(theme.Info.Render("File"), path, 8, m.width))
	}
	if m.height >= 12 {
		lines = append([]string{""}, lines...)
	}
	return strings.Join(lines, "\n")
}

func (m *chatModel) View() tea.View {
	if !m.ready {
		return tea.NewView(theme.Dim.Render("Opening chat…"))
	}

	chrome := m.chromeHeight()
	var lines []string
	if chrome >= 2 {
		lines = append(lines, m.header())
	}
	if m.height > chrome {
		lines = append(lines, m.viewport.View())
	}
	if chrome == 4 {
		lines = append(lines, theme.Divider.Render(strings.Repeat("─", m.width)))
	}
	inputRow := m.height - 1
	if chrome == 4 {
		inputRow--
	}
	composer := m.input.View()
	if m.streaming {
		composer = theme.Info.Render(" Working…")
	}
	lines = append(lines, ansi.Truncate(composer, m.width, ""))
	if chrome == 4 {
		hints := " Enter send   /help commands   Ctrl+C exit"
		if m.width < lipgloss.Width(hints) {
			hints = " Enter send   /help"
		}
		if m.streaming {
			hints = " Ctrl+C cancel"
		}
		lines = append(lines, theme.Dim.Render(ansi.Truncate(hints, m.width, "")))
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	if !m.streaming {
		v.Cursor = m.input.Cursor()
		if v.Cursor != nil {
			v.Cursor.Y += inputRow
		}
	}
	return v
}
