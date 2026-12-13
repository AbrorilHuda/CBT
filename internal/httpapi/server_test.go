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
	st          *store.Store
	authSvc     *auth.Service
	examSvc     *exam.Service
	rateLimiter *auth.LoginRateLimiter
	srv         *Server
	rawHandler  http.Handler
	handler     http.Handler
	media       string
	backupDir   string
	examID      int64
	token       string
	hmacSecret  string
	pins        map[string]string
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
	hmacSecret, err := st.EnsureHMACSecret(context.Background(), "test-hmac-secret-key")
	if err != nil {
		t.Fatalf("ensure hmac secret: %v", err)
	}
	pins := map[string]string{
		"NIS0001": "ABCD2345",
		"NIS0002": "EFGH6789",
	}

	db := st.WriteDB()
	_, err = db.Exec(`INSERT INTO users (nis, nama, role, password_hash, pin_hmac) VALUES ('admin', 'Admin', 'admin', ?, NULL)`, adminHash)
	if err != nil {
		t.Fatalf("insert admin: %v", err)
	}
	_, err = db.Exec(`INSERT INTO users (nis, nama, role, password_hash, pin_hmac) VALUES ('NIS0001', 'Budi', 'murid', NULL, ?)`, auth.ComputePinHMAC(pins["NIS0001"], hmacSecret))
	if err != nil {
		t.Fatalf("insert student 1: %v", err)
	}
	_, err = db.Exec(`INSERT INTO users (nis, nama, role, password_hash, pin_hmac) VALUES ('NIS0002', 'Siti', 'murid', NULL, ?)`, auth.ComputePinHMAC(pins["NIS0002"], hmacSecret))
	if err != nil {
		t.Fatalf("insert student 2: %v", err)
	}

	now := time.Now().Unix()
	token := "TOK123"
	res, err := db.Exec(
		`INSERT INTO exams (judul, durasi_menit, mulai, selesai, token, token_active, settings_json) VALUES ('Ujian Test', 60, ?, ?, ?, 1, '{}')`,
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

	backupDir := filepath.Join(dir, "backups")
	authSvc := auth.NewService(st, auth.ServiceOptions{
		HMACSecret:      hmacSecret,
		ActiveWindowSec: 90,
	})
	rl := auth.NewLoginRateLimiter(5, 60*time.Second)
	examSvc := exam.NewService(st)
	adminCIDRs, _ := ParseAdminCIDRs("127.0.0.1/32,::1/128")
	srv := NewServer(st, authSvc, examSvc, ServerOptions{
		MediaDir:    mediaDir,
		DebugSecret: "test-debug-secret",
		AdminCIDRs:  adminCIDRs,
		BackupDir:   backupDir,
		BackupKeep:  3,
		Metrics:     reg,
		RateLimiter: rl,
	})

	rawH := srv.Handler()
	// Convenience wrapper for existing tests that automatically attaches X-CAT-Client and defaults
	// RemoteAddr to localhost (since httptest.NewRequest uses 192.0.2.1:1234).
	// Security tests use rawHandler directly to verify CSRF and CIDR rejections.
	wrappedH := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(CSRFHeaderName) == "" {
			r.Header.Set(CSRFHeaderName, "go-test")
		}
		if r.RemoteAddr == "" || strings.HasPrefix(r.RemoteAddr, "192.0.2.") {
			r.RemoteAddr = "127.0.0.1:55555"
		}
		rawH.ServeHTTP(w, r)
	})

	return &testEnv{
		st:          st,
		authSvc:     authSvc,
		examSvc:     examSvc,
		rateLimiter: rl,
		srv:         srv,
		rawHandler:  rawH,
		handler:     wrappedH,
		media:       mediaDir,
		backupDir:   backupDir,
		examID:      examID,
		token:       token,
		hmacSecret:  hmacSecret,
		pins:        pins,
	}
}

func (e *testEnv) loginStudentDevice(t *testing.T, nis, pin, token, deviceID string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]string{
		"nis":         nis,
		"pin":         pin,
		"token_ujian": token,
		"device_id":   deviceID,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "10.1.1.10:50000"
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) loginStudent(t *testing.T, nis, token string) *http.Cookie {
	t.Helper()
	rec := e.loginStudentDevice(t, nis, e.pins[nis], token, "dev-"+nis)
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

func (e *testEnv) loginAdmin(t *testing.T) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"nis": "admin", "password": "secret123", "device_id": "admin-dev"})
	req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:50001"
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin login failed: %d %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	t.Fatalf("missing admin cookie")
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
	if resp1.Status != store.StatusMenungguSiap || resp1.DeadlineAt != nil || resp1.StartedAt != nil {
		t.Fatalf("expected menunggu_siap with nil started/deadline before ready, got status=%s started=%v deadline=%v", resp1.Status, resp1.StartedAt, resp1.DeadlineAt)
	}
	if resp1.DurasiDetik != 3600 || resp1.RemainingSeconds != 3600 {
		t.Fatalf("expected durasi_detik=3600 remaining=3600, got %d / %d", resp1.DurasiDetik, resp1.RemainingSeconds)
	}
	if resp2.Status != store.StatusMenungguSiap || resp2.DeadlineAt != nil {
		t.Fatalf("expected idempotent menunggu_siap on second start, got status=%s deadline=%v", resp2.Status, resp2.DeadlineAt)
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

	// Small response (< 1 KB) like /healthz MUST NOT be gzipped even with Accept-Encoding: gzip (B4)
	hReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	hReq.Header.Set("Accept-Encoding", "gzip")
	hRec := httptest.NewRecorder()
	env.handler.ServeHTTP(hRec, hReq)
	if hRec.Code != http.StatusOK || hRec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("expected small <1KB response to skip gzip, got status=%d enc=%q", hRec.Code, hRec.Header().Get("Content-Encoding"))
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

	// Saving answers before /ready MUST be rejected (409 session_not_ready)
	ansPayload := `{"answers":[{"question_id":1,"jawaban":"A","seq":1}]}`
	reqPreReady := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(ansPayload))
	reqPreReady.AddCookie(cookie1)
	recPreReady := httptest.NewRecorder()
	env.handler.ServeHTTP(recPreReady, reqPreReady)
	if recPreReady.Code != http.StatusConflict || !strings.Contains(recPreReady.Body.String(), `"session_not_ready"`) {
		t.Fatalf("expected 409 session_not_ready before /ready, got %d %s", recPreReady.Code, recPreReady.Body.String())
	}

	// Student 1 calls /ready to start timer
	reqReady := httptest.NewRequest(http.MethodPost, "/api/sessions/1/ready", nil)
	reqReady.AddCookie(cookie1)
	recReady := httptest.NewRecorder()
	env.handler.ServeHTTP(recReady, reqReady)
	if recReady.Code != http.StatusOK {
		t.Fatalf("ready failed: %d %s", recReady.Code, recReady.Body.String())
	}

	// Student 2 MUST NOT access student 1's session (ready, answers, heartbeat, submit)
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/sessions/1/ready", ""},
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
		items = append(items, store.AnswerInput{QuestionID: i, Jawaban: "A", Seq: 1})
	}
	for i := int64(7); i <= 8; i++ {
		items = append(items, store.AnswerInput{QuestionID: i, Jawaban: "B", Seq: 1})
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

	// Start exam -> menunggu_siap (timer not started yet)
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(cookie)
	recStart := httptest.NewRecorder()
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("start failed: %d", recStart.Code)
	}

	// Ready starts the timer (durasi = 60 menit -> deadline = baseTime + 3600s)
	reqReady := httptest.NewRequest(http.MethodPost, "/api/sessions/1/ready", nil)
	reqReady.AddCookie(cookie)
	recReady := httptest.NewRecorder()
	env.handler.ServeHTTP(recReady, reqReady)
	if recReady.Code != http.StatusOK {
		t.Fatalf("ready failed: %d %s", recReady.Code, recReady.Body.String())
	}

	// Within 5-second tolerance (deadline + 5s) -> still accepted
	curTime = baseTime.Add(3605 * time.Second)
	reqTol := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(`{"answers":[{"question_id":1,"jawaban":"A","seq":1},{"question_id":2,"jawaban":"A","seq":1}]}`))
	reqTol.AddCookie(cookie)
	recTol := httptest.NewRecorder()
	env.handler.ServeHTTP(recTol, reqTol)
	if recTol.Code != http.StatusOK {
		t.Fatalf("expected 200 within 5s tolerance, got %d: %s", recTol.Code, recTol.Body.String())
	}

	// Past 5-second tolerance (deadline + 6s) -> rejected with 409
	curTime = baseTime.Add(3606 * time.Second)
	reqLate := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(`{"answers":[{"question_id":3,"jawaban":"A","seq":1}]}`))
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

	// Start + ready so active_sessions = 1
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(cookie)
	recStart := httptest.NewRecorder()
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("start failed: %d", recStart.Code)
	}
	reqReady := httptest.NewRequest(http.MethodPost, "/api/sessions/1/ready", nil)
	reqReady.AddCookie(cookie)
	recReady := httptest.NewRecorder()
	env.handler.ServeHTTP(recReady, reqReady)
	if recReady.Code != http.StatusOK {
		t.Fatalf("ready failed: %d", recReady.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/debug/stats", nil)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /debug/stats, got %d", rec.Code)
	}

	var body struct {
		ActiveSessions int64                               `json:"active_sessions"`
		SQLiteSync     string                              `json:"sqlite_sync"`
		Writer         store.WriterStats                   `json:"writer"`
		Endpoints      map[string]metrics.EndpointSnapshot `json:"endpoints"`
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
	if body.Endpoints["login"].WriterQueueWait == nil || body.Endpoints["login"].WriterCommit == nil {
		t.Fatalf("expected per-endpoint writer histograms on login, got %+v", body.Endpoints["login"])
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

func TestStudentPINRequiredAndDeviceTakeoverPolicy(t *testing.T) {
	env := setupTestEnv(t)
	base := time.Now()
	cur := base
	env.authSvc.SetNowFunc(func() time.Time { return cur })

	// 1. Student B cannot login as Student A without Student A's PIN (or with wrong PIN)
	recNoPin := env.loginStudentDevice(t, "NIS0001", "", env.token, "dev-attacker")
	if recNoPin.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without PIN, got %d", recNoPin.Code)
	}
	recWrongPin := env.loginStudentDevice(t, "NIS0001", env.pins["NIS0002"], env.token, "dev-attacker")
	if recWrongPin.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with another student's PIN, got %d", recWrongPin.Code)
	}

	// 2. Legitimate login on dev-1 succeeds
	rec1 := env.loginStudentDevice(t, "NIS0001", env.pins["NIS0001"], env.token, "dev-1")
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 on dev-1, got %d: %s", rec1.Code, rec1.Body.String())
	}
	var cookieDev1 *http.Cookie
	for _, c := range rec1.Result().Cookies() {
		if c.Name == auth.CookieName {
			cookieDev1 = c
		}
	}

	// 3. Another device (dev-2) trying to take over while dev-1 is active (<90s) -> 409 needs_release
	recTakeover := env.loginStudentDevice(t, "NIS0001", env.pins["NIS0001"], env.token, "dev-2")
	if recTakeover.Code != http.StatusConflict {
		t.Fatalf("expected 409 needs_release from different device while active, got %d: %s", recTakeover.Code, recTakeover.Body.String())
	}
	if !strings.Contains(recTakeover.Body.String(), `"needs_release"`) {
		t.Fatalf("expected code=needs_release in body, got %s", recTakeover.Body.String())
	}

	// dev-1's session MUST still work!
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(cookieDev1)
	recStart := httptest.NewRecorder()
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("expected dev-1 session to remain valid after rejected takeover, got %d", recStart.Code)
	}

	// 4. Proktor releases NIS0001 (user_id=2) -> dev-2 can now login immediately
	adminCookie := env.loginAdmin(t)
	reqRel := httptest.NewRequest(http.MethodPost, "/api/proktor/users/2/release", nil)
	reqRel.AddCookie(adminCookie)
	recRel := httptest.NewRecorder()
	env.handler.ServeHTTP(recRel, reqRel)
	if recRel.Code != http.StatusOK {
		t.Fatalf("expected 200 from proktor release, got %d: %s", recRel.Code, recRel.Body.String())
	}

	recDev2 := env.loginStudentDevice(t, "NIS0001", env.pins["NIS0001"], env.token, "dev-2")
	if recDev2.Code != http.StatusOK {
		t.Fatalf("expected 200 for dev-2 after proktor release, got %d: %s", recDev2.Code, recDev2.Body.String())
	}

	// 5. After >90s of silence, dev-3 can take over automatically without proktor release
	cur = base.Add(95 * time.Second)
	recDev3 := env.loginStudentDevice(t, "NIS0001", env.pins["NIS0001"], env.token, "dev-3")
	if recDev3.Code != http.StatusOK {
		t.Fatalf("expected 200 for dev-3 after >90s silence, got %d: %s", recDev3.Code, recDev3.Body.String())
	}
}

func TestProktorExamTokenToggleAndLoginRateLimit(t *testing.T) {
	env := setupTestEnv(t)
	adminCookie := env.loginAdmin(t)

	// Proktor closes exam token gate
	reqClose := httptest.NewRequest(http.MethodPost, "/api/proktor/exams/1/token", strings.NewReader(`{"active":false}`))
	reqClose.AddCookie(adminCookie)
	recClose := httptest.NewRecorder()
	env.handler.ServeHTTP(recClose, reqClose)
	if recClose.Code != http.StatusOK {
		t.Fatalf("expected 200 closing exam token, got %d: %s", recClose.Code, recClose.Body.String())
	}

	// Student login must fail while gate is closed
	recClosed := env.loginStudentDevice(t, "NIS0001", env.pins["NIS0001"], env.token, "dev-1")
	if recClosed.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when exam token gate is closed, got %d", recClosed.Code)
	}

	// Proktor re-opens gate
	reqOpen := httptest.NewRequest(http.MethodPost, "/api/proktor/exams/1/token", strings.NewReader(`{"active":true}`))
	reqOpen.AddCookie(adminCookie)
	recOpen := httptest.NewRecorder()
	env.handler.ServeHTTP(recOpen, reqOpen)
	if recOpen.Code != http.StatusOK {
		t.Fatalf("expected 200 opening exam token, got %d", recOpen.Code)
	}

	// Rate limit: 5 failed attempts on NIS0002 (from a fresh IP) -> 6th attempt returns 429 Too Many Requests
	env2 := setupTestEnv(t)
	for i := 0; i < 5; i++ {
		rec := env2.loginStudentDevice(t, "NIS0002", "WRONGPIN", env2.token, "dev-x")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, rec.Code)
		}
	}
	recBlocked := env2.loginStudentDevice(t, "NIS0002", env2.pins["NIS0002"], env2.token, "dev-x")
	if recBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 5 failed attempts, got %d: %s", recBlocked.Code, recBlocked.Body.String())
	}
	if recBlocked.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}
}

func TestGladiModeSecurityDashboardAndQR(t *testing.T) {
	env := setupTestEnv(t)

	// 1. Disabled by default -> /gladi and /api/gladi/pack return 404
	recOff := httptest.NewRecorder()
	env.handler.ServeHTTP(recOff, httptest.NewRequest(http.MethodGet, "/gladi", nil))
	if recOff.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when gladi disabled, got %d", recOff.Code)
	}

	// 2. Dashboard requires admin/proktor auth -> 401 without cookie
	recDashUnauth := httptest.NewRecorder()
	env.handler.ServeHTTP(recDashUnauth, httptest.NewRequest(http.MethodGet, "/gladi/dashboard", nil))
	if recDashUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /gladi/dashboard without login, got %d", recDashUnauth.Code)
	}

	// 3. Admin enables gladi via /api/proktor/gladi/config
	adminCookie := env.loginAdmin(t)
	reqToggle := httptest.NewRequest(http.MethodPost, "/api/proktor/gladi/config", strings.NewReader(`{"enabled":true,"exam_id":1}`))
	reqToggle.AddCookie(adminCookie)
	recToggle := httptest.NewRecorder()
	env.handler.ServeHTTP(recToggle, reqToggle)
	if recToggle.Code != http.StatusOK {
		t.Fatalf("expected 200 enabling gladi, got %d: %s", recToggle.Code, recToggle.Body.String())
	}

	// 4. GET /gladi returns embedded HTML page
	recPage := httptest.NewRecorder()
	env.handler.ServeHTTP(recPage, httptest.NewRequest(http.MethodGet, "/gladi", nil))
	if recPage.Code != http.StatusOK || !strings.Contains(recPage.Body.String(), "Gladi") {
		t.Fatalf("expected 200 HTML on /gladi, got %d", recPage.Code)
	}

	// 5. GET /api/gladi/pack returns exam questions WITHOUT `kunci`
	recPack := httptest.NewRecorder()
	env.handler.ServeHTTP(recPack, httptest.NewRequest(http.MethodGet, "/api/gladi/pack", nil))
	if recPack.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/gladi/pack, got %d: %s", recPack.Code, recPack.Body.String())
	}
	if strings.Contains(strings.ToLower(recPack.Body.String()), "kunci") {
		t.Fatalf("SECURITY VIOLATION: /api/gladi/pack leaked 'kunci': %s", recPack.Body.String())
	}

	// 6. Gladi answer, heartbeat, and report submission
	recAns := httptest.NewRecorder()
	env.handler.ServeHTTP(recAns, httptest.NewRequest(http.MethodPut, "/api/gladi/answer", strings.NewReader(`{"device_id":"hp-test-1","question_id":1,"jawaban":"A"}`)))
	if recAns.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/gladi/answer, got %d", recAns.Code)
	}
	recHB := httptest.NewRecorder()
	env.handler.ServeHTTP(recHB, httptest.NewRequest(http.MethodPost, "/api/gladi/heartbeat", strings.NewReader(`{"device_id":"hp-test-1"}`)))
	if recHB.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/gladi/heartbeat, got %d", recHB.Code)
	}
	recRep := httptest.NewRecorder()
	env.handler.ServeHTTP(recRep, httptest.NewRequest(http.MethodPost, "/api/gladi/report", strings.NewReader(`{"device_id":"hp-test-1","user_agent":"Android","download_ms":1250,"download_bytes":1500000,"save_p50_ms":4.5,"save_p95_ms":9.2,"retries":0,"failures":0}`)))
	if recRep.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/gladi/report, got %d: %s", recRep.Code, recRep.Body.String())
	}

	// 7. Admin summary shows 1 device, green traffic light; then clear works
	reqSum := httptest.NewRequest(http.MethodGet, "/api/gladi/summary", nil)
	reqSum.AddCookie(adminCookie)
	recSum := httptest.NewRecorder()
	env.handler.ServeHTTP(recSum, reqSum)
	if recSum.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/gladi/summary, got %d", recSum.Code)
	}
	var sumOut struct {
		DeviceCount  int    `json:"device_count"`
		TrafficLight string `json:"traffic_light"`
	}
	_ = json.Unmarshal(recSum.Body.Bytes(), &sumOut)
	if sumOut.DeviceCount != 1 || sumOut.TrafficLight != "green" {
		t.Fatalf("expected device_count=1 traffic_light=green, got %+v", sumOut)
	}

	reqClr := httptest.NewRequest(http.MethodDelete, "/api/gladi/reports", nil)
	reqClr.AddCookie(adminCookie)
	recClr := httptest.NewRecorder()
	env.handler.ServeHTTP(recClr, reqClr)
	if recClr.Code != http.StatusOK {
		t.Fatalf("expected 200 on DELETE /api/gladi/reports, got %d", recClr.Code)
	}

	// 8. QR PNG endpoint returns valid PNG magic bytes
	recQR := httptest.NewRecorder()
	env.handler.ServeHTTP(recQR, httptest.NewRequest(http.MethodGet, "/qr", nil))
	if recQR.Code != http.StatusOK || recQR.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected 200 image/png on /qr, got %d %q", recQR.Code, recQR.Header().Get("Content-Type"))
	}
	if !bytes.HasPrefix(recQR.Body.Bytes(), []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("expected valid PNG header on /qr")
	}
}

func TestReadyIdempotentWaitingTimeoutAndExamWindow(t *testing.T) {
	env := setupTestEnv(t)
	base := time.Now()
	cur := base
	env.examSvc.SetNowFunc(func() time.Time { return cur })
	env.examSvc.SetWaitingTimeout(30 * time.Minute)

	cookie1 := env.loginStudent(t, "NIS0001", env.token)
	cookie2 := env.loginStudent(t, "NIS0002", env.token)

	// Student 1 starts -> menunggu_siap; auto-submit must NOT touch it even after 2 hours
	recS1 := httptest.NewRecorder()
	reqS1 := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqS1.AddCookie(cookie1)
	env.handler.ServeHTTP(recS1, reqS1)
	if recS1.Code != http.StatusOK {
		t.Fatalf("start 1 failed: %d", recS1.Code)
	}

	// Ready at base+10s sets deadline = (base+10s) + 3600s; second ready at base+40s returns identical values
	cur = base.Add(10 * time.Second)
	recR1 := httptest.NewRecorder()
	reqR1 := httptest.NewRequest(http.MethodPost, "/api/sessions/1/ready", nil)
	reqR1.AddCookie(cookie1)
	env.handler.ServeHTTP(recR1, reqR1)
	if recR1.Code != http.StatusOK {
		t.Fatalf("ready 1 failed: %d %s", recR1.Code, recR1.Body.String())
	}
	var ready1 exam.ReadyResponse
	_ = json.Unmarshal(recR1.Body.Bytes(), &ready1)
	if ready1.Status != store.StatusBerjalan || ready1.StartedAt == nil || ready1.DeadlineAt == nil {
		t.Fatalf("unexpected ready1: %+v", ready1)
	}
	if *ready1.DeadlineAt != *ready1.StartedAt+3600 {
		t.Fatalf("expected deadline = started + 3600, got %d vs %d", *ready1.DeadlineAt, *ready1.StartedAt)
	}

	cur = base.Add(40 * time.Second)
	recR2 := httptest.NewRecorder()
	reqR2 := httptest.NewRequest(http.MethodPost, "/api/sessions/1/ready", nil)
	reqR2.AddCookie(cookie1)
	env.handler.ServeHTTP(recR2, reqR2)
	var ready2 exam.ReadyResponse
	_ = json.Unmarshal(recR2.Body.Bytes(), &ready2)
	if *ready2.StartedAt != *ready1.StartedAt || *ready2.DeadlineAt != *ready1.DeadlineAt {
		t.Fatalf("ready not idempotent: %+v vs %+v", ready1, ready2)
	}
	if ready2.RemainingSeconds != 3570 {
		t.Fatalf("expected remaining_seconds=3570, got %d", ready2.RemainingSeconds)
	}

	// Student 2 starts and stays in menunggu_siap; AutoSubmitExpired ignores it, CancelStaleWaiting cancels it after 30m
	cur = base
	recS2 := httptest.NewRecorder()
	reqS2 := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqS2.AddCookie(cookie2)
	env.handler.ServeHTTP(recS2, reqS2)

	cur = base.Add(31 * time.Minute)
	autoN, err := env.examSvc.AutoSubmitExpired(context.Background())
	if err != nil || autoN != 0 {
		t.Fatalf("auto-submit must not touch menunggu_siap, got n=%d err=%v", autoN, err)
	}
	cancelled, err := env.examSvc.CancelStaleWaiting(context.Background())
	if err != nil || cancelled != 1 {
		t.Fatalf("expected 1 stale waiting session cancelled, got n=%d err=%v", cancelled, err)
	}

	// Outside exam window -> start is rejected with 403 exam_not_open
	cur = base.Add(2 * time.Hour) // exam selesai = base + 1h
	recClosed := httptest.NewRecorder()
	reqClosed := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqClosed.AddCookie(cookie2)
	env.handler.ServeHTTP(recClosed, reqClosed)
	if recClosed.Code != http.StatusForbidden || !strings.Contains(recClosed.Body.String(), `"exam_not_open"`) {
		t.Fatalf("expected 403 exam_not_open outside window, got %d %s", recClosed.Code, recClosed.Body.String())
	}
}

func TestMixedQuestionTypesEssayAndNoKunciLeak(t *testing.T) {
	env := setupTestEnv(t)
	env.examSvc.SetMaxEssayLen(50)

	// Add 2 essay questions with secret rubrics to exam 1
	db := env.st.WriteDB()
	resE1, err := db.Exec(`INSERT INTO questions (exam_id, tipe, isi, opsi_json, kunci, poin, media) VALUES (1, 'esai', 'Jelaskan fotosintesis', '[]', 'KUNCI_RAHASIA_ESAI_1', 25, '')`)
	if err != nil {
		t.Fatalf("insert essay 1: %v", err)
	}
	e1ID, _ := resE1.LastInsertId()
	resE2, err := db.Exec(`INSERT INTO questions (exam_id, tipe, isi, opsi_json, kunci, poin, media) VALUES (1, 'esai', 'Sebutkan 3 contoh energi', '[]', 'KUNCI_RAHASIA_ESAI_2', 25, '')`)
	if err != nil {
		t.Fatalf("insert essay 2: %v", err)
	}
	e2ID, _ := resE2.LastInsertId()

	cookie := env.loginStudent(t, "NIS0001", env.token)

	// 1. Start returns mixed PG + essay questions; NO `kunci` or secret rubric may appear anywhere
	recStart := httptest.NewRecorder()
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(cookie)
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("start failed: %d %s", recStart.Code, recStart.Body.String())
	}
	rawStart := recStart.Body.String()
	if strings.Contains(strings.ToLower(rawStart), "kunci") || strings.Contains(rawStart, "KUNCI_RAHASIA_ESAI") {
		t.Fatalf("SECURITY VIOLATION: start leaked essay/pg kunci: %s", rawStart)
	}

	var startOut exam.StartResponse
	_ = json.Unmarshal([]byte(rawStart), &startOut)
	pgSeen, essaySeen := 0, 0
	for _, q := range startOut.Questions {
		switch q.Tipe {
		case store.QuestionTypePG:
			pgSeen++
			if len(q.Opsi) == 0 {
				t.Fatalf("expected options for pilihan_ganda question %d", q.ID)
			}
		case store.QuestionTypeEsai:
			essaySeen++
			if len(q.Opsi) != 0 {
				t.Fatalf("expected no options for esai question %d, got %s", q.ID, string(q.Opsi))
			}
			if q.MaxLength != 50 {
				t.Fatalf("expected max_length=50 for esai, got %d", q.MaxLength)
			}
		}
	}
	if pgSeen != 10 || essaySeen != 2 {
		t.Fatalf("expected 10 PG + 2 essay, got %d PG + %d essay", pgSeen, essaySeen)
	}

	// Ready session
	recReady := httptest.NewRecorder()
	reqReady := httptest.NewRequest(http.MethodPost, "/api/sessions/1/ready", nil)
	reqReady.AddCookie(cookie)
	env.handler.ServeHTTP(recReady, reqReady)
	if recReady.Code != http.StatusOK {
		t.Fatalf("ready failed: %d", recReady.Code)
	}

	// 2. Essay exceeding max_length (51 runes) is rejected with 400 answer_too_long
	tooLong, _ := json.Marshal(map[string]any{
		"answers": []store.AnswerInput{{QuestionID: e1ID, Jawaban: strings.Repeat("a", 51), Seq: 1}},
	})
	recLong := httptest.NewRecorder()
	reqLong := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", bytes.NewReader(tooLong))
	reqLong.AddCookie(cookie)
	env.handler.ServeHTTP(recLong, reqLong)
	if recLong.Code != http.StatusBadRequest || !strings.Contains(recLong.Body.String(), `"answer_too_long"`) {
		t.Fatalf("expected 400 answer_too_long, got %d %s", recLong.Code, recLong.Body.String())
	}

	// 3. Save 3 correct PG (3*10=30), 1 wrong PG, and 2 valid essay answers
	saveBody, _ := json.Marshal(map[string]any{
		"answers": []store.AnswerInput{
			{QuestionID: 1, Jawaban: "A", Seq: 1},
			{QuestionID: 2, Jawaban: "A", Seq: 1},
			{QuestionID: 3, Jawaban: "A", Seq: 1},
			{QuestionID: 4, Jawaban: "B", Seq: 1},
			{QuestionID: e1ID, Jawaban: "Proses tumbuhan membuat makanan", Seq: 1},
			{QuestionID: e2ID, Jawaban: "Air, angin, surya", Seq: 1},
		},
	})
	recSave := httptest.NewRecorder()
	reqSave := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", bytes.NewReader(saveBody))
	reqSave.AddCookie(cookie)
	env.handler.ServeHTTP(recSave, reqSave)
	if recSave.Code != http.StatusOK {
		t.Fatalf("save mixed answers failed: %d %s", recSave.Code, recSave.Body.String())
	}

	// 4. Submit mixed exam -> status=menunggu_koreksi, provisional skor=30, idempotent
	for attempt := 1; attempt <= 2; attempt++ {
		recSub := httptest.NewRecorder()
		reqSub := httptest.NewRequest(http.MethodPost, "/api/sessions/1/submit", nil)
		reqSub.AddCookie(cookie)
		env.handler.ServeHTTP(recSub, reqSub)
		if recSub.Code != http.StatusOK {
			t.Fatalf("submit %d failed: %d %s", attempt, recSub.Code, recSub.Body.String())
		}
		var sub exam.SubmitResponse
		_ = json.Unmarshal(recSub.Body.Bytes(), &sub)
		if sub.Status != store.StatusMenungguKoreksi || sub.Skor != 30 || !sub.NeedsManualGrading {
			t.Fatalf("submit %d unexpected: %+v", attempt, sub)
		}
	}

	// Verify essay answers are flagged koreksi_status='menunggu' in DB
	saved, err := env.st.ListAnswersBySession(context.Background(), 1)
	if err != nil {
		t.Fatalf("list answers: %v", err)
	}
	essayWaiting := 0
	for _, a := range saved {
		if (a.QuestionID == e1ID || a.QuestionID == e2ID) && a.KoreksiStatus == store.KoreksiStatusMenunggu {
			essayWaiting++
		}
	}
	if essayWaiting != 2 {
		t.Fatalf("expected 2 essay answers marked menunggu, got %d", essayWaiting)
	}
}

func TestSetupWizardOnlyActiveWhenNoAdminAndSPARoutes(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(store.Config{DBPath: filepath.Join(dir, "fresh.db"), SyncMode: "full"})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	secret, _ := st.EnsureHMACSecret(context.Background(), "")
	authSvc := auth.NewService(st, auth.ServiceOptions{HMACSecret: secret})
	examSvc := exam.NewService(st)
	srv := NewServer(st, authSvc, examSvc, ServerOptions{})
	h := srv.Handler()

	// 1. Fresh DB (no admin) -> GET /setup returns 200 HTML from localhost
	recPage := httptest.NewRecorder()
	reqPage := httptest.NewRequest(http.MethodGet, "/setup", nil)
	reqPage.RemoteAddr = "127.0.0.1:50000"
	h.ServeHTTP(recPage, reqPage)
	if recPage.Code != http.StatusOK || !strings.Contains(recPage.Body.String(), "Wizard Setup Awal") {
		t.Fatalf("expected 200 setup page on fresh DB, got %d %s", recPage.Code, recPage.Body.String())
	}

	// 2. POST /api/setup creates first admin
	recCreate := httptest.NewRecorder()
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/setup", strings.NewReader(`{"nis":"admin","nama":"Admin Awal","password":"supersecret123"}`))
	reqCreate.RemoteAddr = "127.0.0.1:50000"
	reqCreate.Header.Set(CSRFHeaderName, "setup-test")
	h.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating initial admin, got %d %s", recCreate.Code, recCreate.Body.String())
	}

	// 3. After admin exists -> GET /setup returns 404 and POST /api/setup returns 409
	recPageAfter := httptest.NewRecorder()
	reqPageAfter := httptest.NewRequest(http.MethodGet, "/setup", nil)
	reqPageAfter.RemoteAddr = "127.0.0.1:50000"
	h.ServeHTTP(recPageAfter, reqPageAfter)
	if recPageAfter.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on /setup after admin exists, got %d", recPageAfter.Code)
	}
	recCreateAfter := httptest.NewRecorder()
	reqCreateAfter := httptest.NewRequest(http.MethodPost, "/api/setup", strings.NewReader(`{"nis":"admin2","password":"supersecret123"}`))
	reqCreateAfter.RemoteAddr = "127.0.0.1:50000"
	reqCreateAfter.Header.Set(CSRFHeaderName, "setup-test")
	h.ServeHTTP(recCreateAfter, reqCreateAfter)
	if recCreateAfter.Code != http.StatusConflict {
		t.Fatalf("expected 409 on second /api/setup, got %d", recCreateAfter.Code)
	}

	// 4. SPA routes work and unknown /api/* returns JSON 404 (not HTML)
	recRoot := httptest.NewRecorder()
	h.ServeHTTP(recRoot, httptest.NewRequest(http.MethodGet, "/", nil))
	if recRoot.Code != http.StatusOK || !strings.Contains(recRoot.Body.String(), "Aplikasi Murid") {
		t.Fatalf("expected student SPA on /, got %d", recRoot.Code)
	}
	recAPI404 := httptest.NewRecorder()
	h.ServeHTTP(recAPI404, httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil))
	if recAPI404.Code != http.StatusNotFound || !strings.Contains(recAPI404.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected JSON 404 on unknown /api/*, got %d %q", recAPI404.Code, recAPI404.Header().Get("Content-Type"))
	}
}

func TestSecurityCIDRCSRFAndAdminBackup(t *testing.T) {
	env := setupTestEnv(t)

	// 1. State-changing /api/* without X-CAT-Client header -> 403 csrf_header_required
	body, _ := json.Marshal(map[string]string{
		"nis": "NIS0001", "pin": env.pins["NIS0001"], "token_ujian": env.token, "device_id": "d1",
	})
	reqNoCSRF := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	reqNoCSRF.RemoteAddr = "127.0.0.1:50000"
	recNoCSRF := httptest.NewRecorder()
	env.rawHandler.ServeHTTP(recNoCSRF, reqNoCSRF)
	if recNoCSRF.Code != http.StatusForbidden || !strings.Contains(recNoCSRF.Body.String(), `"csrf_header_required"`) {
		t.Fatalf("expected 403 csrf_header_required without X-CAT-Client, got %d %s", recNoCSRF.Code, recNoCSRF.Body.String())
	}

	// 2. Login cookie MUST be HttpOnly and SameSite=Strict
	reqLogin := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	reqLogin.RemoteAddr = "127.0.0.1:50000"
	reqLogin.Header.Set(CSRFHeaderName, "student-web")
	recLogin := httptest.NewRecorder()
	env.rawHandler.ServeHTTP(recLogin, reqLogin)
	if recLogin.Code != http.StatusOK {
		t.Fatalf("login failed: %d", recLogin.Code)
	}
	var sessCookie *http.Cookie
	for _, c := range recLogin.Result().Cookies() {
		if c.Name == auth.CookieName {
			sessCookie = c
		}
	}
	if sessCookie == nil || !sessCookie.HttpOnly || sessCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected HttpOnly + SameSite=Strict cookie, got %+v", sessCookie)
	}

	// 3. Panel and admin endpoints from non-allowed IP (e.g. student phone on WiFi) -> 403 admin_cidr_denied
	adminCookie := env.loginAdmin(t)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/panel"},
		{http.MethodGet, "/panel/exams"},
		{http.MethodGet, "/gladi/dashboard"},
		{http.MethodPost, "/api/proktor/users/2/release"},
		{http.MethodPost, "/api/admin/backup"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.RemoteAddr = "192.168.99.50:44444"
		req.Header.Set(CSRFHeaderName, "proktor-web")
		req.AddCookie(adminCookie)
		rec := httptest.NewRecorder()
		env.rawHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"admin_cidr_denied"`) {
			t.Fatalf("%s %s from disallowed IP: expected 403 admin_cidr_denied, got %d %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// 4. Admin backup from allowed localhost CIDR succeeds and lists the created backup
	reqB := httptest.NewRequest(http.MethodPost, "/api/admin/backup", nil)
	reqB.RemoteAddr = "127.0.0.1:50000"
	reqB.Header.Set(CSRFHeaderName, "panel-web")
	reqB.AddCookie(adminCookie)
	recB := httptest.NewRecorder()
	env.rawHandler.ServeHTTP(recB, reqB)
	if recB.Code != http.StatusOK {
		t.Fatalf("admin backup failed: %d %s", recB.Code, recB.Body.String())
	}
	var bRes store.BackupResult
	if err := json.Unmarshal(recB.Body.Bytes(), &bRes); err != nil || bRes.SizeBytes == 0 {
		t.Fatalf("unexpected backup response: %s", recB.Body.String())
	}

	reqList := httptest.NewRequest(http.MethodGet, "/api/admin/backups", nil)
	reqList.RemoteAddr = "127.0.0.1:50000"
	reqList.AddCookie(adminCookie)
	recList := httptest.NewRecorder()
	env.rawHandler.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), bRes.Filename) {
		t.Fatalf("expected backup %q in list, got %d %s", bRes.Filename, recList.Code, recList.Body.String())
	}
}

func TestSeqOutOfOrderAtomicSubmitAndRevokedSessionCodes(t *testing.T) {
	env := setupTestEnv(t)
	cookie := env.loginStudent(t, "NIS0001", env.token)

	// Start + ready
	recS := httptest.NewRecorder()
	reqS := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqS.AddCookie(cookie)
	env.handler.ServeHTTP(recS, reqS)
	recR := httptest.NewRecorder()
	reqR := httptest.NewRequest(http.MethodPost, "/api/sessions/1/ready", nil)
	reqR.AddCookie(cookie)
	env.handler.ServeHTTP(recR, reqR)

	// 1. Out-of-order seq: seq=3 arrives first ('A'), then stale seq=2 ('B') and duplicate seq=3 ('C') arrive -> both ignored (applied=false)
	putAns := func(payload string) exam.SaveAnswersResponse {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(payload))
		req.AddCookie(cookie)
		env.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT answers failed: %d %s", rec.Code, rec.Body.String())
		}
		var out exam.SaveAnswersResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	r1 := putAns(`{"answers":[{"question_id":1,"jawaban":"A","seq":3}]}`)
	if len(r1.Results) != 1 || !r1.Results[0].Applied || r1.Results[0].Seq != 3 {
		t.Fatalf("expected seq=3 applied, got %+v", r1)
	}
	r2 := putAns(`{"answers":[{"question_id":1,"jawaban":"B","seq":2},{"question_id":1,"jawaban":"C","seq":3}]}`)
	if len(r2.Results) != 2 || r2.Results[0].Applied || r2.Results[0].Seq != 3 || r2.Results[1].Applied || r2.Results[1].Seq != 3 {
		t.Fatalf("expected stale/duplicate seq ignored with stored seq=3, got %+v", r2)
	}

	// seq < 1 rejected with 400 invalid_seq
	recBadSeq := httptest.NewRecorder()
	reqBadSeq := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(`{"answers":[{"question_id":2,"jawaban":"A","seq":0}]}`))
	reqBadSeq.AddCookie(cookie)
	env.handler.ServeHTTP(recBadSeq, reqBadSeq)
	if recBadSeq.Code != http.StatusBadRequest || !strings.Contains(recBadSeq.Body.String(), `"invalid_seq"`) {
		t.Fatalf("expected 400 invalid_seq for seq=0, got %d %s", recBadSeq.Code, recBadSeq.Body.String())
	}

	// 2. Atomic submit with final answers (question 2 seq=1 'A' + stale question 1 seq=1 'B' ignored) -> score = 20 (q1='A', q2='A')
	recSub := httptest.NewRecorder()
	reqSub := httptest.NewRequest(http.MethodPost, "/api/sessions/1/submit", strings.NewReader(`{"answers":[{"question_id":2,"jawaban":"A","seq":1},{"question_id":1,"jawaban":"B","seq":1}]}`))
	reqSub.AddCookie(cookie)
	env.handler.ServeHTTP(recSub, reqSub)
	if recSub.Code != http.StatusOK {
		t.Fatalf("atomic submit failed: %d %s", recSub.Code, recSub.Body.String())
	}
	var subOut exam.SubmitResponse
	_ = json.Unmarshal(recSub.Body.Bytes(), &subOut)
	if subOut.Skor != 20 || len(subOut.Results) != 2 || !subOut.Results[0].Applied || subOut.Results[1].Applied {
		t.Fatalf("unexpected atomic submit result: %+v", subOut)
	}

	// 3. Revoked session codes: login again with same device_id -> old cookie receives 401 session_replaced
	cookieNew := env.loginStudent(t, "NIS0001", env.token)
	recRepl := httptest.NewRecorder()
	reqRepl := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqRepl.AddCookie(cookie)
	env.handler.ServeHTTP(recRepl, reqRepl)
	if recRepl.Code != http.StatusUnauthorized || !strings.Contains(recRepl.Body.String(), `"session_replaced"`) {
		t.Fatalf("expected 401 session_replaced on old cookie, got %d %s", recRepl.Code, recRepl.Body.String())
	}

	// 4. Proktor releases user -> cookieNew receives 401 session_released
	adminCookie := env.loginAdmin(t)
	recRel := httptest.NewRecorder()
	reqRel := httptest.NewRequest(http.MethodPost, "/api/proktor/users/2/release", nil)
	reqRel.AddCookie(adminCookie)
	env.handler.ServeHTTP(recRel, reqRel)
	if recRel.Code != http.StatusOK {
		t.Fatalf("proktor release failed: %d", recRel.Code)
	}
	recRelErr := httptest.NewRecorder()
	reqRelErr := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqRelErr.AddCookie(cookieNew)
	env.handler.ServeHTTP(recRelErr, reqRelErr)
	if recRelErr.Code != http.StatusUnauthorized || !strings.Contains(recRelErr.Body.String(), `"session_released"`) {
		t.Fatalf("expected 401 session_released after proktor release, got %d %s", recRelErr.Code, recRelErr.Body.String())
	}
}

func TestMeLogoutExamInfoAndMediaManifest(t *testing.T) {
	env := setupTestEnv(t)

	inlineBytes := []byte("INLINE-IMG-PAYLOAD-12345")
	opsiBytes := []byte("OPSI-IMG-PAYLOAD-6789012345")
	if err := os.WriteFile(filepath.Join(env.media, "inline-1.webp"), inlineBytes, 0o644); err != nil {
		t.Fatalf("write inline media: %v", err)
	}
	if err := os.WriteFile(filepath.Join(env.media, "opsi-a.webp"), opsiBytes, 0o644); err != nil {
		t.Fatalf("write opsi media: %v", err)
	}

	// Set exam aturan and update question 2 with inline media + option media + XSS attempt
	_, err := env.st.WriteDB().Exec(`UPDATE exams SET aturan = '<p>Kerjakan jujur.</p><script>bad()</script>' WHERE id = ?`, env.examID)
	if err != nil {
		t.Fatalf("update exam aturan: %v", err)
	}
	_, err = env.st.WriteDB().Exec(
		`UPDATE questions SET isi = ?, opsi_json = ? WHERE exam_id = ? AND id = 2`,
		`<p>Rumus \(x^2\) <img src="/media/inline-1.webp" onerror="alert(1)"></p><script>xss()</script>`,
		`[{"kode":"A","teks":"<p>Gambar <img src=\"/media/opsi-a.webp\"></p><script>no()</script>"},{"kode":"B","teks":"Opsi B"}]`,
		env.examID,
	)
	if err != nil {
		t.Fatalf("update question 2: %v", err)
	}
	env.examSvc.InvalidateExamCache(env.examID)

	// 1. Login returns exam info (sanitized aturan)
	loginBody := `{"nis":"NIS0001","pin":"` + env.pins["NIS0001"] + `","token_ujian":"` + env.token + `","device_id":"dev-me-1"}`
	recLogin := httptest.NewRecorder()
	reqLogin := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(loginBody))
	env.handler.ServeHTTP(recLogin, reqLogin)
	if recLogin.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", recLogin.Code, recLogin.Body.String())
	}
	var loginOut struct {
		ExamID int64         `json:"exam_id"`
		Exam   exam.ExamInfo `json:"exam"`
	}
	if err := json.Unmarshal(recLogin.Body.Bytes(), &loginOut); err != nil {
		t.Fatalf("unmarshal login: %v", err)
	}
	if loginOut.Exam.ID != env.examID || loginOut.Exam.DurasiDetik != 3600 || !strings.Contains(loginOut.Exam.Aturan, "Kerjakan jujur.") || strings.Contains(loginOut.Exam.Aturan, "<script") {
		t.Fatalf("unexpected login exam info: %+v", loginOut.Exam)
	}
	cookie := recLogin.Result().Cookies()[0]

	// 2. GET /api/me before /start -> exam present, session absent
	recMe1 := httptest.NewRecorder()
	reqMe1 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe1.AddCookie(cookie)
	env.handler.ServeHTTP(recMe1, reqMe1)
	if recMe1.Code != http.StatusOK {
		t.Fatalf("GET /api/me failed: %d %s", recMe1.Code, recMe1.Body.String())
	}
	var me1 struct {
		User struct {
			NIS string `json:"nis"`
		} `json:"user"`
		ExamID     int64                  `json:"exam_id"`
		Exam       *exam.ExamInfo         `json:"exam"`
		Session    *exam.MeSessionSummary `json:"session"`
		ServerTime int64                  `json:"server_time"`
	}
	_ = json.Unmarshal(recMe1.Body.Bytes(), &me1)
	if me1.User.NIS != "NIS0001" || me1.ExamID != env.examID || me1.Exam == nil || me1.Session != nil || me1.ServerTime <= 0 {
		t.Fatalf("unexpected /api/me before start: %+v", me1)
	}

	// 3. POST /start returns sanitized HTML + media_manifest with byte sizes
	recStart := httptest.NewRecorder()
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(cookie)
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("start failed: %d %s", recStart.Code, recStart.Body.String())
	}
	startRaw := recStart.Body.String()
	if strings.Contains(startRaw, "<script") || strings.Contains(startRaw, "onerror") {
		t.Fatalf("unsanitized HTML leaked in start response: %s", startRaw)
	}
	var startOut exam.StartResponse
	_ = json.Unmarshal(recStart.Body.Bytes(), &startOut)
	manifestMap := make(map[string]int64)
	for _, m := range startOut.MediaManifest {
		manifestMap[m.Name] = m.Bytes
	}
	if manifestMap["soal-01.webp"] != int64(len("RIFF0000WEBPdummydata")) ||
		manifestMap["inline-1.webp"] != int64(len(inlineBytes)) ||
		manifestMap["opsi-a.webp"] != int64(len(opsiBytes)) {
		t.Fatalf("unexpected media_manifest: %+v", startOut.MediaManifest)
	}

	// 4. GET /api/me after /start -> session waiting; after /ready -> session running
	recMe2 := httptest.NewRecorder()
	reqMe2 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe2.AddCookie(cookie)
	env.handler.ServeHTTP(recMe2, reqMe2)
	var me2 struct {
		Session *exam.MeSessionSummary `json:"session"`
	}
	_ = json.Unmarshal(recMe2.Body.Bytes(), &me2)
	if me2.Session == nil || me2.Session.Status != store.StatusMenungguSiap || me2.Session.RemainingSeconds != 3600 {
		t.Fatalf("unexpected /api/me after start: %+v", me2.Session)
	}

	recReady := httptest.NewRecorder()
	reqReady := httptest.NewRequest(http.MethodPost, "/api/sessions/1/ready", nil)
	reqReady.AddCookie(cookie)
	env.handler.ServeHTTP(recReady, reqReady)
	if recReady.Code != http.StatusOK {
		t.Fatalf("ready failed: %d", recReady.Code)
	}

	recMe3 := httptest.NewRecorder()
	reqMe3 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe3.AddCookie(cookie)
	env.handler.ServeHTTP(recMe3, reqMe3)
	var me3 struct {
		Session *exam.MeSessionSummary `json:"session"`
	}
	_ = json.Unmarshal(recMe3.Body.Bytes(), &me3)
	if me3.Session == nil || me3.Session.Status != store.StatusBerjalan || me3.Session.StartedAt == nil || me3.Session.RemainingSeconds <= 0 {
		t.Fatalf("unexpected /api/me after ready: %+v", me3.Session)
	}

	// 5. POST /api/logout revokes cookie and clears cookie header
	recOut := httptest.NewRecorder()
	reqOut := httptest.NewRequest(http.MethodPost, "/api/logout", nil)
	reqOut.AddCookie(cookie)
	env.handler.ServeHTTP(recOut, reqOut)
	if recOut.Code != http.StatusOK || !strings.Contains(recOut.Body.String(), `"logged_out":true`) {
		t.Fatalf("logout failed: %d %s", recOut.Code, recOut.Body.String())
	}

	recAfter := httptest.NewRecorder()
	reqAfter := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqAfter.AddCookie(cookie)
	env.handler.ServeHTTP(recAfter, reqAfter)
	if recAfter.Code != http.StatusUnauthorized || strings.Contains(recAfter.Body.String(), "session_replaced") || strings.Contains(recAfter.Body.String(), "session_released") {
		t.Fatalf("expected plain 401 unauthorized after logout, got %d %s", recAfter.Code, recAfter.Body.String())
	}

	// After logout, another device can log in immediately without 409 needs_release
	loginBody2 := `{"nis":"NIS0001","pin":"` + env.pins["NIS0001"] + `","token_ujian":"` + env.token + `","device_id":"dev-me-2"}`
	recLogin2 := httptest.NewRecorder()
	reqLogin2 := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(loginBody2))
	env.handler.ServeHTTP(recLogin2, reqLogin2)
	if recLogin2.Code != http.StatusOK {
		t.Fatalf("expected login from another device to succeed after logout, got %d %s", recLogin2.Code, recLogin2.Body.String())
	}
}
