package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestModelInspectExactOfflineID(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	cmd := newModelInspectCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"glm-5.4", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var got documentedModel
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != "glm-5.4" || got.ContextWindow == "" || got.Price == nil || got.Source == "" {
		t.Fatalf("missing catalog metadata: %+v", got)
	}
	out.Reset()
	if err := writeModelInspection(&out, "GLM-5.4", true); err == nil || !strings.Contains(err.Error(), "zai model catalog") {
		t.Fatalf("unknown ID error = %v", err)
	}
	if out.Len() != 0 {
		t.Fatal("unknown model produced output")
	}
}

func TestDefaultModelYAMLPreservesUnrelatedValuesAndComments(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, before string
		comments     []string
	}{
		{"ordinary", "# user config\napi:\n  key: secret # retain\n  model: old # model comment\nother: 'keep'\n", []string{"# user config", "# retain", "# model comment"}},
		{"flow", "api: {key: secret, model: old,} # retain\n", []string{"# retain"}},
		{"tagged", "api:\n  model: !!str old # retain\n", []string{"# retain"}},
		{"missing key", "api:\n    key: secret # retain\nother: true\n", []string{"# retain"}},
		{"missing api", "# retain\nother: 'keep'\n", []string{"# retain"}},
		{"flow empty", "api: {}\n", nil},
		{"block", "api:\n  model: | # retain\n    old\n    value\nother: true\n", []string{"# retain"}},
		{"multiline", "api:\n  model: old\n    value\nother: true\n", nil},
		{"empty", "", nil},
		{"comments only", "# keep comments", []string{"# keep comments"}},
		{"empty value", "api:\n  model:\nother: true\n", nil},
		{"document end", "other: true\n...\n", nil},
		{"anchored model", "api:\n  model: &model old # retain\nother_model: *model\n", []string{"# retain"}},
		{"aliased model", "default_model: &model old\napi:\n  model: *model # retain\nother_model: *model\n", []string{"# retain"}},
		{"anchored api", "api: &defaults {model: old, key: secret}\nother: *defaults # retain\n", []string{"# retain"}},
		{"aliased api", "defaults: &defaults {model: old, key: secret}\napi: *defaults # retain\nother: *defaults\n", []string{"# retain"}},
		{"merged api", "defaults: &defaults {model: old, key: secret}\napi:\n  <<: *defaults # retain\nother: *defaults\n", []string{"# retain"}},
		{"merged root", "defaults: &defaults {api: {model: old, key: secret}}\n<<: *defaults # retain\n", []string{"# retain"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := updateDefaultModelYAML([]byte(test.before), "provider/custom")
			if err != nil {
				t.Fatal(err)
			}
			var before, after map[string]interface{}
			if err := yaml.Unmarshal([]byte(test.before), &before); err != nil {
				t.Fatal(err)
			}
			if err := yaml.Unmarshal(got, &after); err != nil {
				t.Fatal(err)
			}
			if before == nil {
				before = make(map[string]interface{})
			}
			api, _ := before["api"].(map[string]interface{})
			if api == nil {
				api = make(map[string]interface{})
			}
			api["model"] = "provider/custom"
			before["api"] = api
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("changed unrelated values\nbefore: %#v\nafter: %#v\n%s", before, after, got)
			}
			for _, comment := range test.comments {
				if !bytes.Contains(got, []byte(comment)) {
					t.Fatalf("lost comment %q in %s", comment, got)
				}
			}
		})
	}
}

func TestDefaultModelAtomicPersistence(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "explicit.yaml")
	original := "# retain\napi:\n  key: secret\n  model: old\n"
	if err := os.WriteFile(path, []byte(original), 0640); err != nil {
		t.Fatal(err)
	}
	if err := saveDefaultModel(path, "custom/provider"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("mode was not preserved: %v %v", info, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "custom/provider") || !strings.Contains(string(data), "# retain") {
		t.Fatalf("saved data = %q, err = %v", data, err)
	}
	for _, invalid := range []string{"api: [broken", "api:\n  model: one\n  model: two\n", "api: {}\n---\nother: true\n"} {
		if err := os.WriteFile(path, []byte(invalid), 0640); err != nil {
			t.Fatal(err)
		}
		if err := saveDefaultModel(path, "new"); err == nil {
			t.Fatalf("accepted invalid config %q", invalid)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != invalid {
			t.Fatal("failed update changed original config")
		}
	}
	if err := saveDefaultModel(filepath.Join(t.TempDir(), "nested", "config.yaml"), "custom/provider"); err != nil {
		t.Fatal(err)
	}
}
