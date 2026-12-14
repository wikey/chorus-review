package run

import (
	"bytes"
	"github.com/wikey/chorus-review/internal/store"
	"os"
	"path/filepath"
	"testing"
)

func writeCue(t *testing.T, root, name, value string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func managedBytes(t *testing.T, root string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if filepath.Base(rel) == "writer.lock" {
			return nil
		}
		out[rel], err = os.ReadFile(path)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}
func equalBytes(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if !bytes.Equal(value, b[key]) {
			return false
		}
	}
	return true
}

type resolutionResponse struct {
	Action      string                `json:"action" yaml:"action"`
	RoleActions map[string]roleAction `json:"role_actions,omitempty" yaml:"role_actions,omitempty"`
}
type roleAction struct {
	Action              string `json:"action" yaml:"action"`
	TargetRef           string `json:"target_ref,omitempty" yaml:"target_ref,omitempty"`
	ResponsePath        string `json:"response_path,omitempty" yaml:"response_path,omitempty"`
	ResponseSHA256      string `json:"response_sha256,omitempty" yaml:"response_sha256,omitempty"`
	Preparation         string `json:"preparation,omitempty" yaml:"preparation,omitempty"`
	DownstreamTargetRef string `json:"downstream_target_ref,omitempty" yaml:"downstream_target_ref,omitempty"`
}
type resolutionRoleFacts struct {
	Role                      string             `json:"role"`
	Reason                    string             `json:"reason"`
	AttemptRefs               []store.ContentRef `json:"attempt_refs"`
	TrustedTargetRefs         []string           `json:"trusted_target_refs"`
	FreshSuccessfulTargetRefs []string           `json:"fresh_successful_target_refs"`
	OtherUntriedTargetRefs    []string           `json:"other_untried_target_refs"`
	MayContinueWithoutRole    bool               `json:"may_continue_without_role"`
	AvailableActions          []string           `json:"available_actions"`
}
type resolutionFactsWire struct {
	FactsSchema string                `json:"facts_schema"`
	Roles       []resolutionRoleFacts `json:"roles"`
}
type interactionBriefWire struct {
	InteractionSchema string `json:"interaction_schema"`
	Label             struct {
		Type   string `json:"type"`
		Number int    `json:"number"`
	} `json:"label"`
	Target struct {
		InteractionRef string `json:"interaction_ref"`
	} `json:"target"`
	StageRef       string              `json:"stage_ref"`
	FactsSchema    store.ContentRef    `json:"facts_schema"`
	Facts          resolutionFactsWire `json:"facts"`
	Choices        []interactionChoice `json:"choices"`
	ResponseSchema store.ContentRef    `json:"response_schema"`
	EvidenceRefs   []ArtifactRef       `json:"evidence_refs"`
	DisplayPrompt  store.ContentRef    `json:"display_prompt"`
}
