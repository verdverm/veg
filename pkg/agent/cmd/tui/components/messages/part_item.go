package messages

import (
	"google.golang.org/genai"
)

// partItem is one content item, pre-classified, that a Message builds a Part
// from. A function call and the response with the same ID become one item so
// a single tool component owns both. A response whose call lives in another
// event is an orphan: it still becomes a tool item, with a nil call.
type partItem struct {
	kind     partItemKind
	text     string
	call     *genai.FunctionCall
	response *genai.FunctionResponse
}

type partItemKind int

const (
	partItemThinking partItemKind = iota
	partItemText
	partItemTool
)

// indexParts classifies every content part into a partItem.
func indexParts(parts []*genai.Part) []partItem {
	var items []partItem
	calls := make(map[string]int)
	for _, part := range parts {
		switch {
		case part == nil:
			continue
		case part.FunctionCall != nil:
			if part.FunctionCall.ID != "" {
				calls[part.FunctionCall.ID] = len(items)
			}
			items = append(items, partItem{kind: partItemTool, call: part.FunctionCall})
		case part.FunctionResponse != nil && part.FunctionResponse.ID != "" && func() bool { _, ok := calls[part.FunctionResponse.ID]; return ok }():
			items[calls[part.FunctionResponse.ID]].response = part.FunctionResponse
		case part.FunctionResponse != nil:
			items = append(items, partItem{kind: partItemTool, response: part.FunctionResponse})
		case part.Thought && part.Text != "":
			items = append(items, partItem{kind: partItemThinking, text: part.Text})
		case part.Text != "":
			items = append(items, partItem{kind: partItemText, text: part.Text})
		}
	}
	return items
}

// partKey identifies the component class an item needs: a tool item is keyed
// by tool name so a change of tool rebuilds the part rather than syncing it.
func (it partItem) partKey() string {
	switch it.kind {
	case partItemThinking:
		return "thinking"
	case partItemText:
		return "text"
	}
	name := ""
	if it.call != nil {
		name = it.call.Name
	} else if it.response != nil {
		name = it.response.Name
	}
	return "tool:" + name
}

// matches reports whether the existing part was built for this item's
// component class: same kind, and for a tool the same tool name.
func (it partItem) matches(p Part) bool {
	switch it.kind {
	case partItemThinking:
		_, ok := p.(*Thinking)
		return ok
	case partItemText:
		_, ok := p.(*Text)
		return ok
	}
	t, ok := p.(*ToolPart)
	return ok && t.Name() == toolName(it.call, it.response)
}

// syncTo pushes updated data into an existing matching part.
func (it partItem) syncTo(p Part) {
	switch part := p.(type) {
	case *Thinking:
		part.SetContent(it.text)
	case *Text:
		part.SetContent(it.text)
	case *ToolPart:
		if it.call != nil {
			part.SetCall(it.call)
		}
		part.SetResponse(it.response)
	}
}

// toolName is the function name of a call or response.
func toolName(call *genai.FunctionCall, response *genai.FunctionResponse) string {
	if call != nil {
		return call.Name
	}
	if response != nil {
		return response.Name
	}
	return ""
}
