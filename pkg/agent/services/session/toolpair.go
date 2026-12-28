package session

import "encoding/json"

// ToolObjects decodes a value as a list of objects, reporting whether it was.
func ToolObjects(value any) ([]map[string]any, bool) {
	if value == nil {
		return nil, false
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	var objects []map[string]any
	if err := json.Unmarshal(encoded, &objects); err != nil {
		return nil, false
	}
	return objects, true
}

// ToolPair aligns one tool request with its corresponding result.
type ToolPair struct {
	Request map[string]any
	Result  map[string]any
}

// PairToolBatch pairs batched call args (args["requests"]) with batched response
// results (response["results"]) by index, like the TUI's tool layout. Unbatched
// calls yield a single pair with the call args and response.
func PairToolBatch(args, response map[string]any) []ToolPair {
	requests, batched := ToolObjects(args["requests"])
	if !batched || len(requests) == 0 {
		requests = []map[string]any{args}
	}
	var results []map[string]any
	if response != nil {
		results, _ = ToolObjects(response["results"])
	}
	count := max(len(requests), len(results))
	pairs := make([]ToolPair, 0, count)
	for i := 0; i < count; i++ {
		var p ToolPair
		if i < len(requests) {
			p.Request = requests[i]
		}
		if i < len(results) {
			p.Result = results[i]
		}
		pairs = append(pairs, p)
	}
	return pairs
}
