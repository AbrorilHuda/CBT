package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenAPIContractMatchesCoreBehavior(t *testing.T) {
	specPath := filepath.Join("..", "..", "docs", "openapi.yaml")
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read docs/openapi.yaml: %v", err)
	}
	spec := string(raw)

	if !strings.Contains(spec, "openapi: 3.1.0") {
		t.Fatalf("expected OpenAPI 3.1.0 header in docs/openapi.yaml")
	}

	requiredPaths := []string{
		"/healthz:",
		"/api/login:",
		"/api/me:",
		"/api/logout:",
		"/api/exams/{id}/start:",
		"/api/sessions/{id}/ready:",
		"/api/sessions/{id}/answers:",
		"/api/sessions/{id}/heartbeat:",
		"/api/sessions/{id}/submit:",
		"/media/{filename}:",
		"/gladi:",
		"/api/gladi/pack:",
		"/api/gladi/ready:",
		"/api/gladi/answer:",
		"/api/gladi/heartbeat:",
		"/api/gladi/report:",
		"/qr:",
		"/gladi/dashboard:",
		"/api/gladi/summary:",
		"/api/gladi/reports:",
		"/api/proktor/users/{id}/release:",
		"/api/proktor/exams/{id}/token:",
		"/api/proktor/gladi/config:",
	}
	for _, p := range requiredPaths {
		if !strings.Contains(spec, "\n  "+p) {
			t.Fatalf("docs/openapi.yaml missing documented path %q", p)
		}
	}

	// Verify live endpoint responses match the documented uniform error format and core JSON keys.
	env := setupTestEnv(t)

	assertErrorShape := func(name string, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
		t.Helper()
		if rec.Code != wantStatus {
			t.Fatalf("%s: expected HTTP %d, got %d (body=%s)", name, wantStatus, rec.Code, rec.Body.String())
		}
		var errObj map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &errObj); err != nil {
			t.Fatalf("%s: error body not JSON: %v", name, err)
		}
		if errObj["code"] != wantCode {
			t.Fatalf("%s: expected code=%q, got %v", name, wantCode, errObj["code"])
		}
		if msg, ok := errObj["error"].(string); !ok || msg == "" {
			t.Fatalf("%s: expected non-empty error message, got %v", name, errObj["error"])
		}
		if !strings.Contains(spec, wantCode) {
			t.Fatalf("error code %q not documented in docs/openapi.yaml", wantCode)
		}
	}

	assertKeys := func(name string, body []byte, keys ...string) {
		t.Helper()
		var obj map[string]any
		if err := json.Unmarshal(body, &obj); err != nil {
			t.Fatalf("%s: decode JSON: %v", name, err)
		}
		for _, k := range keys {
			if _, ok := obj[k]; !ok {
				t.Fatalf("%s: response missing documented field %q (body=%s)", name, k, string(body))
			}
		}
	}

	// 1. invalid_credentials
	assertErrorShape("bad login", env.loginStudentDevice(t, "NIS0001", "WRONGPIN", env.token, "d1"), http.StatusUnauthorized, "invalid_credentials")

	// 2. login 200 shape + needs_release
	recLogin := env.loginStudentDevice(t, "NIS0001", env.pins["NIS0001"], env.token, "d1")
	if recLogin.Code != http.StatusOK {
		t.Fatalf("login failed: %d", recLogin.Code)
	}
	assertKeys("login", recLogin.Body.Bytes(), "user", "exam_id", "exam")
	cookie := recLogin.Result().Cookies()[0]

	// 2b. GET /api/me shape
	recMe := httptest.NewRecorder()
	reqMe := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe.AddCookie(cookie)
	env.handler.ServeHTTP(recMe, reqMe)
	if recMe.Code != http.StatusOK {
		t.Fatalf("GET /api/me failed: %d", recMe.Code)
	}
	assertKeys("me", recMe.Body.Bytes(), "user", "exam_id", "exam", "server_time")

	assertErrorShape("needs_release", env.loginStudentDevice(t, "NIS0001", env.pins["NIS0001"], env.token, "d2"), http.StatusConflict, "needs_release")

	// 3. start shape
	recStart := httptest.NewRecorder()
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(cookie)
	env.handler.ServeHTTP(recStart, reqStart)
	assertKeys("start", recStart.Body.Bytes(), "session_id", "exam_id", "judul", "status", "durasi_detik", "started_at", "deadline_at", "remaining_seconds", "urutan_soal", "questions", "media_manifest", "answers")

	// 4. answers before ready -> session_not_ready
	recNotReady := httptest.NewRecorder()
	reqNotReady := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(`{"answers":[{"question_id":1,"jawaban":"A","seq":1}]}`))
	reqNotReady.AddCookie(cookie)
	env.handler.ServeHTTP(recNotReady, reqNotReady)
	assertErrorShape("session_not_ready", recNotReady, http.StatusConflict, "session_not_ready")

	// 5. ready shape
	recReady := httptest.NewRecorder()
	reqReady := httptest.NewRequest(http.MethodPost, "/api/sessions/1/ready", nil)
	reqReady.AddCookie(cookie)
	env.handler.ServeHTTP(recReady, reqReady)
	assertKeys("ready", recReady.Body.Bytes(), "session_id", "status", "durasi_detik", "started_at", "deadline_at", "remaining_seconds", "server_time")

	// 6. answers shape
	recAns := httptest.NewRecorder()
	reqAns := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", bytes.NewReader([]byte(`{"answers":[{"question_id":1,"jawaban":"A","seq":1}]}`)))
	reqAns.AddCookie(cookie)
	env.handler.ServeHTTP(recAns, reqAns)
	assertKeys("answers", recAns.Body.Bytes(), "saved", "results", "remaining_seconds")

	// 7. heartbeat shape
	recHB := httptest.NewRecorder()
	reqHB := httptest.NewRequest(http.MethodPost, "/api/sessions/1/heartbeat", nil)
	reqHB.AddCookie(cookie)
	env.handler.ServeHTTP(recHB, reqHB)
	assertKeys("heartbeat", recHB.Body.Bytes(), "remaining_seconds", "status", "server_time")

	// 8. submit shape
	recSub := httptest.NewRecorder()
	reqSub := httptest.NewRequest(http.MethodPost, "/api/sessions/1/submit", nil)
	reqSub.AddCookie(cookie)
	env.handler.ServeHTTP(recSub, reqSub)
	assertKeys("submit", recSub.Body.Bytes(), "session_id", "status", "skor", "needs_manual_grading", "remaining_seconds")

	// 9. answers after submit -> session_closed
	recClosed := httptest.NewRecorder()
	reqClosed := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(`{"answers":[{"question_id":1,"jawaban":"A","seq":2}]}`))
	reqClosed.AddCookie(cookie)
	env.handler.ServeHTTP(recClosed, reqClosed)
	assertErrorShape("session_closed", recClosed, http.StatusConflict, "session_closed")

	// 10. gladi disabled -> gladi_disabled
	recGladi := httptest.NewRecorder()
	env.handler.ServeHTTP(recGladi, httptest.NewRequest(http.MethodGet, "/api/gladi/pack", nil))
	assertErrorShape("gladi_disabled", recGladi, http.StatusNotFound, "gladi_disabled")

	// 11. invalid_seq + logout + required contract clauses in openapi.yaml
	for _, mustDoc := range []string{"invalid_seq", "session_replaced", "session_released", "media_manifest", "bluemonday", "fallback"} {
		if !strings.Contains(spec, mustDoc) {
			t.Fatalf("docs/openapi.yaml missing documented contract keyword %q", mustDoc)
		}
	}
	recLogout := httptest.NewRecorder()
	reqLogout := httptest.NewRequest(http.MethodPost, "/api/logout", nil)
	reqLogout.AddCookie(cookie)
	env.handler.ServeHTTP(recLogout, reqLogout)
	assertKeys("logout", recLogout.Body.Bytes(), "logged_out")
}
