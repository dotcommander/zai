package cmd

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func masthead(section string) string {
	return theme.Title.Render("Z.AI") + "  " + theme.Section.Render(section)
}

// detailRow is also used by interactive chat, whose layout is independent of help.
func detailRow(label, value string, column, width int) string {
	gap := column - lipgloss.Width(label)
	if gap < 1 || width-column < 22 {
		return label + "\n  " + strings.ReplaceAll(ansi.Wrap(value, max(1, width-2), ""), "\n", "\n  ")
	}
	value = ansi.Wrap(value, width-column, "")
	return label + strings.Repeat(" ", gap) + strings.ReplaceAll(value, "\n", "\n"+strings.Repeat(" ", column))
}

var defaultHelp = (&cobra.Command{}).HelpFunc()

// registerHelpTopics extends Cobra's topic routing and completion without adding
// "all" to the root command namespace, where it remains a valid prompt.
func registerHelpTopics() {
	rootCmd.InitDefaultHelpCmd()
	for _, child := range rootCmd.Commands() {
		if child.Name() != "help" {
			continue
		}
		run := child.Run
		complete := child.ValidArgsFunction
		child.Run = func(cmd *cobra.Command, args []string) {
			if len(args) == 1 && args[0] == "all" {
				writeCommandHelp(cmd.Root(), true)
				return
			}
			run(cmd, args)
		}
		child.ValidArgsFunction = func(cmd *cobra.Command, args []string, prefix string) ([]cobra.Completion, cobra.ShellCompDirective) {
			values, directive := complete(cmd, args, prefix)
			if len(args) == 0 && strings.HasPrefix("all", prefix) {
				values = append(values, cobra.CompletionWithDesc("all", "All commands and root flags"))
			}
			return values, directive
		}
		return
	}
}

func styledHelp(cmd *cobra.Command, args []string) {
	if cmd != rootCmd {
		defaultHelp(cmd, args)
		return
	}
	writeCommandHelp(cmd, false)
}

func writeCommandHelp(cmd *cobra.Command, all bool) {
	width, colored := helpOutputStyle(cmd)
	cmd.InitDefaultHelpFlag()
	cmd.InitDefaultVersionFlag()
	if _, err := fmt.Fprint(cmd.OutOrStdout(), renderCommandHelp(cmd, all, width, colored)); err != nil {
		cmd.PrintErrln(err)
	}
}

func helpOutputStyle(cmd *cobra.Command) (int, bool) {
	width := 80
	f, ok := cmd.OutOrStdout().(*os.File)
	if !ok || !term.IsTerminal(f.Fd()) {
		return width, false
	}
	if w, _, err := term.GetSize(f.Fd()); err == nil && w > 0 {
		width = w
	}
	_, noColor := os.LookupEnv("NO_COLOR")
	return width, !noColor && os.Getenv("TERM") != "dumb"
}

type helpCommandGroup struct {
	title    string
	commands []helpCommandCopy
}
type helpCommandCopy struct{ name, description string }

var helpGroups = []helpCommandGroup{
	{"SESSION", []helpCommandCopy{{"chat", "interactive REPL"}, {"history", "list / replay past sessions"}, {"model", "list, inspect, set default"}}},
	{"RETRIEVE", []helpCommandCopy{{"search", "web search, raw results"}, {"reader", "fetch URL as markdown"}}},
	{"GENERATE", []helpCommandCopy{{"image", "text → image"}, {"video", "text → video"}, {"tts", ""}}},
	{"ANALYZE", []helpCommandCopy{{"vision", "image → text"}, {"audio", "audio → transcript"}, {"embed", ""}, {"layout", ""}, {"tokenize", ""}}},
	{"DEVELOPER API", []helpCommandCopy{{"agent", ""}, {"api", ""}, {"files", ""}, {"mcp", ""}, {"messages", ""}, {"responses", ""}, {"task", ""}}},
	{"UTILITIES", []helpCommandCopy{{"completion", ""}, {"help", ""}, {"usage", ""}, {"version", ""}}},
}

type helpFlagCopy struct{ name, placeholder, description string }

var helpFlags = []helpFlagCopy{
	{"file", "<path|url>", "attach file or URL (repeatable)"},
	{"search", "", "ground answer in web results"},
	{"think", "", "enable reasoning"},
	{"coding", "", "use coding endpoint"},
	{"model", "<id>", "override model  [default: $ZAI_MODEL]"},
	{"json", "", "emit JSON to stdout"},
	{"verbose", "", "debug to stderr"},
	{"version", "", "print version"},
	{"help", "", "this help"},
}

var helpTokens = regexp.MustCompile(`<[^>]+>|\[[^]]+\]`)

type helpPalette struct{ colored bool }

func (p helpPalette) style(code, text string) string {
	if !p.colored || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}
func (p helpPalette) heading(text string) string { return p.style("1;38;2;139;92;246", text) }
func (p helpPalette) faint(text string) string   { return p.style("2", text) }
func (p helpPalette) tokens(text string, bold bool) string {
	var out strings.Builder
	end := 0
	for _, match := range helpTokens.FindAllStringIndex(text, -1) {
		plain := text[end:match[0]]
		if bold {
			plain = p.style("1", plain)
		}
		out.WriteString(plain)
		out.WriteString(p.style("38;2;34;211;238", text[match[0]:match[1]]))
		end = match[1]
	}
	plain := text[end:]
	if bold {
		plain = p.style("1", plain)
	}
	out.WriteString(plain)
	return out.String()
}
func (p helpPalette) description(text string) string {
	if i := strings.Index(text, "[default:"); i >= 0 {
		return text[:i] + p.faint(text[i:])
	}
	return text
}

func helpRow(label, description string, width int) string {
	labelWidth := ansi.StringWidth(label)
	if width < 48 || labelWidth >= 26 {
		return label + "\n    " + strings.ReplaceAll(ansi.Wordwrap(description, max(1, width-4), ""), "\n", "\n    ")
	}
	return label + strings.Repeat(" ", 26-labelWidth) + strings.ReplaceAll(ansi.Wordwrap(description, max(1, width-26), ""), "\n", "\n"+strings.Repeat(" ", 26))
}

func renderCommandHelp(cmd *cobra.Command, all bool, width int, colored bool) string {
	p := helpPalette{colored: colored}
	var b strings.Builder
	title := p.heading("zai") + "  chat with Z.AI models"
	version := p.faint(cmd.Version)
	gap := min(63, width) - ansi.StringWidth(title) - ansi.StringWidth(version)
	if gap < 2 {
		fmt.Fprintln(&b, title)
		fmt.Fprintln(&b, version)
	} else {
		fmt.Fprintln(&b, title+strings.Repeat(" ", gap)+version)
	}
	section := func(name string) { fmt.Fprintln(&b, "\n"+p.heading(name)) }
	row := func(label, desc string) { fmt.Fprintln(&b, helpRow(label, p.description(desc), width)) }
	section("USAGE")
	for _, usage := range []string{"zai [flags] [prompt]", "zai <command> [flags] [args]", "… | zai [flags] [prompt]"} {
		fmt.Fprintln(&b, "  "+p.tokens(usage, false))
	}
	seen := map[string]bool{}
	for gi, group := range helpGroups {
		if !all && gi >= 4 {
			break
		}
		entries := group.commands
		if all {
			entries = append([]helpCommandCopy(nil), entries...)
		}
		if all && group.title == "UTILITIES" {
			known := map[string]bool{}
			for _, g := range helpGroups {
				for _, c := range g.commands {
					known[c.name] = true
				}
			}
			for _, child := range sortedHelpChildren(cmd) {
				if !known[child.Name()] {
					entries = append(entries, helpCommandCopy{child.Name(), ""})
				}
			}
		}
		if all {
			sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
		}
		opened := false
		for _, entry := range entries {
			if !all && entry.description == "" {
				continue
			}
			child := helpChild(cmd, entry.name)
			if child == nil || child.Hidden || seen[entry.name] {
				continue
			}
			if !opened {
				section(group.title)
				opened = true
			}
			desc := entry.description
			if desc == "" {
				desc = child.Short
			}
			row("  "+p.tokens(entry.name, true), desc)
			seen[entry.name] = true
			if all {
				var nested func(*cobra.Command, string)
				nested = func(parent *cobra.Command, path string) {
					for _, sub := range sortedHelpChildren(parent) {
						subpath := path + " " + sub.Name()
						row("  "+p.tokens(subpath, true), sub.Short)
						nested(sub, subpath)
					}
				}
				nested(child, entry.name)
				if entry.name == "help" {
					row("  "+p.tokens("help all", true), "all commands and flags")
				}
			}
		}
	}
	section("FLAGS")
	flags := pflag.NewFlagSet("help", pflag.ContinueOnError)
	flags.AddFlagSet(cmd.Flags())
	flags.AddFlagSet(cmd.PersistentFlags())
	shown := map[string]bool{}
	flagRow := func(f *pflag.Flag, placeholder, description string) {
		if f.Hidden {
			return
		}
		label := "      --" + f.Name
		if f.Shorthand != "" {
			label = "  -" + f.Shorthand + ", --" + f.Name
		}
		if f.NoOptDefVal == "" {
			if placeholder == "" {
				kind, _ := pflag.UnquoteUsage(f)
				placeholder = "<" + kind + ">"
			}
			label += " " + placeholder
		}
		row(p.tokens(label, true), description)
		shown[f.Name] = true
	}
	for _, copy := range helpFlags {
		if f := flags.Lookup(copy.name); f != nil {
			flagRow(f, copy.placeholder, copy.description)
		}
	}
	if all {
		flags.VisitAll(func(f *pflag.Flag) {
			if !shown[f.Name] {
				flagRow(f, "", f.Usage)
			}
		})
	}
	section("EXAMPLES")
	for _, example := range []string{`zai "explain quantum computing"`, `zai -f main.go "review this"`, `zai -s "latest AI news"`, `git diff | zai -C "write a commit message"`} {
		fmt.Fprintln(&b, "  "+p.faint("$")+" "+example)
	}
	section("ENV")
	for _, env := range [][2]string{{"ZAI_API_KEY", "API key for provider calls"}, {"ZAI_MODEL", "default model"}, {"NO_COLOR", "disable color"}} {
		row("  "+p.tokens(env[0], true), env[1])
	}
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, p.faint("zai <command> -h for command help"))
	fmt.Fprintln(&b, p.faint("zai help all for all commands and flags"))
	return b.String()
}

func helpChild(cmd *cobra.Command, name string) *cobra.Command {
	for _, child := range cmd.Commands() {
		if child.Name() == name {
			return child
		}
	}
	return nil
}
func sortedHelpChildren(cmd *cobra.Command) []*cobra.Command {
	var children []*cobra.Command
	for _, child := range cmd.Commands() {
		if !child.Hidden {
			children = append(children, child)
		}
	}
	sort.Slice(children, func(i, j int) bool { return children[i].Name() < children[j].Name() })
	return children
}
