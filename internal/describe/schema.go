package describe

import "encoding/json"

// The forms of the answers that a provider is asked for. Every property is
// required and no other is allowed. There is no minimum, maximum or maxItems,
// which some providers refuse: the ranges are in the descriptions.
const (
	ScoreSchemaName   = "photo_score"
	RankingSchemaName = "photo_ranking"
)

var ScoreSchema = json.RawMessage(`{"type":"object","additionalProperties":false,` +
	`"required":["aesthetic","composition","expression","technical_quality","scene_type","issues","explanation"],"properties":{` +
	`"aesthetic":{"type":"number","description":"from 0.0 to 1.0"},` +
	`"composition":{"type":"number","description":"from 0.0 to 1.0"},` +
	`"expression":{"type":"number","description":"from 0.0 to 1.0"},` +
	`"technical_quality":{"type":"number","description":"from 0.0 to 1.0"},` +
	`"scene_type":{"type":"string"},` +
	`"issues":{"type":"array","items":{"type":"string"},"description":"at most 3 observable problems, or none"},` +
	`"explanation":{"type":"string","description":"not empty"}}}`)

var RankingSchema = json.RawMessage(`{"type":"object","additionalProperties":false,` +
	`"required":["ranked","explanation"],"properties":{` +
	`"ranked":{"type":"array","description":"each photo once, best first","items":{` +
	`"type":"object","additionalProperties":false,"required":["rank","photo_index","score","notes"],"properties":{` +
	`"rank":{"type":"integer","description":"1 is the best"},` +
	`"photo_index":{"type":"integer","description":"the number of the photo, from 1"},` +
	`"score":{"type":"number","description":"from 0.0 to 1.0"},` +
	`"notes":{"type":"string"}}}},` +
	`"explanation":{"type":"string"}}}`)
