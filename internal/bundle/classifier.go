package bundle

import (
	"cmp"
	"errors"
	"path"
	"slices"
)

type ExpectedNode struct {
	Kind, Mode string
	Member     *Member
}
type Difference struct{ Class, Path, Expected, Observed string }

func ExpectedTree(manifest ManifestV2) (map[string]ExpectedNode, error) {
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	tree := map[string]ExpectedNode{"": {Kind: "directory", Mode: "0755"}, "bundle-manifest.json": {Kind: "manifest", Mode: "0644"}}
	for i := range manifest.Members {
		m := &manifest.Members[i]
		if _, exists := tree[m.Path]; exists {
			return nil, errors.New("duplicate expected node")
		}
		tree[m.Path] = ExpectedNode{Kind: m.Kind, Mode: m.Mode, Member: m}
		for parent := path.Dir(m.Path); parent != "."; parent = path.Dir(parent) {
			if node, exists := tree[parent]; exists && node.Kind != "directory" {
				return nil, errors.New("member ancestor is not a directory")
			}
			tree[parent] = ExpectedNode{Kind: "directory", Mode: "0755"}
		}
	}
	return tree, nil
}

var differenceRank = map[string]int{"missing": 0, "extra": 1, "type": 2, "link": 3, "mode": 4, "size": 5, "digest": 6}

func SortDifferences(values []Difference) {
	slices.SortFunc(values, func(a, b Difference) int {
		return cmp.Or(cmp.Compare(differenceRank[a.Class], differenceRank[b.Class]), cmp.Compare(a.Path, b.Path))
	})
}
