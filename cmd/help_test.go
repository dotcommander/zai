package cmd

import (
	"bytes"
	"github.com/spf13/pflag"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

func helpFixtureCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "zai [prompt]", Version: "v0.9.2"}
	for gi, group := range helpGroups {
		if gi > 3 {
			break
		}
		for _, entry := range group.commands {
			if entry.description != "" {
				cmd.AddCommand(&cobra.Command{Use: entry.name, Short: entry.description, Run: func(*cobra.Command, []string) {}})
			}
		}
	}
	cmd.Flags().StringArrayP("file", "f", nil, "files")
	cmd.Flags().BoolP("search", "s", false, "search")
	cmd.Flags().BoolP("think", "t", false, "think")
	cmd.Flags().BoolP("coding", "C", false, "coding")
	cmd.Flags().StringP("model", "m", "", "model")
	cmd.Flags().Bool("json", false, "json")
	cmd.Flags().BoolP("verbose", "v", false, "verbose")
	cmd.Flags().BoolP("version", "V", false, "version")
	cmd.InitDefaultHelpFlag()
	return cmd
}

// Registration uses package-global commands and flags. Run this test in a
// clean process to exercise exactly the tree that the executable registers.
func TestHelpRegisteredDirectoryAndCompactReference(t *testing.T) {
	if os.Getenv("ZAI_TEST_HELP_TREE") != "1" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestHelpRegisteredDirectoryAndCompactReference$")
		cmd.Env = append(os.Environ(), "ZAI_TEST_HELP_TREE=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	registerCommands()
	rootCmd.Version = "v0.9.2"
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetArgs([]string{"--help"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile("testdata/help-compact.txt")
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != string(expected) {
		t.Fatalf("compact help differs from reference\n%s", out.String())
	}

	out.Reset()
	rootCmd.SetArgs([]string{"help", "all"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	directory := out.String()
	commandsText, flagsAndExamples, ok := strings.Cut(directory, "\nFLAGS\n")
	if !ok {
		t.Fatal("missing FLAGS")
	}
	flagsText, _, _ := strings.Cut(flagsAndExamples, "\nEXAMPLES\n")
	var visit func(*cobra.Command)
	visit = func(parent *cobra.Command) {
		for _, child := range parent.Commands() {
			if child.Hidden {
				continue
			}
			path := strings.TrimPrefix(child.CommandPath(), rootCmd.Name()+" ")
			label := "  " + path
			if len(label) < 26 {
				label += strings.Repeat(" ", 26-len(label))
			} else {
				label += "\n"
			}
			if n := strings.Count(commandsText, "\n"+label); n != 1 {
				t.Errorf("directory has %d rows for %s", n, path)
			}
			visit(child)
		}
	}
	visit(rootCmd)
	rootCmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Hidden {
			return
		}
		pattern := regexp.MustCompile("(?m)^ +(?:-., )?--" + regexp.QuoteMeta(flag.Name) + "(?: |$)")
		if n := len(pattern.FindAllStringIndex(flagsText, -1)); n != 1 {
			t.Errorf("directory has %d rows for --%s", n, flag.Name)
		}
	})
}

func TestHelpCellGutterAndNarrowLayout(t *testing.T) {
	for _, colored := range []bool{false, true} {
		p := helpPalette{colored: colored}
		line := helpRow("  "+p.tokens("vision", true), "image → text", 80)
		before, _, ok := strings.Cut(line, "image")
		if !ok || ansi.StringWidth(before) != 26 {
			t.Fatalf("description gutter = %d, line %q", ansi.StringWidth(before), line)
		}
		for _, label := range []string{"  vision", "  extremely-long-command-label"} {
			line := helpRow(label, "a description with several words to wrap", 40)
			if !strings.HasPrefix(line, label+"\n    ") {
				t.Fatalf("missing stacked description in %q", line)
			}
		}
	}
	actual := renderCommandHelp(helpFixtureCommand(), false, 30, true)
	if !strings.HasPrefix(ansi.Strip(actual), "zai  chat with Z.AI models\nv0.9.2\n") {
		t.Fatal("narrow header should put version on its own line")
	}
	if ansi.Strip(actual) != renderCommandHelp(helpFixtureCommand(), false, 30, false) {
		t.Fatal("color changed layout")
	}
}

func TestHelpCompleteDirectoryTracksTreeAndFlags(t *testing.T) {
	cmd := helpFixtureCommand()
	future := &cobra.Command{Use: "future", Short: "future command"}
	future.AddCommand(&cobra.Command{Use: "zulu", Short: "last child"}, &cobra.Command{Use: "alpha", Short: "first child"}, &cobra.Command{Use: "secret", Hidden: true})
	cmd.AddCommand(future, &cobra.Command{Use: "hidden", Hidden: true}, &cobra.Command{Use: "help", Short: "help"})
	cmd.Flags().String("advanced", "", "advanced flag")
	cmd.Flags().String("secret-flag", "", "hidden flag")
	_ = cmd.Flags().MarkHidden("secret-flag")
	actual := renderCommandHelp(cmd, true, 80, false)
	for _, want := range []string{"UTILITIES", "  future ", "  future alpha ", "  future zulu ", "  help all ", "      --advanced <string>"} {
		if !strings.Contains(actual, want) {
			t.Errorf("complete help missing %q", want)
		}
	}
	if strings.Index(actual, "future alpha") > strings.Index(actual, "future zulu") {
		t.Fatal("children are out of order")
	}
	for _, unwanted := range []string{"secret", "hidden"} {
		if strings.Contains(actual, unwanted) {
			t.Errorf("hidden entry %q shown", unwanted)
		}
	}
	if strings.Count(actual, "--model") != 1 {
		t.Fatal("model flag must appear once")
	}
}

func TestHelpTopicRoutingAndCompletion(t *testing.T) {
	original := rootCmd
	defer func() { rootCmd = original }()
	rootCmd = helpFixtureCommand()
	rootCmd.SetHelpFunc(styledHelp)
	nested := &cobra.Command{Use: "catalog", Short: "catalog details", Run: func(*cobra.Command, []string) {}}
	helpChild(rootCmd, "model").AddCommand(nested)
	registerHelpTopics()
	var output bytes.Buffer
	rootCmd.SetOut(&output)
	help := helpChild(rootCmd, "help")
	help.Run(help, []string{"all"})
	if !strings.Contains(output.String(), "  model catalog") {
		t.Fatal("complete directory missing nested command")
	}
	output.Reset()
	help.Run(help, []string{"model", "catalog"})
	if !strings.Contains(output.String(), "catalog details") {
		t.Fatal("nested help did not use Cobra")
	}
	completions, _ := help.ValidArgsFunction(help, nil, "al")
	if len(completions) != 1 || !strings.HasPrefix(completions[0], "all\t") {
		t.Fatalf("topic completion = %v", completions)
	}
	completions, _ = help.ValidArgsFunction(help, []string{"model"}, "cat")
	if len(completions) != 1 || !strings.HasPrefix(completions[0], "catalog\t") {
		t.Fatalf("nested completion = %v", completions)
	}
	if helpChild(rootCmd, "all") != nil {
		t.Fatal("all leaked into root namespace")
	}
}
