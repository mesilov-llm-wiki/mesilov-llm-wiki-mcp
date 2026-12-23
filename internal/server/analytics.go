package server

import "encoding/json"

// maxQuery bounds the logged search text: the tool schema does not limit it.
const maxQuery = 2000

// event starts the analytics record of a call with valid arguments. Successful
// handlers add what they served. A requested path never goes into the record:
// a missing one is invented by the agent and may repeat the user's words.
func (s *service) event(c *call, in object) object {
	name := c.stats["tool"]
	if s.Analytics == nil || name != "wiki_search" && name != "wiki_read" {
		return nil
	}
	e := object{"time": c.now, "wiki": s.Name, "tool": name}
	if c.id != "" {
		e["question_id"] = c.id
	}
	if name == "wiki_search" {
		e["scope"] = "knowledge"
		if scope, ok := in["scope"]; ok {
			e["scope"] = scope
		}
		if s.LogQueries {
			q := []rune(in["query"].(string))
			e["query"] = string(q[:min(len(q), maxQuery)])
		}
	}
	return e
}

// track writes the record. A failure must not affect the answer, so it is only
// reported in the operational log, without the error text: it has the path.
func (s *service) track(c *call, failed bool) {
	if c.event == nil {
		return
	}
	if failed {
		c.event["error"] = c.stats["error_code"]
	}
	line, err := json.Marshal(c.event)
	if err == nil {
		s.mu.Lock()
		_, err = s.Analytics.Write(append(line, '\n'))
		s.mu.Unlock()
	}
	if err != nil {
		c.stats["analytics_error"] = "write_failed"
	}
}
