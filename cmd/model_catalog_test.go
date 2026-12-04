package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/dotcommander/zai/internal/app"
)

func TestModelCatalogOfflineCommand(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	cmd := newModelCatalogCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var document struct {
		DocumentedAsOf string            `json:"documented_as_of"`
		Availability   string            `json:"availability"`
		Models         []documentedModel `json:"models"`
	}
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document.DocumentedAsOf == "" || document.Availability == "" || len(document.Models) == 0 {
		t.Fatal("catalog lacks provenance or models")
	}
	var flagship, flashX, compatibility *documentedModel
	for i := range document.Models {
		model := &document.Models[i]
		switch model.ID {
		case "glm-5.4":
			flagship = model
		case "glm-5.3-flashx":
			flashX = model
		case "embedding-3":
			compatibility = model
		}
	}
	if flagship == nil || !flagship.ThinkingRequired || flagship.ContextWindow != "1M" || len(flagship.InputModalities) < 2 {
		t.Fatal("flagship lacks current reasoning or multimodal capabilities")
	}
	if flashX == nil || !strings.Contains(flashX.CodingPlan, "unavailable") {
		t.Fatal("catalog conflates FlashX API access and plan eligibility")
	}
	if compatibility == nil || !strings.Contains(compatibility.Notes, "compatibility") || compatibility.Price != nil {
		t.Fatal("compatibility integration presented without availability qualification")
	}
}

func TestModelListJSONKeepsAccountAndDocumentedModelsSeparate(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	account := []app.Model{{ID: "account-specific-model", Created: 123}}
	configured := []configuredModel{{ID: "configured-custom-model", Type: "chat"}}
	if err := writeModelListJSON(&out, account, configured); err != nil {
		t.Fatal(err)
	}
	var document struct {
		ChatModels       []app.Model       `json:"chat_models"`
		ConfiguredModels []configuredModel `json:"configured_models"`
		Timestamp        string            `json:"timestamp"`
		DocumentedModels []documentedModel `json:"documented_models"`
		Catalog          catalogMetadata   `json:"catalog"`
	}
	if err := json.Unmarshal(out.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if len(document.ChatModels) != 1 || document.ChatModels[0].ID != account[0].ID || document.Timestamp == "" {
		t.Fatal("existing account response contract changed")
	}
	if len(document.ConfiguredModels) != 1 || document.ConfiguredModels[0] != configured[0] {
		t.Fatal("custom configured model lost")
	}
	if len(document.DocumentedModels) == 0 || document.Catalog.DocumentedAsOf == "" {
		t.Fatal("documented catalog missing")
	}
	for _, model := range document.DocumentedModels {
		if model.ID == account[0].ID || model.ID == configured[0].ID {
			t.Fatal("account or configuration was promoted to documented capability")
		}
	}
}

type catalogFailWriter struct{}

func (catalogFailWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestModelCatalogOutputFailure(t *testing.T) {
	t.Parallel()
	for _, jsonMode := range []bool{false, true} {
		if err := writeModelCatalog(catalogFailWriter{}, jsonMode); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("json=%t error=%v", jsonMode, err)
		}
	}
}
