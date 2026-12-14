package run

import (
	"errors"

	"github.com/wikey/chorus-review/internal/catalog"
	"github.com/wikey/chorus-review/internal/request"
	"github.com/wikey/chorus-review/internal/store"
)

func framingRecoveryTargetV8(reader *store.Store, resolution ConfigurationResolutionV8, envelope request.ExecutorRequestV8, chosen, action string) (catalog.ResolvedTarget, store.ContentRef, error) {
	target, ref := envelope.Target, envelope.ResolvedTargetRef
	if action == "dispatch_target" {
		ref = store.ContentRef{}
		for _, item := range resolution.CapturedTargetRegistry {
			if item.TargetRef == chosen {
				ref = item.ResolvedTargetRef
				break
			}
		}
		var err error
		target, err = readJSON[catalog.ResolvedTarget](reader, ref)
		if err != nil {
			return catalog.ResolvedTarget{}, store.ContentRef{}, err
		}
	}
	if target.TargetRef != chosen || ref.BlobRef == "" {
		return catalog.ResolvedTarget{}, store.ContentRef{}, errors.New("framing recovery lacks its selected captured target")
	}
	return target, ref, nil
}
