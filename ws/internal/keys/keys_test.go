package keys

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func decode(t *testing.T, b []byte) map[string]map[string]any {
	t.Helper()
	var m map[string]map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, b)
	}
	return m
}

const ours = `{"mod:code": {"cmd-s": "code.save", "cmd-w": "code.close", "f12": "code.definition"},
  "global": {"cmd-shift-f": "code.searchFiles", "cmd-shift-e": "code.explorer"}}`

func TestMergeAddsFreeKeysAndKeepsThePersons(t *testing.T) {
	current := `{"global": {"cmd-w": "tab.close", "cmd-shift-f": "my.search"}, "mod:code": {"cmd-s": "my.save"}}`
	out, owned, skipped, err := Merge([]byte(current), []byte(ours), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := decode(t, out)
	if m["mod:code"]["cmd-w"] != "code.close" || m["mod:code"]["cmd-s"] != "my.save" || m["global"]["cmd-shift-e"] != "code.explorer" ||
		m["global"]["cmd-shift-f"] != "my.search" || m["global"]["cmd-w"] != "tab.close" {
		t.Fatalf("merged: %s", out)
	}
	var keys []string
	for _, s := range skipped {
		keys = append(keys, s.Section+" "+s.Key)
	}
	if !reflect.DeepEqual(keys, []string{"mod:code cmd-s", "global cmd-shift-f"}) {
		t.Fatalf("skipped: %v", keys)
	}
	if _, ok := owned["mod:code"]["cmd-s"]; ok {
		t.Fatal("a key the person bound must not become ours")
	}
	if owned["mod:code"]["f12"] != `"code.definition"` {
		t.Fatalf("owned: %v", owned)
	}
}

func TestMergeKeepsTheFileOrder(t *testing.T) {
	current := `{"terminal": {"b": "x", "a": "y"}, "global": {"z": "q"}}`
	out, _, _, err := Merge([]byte(current), []byte(`{"global": {"k": "code.k"}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"terminal\": {\n    \"b\": \"x\",\n    \"a\": \"y\"\n  },\n  \"global\": {\n    \"z\": \"q\",\n    \"k\": \"code.k\"\n  }\n}\n"
	if string(out) != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

func TestMergeUpdatesAndDropsOnlyItsOwnUnchangedBindings(t *testing.T) {
	before := Owned{"mod:code": {"f12": `"code.old"`, "cmd-\\": `"code.split"`, "ctrl-x": `"code.gone"`}}
	current := `{"mod:code": {"f12": "code.old", "cmd-\\": "code.split", "ctrl-x": "my.thing"}}`
	out, owned, skipped, err := Merge([]byte(current), []byte(`{"mod:code": {"f12": "code.definition"}}`), before)
	if err != nil {
		t.Fatal(err)
	}
	m := decode(t, out)
	if !reflect.DeepEqual(m["mod:code"], map[string]any{"f12": "code.definition", "ctrl-x": "my.thing"}) {
		t.Fatalf("merged: %s", out)
	}
	if len(skipped) != 0 || !reflect.DeepEqual(owned, Owned{"mod:code": {"f12": `"code.definition"`}}) {
		t.Fatalf("owned %v skipped %v", owned, skipped)
	}
}

func TestMergeIsIdempotentAndHandlesObjectActions(t *testing.T) {
	want := `{"global": {"ctrl-r": {"command": "layout.resize", "args": {"px": 240}}}}`
	once, owned, _, err := Merge(nil, []byte(want), nil)
	if err != nil {
		t.Fatal(err)
	}
	twice, owned2, skipped, err := Merge(once, []byte(want), owned)
	if err != nil || string(once) != string(twice) || len(skipped) != 0 || !reflect.DeepEqual(owned, owned2) {
		t.Fatalf("second merge changed things: %v\n%s\n%s %v", err, once, twice, skipped)
	}
	if !strings.Contains(string(once), `"ctrl-r": {"command":"layout.resize","args":{"px":240}}`) {
		t.Fatalf("object action: %s", once)
	}
}

func TestRemoveTakesOutOnlyUnchangedOwnBindings(t *testing.T) {
	current := `{"global": {"a": "code.a", "b": "my.b"}, "mod:code": {"s": "code.save"}}`
	owned := Owned{"global": {"a": `"code.a"`, "b": `"code.b"`}, "mod:code": {"s": `"code.save"`}}
	out, err := Remove([]byte(current), owned)
	if err != nil {
		t.Fatal(err)
	}
	m := decode(t, out)
	if !reflect.DeepEqual(m, map[string]map[string]any{"global": {"b": "my.b"}}) {
		t.Fatalf("removed: %s", out)
	}
}

func TestMergeRefusesBrokenFiles(t *testing.T) {
	if _, _, _, err := Merge([]byte(`{"global": [}`), []byte(ours), nil); err == nil {
		t.Fatal("a broken keys.json must be refused")
	}
	if _, _, _, err := Merge([]byte(`{"global": "x"}`), []byte(ours), nil); err == nil {
		t.Fatal("a section that is not an object must be refused")
	}
}
