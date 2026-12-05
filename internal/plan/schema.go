package plan

import (
	_ "embed"
	"encoding/json"
)

// SchemaJSON is the JSON Schema for a plan. It is also the structured-output
// format sent to the model, so it only uses keywords structured outputs accept:
// every property is required, nullable fields use anyOf with null, and every
// object sets additionalProperties false. filament_id and external_id are
// left out: they are for agents and hand edits, not for the model.
//
//go:embed schema.json
var SchemaJSON []byte

// Schema returns the schema as a map, for the Anthropic SDK.
func Schema() map[string]any {
	var m map[string]any
	if err := json.Unmarshal(SchemaJSON, &m); err != nil {
		panic("plan: bad embedded schema: " + err.Error())
	}
	return m
}
