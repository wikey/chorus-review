package pathcontract

import (
	"errors"
	"path"
	"strings"
	"unicode"
)

func CanonicalBundlePath(value string) error {
	if value == "" || value == "." || value == ".." || strings.HasPrefix(value, "../") || strings.Contains(value, `\`) || strings.HasPrefix(value, "/") || path.Clean(value) != value || strings.Contains(value, "//") || (len(value) > 1 && value[1] == ':') || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return errors.New("path is not canonical relative slash form")
	}
	return nil
}
