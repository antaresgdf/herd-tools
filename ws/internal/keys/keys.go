// Package keys merges the bindings herdr-tools brings into the person's
// Herdr keys.json and takes them out again.
//
// keys.json maps sections ("global", "mod:code", ...) to keys and actions; an
// action is a string or an object. The person's file keeps its order and
// every binding herdr-tools did not make. herdr-tools remembers the bindings
// it made (Owned): a later version changes or removes only those, and only
// while they still hold the action it set.
package keys

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// Owned is what herdr-tools bound: section -> key -> action (compact JSON).
type Owned map[string]map[string]string

// Skipped is a binding herdr-tools wanted but the person uses otherwise.
type Skipped struct {
	Section string `json:"section"`
	Key     string `json:"key"`
	Want    string `json:"want"`
	Has     string `json:"has"`
}

// member is one key of a JSON object, in file order.
type member struct {
	key   string
	value json.RawMessage
}

// object is a JSON object that keeps its order.
type object []member

func (o object) index(key string) int {
	for i, m := range o {
		if m.key == key {
			return i
		}
	}
	return -1
}

func (o object) get(key string) (json.RawMessage, bool) {
	if i := o.index(key); i >= 0 {
		return o[i].value, true
	}
	return nil, false
}

func (o *object) set(key string, value json.RawMessage) {
	if i := o.index(key); i >= 0 {
		(*o)[i].value = value
		return
	}
	*o = append(*o, member{key, value})
}

func (o *object) remove(key string) {
	if i := o.index(key); i >= 0 {
		*o = append((*o)[:i], (*o)[i+1:]...)
	}
}

// parseObject reads a JSON object, keeping the order of its keys.
func parseObject(data []byte) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("not a JSON object")
	}
	var out object
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		out.set(key, value)
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("text after the JSON object")
	}
	return out, nil
}

// compact is the canonical text of an action, for comparing.
func compact(v json.RawMessage) string {
	var b bytes.Buffer
	if err := json.Compact(&b, v); err != nil {
		return string(v)
	}
	return b.String()
}

// write prints the file with two-space indents, sections in their order.
func (o object) write() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("{\n")
	for i, sec := range o {
		name, _ := json.Marshal(sec.key)
		b.WriteString("  ")
		b.Write(name)
		b.WriteString(": ")
		inner, err := parseObject(sec.value)
		if err != nil {
			// Not an object: keep the value as it was written, indented.
			var ind bytes.Buffer
			if err := json.Indent(&ind, sec.value, "  ", "  "); err != nil {
				return nil, err
			}
			b.Write(ind.Bytes())
		} else if len(inner) == 0 {
			b.WriteString("{}")
		} else {
			b.WriteString("{\n")
			for j, m := range inner {
				k, _ := json.Marshal(m.key)
				b.WriteString("    ")
				b.Write(k)
				b.WriteString(": ")
				b.WriteString(compact(m.value))
				if j < len(inner)-1 {
					b.WriteString(",")
				}
				b.WriteString("\n")
			}
			b.WriteString("  }")
		}
		if i < len(o)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("}\n")
	return b.Bytes(), nil
}

func (o object) section(name string) (object, error) {
	raw, ok := o.get(name)
	if !ok {
		return nil, nil
	}
	sec, err := parseObject(raw)
	if err != nil {
		return nil, fmt.Errorf("keys.json: section %q: %w", name, err)
	}
	return sec, nil
}

func (o *object) setSection(name string, sec object) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range sec {
		k, _ := json.Marshal(m.key)
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(k)
		b.WriteByte(':')
		b.WriteString(compact(m.value))
	}
	b.WriteByte('}')
	o.set(name, json.RawMessage(b.Bytes()))
}

// Merge adds want (a keys.json of herdr-tools' bindings) to the person's file
// current (nil or empty: no file). before is what herdr-tools bound last time.
//
//   - A free key gets herdr-tools' action.
//   - A key that already has that action becomes herdr-tools'.
//   - A key herdr-tools bound before and the person left alone gets the new action.
//   - A key the person bound otherwise stays, and is reported in Skipped.
//   - A binding herdr-tools made before and no longer wants goes, if unchanged.
//
// It returns the new file, what herdr-tools now owns and what it skipped.
func Merge(current, want []byte, before Owned) ([]byte, Owned, []Skipped, error) {
	file := object{}
	if len(bytes.TrimSpace(current)) > 0 {
		var err error
		if file, err = parseObject(current); err != nil {
			return nil, nil, nil, fmt.Errorf("keys.json: %w", err)
		}
	}
	ours, err := parseObject(want)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("herdr-tools keys: %w", err)
	}
	owned := Owned{}
	var skipped []Skipped
	names := make([]string, 0, len(ours)+len(before))
	for _, s := range ours {
		names = append(names, s.key)
	}
	var gone []string
	for name := range before {
		if _, ok := ours.get(name); !ok {
			gone = append(gone, name)
		}
	}
	sort.Strings(gone)
	names = append(names, gone...)

	for _, name := range names {
		sec, err := file.section(name)
		if err != nil {
			return nil, nil, nil, err
		}
		wantSec, err := ours.section(name)
		if err != nil {
			return nil, nil, nil, err
		}
		had := before[name]
		// Bindings herdr-tools made and no longer wants.
		for key, action := range had {
			if _, still := wantSec.get(key); still {
				continue
			}
			if cur, ok := sec.get(key); ok && compact(cur) == action {
				sec.remove(key)
			}
		}
		for _, m := range wantSec {
			action := compact(m.value)
			cur, ok := sec.get(m.key)
			switch {
			case !ok, compact(cur) == action, had[m.key] == compact(cur):
				sec.set(m.key, m.value)
				if owned[name] == nil {
					owned[name] = map[string]string{}
				}
				owned[name][m.key] = action
			default:
				skipped = append(skipped, Skipped{Section: name, Key: m.key, Want: action, Has: compact(cur)})
			}
		}
		if len(sec) == 0 {
			file.remove(name)
			continue
		}
		file.setSection(name, sec)
	}
	out, err := file.write()
	if err != nil {
		return nil, nil, nil, err
	}
	return out, owned, skipped, nil
}

// Remove takes out of current the bindings herdr-tools owns that still hold
// its action. A section left empty goes.
func Remove(current []byte, owned Owned) ([]byte, error) {
	if len(bytes.TrimSpace(current)) == 0 {
		return current, nil
	}
	file, err := parseObject(current)
	if err != nil {
		return nil, fmt.Errorf("keys.json: %w", err)
	}
	names := make([]string, 0, len(owned))
	for name := range owned {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		sec, err := file.section(name)
		if err != nil {
			return nil, err
		}
		for key, action := range owned[name] {
			if cur, ok := sec.get(key); ok && compact(cur) == action {
				sec.remove(key)
			}
		}
		if len(sec) == 0 {
			file.remove(name)
		} else {
			file.setSection(name, sec)
		}
	}
	return file.write()
}
