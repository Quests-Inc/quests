package knowledge

import (
	"context"
	"strings"
	"testing"

	"github.com/quests-inc/quests/go/internal/platform/pgtest"
)

func TestSearchVariantsLayout(t *testing.T) {
	if got := SearchVariants("ghbdtn"); len(got) != 2 || got[1] != "привет" {
		t.Fatalf("latin keys: %v", got)
	}
	if got := SearchVariants("руддщ"); len(got) != 2 || got[1] != "hello" {
		t.Fatalf("cyrillic keys: %v", got)
	}
	if got := SearchVariants("deploy 2"); len(got) != 2 {
		t.Logf("mixed digits still switch layout: %v", got)
	}
	if got := SearchVariants("деплой deploy"); len(got) != 1 {
		t.Fatalf("a query in two scripts must stay as typed: %v", got)
	}
}

func TestPrefixTerm(t *testing.T) {
	for in, want := range map[string]string{"деплой": "деплой:*", "как депл": "депл:*", "ab": "", "деплой ": "", "деплой -борщ": "", `"архив вложений"`: ""} {
		if got := prefixTerm(in); got != want {
			t.Errorf("prefixTerm(%q) = %q, want %q", in, got, want)
		}
	}
}

func seedSearchNotes(t *testing.T) *Store {
	t.Helper()
	pool := pgtest.New(t)
	_, err := pool.Exec(`INSERT INTO note (id, title, description, is_private, created_at, updated_at) VALUES
 (1, 'Деплой на прод', 'Как выкатить сервис: ci-deploy.sh, затем проверить здоровье.', 0, '2026-10-01 10:00:00', '2026-10-01 10:00:00'),
 (2, 'Мониторинг', 'Kuma, Prometheus, Grafana. Деплой не нужен.', 0, '2026-10-02 10:00:00', '2026-10-02 10:00:00'),
 (3, 'Пароли', 'деплой-секрет и прочее', 1, '2026-10-03 10:00:00', '2026-10-03 10:00:00'),
 (4, 'Рецепты', 'Борщ и пельмени', 0, '2026-10-04 10:00:00', '2026-10-04 10:00:00')`)
	if err != nil {
		t.Fatal(err)
	}
	return &Store{DB: pool}
}

func TestSearchNoteByBareID(t *testing.T) {
	st := seedSearchNotes(t)
	if _, err := st.DB.Exec(`INSERT INTO note (id, title, description, is_private, created_at, updated_at) VALUES
 (1110, 'Карта района', 'просто описание без номера', 0, '2026-10-05 10:00:00', '2026-10-05 10:00:00'),
 (5, 'Слухи', 'смотри note=1110 в конце', 0, '2026-10-05 10:00:00', '2026-10-05 10:00:00')`); err != nil {
		t.Fatal(err)
	}
	hits, err := st.SearchNotes(context.Background(), "1110", SearchOpts{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) < 2 || hits[0].ID != 1110 || hits[0].Where != "id" {
		t.Fatalf("identity first: %+v", hits)
	}
	var mention bool
	for _, h := range hits {
		if h.ID == 5 && h.Where == "body" {
			mention = true
		}
	}
	if !mention {
		t.Fatalf("mention of the id was lost: %+v", hits)
	}
	typed, err := st.SearchNotes(context.Background(), "note=1110", SearchOpts{})
	if err != nil || len(typed) != 1 || typed[0].ID != 1110 || typed[0].Where != "id" {
		t.Fatalf("typed identity: %+v %v", typed, err)
	}
}

func TestSearchRanksTitleAboveBodyAndHidesPrivate(t *testing.T) {
	st := seedSearchNotes(t)
	hits, err := st.SearchNotes(context.Background(), "деплой", SearchOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 3 || hits[0].ID != 1 || hits[0].Where != "title" {
		t.Fatalf("hits = %+v (the title match must come first)", hits)
	}
	if !strings.Contains(strings.ToLower(hits[1].Snippet), MarkOpen+"деплой"+MarkClose) {
		t.Fatalf("snippet does not mark the match: %q", hits[1].Snippet)
	}
	for _, h := range hits {
		if h.ID == 4 {
			t.Fatal("an unrelated note was found")
		}
	}
	hidden, _ := st.SearchNotes(context.Background(), "деплой", SearchOpts{ExcludePrivate: true})
	for _, h := range hidden {
		if h.ID == 3 {
			t.Fatal("a private note reached an agent's results")
		}
	}
	// Wrong layout: "ltgkjq" is "деплой" typed on a Latin keyboard.
	if h, _ := st.SearchNotes(context.Background(), "ltgkjq", SearchOpts{}); len(h) == 0 || h[0].ID != 1 {
		t.Fatalf("layout variant not searched: %+v", h)
	}
	if h, _ := st.SearchNotes(context.Background(), "   ", SearchOpts{}); len(h) != 0 {
		t.Fatal("blank query must return nothing")
	}
}

func TestSearchOwnVariablesNotFormulasOrParents(t *testing.T) {
	st := seedSearchNotes(t)
	_, err := st.DB.Exec(`INSERT INTO named_value (note_id, name, type, value, formula, created_at, updated_at) VALUES
 (1, 'slot', 'int', '99', '', '2026-10-01 10:00:00', '2026-10-01 10:00:00'),
 (2, 'hp', 'int', '12', 'секретнаяформула', '2026-10-02 10:00:00', '2026-10-02 10:00:00'),
 (2, 'motto', 'str', 'огонь', '', '2026-10-02 10:00:00', '2026-10-02 10:00:00')`)
	if err != nil {
		t.Fatal(err)
	}
	hits, err := st.SearchNotes(context.Background(), "огонь", SearchOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != 2 {
		t.Fatalf("value text: %+v", hits)
	}
	if hits, err = st.SearchNotes(context.Background(), "секретнаяформула", SearchOpts{}); err != nil || len(hits) != 0 {
		t.Fatalf("formula text must stay out: %v %+v", err, hits)
	}
	if hits, err = st.SearchNotes(context.Background(), "var:hp", SearchOpts{}); err != nil || len(hits) != 1 || hits[0].ID != 2 {
		t.Fatalf("var:hp: %v %+v", err, hits)
	}
	if hits, err = st.SearchNotes(context.Background(), "var:hp=12", SearchOpts{}); err != nil || len(hits) != 1 || hits[0].ID != 2 {
		t.Fatalf("var:hp=12: %v %+v", err, hits)
	}
	if hits, err = st.SearchNotes(context.Background(), "var:hp=99", SearchOpts{}); err != nil || len(hits) != 0 {
		t.Fatalf("wrong value: %v %+v", err, hits)
	}
	if hits, err = st.SearchNotes(context.Background(), "var:slot", SearchOpts{}); err != nil || len(hits) != 1 || hits[0].ID != 1 {
		t.Fatalf("own slot, not the child: %v %+v", err, hits)
	}
	if hits, err = st.SearchNotes(context.Background(), "мониторинг -var:hp", SearchOpts{}); err != nil || len(hits) != 0 {
		t.Fatalf("excluded: %v %+v", err, hits)
	}
}

// The stored search_vec must follow writes: the note itself and its own variables.
func TestSearchVectorFollowsWrites(t *testing.T) {
	st := seedSearchNotes(t)
	if hits, _ := st.SearchNotes(context.Background(), "табличка", SearchOpts{}); len(hits) != 0 {
		t.Fatalf("nothing to find yet: %+v", hits)
	}
	if _, err := st.DB.Exec(`UPDATE note SET description = description || ' и табличка в цеху' WHERE id = 4`); err != nil {
		t.Fatal(err)
	}
	if hits, _ := st.SearchNotes(context.Background(), "табличка", SearchOpts{}); len(hits) != 1 || hits[0].ID != 4 {
		t.Fatalf("note edit must refresh the vector: %+v", hits)
	}
	if _, err := st.DB.Exec(`INSERT INTO named_value (note_id, name, type, value, created_at, updated_at) VALUES
 (4, 'место', 'str', 'б yOffset', '2026-10-04 10:00:00', '2026-10-04 10:00:00')`); err != nil {
		t.Fatal(err)
	}
	if hits, _ := st.SearchNotes(context.Background(), "б yOffset", SearchOpts{}); len(hits) != 1 || hits[0].ID != 4 {
		t.Fatalf("variable write must refresh the vector: %+v", hits)
	}
	if _, err := st.DB.Exec(`DELETE FROM named_value WHERE note_id = 4`); err != nil {
		t.Fatal(err)
	}
	if hits, _ := st.SearchNotes(context.Background(), "б yOffset", SearchOpts{}); len(hits) != 0 {
		t.Fatalf("variable delete must refresh the vector: %+v", hits)
	}
}

func TestSearchInNote(t *testing.T) {
	st := &Store{DB: pgtest.New(t)}
	body := "Как выкатить сервис.\n\nДеплой делает ci-deploy.sh.\n\nБорщ и пельмени"
	r, err := st.SearchInNote(context.Background(), body, "ltgkjq") // "деплой" in the wrong layout
	if err != nil {
		t.Fatal(err)
	}
	if r.Passages != 1 || len(r.Terms) != 1 || r.Terms[0] != "деплой" {
		t.Fatalf("result = %+v", r)
	}
	if r, _ := st.SearchInNote(context.Background(), body, "zzz"); r.Passages != 0 || len(r.Terms) != 0 {
		t.Fatalf("a missing word matched: %+v", r)
	}
}
