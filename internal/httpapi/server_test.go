package httpapi

import (
	"bytes"
	"compress/gzip"
	"context"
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
	"cat-aida/internal/metrics"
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

	reg := metrics.NewRegistry()
	st, err := store.Open(store.Config{
		DBPath:   dbPath,
		SyncMode: "full",
		Metrics:  reg,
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
	srv := NewServer(st, authSvc, examSvc, ServerOptions{
		MediaDir:    mediaDir,
		DebugSecret: "test-debug-secret",
		Metrics:     reg,
	})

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

func TestAnswersHeartbeatSubmitAndCrossStudentIsolation(t *testing.T) {
	env := setupTestEnv(t)
	cookie1 := env.loginStudent(t, "NIS0001", env.token)
	cookie2 := env.loginStudent(t, "NIS0002", env.token)

	// Student 1 starts exam
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(cookie1)
	recStart := httptest.NewRecorder()
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("start failed: %d", recStart.Code)
	}
	var startResp exam.StartResponse
	_ = json.Unmarshal(recStart.Body.Bytes(), &startResp)
	sid := startResp.SessionID

	// Student 2 MUST NOT access student 1's session (answers, heartbeat, submit)
	ansPayload := `{"answers":[{"question_id":1,"jawaban":"A"}]}`
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPut, "/api/sessions/1/answers", ansPayload},
		{http.MethodPost, "/api/sessions/1/heartbeat", ""},
		{http.MethodPost, "/api/sessions/1/submit", ""},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.AddCookie(cookie2)
		rec := httptest.NewRecorder()
		env.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for student 2 on %s %s, got %d", tc.method, tc.path, rec.Code)
		}
	}

	// Student 1 saves 6 correct answers ('A') and 2 wrong answers ('B')
	var items []store.AnswerInput
	for i := int64(1); i <= 6; i++ {
		items = append(items, store.AnswerInput{QuestionID: i, Jawaban: "A"})
	}
	for i := int64(7); i <= 8; i++ {
		items = append(items, store.AnswerInput{QuestionID: i, Jawaban: "B"})
	}
	saveBody, _ := json.Marshal(map[string]any{"answers": items})
	reqSave := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", bytes.NewReader(saveBody))
	reqSave.AddCookie(cookie1)
	recSave := httptest.NewRecorder()
	env.handler.ServeHTTP(recSave, reqSave)
	if recSave.Code != http.StatusOK {
		t.Fatalf("save answers failed: %d %s", recSave.Code, recSave.Body.String())
	}
	var saveResp exam.SaveAnswersResponse
	_ = json.Unmarshal(recSave.Body.Bytes(), &saveResp)
	if saveResp.Saved != 8 {
		t.Fatalf("expected saved=8, got %d", saveResp.Saved)
	}

	// Resume via /start returns saved answers
	reqResume := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqResume.AddCookie(cookie1)
	recResume := httptest.NewRecorder()
	env.handler.ServeHTTP(recResume, reqResume)
	var resumeResp exam.StartResponse
	_ = json.Unmarshal(recResume.Body.Bytes(), &resumeResp)
	if len(resumeResp.Answers) != 8 {
		t.Fatalf("expected 8 resumed answers, got %d", len(resumeResp.Answers))
	}

	// Heartbeat works and returns remaining_seconds
	reqHB := httptest.NewRequest(http.MethodPost, "/api/sessions/1/heartbeat", nil)
	reqHB.AddCookie(cookie1)
	recHB := httptest.NewRecorder()
	env.handler.ServeHTTP(recHB, reqHB)
	if recHB.Code != http.StatusOK {
		t.Fatalf("heartbeat failed: %d %s", recHB.Code, recHB.Body.String())
	}
	var hbResp exam.HeartbeatResponse
	_ = json.Unmarshal(recHB.Body.Bytes(), &hbResp)
	if hbResp.RemainingSeconds <= 0 || hbResp.Status != "berjalan" {
		t.Fatalf("unexpected heartbeat response: %+v", hbResp)
	}

	// Submit is idempotent and scores 6 * 10 = 60
	for attempt := 1; attempt <= 2; attempt++ {
		reqSub := httptest.NewRequest(http.MethodPost, "/api/sessions/1/submit", nil)
		reqSub.AddCookie(cookie1)
		recSub := httptest.NewRecorder()
		env.handler.ServeHTTP(recSub, reqSub)
		if recSub.Code != http.StatusOK {
			t.Fatalf("submit attempt %d failed: %d %s", attempt, recSub.Code, recSub.Body.String())
		}
		var subResp exam.SubmitResponse
		_ = json.Unmarshal(recSub.Body.Bytes(), &subResp)
		if subResp.SessionID != sid || subResp.Status != "selesai" || subResp.Skor != 60 {
			t.Fatalf("submit attempt %d unexpected: %+v", attempt, subResp)
		}
	}

	// Saving answers after submit must be rejected (409)
	reqLate := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(ansPayload))
	reqLate.AddCookie(cookie1)
	recLate := httptest.NewRecorder()
	env.handler.ServeHTTP(recLate, reqLate)
	if recLate.Code != http.StatusConflict {
		t.Fatalf("expected 409 saving answers after submit, got %d", recLate.Code)
	}
}

func TestDeadlineEnforcementAndAutoSubmit(t *testing.T) {
	env := setupTestEnv(t)

	baseTime := time.Now()
	curTime := baseTime
	env.examSvc.SetNowFunc(func() time.Time { return curTime })

	cookie := env.loginStudent(t, "NIS0001", env.token)

	// Start exam (durasi = 60 menit -> deadline = baseTime + 3600s)
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(cookie)
	recStart := httptest.NewRecorder()
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("start failed: %d", recStart.Code)
	}

	// Within 5-second tolerance (deadline + 5s) -> still accepted
	curTime = baseTime.Add(3605 * time.Second)
	reqTol := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(`{"answers":[{"question_id":1,"jawaban":"A"},{"question_id":2,"jawaban":"A"}]}`))
	reqTol.AddCookie(cookie)
	recTol := httptest.NewRecorder()
	env.handler.ServeHTTP(recTol, reqTol)
	if recTol.Code != http.StatusOK {
		t.Fatalf("expected 200 within 5s tolerance, got %d: %s", recTol.Code, recTol.Body.String())
	}

	// Past 5-second tolerance (deadline + 6s) -> rejected with 409
	curTime = baseTime.Add(3606 * time.Second)
	reqLate := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(`{"answers":[{"question_id":3,"jawaban":"A"}]}`))
	reqLate.AddCookie(cookie)
	recLate := httptest.NewRecorder()
	env.handler.ServeHTTP(recLate, reqLate)
	if recLate.Code != http.StatusConflict {
		t.Fatalf("expected 409 past deadline+5s, got %d", recLate.Code)
	}

	// Auto-submit expired sessions grades the 2 correct answers (skor = 20)
	submitted, err := env.examSvc.AutoSubmitExpired(context.Background())
	if err != nil {
		t.Fatalf("AutoSubmitExpired: %v", err)
	}
	if submitted != 1 {
		t.Fatalf("expected 1 auto-submitted session, got %d", submitted)
	}

	sess, err := env.st.GetExamSessionByID(context.Background(), 1)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if sess.Status != "selesai" || !sess.Skor.Valid || sess.Skor.Float64 != 20 {
		t.Fatalf("unexpected auto-submitted session: status=%s skor=%+v", sess.Status, sess.Skor)
	}
}

func TestDebugStatsEndpoint(t *testing.T) {
	env := setupTestEnv(t)
	cookie := env.loginStudent(t, "NIS0001", env.token)

	// Start exam so active_sessions = 1
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(cookie)
	recStart := httptest.NewRecorder()
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("start failed: %d", recStart.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/debug/stats", nil)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /debug/stats, got %d", rec.Code)
	}

	var body struct {
		ActiveSessions int64                              `json:"active_sessions"`
		SQLiteSync     string                             `json:"sqlite_sync"`
		Writer         store.WriterStats                  `json:"writer"`
		Endpoints      map[string]metrics.HistogramSnapshot `json:"endpoints"`
		Memory         struct {
			AllocMB    float64 `json:"alloc_mb"`
			SysMB      float64 `json:"sys_mb"`
			Goroutines int     `json:"goroutines"`
		} `json:"memory"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode /debug/stats: %v", err)
	}
	if body.ActiveSessions != 1 {
		t.Fatalf("expected active_sessions=1, got %d", body.ActiveSessions)
	}
	if body.SQLiteSync != "FULL" {
		t.Fatalf("expected default sqlite_sync=FULL, got %q", body.SQLiteSync)
	}
	if body.Writer.TotalOps == 0 || body.Writer.TotalBatches == 0 {
		t.Fatalf("expected non-zero writer ops/batches, got %+v", body.Writer)
	}
	if body.Writer.QueueWait.Count == 0 || body.Writer.CommitDur.Count == 0 {
		t.Fatalf("expected non-zero writer histograms, got %+v", body.Writer)
	}
	if body.Endpoints["login"].Count == 0 || body.Endpoints["start"].Count == 0 {
		t.Fatalf("expected endpoint histograms for login/start, got %+v", body.Endpoints)
	}
	if body.Memory.SysMB <= 0 || body.Memory.Goroutines <= 0 {
		t.Fatalf("expected positive memory/goroutines, got %+v", body.Memory)
	}

	// Non-loopback without secret -> 403
	resetReqForbidden := httptest.NewRequest(http.MethodPost, "/debug/stats/reset", nil)
	resetReqForbidden.RemoteAddr = "192.168.1.55:12345"
	resetRecForbidden := httptest.NewRecorder()
	env.handler.ServeHTTP(resetRecForbidden, resetReqForbidden)
	if resetRecForbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on non-loopback reset without secret, got %d", resetRecForbidden.Code)
	}

	// Non-loopback WITH valid secret -> 200
	resetReqSecret := httptest.NewRequest(http.MethodPost, "/debug/stats/reset", nil)
	resetReqSecret.RemoteAddr = "192.168.1.55:12345"
	resetReqSecret.Header.Set("X-Debug-Secret", "test-debug-secret")
	resetRecSecret := httptest.NewRecorder()
	env.handler.ServeHTTP(resetRecSecret, resetReqSecret)
	if resetRecSecret.Code != http.StatusOK {
		t.Fatalf("expected 200 on reset with valid secret, got %d", resetRecSecret.Code)
	}

	// Verify counters were reset
	reqAfter := httptest.NewRequest(http.MethodGet, "/debug/stats", nil)
	recAfter := httptest.NewRecorder()
	env.handler.ServeHTTP(recAfter, reqAfter)
	var afterBody struct {
		Writer    store.WriterStats                    `json:"writer"`
		Endpoints map[string]metrics.HistogramSnapshot `json:"endpoints"`
	}
	_ = json.Unmarshal(recAfter.Body.Bytes(), &afterBody)
	if afterBody.Writer.TotalOps != 0 || afterBody.Endpoints["login"].Count != 0 {
		t.Fatalf("expected reset stats to be zero, got writer=%+v login=%+v", afterBody.Writer, afterBody.Endpoints["login"])
	}
}
