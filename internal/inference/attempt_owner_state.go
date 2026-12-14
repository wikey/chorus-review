package inference

type ownerStartKnowledge uint8

const (
	ownerStartUnknown ownerStartKnowledge = iota
	ownerKnownNoStart
	ownerKnownStarted
)
