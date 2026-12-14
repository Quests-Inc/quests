package graph

import (
	"encoding/json"
	"strings"
	"testing"
)

func card(t *testing.T, reg Registry, typ, params string) []CardRow {
	t.Helper()
	rows := reg.Card(typ, json.RawMessage(params))
	if _, _, err := reg.Ports(typ, json.RawMessage(params)); err != nil {
		t.Fatalf("%s: ports: %v", typ, err)
	}
	return rows
}

func wantRows(t *testing.T, typ, params string, want ...CardRow) []CardRow {
	t.Helper()
	rows := card(t, Builtin(), typ, params)
	if len(rows) != len(want) {
		t.Fatalf("%s: got %d rows (%v), want %d", typ, len(rows), rows, len(want))
	}
	for i, r := range rows {
		if r != want[i] {
			t.Errorf("%s row %d: got {%s %s}, want {%s %s}", typ, i, r.Label, r.Value, want[i].Label, want[i].Value)
		}
	}
	return rows
}

func TestCardRowsOfBuiltinNodes(t *testing.T) {
	wantRows(t, "constant", `{"type":"str","value":"привет"}`, CardRow{"значение", `"привет"`})
	wantRows(t, "constant", `{"type":"int","value":42}`, CardRow{"значение", "42"})
	wantRows(t, "constant", `{"type":"bool","value":false}`, CardRow{"значение", "false"})
	wantRows(t, "convert", `{"from":"str","to":"int"}`, CardRow{"типы", "str → int"})
	wantRows(t, "code", `{"text":"true"}`, CardRow{"язык", "sh"})
	wantRows(t, "code", `{"language":"python","text":"print(1)"}`, CardRow{"язык", "python"})
	wantRows(t, "parse", `{"schema":[{"name":"progress","type":"int"},{"name":"note","type":"str","required":true}]}`,
		CardRow{"схема", "progress: int, note: str"})
	wantRows(t, "compare", `{"type":"int","op":"ge","operand":5}`, CardRow{"условие", "int ≥ 5"})
	wantRows(t, "compare", `{"type":"str","op":"contains","operand":"main"}`, CardRow{"условие", `str содержит "main"`})
	wantRows(t, "any_of", `{"type":"int"}`, CardRow{"тип", "int"})
	wantRows(t, "args", `{"params":[{"name":"expr","type":"str"},{"name":"count","type":"int"}]}`,
		CardRow{"аргументы", "expr, count"})
	wantRows(t, "expr", `{"expr":"2*d6","vars":["d6"]}`, CardRow{"формула", "2*d6"})
	wantRows(t, "expr", `{"vars":[]}`, CardRow{"формула", "(по связи)"})
	wantRows(t, "random", `{"kind":"int","lo":1,"hi":6,"count":3,"aggregate":"sum"}`, CardRow{"бросок", "int 1–6 ×3"})
	wantRows(t, "random", `{"kind":"pick","aggregate":"first"}`, CardRow{"бросок", "pick границы по связи"})
	wantRows(t, "regex", `{"mode":"match","pattern":".*"}`, CardRow{"шаблон", "match · .*"})
	wantRows(t, "http.get", `{"host":"api.example.org","path":"/v1/x"}`, CardRow{"адрес", "api.example.org/v1/x"})
	wantRows(t, "json.get", `{"path":"value","type":"str"}`, CardRow{"путь", "value (str)"})
	wantRows(t, "text.build", `{"inputs":[{"name":"value","type":"str"}],"template":"{{value}}"}`,
		CardRow{"входы", "value"})
	wantRows(t, "markdown.table", `{"table":"example","column":2}`, CardRow{"столбец", "example[2]"})
	wantRows(t, "markdown.table", `{"table":"example"}`, CardRow{"столбец", "example[*]"})
	wantRows(t, "notes.by_row", `{"table":"example","row":"ok","heads":"note=1+"}`, CardRow{"таблица", "example · ok"})
	wantRows(t, "sink.value", `{"name":"count","type":"int"}`, CardRow{"переменная", "count: int"})
	wantRows(t, "sink.step_result", `{"result":"not_started"}`, CardRow{"итог", "ждёт устройство"})
	wantRows(t, "sink.template_error", `{"kind":"bad_json"}`, CardRow{"вид", "битый JSON"})
	wantRows(t, "sink.http", `{"url":"https://hooks.example.org/x"}`, CardRow{"адрес", "POST https://hooks.example.org/x"})
	wantRows(t, "sink.http", `{"url":"/x","method":"delete"}`, CardRow{"адрес", "DELETE /x"})
	wantRows(t, "sink.socket", `{"path":"/tmp/notify.sock"}`, CardRow{"путь", "/tmp/notify.sock"})
	wantRows(t, "source.step", `{"id":12}`, CardRow{"номер", "12"})

	// Nodes that have nothing to say: no rows and no Card at all.
	for _, typ := range []string{"all_of", "sink.done", "sink.values", "source.signal", "source.workspace"} {
		if rows := card(t, Builtin(), typ, ``); rows != nil {
			t.Errorf("%s: got rows %v, want none", typ, rows)
		}
	}
	// An unbound source reads the run's own entity: nothing to show.
	if rows := card(t, Builtin(), "source.step", ``); rows != nil {
		t.Errorf("source.step without id: got rows %v, want none", rows)
	}
	// A long expression is cut with an ellipsis (the editor's own ellipsis does the fine work).
	long := strings.Repeat("1+", 120) + "1"
	rows := card(t, Builtin(), "expr", `{"expr":"`+long+`"}`)
	if len(rows) != 1 || rows[0].Label != "формула" || rows[0].Value == long || len([]rune(rows[0].Value)) > 96 {
		t.Fatalf("a long value was not cut: %v", rows)
	}
}

func TestCardOfCustomNode(t *testing.T) {
	def := codeNode()
	def.Fields = []CustomField{
		{Name: "ref", Label: "Коммит", Type: "str", Default: "aaa", Node: 1, Param: "vars.REF", Card: true},
		{Name: "tries", Type: "int", Default: 3, Node: 1, Param: "vars", Card: false},
	}
	reg, errs := Builtin().WithCustoms([]Custom{def})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	rows := card(t, reg, "custom.7", `{"ref":"bbb"}`)
	if len(rows) != 1 || rows[0] != (CardRow{Label: "Коммит", Value: "bbb"}) {
		t.Fatalf("got %v, want one row Коммит: bbb", rows)
	}
	// Without its own value the field shows the baked default.
	rows = card(t, reg, "custom.7", ``)
	if len(rows) != 1 || rows[0].Value != "aaa" {
		t.Fatalf("default not shown: %v", rows)
	}
}
