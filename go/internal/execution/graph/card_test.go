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

func row(label, value string) CardRow { return CardRow{Label: label, Value: value} }

func wantRows(t *testing.T, typ, params string, want ...CardRow) []CardRow {
	t.Helper()
	rows := card(t, Builtin(), typ, params)
	if len(rows) != len(want) {
		t.Fatalf("%s: got %d rows (%v), want %d", typ, len(rows), rows, len(want))
	}
	for i, r := range rows {
		if r.Label != want[i].Label || r.Value != want[i].Value {
			t.Errorf("%s row %d: got {%s %s}, want {%s %s}", typ, i, r.Label, r.Value, want[i].Label, want[i].Value)
		}
	}
	return rows
}

func TestCardRowsOfBuiltinNodes(t *testing.T) {
	wantRows(t, "constant", `{"type":"str","value":"привет"}`, row("значение", `"привет"`))
	wantRows(t, "constant", `{"type":"int","value":42}`, row("значение", "42"))
	wantRows(t, "constant", `{"type":"bool","value":false}`, row("значение", "false"))
	wantRows(t, "convert", `{"from":"str","to":"int"}`, row("типы", "str → int"))
	wantRows(t, "code", `{"text":"true"}`, row("язык", "sh"))
	wantRows(t, "code", `{"language":"python","text":"print(1)"}`, row("язык", "python"))
	wantRows(t, "parse", `{"schema":[{"name":"progress","type":"int"},{"name":"note","type":"str","required":true}]}`,
		row("схема", "progress: int, note: str"))
	wantRows(t, "compare", `{"type":"int","op":"ge","operand":5}`,
		row("условие", "int ≥"),
		row("с чем", "5"))
	wantRows(t, "compare", `{"type":"str","op":"contains","operand":"main"}`,
		row("условие", "str содержит"),
		row("с чем", `"main"`))
	wantRows(t, "any_of", `{"type":"int"}`, row("тип", "int"))
	wantRows(t, "args", `{"params":[{"name":"expr","type":"str"},{"name":"count","type":"int"}]}`,
		row("аргументы", "expr, count"))
	wantRows(t, "expr", `{"expr":"2*d6","vars":["d6"]}`, row("формула", "2*d6"))
	wantRows(t, "expr", `{"vars":[]}`, row("формула", "(по связи)"))
	wantRows(t, "random", `{"kind":"int","lo":1,"hi":6,"count":3,"aggregate":"sum"}`, row("бросок", "int 1–6 ×3"))
	wantRows(t, "random", `{"kind":"pick","aggregate":"first"}`, row("бросок", "pick границы по связи"))
	wantRows(t, "regex", `{"mode":"match","pattern":".*"}`, row("шаблон", "match · .*"))
	wantRows(t, "http.get", `{"host":"api.example.org","path":"/v1/x"}`, row("адрес", "api.example.org/v1/x"))
	wantRows(t, "json.get", `{"path":"value","type":"str"}`, row("путь", "value (str)"))
	wantRows(t, "text.build", `{"inputs":[{"name":"value","type":"str"}],"template":"{{value}}"}`,
		row("входы", "value"))
	wantRows(t, "markdown.table", `{"table":"example","column":2}`, row("столбец", "example[2]"))
	wantRows(t, "markdown.table", `{"table":"example"}`, row("столбец", "example[*]"))
	wantRows(t, "notes.by_row", `{"table":"example","row":"ok","heads":"note=1+"}`, row("таблица", "example · ok"))
	wantRows(t, "sink.value", `{"name":"count","type":"int"}`, row("переменная", "count: int"))
	wantRows(t, "sink.step_result", `{"result":"not_started"}`, row("итог", "ждёт устройство"))
	wantRows(t, "sink.template_error", `{"kind":"bad_json"}`, row("вид", "битый JSON"))
	wantRows(t, "sink.http", `{"url":"https://hooks.example.org/x"}`, row("адрес", "POST https://hooks.example.org/x"))
	wantRows(t, "sink.http", `{"url":"/x","method":"delete"}`, row("адрес", "DELETE /x"))
	wantRows(t, "sink.socket", `{"path":"/tmp/notify.sock"}`, row("путь", "/tmp/notify.sock"))
	wantRows(t, "source.step", `{"id":12}`, row("номер", "12"))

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
	if len(rows) != 1 || rows[0].Label != "Коммит" || rows[0].Value != "bbb" || rows[0].Key != "ref" || rows[0].Widget != "text" || rows[0].Raw != "bbb" {
		t.Fatalf("got %+v, want one editable row Коммит: bbb", rows)
	}
	// Without its own value the field shows the baked default.
	rows = card(t, reg, "custom.7", ``)
	if len(rows) != 1 || rows[0].Value != "aaa" {
		t.Fatalf("default not shown: %v", rows)
	}
}
