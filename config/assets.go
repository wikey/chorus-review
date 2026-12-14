package config

import _ "embed"

//go:embed bundle-layout-v1.json
var bundleLayoutV1 []byte

// BundleLayoutV1 returns a copy of the exact release inventory used by staging
// and installed bundle verification.
func BundleLayoutV1() []byte {
	return append([]byte{}, bundleLayoutV1...)
}
