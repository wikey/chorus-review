package configassets

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/wikey/chorus-review/internal/catalog"
)

const (
	BaselineSchema         = "chorus-review.review-semantics-baseline.v1"
	BaselineCommit         = "797397a03df4000098309f90862f5c53f632d306"
	BaselineTree           = "e445d1346ad77dc4079ae5b8ba26903d641d9ecf"
	expectedBaselineSHA256 = "0fd4c6e900958c1d45186d8682d1f354b0b91033c36aa66e2d191a2a071cdd66"
)

func authorizedDeltas() []string {
	return []string{
		"profile catalog version 1 -> 2",
		"aria profile revision 3 -> 4",
		"contrasto profile revision 4 -> 5",
		"ode profile revision 4 -> 5",
		"insert existing review-control-display@1.0.1 prompt ref and bytes",
		"review-control-display prompt 1.0.1 -> 2.0.0 retires the final approval presentation",
		"prompt registry wrapping",
		"prompt path relocation",
		"managed identity suffix transformation",
	}
}

type Baseline struct {
	Schema                        string               `json:"schema"`
	BaselineCommit                string               `json:"baseline_commit"`
	BaselineTree                  string               `json:"baseline_tree"`
	AuthorizedDeltas              []string             `json:"authorized_deltas"`
	PredecessorProfileProjections []SemanticProjection `json:"predecessor_profile_projections"`
	PredecessorFocusProjections   []SemanticProjection `json:"predecessor_focus_projections"`
	Files                         []BaselineFile       `json:"files"`
}

type BaselineFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type SemanticProjection struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

type File struct {
	Path  string
	Bytes []byte
}

type Trees struct {
	Editable []File
	Managed  []File
}

// CheckProductTree runs the ordinary canonical transformation and compares its
// semantic outputs with the checked-in release trees.
func CheckProductTree(root string) (Trees, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return Trees{}, err
	}
	absolute = filepath.Clean(absolute)
	baseline, err := os.ReadFile(filepath.Join(absolute, "config", "review-semantics-baseline-797397a.json"))
	if err != nil {
		return Trees{}, err
	}
	trees, err := Generate(os.DirFS(filepath.Join(absolute, "config", "review-semantics-source")), baseline)
	if err != nil {
		return Trees{}, err
	}
	checks := []struct {
		name string
		root string
		want []File
	}{
		{name: "editable", root: filepath.Join(absolute, "packaging", "assets", "user-config-seed"), want: trees.Editable},
		{name: "managed", root: filepath.Join(absolute, "packaging", "assets", "managed-fixture"), want: trees.Managed},
	}
	for _, check := range checks {
		actual, err := snapshot(os.DirFS(check.root))
		if err != nil {
			return Trees{}, fmt.Errorf("checked-in %s generated tree: %w", check.name, err)
		}
		expected := make(map[string][]byte, len(check.want))
		for _, file := range check.want {
			expected[file.Path] = file.Bytes
			data, ok := actual[file.Path]
			if !ok {
				return Trees{}, generatedTreeError(check.name, file.Path, digest(file.Bytes), "missing")
			}
			if !bytes.Equal(data, file.Bytes) {
				return Trees{}, generatedTreeError(check.name, file.Path, digest(file.Bytes), digest(data))
			}
		}
		for name, data := range actual {
			if _, ok := expected[name]; !ok {
				return Trees{}, generatedTreeError(check.name, name, "absent", digest(data))
			}
		}
	}
	return trees, nil
}

func generatedTreeError(tree, name, expected, actual string) error {
	return fmt.Errorf("checked-in %s generated asset %q mismatch: expected %s, actual %s", tree, name, expected, actual)
}

func DecodeBaseline(data []byte) (Baseline, error) {
	var value Baseline
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return value, errors.New("baseline has trailing JSON value")
		}
		return value, err
	}
	if value.Schema != BaselineSchema || value.BaselineCommit != BaselineCommit || value.BaselineTree != BaselineTree || !reflect.DeepEqual(value.AuthorizedDeltas, authorizedDeltas()) || len(value.PredecessorProfileProjections) == 0 || len(value.PredecessorFocusProjections) == 0 || len(value.Files) == 0 {
		return value, errors.New("invalid review semantics baseline identity")
	}
	if !validProjectionSet(value.PredecessorProfileProjections) || !validProjectionSet(value.PredecessorFocusProjections) {
		return value, errors.New("baseline semantic projections must have unique unsuffixed identities, positive versions, and SHA-256 values")
	}
	seen := map[string]bool{}
	prior := ""
	for _, file := range value.Files {
		if !canonicalPath(file.Path) || !validDigest(file.SHA256) || seen[file.Path] || prior >= file.Path {
			return value, errors.New("baseline files must have unique ordered canonical paths and SHA-256 values")
		}
		seen[file.Path] = true
		prior = file.Path
	}
	return value, nil
}

func validProjectionSet(projections []SemanticProjection) bool {
	seen := map[string]bool{}
	for _, projection := range projections {
		if projection.ID == "" || strings.HasSuffix(projection.ID, "-fixture") || projection.Version <= 0 || !validDigest(projection.SHA256) || seen[projection.ID] {
			return false
		}
		seen[projection.ID] = true
	}
	return true
}

func Generate(source fs.FS, baselineBytes []byte) (Trees, error) {
	// Fresh canonical output admits only v4/v2/v2. The predecessor generator
	// remains private historical comparison code, never a production fallback.
	return generateCompositionV3(source, baselineBytes)
}

func snapshot(source fs.FS) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() && entry.Type() != 0 {
			return fmt.Errorf("canonical semantic source %q is not a regular file", name)
		}
		if !canonicalPath(name) {
			return fmt.Errorf("canonical semantic source path %q is invalid", name)
		}
		data, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		files[name] = data
		return nil
	})
	return files, err
}

func driftError(name, expected, actual string) error {
	return fmt.Errorf("canonical semantic asset %q drifted: expected %s, actual %s; authorized deltas: %s", name, expected, actual, strings.Join(authorizedDeltas(), "; "))
}

func orderedFiles(files []File) ([]File, error) {
	out := append([]File{}, files...)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	prior := ""
	for index := range out {
		if !canonicalPath(out[index].Path) || out[index].Path == prior {
			return nil, fmt.Errorf("invalid or duplicate generated path %q", out[index].Path)
		}
		out[index].Bytes = append([]byte{}, out[index].Bytes...)
		prior = out[index].Path
	}
	return out, nil
}

func canonicalPath(value string) bool {
	return value != "" && value != "." && path.Clean(value) == value && !path.IsAbs(value) && !strings.HasPrefix(value, "../")
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			if char < 'a' || char > 'f' {
				return false
			}
		}
	}
	return true
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

func fileBytes(files []File, name string) []byte {
	for _, file := range files {
		if file.Path == name {
			return file.Bytes
		}
	}
	return nil
}

type profileCatalogYAML struct {
	CatalogVersion int           `yaml:"catalog_version" json:"catalog_version"`
	Profiles       []profileYAML `yaml:"profiles" json:"profiles"`
}

type profileYAML struct {
	ProfileID    string                 `yaml:"profile_id" json:"profile_id"`
	Version      int                    `yaml:"version" json:"version"`
	PlanSupport  planSupportYAML        `yaml:"plan_support" json:"plan_support"`
	ReviewChorus reviewChorusYAML       `yaml:"review_chorus" json:"review_chorus"`
	Framing      *catalog.FramingChorus `yaml:"framing_chorus,omitempty" json:"framing_chorus,omitempty"`
	Options      *optionsChorusYAML     `yaml:"options_chorus,omitempty" json:"options_chorus,omitempty"`
	Posture      *postureYAML           `yaml:"posture,omitempty" json:"posture,omitempty"`
	PromptRefs   promptRefsYAML         `yaml:"prompt_refs" json:"prompt_refs"`
}

type planSupportYAML struct {
	GoalContract    string `yaml:"goal_contract" json:"goal_contract"`
	ProjectGuidance string `yaml:"project_guidance" json:"project_guidance"`
}

type reviewChorusYAML struct {
	Roles                      []catalog.Role `yaml:"roles" json:"roles"`
	RequiredRoles              []string       `yaml:"required_roles" json:"required_roles"`
	MinSuccessfulRoles         int            `yaml:"min_successful_roles" json:"min_successful_roles"`
	AutomaticFallbackTolerance int            `yaml:"automatic_fallback_tolerance" json:"automatic_fallback_tolerance"`
	MaxParallelCalls           int            `yaml:"max_parallel_calls" json:"max_parallel_calls"`
}

type optionsChorusYAML struct {
	Roles                  []string `yaml:"roles,omitempty" json:"roles,omitempty"`
	Size                   *int     `yaml:"size,omitempty" json:"size,omitempty"`
	GenerationContext      string   `yaml:"generation_context" json:"generation_context"`
	MaxCandidatesPerMember int      `yaml:"max_candidates_per_member" json:"max_candidates_per_member"`
	MaxParallelCalls       int      `yaml:"max_parallel_calls" json:"max_parallel_calls"`
}

type postureYAML struct {
	OptionMode string `yaml:"option_mode" json:"option_mode"`
}

type promptRefsYAML struct {
	Persona                          catalog.PromptRef `yaml:"persona" json:"persona"`
	Review                           catalog.PromptRef `yaml:"review" json:"review"`
	ReviewControlDisplay             catalog.PromptRef `yaml:"review_control_display" json:"review_control_display,omitzero"`
	Grouping                         catalog.PromptRef `yaml:"grouping,omitempty" json:"grouping,omitzero"`
	FramingBallot                    catalog.PromptRef `yaml:"framing_ballot,omitempty" json:"framing_ballot,omitzero"`
	DecisionFrameDisplay             catalog.PromptRef `yaml:"decision_frame_display,omitempty" json:"decision_frame_display,omitzero"`
	OptionGeneration                 catalog.PromptRef `yaml:"option_generation,omitempty" json:"option_generation,omitzero"`
	OptionEvaluation                 catalog.PromptRef `yaml:"option_evaluation,omitempty" json:"option_evaluation,omitzero"`
	OptionChoiceDisplay              catalog.PromptRef `yaml:"option_choice_display,omitempty" json:"option_choice_display,omitzero"`
	ImplementationDispositionDisplay catalog.PromptRef `yaml:"implementation_disposition_display,omitempty" json:"implementation_disposition_display,omitzero"`
	TerminalResponseDisplay          catalog.PromptRef `yaml:"terminal_response_display,omitempty" json:"terminal_response_display,omitzero"`
}

type promptIdentityMap map[string]catalog.PromptRef
