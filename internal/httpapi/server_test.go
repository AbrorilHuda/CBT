package httpapi

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cat-aida/internal/auth"
	"cat-aida/internal/exam"
	"cat-aida/internal/store"
)

type testEnv struct {
	st      *store.Store
	authSvc *auth.Service
	examSvc *exam.Service
	srv     *Server
	handler http.Handler
	media   string
	examID  int64
	token   string
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	mediaDir := filepath.Join(dir, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "soal-01.webp"), []byte("RIFF0000WEBPdummydata"), 0o644); err != nil {
		t.Fatalf("write media: %v", err)
	}

	st, err := store.Open(store.Config{
		DBPath:   dbPath,
		SyncMode: "normal",
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	adminHash, err := auth.HashPassword("secret123")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	db := st.WriteDB()
	_, err = db.Exec(`INSERT INTO users (nis, nama, role, password_hash) VALUES ('admin', 'Admin', 'admin', ?)`, adminHash)
	if err != nil {
		t.Fatalf("insert admin: %v", err)
	}
	_, err = db.Exec(`INSERT INTO users (nis, nama, role, password_hash) VALUES ('NIS0001', 'Budi', 'murid', NULL)`)
	if err != nil {
		t.Fatalf("insert student 1: %v", err)
	}
	_, err = db.Exec(`INSERT INTO users (nis, nama, role, password_hash) VALUES ('NIS0002', 'Siti', 'murid', NULL)`)
	if err != nil {
		t.Fatalf("insert student 2: %v", err)
	}

	now := time.Now().Unix()
	token := "TOK123"
	res, err := db.Exec(
		`INSERT INTO exams (judul, durasi_menit, mulai, selesai, token, settings_json) VALUES ('Ujian Test', 60, ?, ?, ?, '{}')`,
		now-3600, now+3600, token,
	)
	if err != nil {
		t.Fatalf("insert exam: %v", err)
	}
	examID, _ := res.LastInsertId()

	opsi := `[{"kode":"A","teks":"Opsi A"},{"kode":"B","teks":"Opsi B"}]`
	for i := 1; i <= 10; i++ {
		var gid any
		if i >= 3 && i <= 5 {
			gid = "grp-1"
		}
		media := ""
		if i == 1 {
			media = "soal-01.webp"
		}
		_, err = db.Exec(
			`INSERT INTO questions (exam_id, tipe, isi, opsi_json, kunci, poin, group_id, media) VALUES (?, 'pg', ?, ?, 'A', 10, ?, ?)`,
			examID, "Soal "+string(rune('0'+i)), opsi, gid, media,
		)
		if err != nil {
			t.Fatalf("insert question %d: %v", i, err)
		}
	}

	authSvc := auth.NewService(st)
	examSvc := exam.NewService(st)
	srv := NewServer(st, authSvc, examSvc, mediaDir, nil)

	return &testEnv{
		st:      st,
		authSvc: authSvc,
		examSvc: examSvc,
		srv:     srv,
		handler: srv.Handler(),
		media:   mediaDir,
		examID:  examID,
		token:   token,
	}
}

func (e *testEnv) loginStudent(t *testing.T, nis, token string) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"nis": nis, "token": token})
	req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s failed: status=%d body=%s", nis, rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			if !c.HttpOnly {
				t.Fatalf("expected HttpOnly cookie")
			}
			return c
		}
	}
	t.Fatalf("missing session cookie")
	return nil
}

func TestHealthz(t *testing.T) {
	env := setupTestEnv(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestLoginSingleActiveSessionPerStudent(t *testing.T) {
	env := setupTestEnv(t)

	// First login succeeds
	cookie1 := env.loginStudent(t, "NIS0001", env.token)

	// Second login for the same student invalidates cookie1
	cookie2 := env.loginStudent(t, "NIS0001", env.token)

	// Old cookie must be rejected
	req1 := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	req1.AddCookie(cookie1)
	rec1 := httptest.NewRecorder()
	env.handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusUnauthorized {
		t.Fatalf("expected old session to be 401, got %d", rec1.Code)
	}

	// New cookie must succeed
	req2 := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	req2.AddCookie(cookie2)
	rec2 := httptest.NewRecorder()
	env.handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected new session to be 200, got %d: %s", rec2.Code, rec2.Body.String())
	}
}

func TestAdminLoginAndStudentRouteForbidden(t *testing.T) {
	env := setupTestEnv(t)

	// Wrong password -> 401
	badBody, _ := json.Marshal(map[string]string{"nis": "admin", "password": "wrong"})
	reqBad := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(badBody))
	recBad := httptest.NewRecorder()
	env.handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d", recBad.Code)
	}

	// Correct password -> 200
	goodBody, _ := json.Marshal(map[string]string{"nis": "admin", "password": "secret123"})
	reqGood := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(goodBody))
	recGood := httptest.NewRecorder()
	env.handler.ServeHTTP(recGood, reqGood)
	if recGood.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin login, got %d", recGood.Code)
	}
	var adminCookie *http.Cookie
	for _, c := range recGood.Result().Cookies() {
		if c.Name == auth.CookieName {
			adminCookie = c
		}
	}
	if adminCookie == nil {
		t.Fatalf("missing admin cookie")
	}

	// Admin cannot call student-only /start -> 403
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(adminCookie)
	recStart := httptest.NewRecorder()
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for admin on student route, got %d", recStart.Code)
	}
}

func TestStartExamIdempotentAndNoKunciLeak(t *testing.T) {
	env := setupTestEnv(t)
	cookie := env.loginStudent(t, "NIS0001", env.token)

	// First start
	req1 := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	req1.AddCookie(cookie)
	rec1 := httptest.NewRecorder()
	env.handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("start 1 failed: %d %s", rec1.Code, rec1.Body.String())
	}

	rawBody := rec1.Body.String()
	// Security rule: `kunci` MUST NEVER appear in student API response
	if strings.Contains(strings.ToLower(rawBody), "kunci") {
		t.Fatalf("SECURITY VIOLATION: response contains 'kunci': %s", rawBody)
	}

	var resp1 exam.StartResponse
	if err := json.Unmarshal([]byte(rawBody), &resp1); err != nil {
		t.Fatalf("decode start 1: %v", err)
	}
	if len(resp1.Questions) != 10 {
		t.Fatalf("expected 10 questions, got %d", len(resp1.Questions))
	}

	// Second start must be idempotent (same session_id, deadline, exact same question order)
	req2 := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	req2.AddCookie(cookie)
	rec2 := httptest.NewRecorder()
	env.handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("start 2 failed: %d", rec2.Code)
	}

	var resp2 exam.StartResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("decode start 2: %v", err)
	}
	if resp1.SessionID != resp2.SessionID {
		t.Fatalf("session_id changed: %d vs %d", resp1.SessionID, resp2.SessionID)
	}
	if resp1.DeadlineAt != resp2.DeadlineAt {
		t.Fatalf("deadline_at changed: %d vs %d", resp1.DeadlineAt, resp2.DeadlineAt)
	}
	for i := range resp1.Questions {
		if resp1.Questions[i].ID != resp2.Questions[i].ID {
			t.Fatalf("question order changed at index %d: %d vs %d", i, resp1.Questions[i].ID, resp2.Questions[i].ID)
		}
	}
}

func TestStartExamGzipAndMediaCache(t *testing.T) {
	env := setupTestEnv(t)
	cookie := env.loginStudent(t, "NIS0001", env.token)

	// Gzip on /start
	req := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	req.AddCookie(cookie)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip Content-Encoding, got %q", rec.Header().Get("Content-Encoding"))
	}
	gr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer gr.Close()
	unzipped, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("read gzip: %v", err)
	}
	if strings.Contains(strings.ToLower(string(unzipped)), "kunci") {
		t.Fatalf("SECURITY VIOLATION: gzipped response contains 'kunci'")
	}

	// Media static file with Cache-Control header
	mReq := httptest.NewRequest(http.MethodGet, "/media/soal-01.webp", nil)
	mRec := httptest.NewRecorder()
	env.handler.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for media, got %d", mRec.Code)
	}
	if !strings.Contains(mRec.Header().Get("Cache-Control"), "max-age=") {
		t.Fatalf("expected Cache-Control header on media, got %q", mRec.Header().Get("Cache-Control"))
	}
}
