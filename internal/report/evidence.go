package report

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/wikey/chorus-review/internal/run"
	"github.com/wikey/chorus-review/internal/store"
	"go.yaml.in/yaml/v3"
)

type evidenceKind int

const (
	evidenceState evidenceKind = iota
	evidenceLog
	evidenceBlob
)

type evidenceItem struct {
	key           string
	kind          evidenceKind
	kinds         []string
	ref           store.ContentRef
	stateRevision int
	logSequence   int
	available     bool
	data          []byte
	semanticRefs  []string
	ordinal       int
}

type evidenceIndex struct {
	items       map[string]*evidenceItem
	order       []*evidenceItem
	next        int
	unavailable map[int]bool
	blobs       BlobReader
}

type queuedArtifact struct {
	artifact run.ArtifactRef
	sections []int
}

func collectEvidence(snapshot Snapshot) *evidenceIndex {
	index := &evidenceIndex{items: map[string]*evidenceItem{}, next: 1, unavailable: map[int]bool{}, blobs: snapshot.Blobs}
	targetCatalogType := targetCatalogArtifactType(snapshot.Blobs, snapshot.State.Configuration.Catalogs.TargetCatalog)
	if snapshot.LogIsV2 {
		index.items["log:run-log.jsonl"] = &evidenceItem{key: "log:run-log.jsonl", kind: evidenceState, kinds: []string{"Run log"}, stateRevision: snapshot.State.Run.Revision, available: true}
	} else {
		index.items["state:state.yaml"] = &evidenceItem{key: "state:state.yaml", kind: evidenceState, kinds: []string{"State"}, stateRevision: snapshot.State.Run.Revision, available: true}
	}
	for _, entry := range snapshot.Log {
		key := fmt.Sprintf("log:%012d", entry.Sequence)
		index.items[key] = &evidenceItem{key: key, kind: evidenceLog, kinds: []string{"Log " + entry.Kind}, logSequence: entry.Sequence, available: true}
	}
	queue := []queuedArtifact{
		{run.ArtifactRef{ArtifactType: "chorus-review.root-configuration.v1", Content: snapshot.State.Configuration.Catalogs.RootConfiguration}, []int{2}},
		{run.ArtifactRef{ArtifactType: "chorus-review.review-profiles-catalog.v1", Content: snapshot.State.Configuration.Catalogs.ReviewProfiles}, []int{2}},
		{run.ArtifactRef{ArtifactType: targetCatalogType, Content: snapshot.State.Configuration.Catalogs.TargetCatalog}, []int{2}},
		{snapshot.State.Configuration.BundleBinding, []int{2}},
		{run.ArtifactRef{ArtifactType: "chorus-review.focus-catalog.v1", Content: snapshot.State.Configuration.Catalogs.Focuses}, []int{2}},
		{run.ArtifactRef{ArtifactType: "chorus-review.prompt-catalog.v1", Content: snapshot.State.Configuration.Catalogs.Prompts}, []int{2}},
		{snapshot.State.Configuration.Resolution, []int{2}},
		{run.ArtifactRef{ArtifactType: "chorus-review.review-bundle.v1", Content: snapshot.State.SourcePackage.ReviewBundleContent}, []int{2}},
	}
	if snapshot.State.Run.Origin.ForkConstructionRef != nil {
		queue = append(queue, queuedArtifact{*snapshot.State.Run.Origin.ForkConstructionRef, []int{1, 2}})
	}
	for _, source := range snapshot.State.SourcePackage.SourceRecords {
		if source.Materialization.Content != nil {
			queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: "chorus-review.source-content.v1", Content: *source.Materialization.Content}, []int{2}})
		}
	}
	for _, assignment := range snapshot.State.AssignmentExecution.Assignments {
		queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: run.AssignmentArtifactV1, Content: assignment.AssignmentArtifactRef}, []int{3}})
		if assignment.DecisionRef != nil {
			queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: run.AssignmentDecisionArtifactV1, Content: *assignment.DecisionRef}, []int{3}})
		}
		for _, attempt := range assignment.AttemptRefs {
			queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: "chorus-review.referenced-evidence.v1", Content: attempt}, []int{3}})
		}
		if assignment.OperatorResponseRef != nil {
			queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: "chorus-review.operator-stage-response.v1", Content: *assignment.OperatorResponseRef}, []int{3}})
		}
		if assignment.SelectedValueRef != nil {
			queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: "chorus-review.referenced-evidence.v1", Content: *assignment.SelectedValueRef}, []int{3}})
		}
	}
	for _, wave := range snapshot.State.AssignmentExecution.Waves {
		queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: run.AssignmentWaveArtifactV1, Content: wave.ArtifactRef}, []int{3}})
	}
	if snapshot.State.ReviewControl.CurrentCandidateRef != nil {
		queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: run.ReviewCandidateArtifactV1, Content: *snapshot.State.ReviewControl.CurrentCandidateRef}, []int{3, 4}})
	}
	if snapshot.State.ReviewControl.ApprovedReviewRecordRef != nil {
		queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: "chorus-review.review-record.v2", Content: *snapshot.State.ReviewControl.ApprovedReviewRecordRef}, []int{3, 4}})
	}
	for _, step := range snapshot.State.Steps {
		for _, group := range [][]run.ArtifactRef{step.Inputs, step.Attempts, step.Outputs, step.Diagnostics} {
			for _, artifact := range group {
				queue = append(queue, queuedArtifact{artifact, artifactSections(artifact.ArtifactType, step.StageRef)})
			}
		}
	}
	if snapshot.State.PendingInteraction != nil {
		// The current step identifies the presentation. Keep the
		// interaction sections and attribute missing bytes to its work stage.
		kind, sections := "chorus-review.interaction-brief.v2", []int{3, 11}
		if snapshot.State.Configuration.Resolution.ArtifactType == run.ConfigurationResolutionArtifactV8 && snapshot.State.NextStepRef != nil {
			switch *snapshot.State.NextStepRef {
			case "framing_questions":
				kind, sections = "chorus-review.framing-questions-brief.v1", []int{3, 6, 11}
			case "framing_portfolio":
				kind, sections = "chorus-review.problem-portfolio-brief.v1", []int{3, 6, 11}
			case "options_input":
				kind, sections = "chorus-review.problem-options-input-brief.v1", []int{3, 8, 11}
			}
		}
		queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: kind, Content: snapshot.State.PendingInteraction.Brief}, sections})
	}
	if snapshot.State.Terminal != nil {
		queue = append(queue, queuedArtifact{*snapshot.State.Terminal, []int{10, 11}})
	}
	for _, entry := range snapshot.Log {
		for _, ref := range entry.Refs {
			queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: "chorus-review.log-evidence.v1", Content: ref}, []int{3}})
		}
	}

	// The factual v2 report's cited evidence must still match its admitted
	// digest and length when rendered. Older report sections retain their
	// historical traversal rules; this closure is scoped to the v2 report.
	// Flags follow queue occurrences, not blob identities: a shared parent
	// reached via another step cannot consume the report's traversal pass.
	reportPaths := make([]bool, len(queue))
	seenTraversal := map[string]bool{}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		reportPath := reportPaths[0]
		reportPaths = reportPaths[1:]
		if current.artifact.ArtifactType == "chorus-review.implementation-report.v2" {
			reportPath = true
		}
		item := index.addBlob(current.artifact.Content, current.artifact.ArtifactType, current.sections)
		if reportPath && item.available {
			data, actual, err := snapshot.Blobs.ResolveBlob(current.artifact.Content.BlobRef)
			if err != nil || actual != current.artifact.Content {
				item.available = false
				index.markUnavailable(current.sections)
			} else {
				item.data = data
			}
		}
		traversalKey := current.artifact.ArtifactType + "\x00" + current.artifact.Content.BlobRef
		// Revisit a shared registered parent through the report: its child
		// loss must be attributed to §9 even if an earlier section saw it.
		if reportPath {
			traversalKey = "report\x00" + traversalKey
		}
		if seenTraversal[traversalKey] || !item.available || !registeredArtifactType(current.artifact.ArtifactType) {
			continue
		}
		seenTraversal[traversalKey] = true
		object, err := decodeObject(item.data)
		if err != nil {
			item.available = false
			index.markUnavailable(current.sections)
			continue
		}
		item.semanticRefs = semanticRefsForType(current.artifact.ArtifactType, object)
		for _, nested := range declaredRefsForType(current.artifact.ArtifactType, object, snapshot.Blobs) {
			queue = append(queue, queuedArtifact{run.ArtifactRef{ArtifactType: nested.kind, Content: nested.ref}, current.sections})
			reportPaths = append(reportPaths, reportPath)
		}
	}
	return index
}

func (e *evidenceIndex) addBlob(ref store.ContentRef, kind string, sections []int) *evidenceItem {
	key := blobKey(ref.BlobRef)
	item := e.items[key]
	if item == nil {
		data, err := e.blobs.ReadBlob(ref)
		available := err == nil && int64(len(data)) == ref.ByteLength
		if available {
			digest := sha256.Sum256(data)
			available = ref.BlobRef == fmt.Sprintf("sha256:%x", digest)
		}
		item = &evidenceItem{key: key, kind: evidenceBlob, ref: ref, available: available, data: data}
		e.items[key] = item
	}
	if item.ref != ref {
		item.available = false
	}
	if !containsString(item.kinds, kind) {
		item.kinds = append(item.kinds, kind)
	}
	if !item.available {
		e.markUnavailable(sections)
	}
	return item
}

func (e *evidenceIndex) markUnavailable(sections []int) {
	for _, section := range sections {
		e.unavailable[section] = true
	}
	e.unavailable[12] = true
}

func (e *evidenceIndex) isAvailable(ref store.ContentRef) bool {
	item := e.items[blobKey(ref.BlobRef)]
	return item != nil && item.available
}

func (e *evidenceIndex) useBlob(ref store.ContentRef) int {
	item := e.items[blobKey(ref.BlobRef)]
	if item == nil {
		item = e.addBlob(ref, "Evidence", []int{12})
	}
	if item.ordinal == 0 {
		item.ordinal = e.next
		e.next++
		e.order = append(e.order, item)
	}
	return item.ordinal
}

func (e *evidenceIndex) assignRemainder() {
	keys := make([]string, 0, len(e.items))
	for key, item := range e.items {
		if item.ordinal == 0 {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		item := e.items[key]
		item.ordinal = e.next
		e.next++
		e.order = append(e.order, item)
	}
}

func (e *evidenceIndex) ordered() []*evidenceItem {
	out := append([]*evidenceItem{}, e.order...)
	sort.Slice(out, func(i, j int) bool { return out[i].ordinal < out[j].ordinal })
	return out
}

func blobKey(ref string) string { return "blob:" + ref }

func blobLink(ref store.ContentRef) string {
	digest := strings.TrimPrefix(ref.BlobRef, "sha256:")
	if len(digest) != 64 {
		return "blobs/sha256/invalid"
	}
	return "blobs/sha256/" + digest[:2] + "/" + digest[2:]
}

func artifactSections(kind, stage string) []int {
	for _, rule := range []struct {
		tokens   []string
		sections []int
	}{
		{[]string{"plan-support", "goal-contract", "goal-mapping-definition", "project-guidance"}, []int{7}},
		{[]string{"normalized-findings"}, []int{4}},
		{[]string{"grouping", "framing-selection"}, []int{5, 6}},
		{[]string{"framing-input.v2"}, []int{5, 6}},
		{[]string{"framing-output.v2", "framing-questions", "framing-counsel", "problem-portfolio", "problem-counsel", "counsel-wave", "semantic-question", "semantic-answer", "raw-ballot", "raw-finding-ballot"}, []int{6}},
		{[]string{"framing-ballot", "framing-record", "decision-frame"}, []int{6}},
		{[]string{"options-frame", "options-input", "options-generation", "options-evaluation"}, []int{8}},
		{[]string{"dimension", "options-record", "option-choice"}, []int{8}},
		{[]string{"implementation-brief.v3", "implementation-brief.v4"}, []int{8, 9}},
		{[]string{"implementation-brief", "implementation-report", "disposition"}, []int{9}},
		{[]string{"terminal-response"}, []int{10}},
		{[]string{"review-record"}, []int{3, 4}},
	} {
		for _, token := range rule.tokens {
			if strings.Contains(kind, token) {
				return rule.sections
			}
		}
	}
	for _, token := range []string{"attempt", "process", "wrapper", "parse-fact", "interaction", "diagnostic"} {
		if strings.Contains(kind, token) {
			return map[string][]int{"review": {3, 4}, "framing": {3, 5, 6}, "options": {3, 8}, "evidence": {3, 9}}[stage]
		}
	}
	return []int{12}
}

type nestedRef struct {
	kind string
	ref  store.ContentRef
}

func parseContentRef(value any) (store.ContentRef, bool) {
	object, ok := value.(map[string]any)
	if !ok {
		return store.ContentRef{}, false
	}
	blob := stringValue(object["blob_ref"])
	length := numberValue(object["byte_length"])
	if blob == "" || length == "0" && object["byte_length"] == nil {
		return store.ContentRef{}, false
	}
	n, err := strconv.ParseInt(length, 10, 64)
	if err != nil || n < 0 {
		return store.ContentRef{}, false
	}
	return store.ContentRef{BlobRef: blob, ByteLength: n}, true
}

func resolveStringRef(value any, resolver BlobReader) (store.ContentRef, bool) {
	blob := stringValue(value)
	if !strings.HasPrefix(blob, "sha256:") {
		return store.ContentRef{}, false
	}
	// Nested string-only refs in a live run have already been admitted to
	// managed content. Do not send them through external-source admission again.
	if trusted, ok := resolver.(interface {
		TrustedBlobRef(string) (store.ContentRef, error)
	}); ok {
		ref, err := trusted.TrustedBlobRef(blob)
		if err == nil {
			return ref, true
		}
		return store.ContentRef{BlobRef: blob, ByteLength: 0}, true
	}
	_, ref, err := resolver.ResolveBlob(blob)
	if err != nil {
		return store.ContentRef{BlobRef: blob, ByteLength: 0}, true
	}
	return ref, true
}

func targetCatalogArtifactType(reader BlobReader, ref store.ContentRef) string {
	data, err := reader.ReadBlob(ref)
	if err != nil {
		return "chorus-review.target-catalog.v3"
	}
	object, err := decodeObject(data)
	if err == nil && numberValue(object["catalog_version"]) == "4" {
		return "chorus-review.target-catalog.v4"
	}
	return "chorus-review.target-catalog.v3"
}

func decodeObject(data []byte) (map[string]any, error) {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err == nil {
		var extra any
		if err = decoder.Decode(&extra); err == io.EOF {
			return object, nil
		}
	}
	object = nil
	if err := yaml.Unmarshal(data, &object); err != nil || object == nil {
		return nil, fmt.Errorf("artifact is not one JSON/YAML object: %w", err)
	}
	return object, nil
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
