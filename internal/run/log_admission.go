package run

import (
	"bytes"
	"errors"

	"github.com/wikey/chorus-review/internal/store"
)

// AdmittedRunLogV2 carries one computed prefix. Continuation refuses its
// FirstUnreadable position. REPORT can inspect its supported preceding state.
type AdmittedRunLogV2 struct {
	Entries         []store.RunLogEntryV2
	State           ReducedRunLog
	FirstUnreadable *store.RunLogDamageV2
	Identity        *RunContractIdentity `json:"-"`
}

// ReadReducedRunLogV2 checks container identity before reduction or repair.
// Required configuration identity is read once per shared opener. Reduction
// itself remains pure and does not resolve content or state.yaml.
func ReadReducedRunLogV2(storage *store.Store, runDir string) (AdmittedRunLogV2, error) {
	wire, err := storage.ReadRunLogV2(runDir)
	if err != nil {
		return AdmittedRunLogV2{}, err
	}
	checked, err := storage.AdmitRunContractOnce(runDir, func() (any, error) {
		return admitRunContract(wire, storage)
	})
	if err != nil {
		return AdmittedRunLogV2{}, err
	}
	identity, ok := checked.(*RunContractIdentity)
	if !ok || identity == nil || !bytes.Equal(identity.first, wire.FirstEnvelope) {
		return AdmittedRunLogV2{}, errors.New("run creation envelope changed within its opener")
	}
	return reduceAdmittedRunLogV2(wire, identity), nil
}

// AdmitDecodedRunLogV2 applies the same container boundary to integrity-checked
// archive wire bytes. Archive framing and member verification remain upstream.
func AdmitDecodedRunLogV2(wire store.RunLogReadV2, blobs contractBlobReader) (AdmittedRunLogV2, error) {
	identity, err := admitRunContract(wire, blobs)
	if err != nil {
		return AdmittedRunLogV2{}, err
	}
	return reduceAdmittedRunLogV2(wire, identity), nil
}

func reduceAdmittedRunLogV2(wire store.RunLogReadV2, identity *RunContractIdentity) AdmittedRunLogV2 {
	admitted := AdmittedRunLogV2{Entries: wire.Entries, State: newReducedRunLog(), FirstUnreadable: wire.FirstUnreadable, Identity: identity}
	for index, entry := range wire.Entries {
		if err := admitted.State.applyEntry(entry); err != nil {
			admitted.Entries = wire.Entries[:index]
			admitted.FirstUnreadable = &store.RunLogDamageV2{Sequence: entry.Sequence, Reason: err.Error()}
			return admitted
		}
	}
	return admitted
}
