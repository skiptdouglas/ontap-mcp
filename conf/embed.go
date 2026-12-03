package conf

import _ "embed"

// EmbeddedCatalog contains the compiled-in ONTAP REST API catalog JSON.
//
//go:embed ontap_api_catalog.json
var EmbeddedCatalog []byte
