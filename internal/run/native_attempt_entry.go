package run

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/store"
)

const (
	nativeDarwinAttemptEntry = "darwin_owner_v1"
	nativeDarwinCatalogEntry = "darwin_catalog_owner_v1"
)

type preparedNativeAttemptStart struct {
	stage, step, attempt, target, nonce string
	request, assignment, wave           store.ContentRef
	assessment                          inference.LaunchAssessment
	catalog, catalogSubmissionBound     bool
	retry                               *scopedRetryGate
	onward                              *nativeOnwardGate
}

type nativeAttemptLaunchBinding struct {
	runID, nonce string
	dispatch     attemptResultBinding
	assessment   inference.LaunchAssessment
	catalog      bool
}

func nativeEntryOwnerLabel(catalog bool, assessment inference.LaunchAssessment) string {
	if catalog {
		if assessment == inference.NativeCatalogLaunchAssessment() {
			return inference.NativeCatalogOwnerID
		}
		return ""
	}
	if assessment.Support == inference.LaunchSupportScoped && assessment.Valid() && assessment.RecipeID != inference.NativeCatalogOwnerID {
		return assessment.RecipeID
	}
	return ""
}

func (b nativeAttemptLaunchBinding) ownerBinding() (inference.NativeOwnerBinding, bool) {
	label := nativeEntryOwnerLabel(b.catalog, b.assessment)
	out := inference.NativeOwnerBinding{RunID: b.runID, AssignmentRef: b.dispatch.Assignment.BlobRef, AssignmentLength: b.dispatch.Assignment.ByteLength, AttemptID: b.dispatch.Attempt, AttemptNonce: b.nonce, EntrySequence: b.dispatch.Sequence, EntrySHA256: b.dispatch.StartSHA256, RecipeID: label}
	if !out.Valid() {
		return inference.NativeOwnerBinding{}, false
	}
	return out, true
}

// enterPreparedNativeAttempt is called by the ordered controller path, not
// by the owner. It consumes the exact preparation once.
func enterPreparedNativeAttempt(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, admission preparedNativeAttemptStart, attempt inference.Attempt, assessment inference.LaunchAssessment) (inference.NativeOwnerBinding, error) {
	if nativeEntryOwnerLabel(admission.catalog, assessment) == "" {
		return inference.NativeOwnerBinding{}, errors.New("native launch assessment does not match its owner entry kind")
	}
	dir := filepath.Join(reader.AttemptRoot(), "attempt-"+attempt.Nonce)
	if attempt.EvidenceDir != filepath.Join(dir, "evidence") || attempt.ClientWorkDir != filepath.Join(dir, "client-work") {
		return inference.NativeOwnerBinding{}, errors.New("native launch preparation belongs to a different run")
	}
	admission.nonce, admission.assessment = attempt.Nonce, assessment
	admission.catalogSubmissionBound = admission.catalog && attempt.CatalogSubmissionBound
	entered, err := emitPreparedNativeAttemptStart(writer, reader, runDir, at, admission)
	if err != nil {
		return inference.NativeOwnerBinding{}, err
	}
	owner, ok := entered.ownerBinding()
	if !ok {
		return inference.NativeOwnerBinding{}, errors.New("synchronized attempt has no scoped owner binding")
	}
	return owner, nil
}

// The controller calls this from its existing ordered writer path. A binding
// is returned only after the native start row has been admitted and synced.
func emitPreparedNativeAttemptStart(writer *store.RunWriter, reader *store.Store, runDir string, at time.Time, prepared preparedNativeAttemptStart) (nativeAttemptLaunchBinding, error) {
	var none nativeAttemptLaunchBinding
	producer, err := runLogProducerFor(writer, reader, runDir)
	if err != nil {
		return none, err
	}
	if producer.state.RunID == "" {
		return none, errors.New("native attempt lacks exact run identity")
	}
	if _, exists := producer.state.Attempts[prepared.attempt]; exists {
		return none, errors.New("native attempt already entered")
	}
	if nativeEntryOwnerLabel(prepared.catalog, prepared.assessment) == "" {
		return none, errors.New("native attempt lacks its exact assessment binding")
	}
	kind := nativeDarwinAttemptEntry
	if prepared.catalog {
		kind = nativeDarwinCatalogEntry
	}
	facts := map[string]string{
		"step": prepared.step, "attempt_id": prepared.attempt, "target": prepared.target,
		"native_entry": kind, "native_nonce": prepared.nonce, "native_recipe": prepared.assessment.RecipeID,
		"native_support": string(prepared.assessment.Support), "native_facet": prepared.assessment.Facet,
	}
	if prepared.catalog {
		facts["native_catalog_submission_bound"] = strconv.FormatBool(prepared.catalogSubmissionBound)
	}
	refs := []store.ContentRef{prepared.request, prepared.assignment, prepared.wave}
	if prepared.retry != nil && prepared.onward != nil {
		return none, errors.New("attempt entry cannot combine retry and onward authority")
	}
	if prepared.retry != nil {
		if err := producer.appendScopedRetryEntry(writer, reader, at, prepared, refs, facts); err != nil {
			return none, err
		}
	} else if prepared.onward != nil {
		choice := prepared.onward
		if err := choice.checkEntry(producer.state, prepared, prepared.assessment); err != nil {
			return none, err
		}
		seq, err := producer.appendExactNativeEntry(writer, reader, at, prepared, refs, facts)
		if err != nil {
			return none, err
		}
		choice.supervised[prepared.attempt] = seq
	} else if err := appendAdmittedRunLogV2(writer, reader, runDir, at, "attempt_started", &prepared.stage, &prepared.step, refs, facts); err != nil {
		return none, err
	}
	admitted := producer.state.Attempts[prepared.attempt]
	if admitted.native == nil || admitted.start == nil || admitted.native.sequence != admitted.start.Sequence {
		return none, errors.New("synced native attempt is missing its exact entry binding")
	}
	return nativeAttemptLaunchBinding{runID: producer.state.RunID, nonce: admitted.native.nonce, dispatch: *admitted.start, assessment: admitted.native.assessment, catalog: admitted.native.catalog}, nil
}

// The native-risk exception covers only this exact entry. The complete
// prefix and required captured references remain under writer custody.
func (p *runLogProducer) appendScopedRetryEntry(writer *store.RunWriter, reader *store.Store, at time.Time, prepared preparedNativeAttemptStart, refs []store.ContentRef, facts map[string]string) error {
	if err := prepared.retry.checkEntry(p.state, prepared, prepared.assessment); err != nil {
		return err
	}
	seq, err := p.appendExactNativeEntry(writer, reader, at, prepared, refs, facts)
	if err != nil {
		return err
	}
	prepared.retry.supervised[prepared.attempt] = seq
	return nil
}

// Callers prove one typed exception before this exact synchronized append.
func (p *runLogProducer) appendExactNativeEntry(writer *store.RunWriter, reader *store.Store, at time.Time, prepared preparedNativeAttemptStart, refs []store.ContentRef, facts map[string]string) (int, error) {
	if err := p.restoredCleanupErrorFor(reader, true); err != nil {
		return 0, err
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		return 0, err
	}
	entry, err := store.NewRunLogEntryV2(p.state.LastSequence+1, at, "attempt_started", &prepared.step, &prepared.stage, refs, raw, "")
	if err != nil {
		return 0, err
	}
	if err := p.appendChecked(writer, entry); err != nil {
		return 0, err
	}
	return entry.Sequence, nil
}

// Native entries bind the prepared nonce and assessment to the one admitted
// dispatch row. Legacy entries retain their former interpretation.
type nativeAttemptEntry struct {
	nonce                  string
	assessment             inference.LaunchAssessment
	sequence               int
	catalog                bool
	catalogSubmissionBound bool
}

func decodeNativeAttemptEntry(e store.RunLogEntryV2) (*nativeAttemptEntry, error) {
	if _, present := e.Facts["native_entry"]; !present {
		for key := range e.Facts {
			if strings.HasPrefix(key, "native_") {
				return nil, errors.New("partial native attempt entry")
			}
		}
		return nil, nil
	}
	for key := range e.Facts {
		if !strings.HasPrefix(key, "native_") {
			continue
		}
		switch key {
		case "native_entry", "native_nonce", "native_recipe", "native_support", "native_facet", "native_catalog_submission_bound":
		default:
			return nil, errors.New("unexpected native attempt entry fact")
		}
	}
	kind, err := factString(e, "native_entry", false)
	if err != nil || (kind != nativeDarwinAttemptEntry && kind != nativeDarwinCatalogEntry) || e.Sequence <= 0 {
		return nil, errors.New("invalid native attempt entry discriminator or sequence")
	}
	nonce, err := factString(e, "native_nonce", false)
	if err != nil || len(nonce) != 32 || strings.ToLower(nonce) != nonce {
		return nil, errors.New("invalid native attempt nonce")
	}
	if _, err = hex.DecodeString(nonce); err != nil {
		return nil, errors.New("invalid native attempt nonce")
	}
	recipe, recipeErr := factString(e, "native_recipe", true)
	support, supportErr := factString(e, "native_support", false)
	facet, facetErr := factString(e, "native_facet", true)
	assessment := inference.LaunchAssessment{RecipeID: recipe, Support: inference.LaunchSupport(support), Facet: facet}
	if recipeErr != nil || supportErr != nil || facetErr != nil || !assessment.Valid() {
		return nil, errors.New("invalid native launch assessment fact")
	}
	catalog := kind == nativeDarwinCatalogEntry
	if catalog && assessment != inference.NativeCatalogLaunchAssessment() || !catalog && assessment.RecipeID == inference.NativeCatalogOwnerID {
		return nil, errors.New("native launch assessment does not match entry kind")
	}
	bound := false
	if catalog {
		value, err := factString(e, "native_catalog_submission_bound", false)
		if err != nil || (value != "false" && value != "true") {
			return nil, errors.New("native catalog entry lacks exact submission topology")
		}
		bound = value == "true"
	} else if _, present := e.Facts["native_catalog_submission_bound"]; present {
		return nil, errors.New("recipe entry cannot have catalog submission topology")
	}
	return &nativeAttemptEntry{nonce: nonce, assessment: assessment, sequence: e.Sequence, catalog: catalog, catalogSubmissionBound: bound}, nil
}
