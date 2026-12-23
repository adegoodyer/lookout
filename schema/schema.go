// Package schema embeds the config's JSON Schema, so lookout check validates against the same file editors use.
package schema

import _ "embed"

// JSON is lookout.schema.json.
//
//go:embed lookout.schema.json
var JSON []byte

// URL is the schema's $id.
const URL = "https://github.com/adegoodyer/lookout/schema/lookout.schema.json"
