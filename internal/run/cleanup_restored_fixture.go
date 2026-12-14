package run

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/inference"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

// Only the native CLI supplies the original unbounded-context source fact.
// A referenced process result follows the synchronous managed callback's return.
// Neither that result nor directory absence alone establishes cleanup.
func (producer *runLogProducer) observeNativeBuiltinCleanup(ctx context.Context, reader *store.Store) {
	if _, bounded := ctx.Deadline(); bounded || ctx.Err() != nil {
		return
	}
	for _, obligation := range producer.restoredCleanup {
		if obligation.native || producer.restoredPhysicalCoverage[obligation.sequence] {
			continue
		}
		nonce, ok := restoredBuiltinResult(reader, obligation)
		if !ok || ctx.Err() != nil {
			continue
		}
		work := filepath.Join(reader.AttemptRoot(), "attempt-"+nonce, "client-work")
		if !restoredCleanupDirectorySafe(work) || ctx.Err() != nil {
			continue
		}
		cleanup := inference.CleanupWorkDirV2(work, nil)
		if !cleanup.Clean || ctx.Err() != nil {
			continue
		}
		if producer.restoredPhysicalCoverage == nil {
			producer.restoredPhysicalCoverage = map[int]bool{}
		}
		producer.restoredPhysicalCoverage[obligation.sequence] = true
	}
}

func restoredBuiltinResult(reader *store.Store, obligation restoredCleanupObligation) (string, bool) {
	if reader == nil || obligation.resultProcess.BlobRef == "" || !strings.HasSuffix(obligation.resultDiagnostic, errCleanupCapacityUnestablished.Error()+": directory_cleanup_unestablished") {
		return "", false
	}
	// Admission already binds this request and its fixture closure. Project
	// those source associations without re-admitting the captured authority.
	envelope, err := readJSON[request.ExecutorRequestV8](reader, obligation.request)
	if err != nil || envelope.RequestSchema != request.ExecutorRequestSchemaV8 || envelope.Target.TargetRef != obligation.target || envelope.Target.WiringKind != inference.WiringInProcessFixture || envelope.Target.Client.WiringKind != inference.WiringInProcessFixture {
		return "", false
	}
	binding := envelope.FixtureExecutionBinding
	if binding == nil || binding.TargetCatalogSource != catalog.TargetCatalogSourceVerifiedFixture || binding.BehaviorIdentity != catalog.ManagedFixtureBehaviorIdentityV1 || binding.TargetCatalogRef.BlobRef == "" || binding.ManifestRef.BlobRef == "" {
		return "", false
	}
	process, err := readJSON[inferenceProcessRecordV2](reader, obligation.resultProcess)
	if err != nil || process.Schema != InferenceProcessArtifactV2 || process.Process != nil || process.Evidence.Identity.Kind != inference.FixtureProcessKindV2 || process.Evidence.Cleanup.Clean {
		return "", false
	}
	profile := process.Evidence.Profile
	if profile.WiringKind != inference.WiringInProcessFixture || profile.ClientRef == "" || profile.ClientRef != envelope.Target.ClientRef || profile.ClientRef != envelope.Target.Client.ClientRef || profile.RegistrationSHA256 != envelope.Target.ClientProfileSHA256 {
		return "", false
	}
	nonce := process.Nonce
	if decoded, err := hex.DecodeString(nonce); err != nil || len(decoded) != 16 || strings.ToLower(nonce) != nonce {
		return "", false
	}
	return nonce, true
}

// The run's trusted custody excludes concurrent hostile ancestor replacement.
// This check rejects existing symlinks and non-directories but is not arbitrary
// filesystem containment. Cleanup touches only the exact nonce's client-work.
func restoredCleanupDirectorySafe(work string) bool {
	if !filepath.IsAbs(work) || filepath.Clean(work) != work {
		return false
	}
	path := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(work, path), string(filepath.Separator)) {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return true
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}
