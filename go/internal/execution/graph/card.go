package graph

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// CardRow is one parameter a node shows on its card in the editor (ADR-0005): a short label and the value formatted by
// the node itself. Display-only: a run never reads them; wrong parameters mean no rows (the ports answer already says why).
type CardRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// cardCut keeps a card value short: the editor truncates again with its own ellipsis, the server keeps rows tidy in JSON.
func cardCut(s string) string {
	const max = 96
	r := []rune(s)
	if len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}

func cardNum(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// constantCard: the value itself, quoted as a string.
func constantCard(raw json.RawMessage) []CardRow {
	v, err := constantValue(raw)
	if err != nil {
		return nil
	}
	var s string
	switch t := v.Value.(type) {
	case string:
		s = strconv.Quote(t)
	case int64:
		s = strconv.FormatInt(t, 10)
	case float64:
		s = cardNum(t)
	case bool:
		s = strconv.FormatBool(t)
	default:
		s = "JSON"
	}
	return []CardRow{{Label: "значение", Value: cardCut(s)}}
}

// convertCard: from → to.
func convertCard(raw json.RawMessage) []CardRow {
	var p convertParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	return []CardRow{{Label: "типы", Value: string(p.From) + " → " + string(p.To)}}
}

// codeCard: the language, sh when the text picks its own interpreter line.
func codeCard(raw json.RawMessage) []CardRow {
	var p codeParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	if p.Language == "" {
		p.Language = "sh"
	}
	return []CardRow{{Label: "язык", Value: p.Language}}
}

// parseCard: the schema's fields.
func parseCard(raw json.RawMessage) []CardRow {
	var p parseParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	parts := make([]string, 0, len(p.Schema))
	for _, f := range p.Schema {
		parts = append(parts, f.Name+": "+string(f.Type))
	}
	return []CardRow{{Label: "схема", Value: cardCut(strings.Join(parts, ", "))}}
}

var compareCardOps = map[string]string{
	"eq": "=", "ne": "≠", "lt": "<", "le": "≤", "gt": ">", "ge": "≥",
	"contains": "содержит", "prefix": "начинается с", "matches": "по шаблону",
}

// compareCard: the condition the branch turns on.
func compareCard(raw json.RawMessage) []CardRow {
	var p struct {
		Type    PortType        `json:"type"`
		Op      string          `json:"op"`
		Operand json.RawMessage `json:"operand"`
	}
	if strictParams(raw, &p) != nil {
		return nil
	}
	op := compareCardOps[p.Op]
	if op == "" {
		op = p.Op
	}
	return []CardRow{{Label: "условие", Value: cardCut(string(p.Type) + " " + op + " " + strings.TrimSpace(string(p.Operand)))}}
}

// anyOfCard: the one type of the inputs.
func anyOfCard(raw json.RawMessage) []CardRow {
	var p struct {
		Type PortType `json:"type"`
	}
	if strictParams(raw, &p) != nil || !p.Type.value() {
		return nil
	}
	return []CardRow{{Label: "тип", Value: string(p.Type)}}
}

// argsCard: the argument names.
func argsCard(raw json.RawMessage) []CardRow {
	var p struct {
		Params []ArgParam `json:"params"`
	}
	if strictParams(raw, &p) != nil {
		return nil
	}
	names := make([]string, 0, len(p.Params))
	for _, a := range p.Params {
		names = append(names, a.Name)
	}
	return []CardRow{{Label: "аргументы", Value: cardCut(strings.Join(names, ", "))}}
}

// exprCard: the formula; over a link when the text is empty.
func exprCard(raw json.RawMessage) []CardRow {
	var p exprParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	if strings.TrimSpace(p.Expr) == "" {
		return []CardRow{{Label: "формула", Value: "(по связи)"}}
	}
	return []CardRow{{Label: "формула", Value: cardCut(p.Expr)}}
}

// randomCard: what is thrown, how many times, into what.
func randomCard(raw json.RawMessage) []CardRow {
	var p randomParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	p = p.norm()
	var bounds string
	switch {
	case p.Lo != nil && p.Hi != nil:
		bounds = cardNum(*p.Lo) + "–" + cardNum(*p.Hi)
	case p.Lo != nil:
		bounds = "от " + cardNum(*p.Lo)
	case p.Hi != nil:
		bounds = "до " + cardNum(*p.Hi)
	default:
		bounds = "границы по связи"
	}
	s := p.Kind + " " + bounds
	if p.Count > 1 {
		s += " ×" + strconv.Itoa(p.Count)
	}
	def := "sum"
	if p.Kind == "pick" {
		def = "first"
	}
	if p.Aggregate != def {
		s += " · " + p.Aggregate
	}
	return []CardRow{{Label: "бросок", Value: s}}
}

// regexCard: mode · pattern.
func regexCard(raw json.RawMessage) []CardRow {
	var p regexParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	return []CardRow{{Label: "шаблон", Value: cardCut(p.Mode + " · " + p.Pattern)}}
}

// httpCard: host with its fixed path.
func httpCard(raw json.RawMessage) []CardRow {
	var p httpParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	return []CardRow{{Label: "адрес", Value: cardCut(p.Host + p.Path)}}
}

// jsonGetCard: the dotted path and the type it wants.
func jsonGetCard(raw json.RawMessage) []CardRow {
	var p jsonGetParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	return []CardRow{{Label: "путь", Value: cardCut(p.Path + " (" + string(p.Type) + ")")}}
}

// buildCard: the input names the template takes.
func buildCard(raw json.RawMessage) []CardRow {
	var p buildParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	names := make([]string, 0, len(p.Inputs))
	for _, a := range p.Inputs {
		names = append(names, a.Name)
	}
	return []CardRow{{Label: "входы", Value: cardCut(strings.Join(names, ", "))}}
}

// tableCard: which table and which column (all rows when zero).
func tableCard(raw json.RawMessage) []CardRow {
	var p tableParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	col := "*"
	if p.Column > 0 {
		col = strconv.Itoa(p.Column)
	}
	return []CardRow{{Label: "столбец", Value: cardCut(p.Table + "[" + col + "]")}}
}

// notesByRowCard: the table and its row.
func notesByRowCard(raw json.RawMessage) []CardRow {
	var p notesByRowParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	return []CardRow{{Label: "таблица", Value: cardCut(p.Table + " · " + p.Row)}}
}

// valueSinkCard: which variable it writes.
func valueSinkCard(raw json.RawMessage) []CardRow {
	var p ValueSinkParams
	if strictParams(raw, &p) != nil {
		return nil
	}
	return []CardRow{{Label: "переменная", Value: cardCut(p.Name + ": " + string(p.Type))}}
}

var stepResultText = map[string]string{
	"done": "выполнен", "not_started": "ждёт устройство", "stopped": "остановлен", "failed": "провален",
}

func stepResultCard(raw json.RawMessage) []CardRow {
	var p struct {
		Result string `json:"result"`
	}
	if strictParams(raw, &p) != nil {
		return nil
	}
	return []CardRow{{Label: "итог", Value: stepResultText[p.Result]}}
}

var templateErrorText = map[string]string{
	"error": "ошибка", "timeout": "таймаут", "bad_json": "битый JSON", "closed": "период закрыт",
}

func templateErrorCard(raw json.RawMessage) []CardRow {
	var p struct {
		Kind string `json:"kind"`
	}
	if strictParams(raw, &p) != nil {
		return nil
	}
	return []CardRow{{Label: "вид", Value: templateErrorText[p.Kind]}}
}

// httpSinkCard: method and URL; POST when not said.
func httpSinkCard(raw json.RawMessage) []CardRow {
	var p struct {
		URL    string `json:"url"`
		Method string `json:"method"`
	}
	if strictParams(raw, &p) != nil {
		return nil
	}
	m := strings.ToUpper(strings.TrimSpace(p.Method))
	if m == "" {
		m = "POST"
	}
	return []CardRow{{Label: "адрес", Value: cardCut(m + " " + p.URL)}}
}

func socketSinkCard(raw json.RawMessage) []CardRow {
	var p struct {
		Path string `json:"path"`
	}
	if strictParams(raw, &p) != nil {
		return nil
	}
	return []CardRow{{Label: "путь", Value: cardCut(p.Path)}}
}

// sourceCard: the entity's number, when the source is pinned to one (an unbound source reads the run's own entity).
func sourceCard(raw json.RawMessage) []CardRow {
	var p SourceParams
	if strictParams(raw, &p) != nil || p.ID <= 0 {
		return nil
	}
	return []CardRow{{Label: "номер", Value: strconv.FormatInt(p.ID, 10)}}
}

// fieldCardText renders a custom field's value for its card row: the instance's own, else the baked default.
func fieldCardText(f CustomField, v any) string {
	if v == nil {
		v = f.Default
	}
	if v == nil {
		return "—"
	}
	if t, err := fieldValue(f, v); err == nil {
		switch x := t.(type) {
		case string:
			return x
		case int64:
			return strconv.FormatInt(x, 10)
		case bool:
			return strconv.FormatBool(x)
		}
	}
	return fmt.Sprint(v)
}
