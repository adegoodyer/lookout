// Package schema embeds the JSON Schemas: the config's, so overwatch check validates against the same file editors use,
// and board-sync's.
package schema

import _ "embed"

// JSON is overwatch.schema.json.
//
//go:embed overwatch.schema.json
var JSON []byte

// URL is the schema's $id.
const URL = "https://github.com/adegoodyer/overwatch/schema/overwatch.schema.json"

// BoardSync is board-sync-v1.schema.json: what a board-sync receiver is sent (docs/board-sync.md).
//
//go:embed board-sync-v1.schema.json
var BoardSync []byte

// BoardSyncURL is its $id.
const BoardSyncURL = "https://github.com/adegoodyer/overwatch/schema/board-sync-v1.schema.json"
