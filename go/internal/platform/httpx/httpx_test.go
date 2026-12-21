package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteErrCodeSanitizesDBInternals(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteErrCode(rec, http.StatusInternalServerError, "internal_error", `ERROR: column "cover_attachment_id" does not exist (SQLSTATE 42703)`)
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body["code"] != "internal_error" {
		t.Fatalf("code = %q, want internal_error", body["code"])
	}
	if body["detail"] != "Ошибка базы данных. Попробуйте позже." {
		t.Fatalf("detail leaked internals: %q", body["detail"])
	}
}

func TestWriteErrKeepsNonDBMessage(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteErr(rec, http.StatusNotFound, "Событие не найдено")
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body["detail"] != "Событие не найдено" {
		t.Fatalf("detail = %q", body["detail"])
	}
}
