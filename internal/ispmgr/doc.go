package ispmgr

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

// Doc is an ISPmanager JSON response document. Scalar values arrive either as
// strings or as {"$": "value"} objects; lists as one object or an array.
type Doc map[string]json.RawMessage

// Row is one list element with every value flattened to a string.
type Row map[string]string

// Str returns a flattened top-level value ("" when absent).
func (d Doc) Str(key string) string { return flatten(d[key]) }

// Rows returns the "elem" list.
func (d Doc) Rows() []Row {
	var rows []Row
	for _, raw := range asList(d["elem"]) {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		row := make(Row, len(m))
		for k, v := range m {
			row[k] = flatten(v)
			if o := orig(v); o != "" {
				row[k+OrigSuffix] = o
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// OrigSuffix marks the untranslated key ISPmanager sends next to a localised
// label: row["name"] is "Disk", row["name#orig"] is "limit_quota".
const OrigSuffix = "#orig"

func orig(raw json.RawMessage) string {
	if len(raw) == 0 || raw[0] != '{' {
		return ""
	}
	var o struct {
		Orig string `json:"$orig"`
	}
	_ = json.Unmarshal(raw, &o)
	return o.Orig
}

// Options returns the choices of a select list ("slist") as key -> label.
func (d Doc) Options(name string) []Option {
	for _, raw := range asList(d["slist"]) {
		var s struct {
			Name string          `json:"$name"`
			Val  json.RawMessage `json:"val"`
		}
		if json.Unmarshal(raw, &s) != nil || s.Name != name {
			continue
		}
		var out []Option
		for _, v := range asList(s.Val) {
			var o struct {
				Key   string `json:"$key"`
				Label string `json:"$"`
			}
			if json.Unmarshal(v, &o) == nil && o.Key != "" {
				out = append(out, Option{Key: o.Key, Label: o.Label})
			}
		}
		return out
	}
	return nil
}

// Option is one select-list choice.
type Option struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

func (d Doc) err() *Error {
	raw, ok := d["error"]
	if !ok {
		return nil
	}
	var e struct {
		Type   string          `json:"$type"`
		Object string          `json:"$object"`
		Msg    json.RawMessage `json:"msg"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return &Error{Type: "unknown", Message: "unreadable error"}
	}
	return &Error{Type: e.Type, Object: e.Object, Message: strings.TrimSpace(flatten(e.Msg))}
}

func asList(raw json.RawMessage) []json.RawMessage {
	raw = json.RawMessage(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if raw[0] == '[' {
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) == nil {
			return list
		}
		return nil
	}
	return []json.RawMessage{raw}
}

func flatten(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	switch raw[0] {
	case '"':
		var s string
		_ = json.Unmarshal(raw, &s)
		return s
	case '{':
		var o struct {
			V json.RawMessage `json:"$"`
		}
		if json.Unmarshal(raw, &o) == nil && o.V != nil {
			return flatten(o.V)
		}
		return ""
	case '[':
		return ""
	}
	return strings.TrimSpace(string(raw)) // numbers, booleans
}

// Int parses an integer field, 0 when absent or malformed.
func (r Row) Int(key string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(r[key]), 10, 64)
	return n
}

// Float parses a numeric field.
func (r Row) Float(key string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(r[key]), 64)
	return f
}

// On reports whether a flag field is "on".
func (r Row) On(key string) bool { return r[key] == "on" }

// structural keys of a form document that are not form fields
var notFields = map[string]bool{
	"messages": true, "tips": true, "slist": true, "elem": true, "error": true, "metadata": true,
	"doc": true, "ok": true, "saved_filters": true, "tparams": true, "page": true, "elid": true, "plid": true,
}

// Values returns the scalar fields of a form document, ready to be submitted
// back with some of them changed. Lists, metadata and "$" attributes are left out.
func (d Doc) Values() url.Values {
	out := url.Values{}
	for k, raw := range d {
		if strings.HasPrefix(k, "$") || notFields[k] {
			continue
		}
		raw = json.RawMessage(strings.TrimSpace(string(raw)))
		if len(raw) == 0 {
			continue
		}
		switch raw[0] {
		case '"':
			out.Set(k, flatten(raw))
		case '{':
			var o map[string]json.RawMessage
			if json.Unmarshal(raw, &o) != nil {
				continue
			}
			if v, ok := o["$"]; ok {
				out.Set(k, flatten(v))
			} else if len(o) == 0 {
				out.Set(k, "")
			}
		}
	}
	return out
}
