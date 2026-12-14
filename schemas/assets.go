package schemas

import (
	"embed"
	"fmt"
)

//go:embed *.schema.json generation/*.schema.json
var files embed.FS

func Read(name string) ([]byte, error) {
	data, err := files.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("stage-owned schema %s: %w", name, err)
	}
	return data, nil
}
