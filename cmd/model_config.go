package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
)

func newModelSetDefaultCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "set-default <id>",
		Short: "Save the default chat model",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(args[0]) == "" {
				return errors.New("model ID must not be empty")
			}
			path := cfgFile
			if path == "" {
				home, err := os.UserHomeDir()
				if err != nil {
					return err
				}
				path = filepath.Join(home, ".config", "zai", "config.yaml")
			}
			if err := saveDefaultModel(path, args[0]); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Saved default model %s to %s\n", args[0], path); err != nil {
				return err
			}
			for _, name := range []string{"ZAI_MODEL", "ZAI_API_MODEL"} {
				if os.Getenv(name) != "" {
					_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s still takes precedence over the saved default.\n", name)
					return err
				}
			}
			return nil
		},
	}
}

func saveDefaultModel(path, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("model ID must not be empty")
	}
	mode := os.FileMode(0600)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read config: %w", err)
	}
	if err == nil {
		info, statErr := os.Stat(path)
		if statErr != nil {
			return fmt.Errorf("stat config: %w", statErr)
		}
		mode = info.Mode().Perm()
	}
	updated, err := updateDefaultModelYAML(data, id)
	if err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".zai-config-*")
	if err != nil {
		return fmt.Errorf("create temporary config: %w", err)
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if err := temp.Chmod(mode); err != nil {
		return fmt.Errorf("preserve config permissions: %w", err)
	}
	if _, err := temp.Write(updated); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := temp.Sync(); err != nil {
		return fmt.Errorf("sync config: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close config: %w", err)
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

func updateDefaultModelYAML(data []byte, id string) ([]byte, error) {
	var document yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&document); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("config must contain a single YAML document")
	}
	// Validate duplicate keys and recursive aliases before changing the tree.
	var config map[string]interface{}
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if len(document.Content) == 0 {
		// The decoder does not attach comments to a node in a comment-only file.
		out.Write(data)
		if len(data) > 0 && data[len(data)-1] != '\n' {
			out.WriteByte('\n')
		}
		document = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	root := document.Content[0]
	if root.Tag == "!!null" && root.Value == "" {
		root.Kind, root.Tag = yaml.MappingNode, "!!map"
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("config must be a YAML mapping")
	}
	api := yamlMappingValue(root, "api")
	if api == nil {
		if inherited := yamlInheritedValue(root, "api"); inherited != nil {
			api = cloneYAMLValue(inherited)
		} else {
			api = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		}
		root.Content = append(root.Content, yamlString("api"), api)
	} else if api.Kind == yaml.AliasNode {
		// An aliased API mapping is a shared default. Give this API its own
		// mapping before changing a setting inherited from that default.
		copy := cloneYAMLValue(api.Alias)
		copy.HeadComment, copy.LineComment, copy.FootComment = api.HeadComment, api.LineComment, api.FootComment
		*api = *copy
	}
	if api.Kind != yaml.MappingNode {
		return nil, errors.New("api must be a YAML mapping")
	}
	// Aliases elsewhere must retain their old values when the API or model
	// itself owns an anchor. Materialize those uses before changing the source.
	detachYAMLAliases(root, api)
	model := yamlMappingValue(api, "model")
	if model == nil {
		api.Content = append(api.Content, yamlString("model"), yamlString(id))
	} else {
		if model.Kind != yaml.ScalarNode && model.Kind != yaml.AliasNode {
			return nil, errors.New("api.model must be a scalar")
		}
		detachYAMLAliases(root, model)
		model.Kind, model.Tag, model.Value = yaml.ScalarNode, "!!str", id
		model.Alias = nil
		model.Content = nil
		if model.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
			model.Style = 0
		}
	}
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&document); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func yamlString(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func yamlMappingValue(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func yamlInheritedValue(node *yaml.Node, key string) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		return yamlInheritedValue(node.Alias, key)
	}
	if node.Kind == yaml.MappingNode {
		if value := yamlMappingValue(node, key); value != nil {
			return value
		}
		if merged := yamlMappingValue(node, "<<"); merged != nil {
			return yamlInheritedValue(merged, key)
		}
	}
	if node.Kind == yaml.SequenceNode {
		for _, child := range node.Content {
			if value := yamlInheritedValue(child, key); value != nil {
				return value
			}
		}
	}
	return nil
}

func detachYAMLAliases(node, target *yaml.Node) {
	for _, child := range node.Content {
		if child.Kind == yaml.AliasNode && child.Alias == target {
			copy := cloneYAMLValue(target)
			copy.HeadComment, copy.LineComment, copy.FootComment = child.HeadComment, child.LineComment, child.FootComment
			*child = *copy
			continue
		}
		detachYAMLAliases(child, target)
	}
}

func cloneYAMLValue(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		return cloneYAMLValue(node.Alias)
	}
	copy := *node
	copy.Anchor = ""
	copy.Content = make([]*yaml.Node, len(node.Content))
	for i, child := range node.Content {
		copy.Content[i] = cloneYAMLValue(child)
	}
	return &copy
}
