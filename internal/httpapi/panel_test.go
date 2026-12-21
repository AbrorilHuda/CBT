package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPanelEndToEnd_UsersExamsQuestionsMediaGradingAndExport(t *testing.T) {
	env := setupTestEnv(t)
	adminCookie := env.loginAdmin(t)
	studentCookie := env.loginStudent(t, "NIS0001", env.token)

	// 1. Authorization & CIDR guard
	recForbid := httptest.NewRecorder()
	reqForbid := httptest.NewRequest(http.MethodGet, "/api/panel/overview", nil)
	reqForbid.AddCookie(studentCookie)
	env.handler.ServeHTTP(recForbid, reqForbid)
	if recForbid.Code != http.StatusForbidden {
		t.Fatalf("student must be forbidden from /api/panel/overview, got %d", recForbid.Code)
	}

	recRemote := httptest.NewRecorder()
	reqRemote := httptest.NewRequest(http.MethodGet, "/api/panel/overview", nil)
	reqRemote.RemoteAddr = "192.168.55.99:54321"
	reqRemote.AddCookie(adminCookie)
	env.handler.ServeHTTP(recRemote, reqRemote)
	if recRemote.Code != http.StatusForbidden || !strings.Contains(recRemote.Body.String(), `"admin_cidr_denied"`) {
		t.Fatalf("non-admin CIDR must be rejected, got %d %s", recRemote.Code, recRemote.Body.String())
	}

	// 2. Import students + verify generated PIN logs in cleanly + reset PIN invalidates old PIN
	impBody := `{"students":[{"nis":"SANTRI01","nama":"Ahmad Fauzi"},{"nis":"NIS0001","nama":"Duplicate Skip"}]}`
	recImp := httptest.NewRecorder()
	reqImp := httptest.NewRequest(http.MethodPost, "/api/panel/users/import", strings.NewReader(impBody))
	reqImp.AddCookie(adminCookie)
	env.handler.ServeHTTP(recImp, reqImp)
	if recImp.Code != http.StatusOK {
		t.Fatalf("import students failed: %d %s", recImp.Code, recImp.Body.String())
	}
	var impOut struct {
		Created []struct {
			ID   int64  `json:"id"`
			NIS  string `json:"nis"`
			Nama string `json:"nama"`
			PIN  string `json:"pin"`
		} `json:"created"`
		Skipped []string `json:"skipped"`
	}
	if err := json.Unmarshal(recImp.Body.Bytes(), &impOut); err != nil {
		t.Fatalf("unmarshal import: %v", err)
	}
	if len(impOut.Created) != 1 || impOut.Created[0].NIS != "SANTRI01" || len(impOut.Created[0].PIN) != 8 || len(impOut.Skipped) != 1 {
		t.Fatalf("unexpected import response: %+v", impOut)
	}
	santriID := impOut.Created[0].ID
	oldPIN := impOut.Created[0].PIN

	// Reset PIN
	recReset := httptest.NewRecorder()
	reqReset := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/panel/users/%d/reset-pin", santriID), nil)
	reqReset.AddCookie(adminCookie)
	env.handler.ServeHTTP(recReset, reqReset)
	if recReset.Code != http.StatusOK {
		t.Fatalf("reset pin failed: %d %s", recReset.Code, recReset.Body.String())
	}
	var resetOut struct {
		PIN string `json:"pin"`
	}
	_ = json.Unmarshal(recReset.Body.Bytes(), &resetOut)
	if len(resetOut.PIN) != 8 {
		t.Fatalf("expected 8-char reset PIN, got %q", resetOut.PIN)
	}

	// 3. Create new exam via panel
	now := time.Now().Unix()
	createExamBody := fmt.Sprintf(
		`{"judul":"UAS Fiqih Ainul Huda","durasi_menit":60,"mulai":%d,"selesai":%d,"token":"AH2026","token_active":true,"aturan":"<p>Baca bismillah.</p><script>evil()</script>"}`,
		now-600, now+3600,
	)
	recEx := httptest.NewRecorder()
	reqEx := httptest.NewRequest(http.MethodPost, "/api/panel/exams", strings.NewReader(createExamBody))
	reqEx.AddCookie(adminCookie)
	env.handler.ServeHTTP(recEx, reqEx)
	if recEx.Code != http.StatusCreated {
		t.Fatalf("create exam failed: %d %s", recEx.Code, recEx.Body.String())
	}
	var exOut struct {
		ID     int64  `json:"id"`
		Token  string `json:"token"`
		Aturan string `json:"aturan"`
	}
	_ = json.Unmarshal(recEx.Body.Bytes(), &exOut)
	if exOut.ID <= 0 || exOut.Token != "AH2026" || strings.Contains(exOut.Aturan, "<script") {
		t.Fatalf("unexpected created exam: %+v", exOut)
	}

	// 4. Upload image via /api/panel/media
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "diagram.webp")
	_, _ = fw.Write([]byte("RIFF0000WEBPpanelupload"))
	_ = mw.Close()

	recUp := httptest.NewRecorder()
	reqUp := httptest.NewRequest(http.MethodPost, "/api/panel/media", &mpBuf)
	reqUp.Header.Set("Content-Type", mw.FormDataContentType())
	reqUp.AddCookie(adminCookie)
	env.handler.ServeHTTP(recUp, reqUp)
	if recUp.Code != http.StatusCreated {
		t.Fatalf("media upload failed: %d %s", recUp.Code, recUp.Body.String())
	}
	var upOut struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	_ = json.Unmarshal(recUp.Body.Bytes(), &upOut)
	if upOut.Name == "" || !strings.HasPrefix(upOut.URL, "/media/") {
		t.Fatalf("unexpected upload response: %+v", upOut)
	}

	// 5. Add 1 PG question (with XSS + uploaded media) and 1 Esai question to the new exam
	q1Body := fmt.Sprintf(`{
		"tipe":"pilihan_ganda",
		"isi":"<p>Berapa rukun wudhu? <img src=\"%s\" onerror=\"alert(1)\"></p><script>x()</script>",
		"opsi":[{"kode":"A","teks":"<p>Enam</p>"},{"kode":"B","teks":"<p>Empat</p>"}],
		"kunci":"A",
		"poin":60,
		"media":"%s"
	}`, upOut.URL, upOut.Name)
	recQ1 := httptest.NewRecorder()
	reqQ1 := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/panel/exams/%d/questions", exOut.ID), strings.NewReader(q1Body))
	reqQ1.AddCookie(adminCookie)
	env.handler.ServeHTTP(recQ1, reqQ1)
	if recQ1.Code != http.StatusCreated {
		t.Fatalf("create PG question failed: %d %s", recQ1.Code, recQ1.Body.String())
	}
	var q1Out struct {
		ID    int64  `json:"id"`
		Isi   string `json:"isi"`
		Kunci string `json:"kunci"`
	}
	_ = json.Unmarshal(recQ1.Body.Bytes(), &q1Out)
	if q1Out.Kunci != "A" || strings.Contains(q1Out.Isi, "<script") || strings.Contains(q1Out.Isi, "onerror") {
		t.Fatalf("unexpected PG question: %+v", q1Out)
	}

	q2Body := `{"tipe":"esai","isi":"<p>Jelaskan syarat sah shalat.</p>","kunci":"RUBRIK_SHALAT","poin":40}`
	recQ2 := httptest.NewRecorder()
	reqQ2 := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/panel/exams/%d/questions", exOut.ID), strings.NewReader(q2Body))
	reqQ2.AddCookie(adminCookie)
	env.handler.ServeHTTP(recQ2, reqQ2)
	if recQ2.Code != http.StatusCreated {
		t.Fatalf("create Esai question failed: %d %s", recQ2.Code, recQ2.Body.String())
	}
	var q2Out struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(recQ2.Body.Bytes(), &q2Out)

	// 6. SANTRI01 old PIN fails; new reset PIN logs in cleanly to AH2026
	if oldPIN != resetOut.PIN {
		recOld := env.loginStudentDevice(t, "SANTRI01", oldPIN, "AH2026", "hp-santri-1")
		if recOld.Code != http.StatusUnauthorized {
			t.Fatalf("old PIN should fail after reset, got %d", recOld.Code)
		}
	}
	recLogin := env.loginStudentDevice(t, "SANTRI01", resetOut.PIN, "AH2026", "hp-santri-1")
	if recLogin.Code != http.StatusOK {
		t.Fatalf("santri login with new PIN failed: %d %s", recLogin.Code, recLogin.Body.String())
	}
	santriCookie := recLogin.Result().Cookies()[0]

	// Start exam -> verify kunci NEVER leaks to student
	recStart := httptest.NewRecorder()
	reqStart := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/exams/%d/start", exOut.ID), nil)
	reqStart.AddCookie(santriCookie)
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("santri start failed: %d %s", recStart.Code, recStart.Body.String())
	}
	if strings.Contains(recStart.Body.String(), "RUBRIK_SHALAT") || strings.Contains(recStart.Body.String(), `"kunci"`) {
		t.Fatalf("kunci leaked in student /start response!")
	}
	var startOut struct {
		SessionID int64 `json:"session_id"`
	}
	_ = json.Unmarshal(recStart.Body.Bytes(), &startOut)

	// Ready -> save PG ('A') & Esai -> Submit (status = menunggu_koreksi, skor = 60)
	recReady := httptest.NewRecorder()
	reqReady := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/sessions/%d/ready", startOut.SessionID), nil)
	reqReady.AddCookie(santriCookie)
	env.handler.ServeHTTP(recReady, reqReady)
	if recReady.Code != http.StatusOK {
		t.Fatalf("ready failed: %d", recReady.Code)
	}

	subPayload := fmt.Sprintf(`{"answers":[{"question_id":%d,"jawaban":"A","seq":1},{"question_id":%d,"jawaban":"Suci dari hadas dan najis, menutup aurat, menghadap kiblat.","seq":1}]}`, q1Out.ID, q2Out.ID)
	recSub := httptest.NewRecorder()
	reqSub := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/sessions/%d/submit", startOut.SessionID), strings.NewReader(subPayload))
	reqSub.AddCookie(santriCookie)
	env.handler.ServeHTTP(recSub, reqSub)
	if recSub.Code != http.StatusOK {
		t.Fatalf("submit failed: %d %s", recSub.Code, recSub.Body.String())
	}

	// 7. Live monitor shows SANTRI01 as menunggu_koreksi with 2/2 answered
	recMon := httptest.NewRecorder()
	reqMon := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/panel/exams/%d/monitor", exOut.ID), nil)
	reqMon.AddCookie(adminCookie)
	env.handler.ServeHTTP(recMon, reqMon)
	if recMon.Code != http.StatusOK || !strings.Contains(recMon.Body.String(), `"SANTRI01"`) || !strings.Contains(recMon.Body.String(), `"menunggu_koreksi"`) {
		t.Fatalf("unexpected monitor response: %d %s", recMon.Code, recMon.Body.String())
	}

	// 8. List essays & grade essay with 35/40 -> total score becomes 95 and status flips to 'selesai'
	recEss := httptest.NewRecorder()
	reqEss := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/panel/exams/%d/essays", exOut.ID), nil)
	reqEss.AddCookie(adminCookie)
	env.handler.ServeHTTP(recEss, reqEss)
	if recEss.Code != http.StatusOK || !strings.Contains(recEss.Body.String(), "RUBRIK_SHALAT") {
		t.Fatalf("unexpected essays list: %d %s", recEss.Code, recEss.Body.String())
	}

	recGrade := httptest.NewRecorder()
	reqGrade := httptest.NewRequest(
		http.MethodPut,
		fmt.Sprintf("/api/panel/sessions/%d/answers/%d/grade", startOut.SessionID, q2Out.ID),
		strings.NewReader(`{"nilai_manual":35,"catatan_koreksi":"Lengkap dan jelas"}`),
	)
	reqGrade.AddCookie(adminCookie)
	env.handler.ServeHTTP(recGrade, reqGrade)
	if recGrade.Code != http.StatusOK {
		t.Fatalf("grade essay failed: %d %s", recGrade.Code, recGrade.Body.String())
	}
	var gradeOut struct {
		SessionSkor   float64 `json:"session_skor"`
		SessionStatus string  `json:"session_status"`
	}
	_ = json.Unmarshal(recGrade.Body.Bytes(), &gradeOut)
	if gradeOut.SessionSkor != 95 || gradeOut.SessionStatus != "selesai" {
		t.Fatalf("expected skor=95 & status=selesai after essay grading, got %+v", gradeOut)
	}

	// 9. Export CSV contains BOM + SANTRI01 + 95.00 + selesai
	recCSV := httptest.NewRecorder()
	reqCSV := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/panel/exams/%d/results.csv", exOut.ID), nil)
	reqCSV.AddCookie(adminCookie)
	env.handler.ServeHTTP(recCSV, reqCSV)
	if recCSV.Code != http.StatusOK || !strings.Contains(recCSV.Body.String(), "SANTRI01,Ahmad Fauzi,,,selesai,2,2,95.00") {
		t.Fatalf("unexpected CSV export: %d %q", recCSV.Code, recCSV.Body.String())
	}
}

func TestPanelRBAC_StrictSeparationAdminGuruProktor(t *testing.T) {
	env := setupTestEnv(t)
	adminCookie := env.loginAdmin(t)

	// Create guru and proktor staff accounts via admin API
	createStaff := func(nis, nama, role, pw string) *http.Cookie {
		t.Helper()
		rec := httptest.NewRecorder()
		body := fmt.Sprintf(`{"nis":%q,"nama":%q,"role":%q,"password":%q}`, nis, nama, role, pw)
		req := httptest.NewRequest(http.MethodPost, "/api/panel/users", strings.NewReader(body))
		req.AddCookie(adminCookie)
		env.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create staff %s failed: %d %s", role, rec.Code, rec.Body.String())
		}
		recLog := httptest.NewRecorder()
		reqLog := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(fmt.Sprintf(`{"nis":%q,"password":%q,"device_id":"panel-%s"}`, nis, pw, role)))
		env.handler.ServeHTTP(recLog, reqLog)
		if recLog.Code != http.StatusOK {
			t.Fatalf("login staff %s failed: %d %s", role, recLog.Code, recLog.Body.String())
		}
		return recLog.Result().Cookies()[0]
	}

	guruCookie := createStaff("guru_ah", "Ustadz Guru", "guru", "guruPass123!")
	proktorCookie := createStaff("proktor_ah", "Ustadz Proktor", "proktor", "proktorPass123!")

	call := func(cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		var rdr *strings.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		var req *http.Request
		if rdr != nil {
			req = httptest.NewRequest(method, path, rdr)
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		req.AddCookie(cookie)
		env.handler.ServeHTTP(rec, req)
		return rec
	}

	// --- GURU allowed: questions (with kunci), essays, results, list exams (token hidden) ---
	if r := call(guruCookie, http.MethodGet, "/api/panel/exams/1/questions", ""); r.Code != http.StatusOK {
		t.Fatalf("guru should access questions, got %d", r.Code)
	}
	if r := call(guruCookie, http.MethodGet, "/api/panel/exams/1/essays", ""); r.Code != http.StatusOK {
		t.Fatalf("guru should access essays, got %d", r.Code)
	}
	if r := call(guruCookie, http.MethodGet, "/api/panel/exams/1/results.csv", ""); r.Code != http.StatusOK {
		t.Fatalf("guru should export results csv, got %d", r.Code)
	}
	if r := call(guruCookie, http.MethodGet, "/api/panel/exams", ""); r.Code != http.StatusOK || strings.Contains(r.Body.String(), env.token) {
		t.Fatalf("guru exam list should succeed and hide token, got %d %s", r.Code, r.Body.String())
	}

	// --- GURU forbidden: monitor, token toggle, release, student list, gladi config, backup, delete exam ---
	guruForbidden := [][2]string{
		{http.MethodGet, "/api/panel/exams/1/monitor"},
		{http.MethodPost, "/api/proktor/exams/1/token"},
		{http.MethodPost, "/api/proktor/users/2/release"},
		{http.MethodGet, "/api/panel/users"},
		{http.MethodPost, "/api/proktor/gladi/config"},
		{http.MethodPost, "/api/admin/backup"},
		{http.MethodDelete, "/api/panel/exams/1"},
	}
	for _, tc := range guruForbidden {
		if r := call(guruCookie, tc[0], tc[1], `{}`); r.Code != http.StatusForbidden {
			t.Fatalf("guru MUST get 403 on %s %s, got %d %s", tc[0], tc[1], r.Code, r.Body.String())
		}
	}

	// --- PROKTOR allowed: monitor, token toggle, release, student list, gladi config ---
	if r := call(proktorCookie, http.MethodGet, "/api/panel/exams/1/monitor", ""); r.Code != http.StatusOK {
		t.Fatalf("proktor should access monitor, got %d", r.Code)
	}
	if r := call(proktorCookie, http.MethodPost, "/api/proktor/exams/1/token", `{"active":true}`); r.Code != http.StatusOK {
		t.Fatalf("proktor should toggle token, got %d", r.Code)
	}
	if r := call(proktorCookie, http.MethodGet, "/api/panel/users?role=murid", ""); r.Code != http.StatusOK {
		t.Fatalf("proktor should list students, got %d", r.Code)
	}
	if r := call(proktorCookie, http.MethodPost, "/api/proktor/gladi/config", `{"enabled":false,"exam_id":1}`); r.Code != http.StatusOK {
		t.Fatalf("proktor should toggle gladi, got %d", r.Code)
	}

	// --- PROKTOR forbidden: questions/kunci, create question, essays, results, staff list, backup, delete user ---
	proktorForbidden := [][2]string{
		{http.MethodGet, "/api/panel/exams/1/questions"},
		{http.MethodPost, "/api/panel/exams/1/questions"},
		{http.MethodGet, "/api/panel/exams/1/essays"},
		{http.MethodGet, "/api/panel/exams/1/results"},
		{http.MethodGet, "/api/panel/exams/1/results.csv"},
		{http.MethodGet, "/api/panel/users?role=staff"},
		{http.MethodPost, "/api/admin/backup"},
		{http.MethodDelete, "/api/panel/users/2"},
	}
	for _, tc := range proktorForbidden {
		if r := call(proktorCookie, tc[0], tc[1], `{}`); r.Code != http.StatusForbidden {
			t.Fatalf("proktor MUST get 403 on %s %s, got %d %s", tc[0], tc[1], r.Code, r.Body.String())
		}
	}
}

func TestAdminBackupDownloadAndLiveRestore(t *testing.T) {
	env := setupTestEnv(t)
	adminCookie := env.loginAdmin(t)

	// 1. Create backup snapshot via POST /api/admin/backup
	recB := httptest.NewRecorder()
	reqB := httptest.NewRequest(http.MethodPost, "/api/admin/backup", nil)
	reqB.AddCookie(adminCookie)
	env.handler.ServeHTTP(recB, reqB)
	if recB.Code != http.StatusOK {
		t.Fatalf("backup failed: %d %s", recB.Code, recB.Body.String())
	}
	var bOut struct {
		Filename  string `json:"filename"`
		SizeBytes int64  `json:"size_bytes"`
		CreatedAt int64  `json:"created_at"`
	}
	_ = json.Unmarshal(recB.Body.Bytes(), &bOut)
	if bOut.Filename == "" || bOut.SizeBytes <= 0 || bOut.CreatedAt <= 0 {
		t.Fatalf("unexpected backup response: %+v", bOut)
	}

	// 2. Download backup & verify SQLite magic header
	recDL := httptest.NewRecorder()
	reqDL := httptest.NewRequest(http.MethodGet, "/api/admin/backups/"+bOut.Filename+"/download", nil)
	reqDL.AddCookie(adminCookie)
	env.handler.ServeHTTP(recDL, reqDL)
	if recDL.Code != http.StatusOK || !bytes.HasPrefix(recDL.Body.Bytes(), []byte("SQLite format 3\x00")) {
		t.Fatalf("download backup failed or invalid sqlite header: code=%d len=%d", recDL.Code, recDL.Body.Len())
	}
	downloadedBytes := append([]byte(nil), recDL.Body.Bytes()...)

	// 3. Mutate live DB (add temporary student TEMP99)
	recAdd := httptest.NewRecorder()
	reqAdd := httptest.NewRequest(http.MethodPost, "/api/panel/users", strings.NewReader(`{"nis":"TEMP99","nama":"Sementara","role":"murid"}`))
	reqAdd.AddCookie(adminCookie)
	env.handler.ServeHTTP(recAdd, reqAdd)
	if recAdd.Code != http.StatusCreated {
		t.Fatalf("add temp student failed: %d %s", recAdd.Code, recAdd.Body.String())
	}

	// 4. Restore from existing backup -> TEMP99 disappears & safety backup is created & original PIN still works
	recRes := httptest.NewRecorder()
	reqRes := httptest.NewRequest(http.MethodPost, "/api/admin/backups/"+bOut.Filename+"/restore", nil)
	reqRes.AddCookie(adminCookie)
	env.handler.ServeHTTP(recRes, reqRes)
	if recRes.Code != http.StatusOK {
		t.Fatalf("live restore failed: %d %s", recRes.Code, recRes.Body.String())
	}
	var resOut struct {
		Restored     bool   `json:"restored"`
		SafetyBackup string `json:"safety_backup"`
		RowsRestored int64  `json:"rows_restored"`
	}
	_ = json.Unmarshal(recRes.Body.Bytes(), &resOut)
	if !resOut.Restored || resOut.SafetyBackup == "" || resOut.RowsRestored == 0 {
		t.Fatalf("unexpected restore response: %+v", resOut)
	}

	// Verify TEMP99 is gone
	recList := httptest.NewRecorder()
	reqList := httptest.NewRequest(http.MethodGet, "/api/panel/users?role=murid&q=TEMP99", nil)
	reqList.AddCookie(adminCookie)
	env.handler.ServeHTTP(recList, reqList)
	if strings.Contains(recList.Body.String(), "TEMP99") {
		t.Fatalf("TEMP99 should be gone after restoring pre-mutation backup: %s", recList.Body.String())
	}

	// Verify original student PIN still logs in cleanly after live restore
	recStu := env.loginStudentDevice(t, "NIS0001", env.pins["NIS0001"], env.token, "post-restore-hp")
	if recStu.Code != http.StatusOK {
		t.Fatalf("student login after live restore failed: %d %s", recStu.Code, recStu.Body.String())
	}

	// 5. Reject non-SQLite file uploaded to /api/admin/restore/upload (400), accept valid .db upload (200)
	uploadRestore := func(fname string, content []byte) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", fname)
		_, _ = fw.Write(content)
		_ = mw.Close()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/restore/upload", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(adminCookie)
		env.handler.ServeHTTP(rec, req)
		return rec
	}

	if rBad := uploadRestore("corrupt.db", []byte("not a sqlite file")); rBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on corrupt .db upload, got %d %s", rBad.Code, rBad.Body.String())
	}
	if rGood := uploadRestore("usb-backup.db", downloadedBytes); rGood.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid .db upload restore, got %d %s", rGood.Code, rGood.Body.String())
	}
}

func TestAntiCheatViolationsLockAndProktorUnlock(t *testing.T) {
	env := setupTestEnv(t)
	adminCookie := env.loginAdmin(t)
	studentCookie := env.loginStudent(t, "NIS0001", env.token)

	// Configure exam 1 anti-cheat: lock after 2 violations
	now := time.Now().Unix()
	updExam := fmt.Sprintf(`{"judul":"Ujian Test","durasi_menit":60,"mulai":%d,"selesai":%d,"token":"%s","token_active":true,"aturan":"","anti_cheat":{"enabled":true,"require_fullscreen":true,"sound_alert":true,"grace_seconds":3,"max_violations":2}}`,
		now-3600, now+3600, env.token)
	recUpd := httptest.NewRecorder()
	reqUpd := httptest.NewRequest(http.MethodPut, "/api/panel/exams/1", strings.NewReader(updExam))
	reqUpd.AddCookie(adminCookie)
	env.handler.ServeHTTP(recUpd, reqUpd)
	if recUpd.Code != http.StatusOK {
		t.Fatalf("update exam anti-cheat failed: %d %s", recUpd.Code, recUpd.Body.String())
	}

	// Student starts and readies exam -> receives anti_cheat config
	recStart := httptest.NewRecorder()
	reqStart := httptest.NewRequest(http.MethodPost, "/api/exams/1/start", nil)
	reqStart.AddCookie(studentCookie)
	env.handler.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK || !strings.Contains(recStart.Body.String(), `"max_violations":2`) {
		t.Fatalf("expected anti_cheat config in /start, got %d %s", recStart.Code, recStart.Body.String())
	}

	recReady := httptest.NewRecorder()
	reqReady := httptest.NewRequest(http.MethodPost, "/api/sessions/1/ready", nil)
	reqReady.AddCookie(studentCookie)
	env.handler.ServeHTTP(recReady, reqReady)
	if recReady.Code != http.StatusOK {
		t.Fatalf("ready failed: %d", recReady.Code)
	}

	// Violation #1 -> warning only (not locked yet)
	recV1 := httptest.NewRecorder()
	reqV1 := httptest.NewRequest(http.MethodPost, "/api/sessions/1/violation", strings.NewReader(`{"kind":"tab_hidden","duration_sec":8,"detail":"keluar tab"}`))
	reqV1.AddCookie(studentCookie)
	env.handler.ServeHTTP(recV1, reqV1)
	if recV1.Code != http.StatusOK || !strings.Contains(recV1.Body.String(), `"locked":false`) {
		t.Fatalf("violation 1 should not lock yet: %d %s", recV1.Code, recV1.Body.String())
	}

	// Violation #2 -> triggers automatic lock
	recV2 := httptest.NewRecorder()
	reqV2 := httptest.NewRequest(http.MethodPost, "/api/sessions/1/violation", strings.NewReader(`{"kind":"fullscreen_exit","duration_sec":5,"detail":"keluar fullscreen"}`))
	reqV2.AddCookie(studentCookie)
	env.handler.ServeHTTP(recV2, reqV2)
	if recV2.Code != http.StatusOK || !strings.Contains(recV2.Body.String(), `"locked":true`) {
		t.Fatalf("violation 2 should lock session: %d %s", recV2.Code, recV2.Body.String())
	}

	// Saving answer while locked is rejected with 423 session_locked
	recAns := httptest.NewRecorder()
	reqAns := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(`{"answers":[{"question_id":1,"jawaban":"A","seq":1}]}`))
	reqAns.AddCookie(studentCookie)
	env.handler.ServeHTTP(recAns, reqAns)
	if recAns.Code != http.StatusLocked || !strings.Contains(recAns.Body.String(), `"session_locked"`) {
		t.Fatalf("expected 423 session_locked while locked, got %d %s", recAns.Code, recAns.Body.String())
	}

	// Proktor sees violation log (2 entries) & locked=true in monitor
	recLog := httptest.NewRecorder()
	reqLog := httptest.NewRequest(http.MethodGet, "/api/panel/sessions/1/violations", nil)
	reqLog.AddCookie(adminCookie)
	env.handler.ServeHTTP(recLog, reqLog)
	if recLog.Code != http.StatusOK || !strings.Contains(recLog.Body.String(), "fullscreen_exit") || !strings.Contains(recLog.Body.String(), "tab_hidden") {
		t.Fatalf("expected 2 violations in proktor log, got %d %s", recLog.Code, recLog.Body.String())
	}

	// Proktor unlocks session -> student can save answers again!
	recUnl := httptest.NewRecorder()
	reqUnl := httptest.NewRequest(http.MethodPost, "/api/proktor/sessions/1/unlock", nil)
	reqUnl.AddCookie(adminCookie)
	env.handler.ServeHTTP(recUnl, reqUnl)
	if recUnl.Code != http.StatusOK {
		t.Fatalf("proktor unlock failed: %d %s", recUnl.Code, recUnl.Body.String())
	}

	recAns2 := httptest.NewRecorder()
	reqAns2 := httptest.NewRequest(http.MethodPut, "/api/sessions/1/answers", strings.NewReader(`{"answers":[{"question_id":1,"jawaban":"A","seq":1}]}`))
	reqAns2.AddCookie(studentCookie)
	env.handler.ServeHTTP(recAns2, reqAns2)
	if recAns2.Code != http.StatusOK {
		t.Fatalf("expected 200 saving answer after proktor unlock, got %d %s", recAns2.Code, recAns2.Body.String())
	}
}

func TestFlexibleStudentShiftsEnforcementAndBulkAssign(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()

	// Create 4 students with known PINs
	s1PIN := "AAAA2222"
	s2PIN := "BBBB3333"
	s3PIN := "CCCC4444"
	s4PIN := "DDDD5555"
	st1, err := env.st.CreateStudent(ctx, "SHF01", "Santri Satu", "IX-A", 0, env.authSvc.ComputePinHMAC(s1PIN))
	if err != nil {
		t.Fatalf("create st1: %v", err)
	}
	st2, err := env.st.CreateStudent(ctx, "SHF02", "Santri Dua", "IX-A", 0, env.authSvc.ComputePinHMAC(s2PIN))
	if err != nil {
		t.Fatalf("create st2: %v", err)
	}
	st3, err := env.st.CreateStudent(ctx, "SHF03", "Santri Tiga", "IX-B", 0, env.authSvc.ComputePinHMAC(s3PIN))
	if err != nil {
		t.Fatalf("create st3: %v", err)
	}
	st4, err := env.st.CreateStudent(ctx, "SHF04", "Santri Empat", "IX-B", 0, env.authSvc.ComputePinHMAC(s4PIN))
	if err != nil {
		t.Fatalf("create st4: %v", err)
	}

	adminCookie := env.loginAdmin(t)

	// 1. Bulk auto-split those 4 students evenly into 2 shifts (Sesi 1 & Sesi 2)
	assignBody := fmt.Sprintf(`{"user_ids":[%d,%d,%d,%d],"num_shifts":2}`, st1.ID, st2.ID, st3.ID, st4.ID)
	recAssign := httptest.NewRecorder()
	reqAssign := httptest.NewRequest(http.MethodPost, "/api/panel/users/assign-shifts", strings.NewReader(assignBody))
	reqAssign.AddCookie(adminCookie)
	reqAssign.Header.Set("X-CAT-Client", "panel-test")
	env.handler.ServeHTTP(recAssign, reqAssign)
	if recAssign.Code != http.StatusOK {
		t.Fatalf("assign shifts failed: %d %s", recAssign.Code, recAssign.Body.String())
	}

	u1, _ := env.st.GetUserByID(ctx, st1.ID)
	u3, _ := env.st.GetUserByID(ctx, st3.ID)
	if u1.Sesi != 1 || u3.Sesi != 2 {
		t.Fatalf("expected SHF01=Sesi 1 and SHF03=Sesi 2, got %d and %d", u1.Sesi, u3.Sesi)
	}

	// 2. Create exam with Sesi 1 open NOW and Sesi 2 scheduled 2 hours in the future
	now := time.Now().Unix()
	createExamBody := fmt.Sprintf(`{
		"judul":"Ujian Multi Sesi",
		"durasi_menit":60,
		"mulai":%d,
		"selesai":%d,
		"token":"SHFT99",
		"token_active":true,
		"shifts":[
			{"sesi":1,"label":"Pagi","mulai":%d,"selesai":%d},
			{"sesi":2,"label":"Siang","mulai":%d,"selesai":%d}
		]
	}`, now-300, now+14400, now-300, now+3600, now+7200, now+10800)
	recEx := httptest.NewRecorder()
	reqEx := httptest.NewRequest(http.MethodPost, "/api/panel/exams", strings.NewReader(createExamBody))
	reqEx.AddCookie(adminCookie)
	reqEx.Header.Set("X-CAT-Client", "panel-test")
	env.handler.ServeHTTP(recEx, reqEx)
	if recEx.Code != http.StatusCreated {
		t.Fatalf("create exam with shifts failed: %d %s", recEx.Code, recEx.Body.String())
	}
	var exResp struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(recEx.Body.Bytes(), &exResp)

	// 3. Sesi 1 student CAN login now
	recL1 := httptest.NewRecorder()
	reqL1 := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(fmt.Sprintf(`{"nis":"SHF01","pin":"%s","token_ujian":"SHFT99","device_id":"dev-s1"}`, s1PIN)))
	env.handler.ServeHTTP(recL1, reqL1)
	if recL1.Code != http.StatusOK {
		t.Fatalf("expected Sesi 1 student to login cleanly, got %d %s", recL1.Code, recL1.Body.String())
	}

	// 4. Sesi 2 student is REJECTED with 403 shift_not_open
	recL2 := httptest.NewRecorder()
	reqL2 := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(fmt.Sprintf(`{"nis":"SHF03","pin":"%s","token_ujian":"SHFT99","device_id":"dev-s2"}`, s3PIN)))
	env.handler.ServeHTTP(recL2, reqL2)
	if recL2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 shift_not_open for Sesi 2 student during Sesi 1, got %d %s", recL2.Code, recL2.Body.String())
	}
	if !strings.Contains(recL2.Body.String(), "shift_not_open") {
		t.Fatalf("expected shift_not_open error code, got %s", recL2.Body.String())
	}

	// 5. Flexible time update: admin moves Sesi 2 window to NOW -> Sesi 2 student immediately succeeds!
	updExamBody := fmt.Sprintf(`{
		"judul":"Ujian Multi Sesi",
		"durasi_menit":60,
		"mulai":%d,
		"selesai":%d,
		"token":"SHFT99",
		"token_active":true,
		"shifts":[
			{"sesi":1,"label":"Pagi","mulai":%d,"selesai":%d},
			{"sesi":2,"label":"Siang Dimajukan","mulai":%d,"selesai":%d}
		]
	}`, now-300, now+14400, now-300, now+3600, now-60, now+3600)
	recUpd := httptest.NewRecorder()
	reqUpd := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/panel/exams/%d", exResp.ID), strings.NewReader(updExamBody))
	reqUpd.AddCookie(adminCookie)
	reqUpd.Header.Set("X-CAT-Client", "panel-test")
	env.handler.ServeHTTP(recUpd, reqUpd)
	if recUpd.Code != http.StatusOK {
		t.Fatalf("update exam shifts failed: %d %s", recUpd.Code, recUpd.Body.String())
	}

	recL2Again := httptest.NewRecorder()
	reqL2Again := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(fmt.Sprintf(`{"nis":"SHF03","pin":"%s","token_ujian":"SHFT99","device_id":"dev-s2"}`, s3PIN)))
	env.handler.ServeHTTP(recL2Again, reqL2Again)
	if recL2Again.Code != http.StatusOK {
		t.Fatalf("expected Sesi 2 student to login after flexible schedule update, got %d %s", recL2Again.Code, recL2Again.Body.String())
	}
}

func TestStudentStandbyLoginAndJoinExamByToken(t *testing.T) {
	env := setupTestEnv(t)

	// 1. Student logs in with NIS + PIN only (no token_ujian -> Standby Mode!)
	recLogin := httptest.NewRecorder()
	reqLogin := httptest.NewRequest(
		http.MethodPost,
		"/api/login",
		strings.NewReader(fmt.Sprintf(`{"nis":"nis0001","pin":"%s","device_id":"hp-standby-1"}`, env.pins["NIS0001"])),
	)
	env.handler.ServeHTTP(recLogin, reqLogin)
	if recLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 standby login with lowercase nis and no token, got %d %s", recLogin.Code, recLogin.Body.String())
	}
	var studentCookie *http.Cookie
	for _, c := range recLogin.Result().Cookies() {
		if c.Name == "cat_session" {
			studentCookie = c
		}
	}
	if studentCookie == nil {
		t.Fatalf("expected session cookie on standby login")
	}

	// 2. GET /api/me shows user in standby (no exam attached yet)
	recMe1 := httptest.NewRecorder()
	reqMe1 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe1.AddCookie(studentCookie)
	env.handler.ServeHTTP(recMe1, reqMe1)
	if recMe1.Code != http.StatusOK || strings.Contains(recMe1.Body.String(), `"exam_id"`) {
		t.Fatalf("expected standby /api/me without exam_id, got %d %s", recMe1.Code, recMe1.Body.String())
	}

	// 3. Join with wrong token fails with 401 invalid_token
	recBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodPost, "/api/exams/join", strings.NewReader(`{"token_ujian":"SALAH9"}`))
	reqBad.AddCookie(studentCookie)
	env.handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized || !strings.Contains(recBad.Body.String(), "invalid_token") {
		t.Fatalf("expected 401 invalid_token, got %d %s", recBad.Code, recBad.Body.String())
	}

	// 4. Join with valid token binds exam_id and returns exam info
	recJoin := httptest.NewRecorder()
	reqJoin := httptest.NewRequest(http.MethodPost, "/api/exams/join", strings.NewReader(fmt.Sprintf(`{"token_ujian":"%s"}`, env.token)))
	reqJoin.AddCookie(studentCookie)
	env.handler.ServeHTTP(recJoin, reqJoin)
	if recJoin.Code != http.StatusOK || !strings.Contains(recJoin.Body.String(), `"exam_id"`) {
		t.Fatalf("expected 200 join exam, got %d %s", recJoin.Code, recJoin.Body.String())
	}

	// 5. GET /api/me now has exam attached
	recMe2 := httptest.NewRecorder()
	reqMe2 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe2.AddCookie(studentCookie)
	env.handler.ServeHTTP(recMe2, reqMe2)
	if recMe2.Code != http.StatusOK || !strings.Contains(recMe2.Body.String(), `"exam_id"`) {
		t.Fatalf("expected /api/me with exam_id after join, got %d %s", recMe2.Code, recMe2.Body.String())
	}

	// 6. Leave back to standby clears exam_id
	recLeave := httptest.NewRecorder()
	reqLeave := httptest.NewRequest(http.MethodPost, "/api/exams/leave", nil)
	reqLeave.AddCookie(studentCookie)
	env.handler.ServeHTTP(recLeave, reqLeave)
	if recLeave.Code != http.StatusOK {
		t.Fatalf("expected 200 leave to standby, got %d %s", recLeave.Code, recLeave.Body.String())
	}
	recMe3 := httptest.NewRecorder()
	reqMe3 := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe3.AddCookie(studentCookie)
	env.handler.ServeHTTP(recMe3, reqMe3)
	if recMe3.Code != http.StatusOK || strings.Contains(recMe3.Body.String(), `"exam_id"`) {
		t.Fatalf("expected standby /api/me after leave, got %d %s", recMe3.Code, recMe3.Body.String())
	}
}

func TestProktorTokenExpiresAfter3Minutes(t *testing.T) {
	env := setupTestEnv(t)
	adminCookie := env.loginAdmin(t)

	// Control auth clock deterministically
	curTime := time.Now()
	env.authSvc.SetNowFunc(func() time.Time { return curTime })

	// 1. Proktor opens exam token with 180s (3 minutes) TTL
	recOpen := httptest.NewRecorder()
	reqOpen := httptest.NewRequest(
		http.MethodPost,
		fmt.Sprintf("/api/proktor/exams/%d/token", env.examID),
		strings.NewReader(`{"active":true,"token":"TIM3MN","ttl_seconds":180}`),
	)
	reqOpen.AddCookie(adminCookie)
	reqOpen.Header.Set("X-CAT-Client", "panel-test")
	env.handler.ServeHTTP(recOpen, reqOpen)
	if recOpen.Code != http.StatusOK {
		t.Fatalf("open 3m token failed: %d %s", recOpen.Code, recOpen.Body.String())
	}

	// Student 1 & Student 2 log in to Standby mode
	loginStandby := func(nis, dev string) *http.Cookie {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/login",
			strings.NewReader(fmt.Sprintf(`{"nis":"%s","pin":"%s","device_id":"%s"}`, nis, env.pins[nis], dev)),
		)
		env.handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("standby login %s failed: %d %s", nis, rec.Code, rec.Body.String())
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == "cat_session" {
				return c
			}
		}
		t.Fatalf("missing cookie for %s", nis)
		return nil
	}
	c1 := loginStandby("NIS0001", "dev-t1")
	c2 := loginStandby("NIS0002", "dev-t2")

	// 2. At t + 170s (still within 3 min), Student 1 joins cleanly
	curTime = curTime.Add(170 * time.Second)
	recJ1 := httptest.NewRecorder()
	reqJ1 := httptest.NewRequest(http.MethodPost, "/api/exams/join", strings.NewReader(`{"token_ujian":"TIM3MN"}`))
	reqJ1.AddCookie(c1)
	env.handler.ServeHTTP(recJ1, reqJ1)
	if recJ1.Code != http.StatusOK {
		t.Fatalf("expected Student 1 to join before 3m expiry, got %d %s", recJ1.Code, recJ1.Body.String())
	}

	// 3. At t + 185s (past 3 min!), Student 2 is REJECTED with 401 token_expired
	curTime = curTime.Add(15 * time.Second)
	recJ2 := httptest.NewRecorder()
	reqJ2 := httptest.NewRequest(http.MethodPost, "/api/exams/join", strings.NewReader(`{"token_ujian":"TIM3MN"}`))
	reqJ2.AddCookie(c2)
	env.handler.ServeHTTP(recJ2, reqJ2)
	if recJ2.Code != http.StatusUnauthorized || !strings.Contains(recJ2.Body.String(), "token_expired") {
		t.Fatalf("expected 401 token_expired after 3 minutes, got %d %s", recJ2.Code, recJ2.Body.String())
	}

	// 4. Attempting to reactivate the SAME expired token MUST auto-rotate to a brand-new random token!
	recSame := httptest.NewRecorder()
	reqSame := httptest.NewRequest(
		http.MethodPost,
		fmt.Sprintf("/api/proktor/exams/%d/token", env.examID),
		strings.NewReader(`{"active":true,"token":"TIM3MN","ttl_seconds":180}`),
	)
	reqSame.AddCookie(adminCookie)
	reqSame.Header.Set("X-CAT-Client", "panel-test")
	env.handler.ServeHTTP(recSame, reqSame)
	if recSame.Code != http.StatusOK {
		t.Fatalf("reactivate expired token failed: %d %s", recSame.Code, recSame.Body.String())
	}
	var rotOut struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(recSame.Body.Bytes(), &rotOut)
	if rotOut.Token == "" || rotOut.Token == "TIM3MN" {
		t.Fatalf("expected expired token TIM3MN to be auto-rotated to a new random token, got %q", rotOut.Token)
	}

	// Old expired token still cannot be used, while rotated random token succeeds!
	recOld := httptest.NewRecorder()
	reqOld := httptest.NewRequest(http.MethodPost, "/api/exams/join", strings.NewReader(`{"token_ujian":"TIM3MN"}`))
	reqOld.AddCookie(c2)
	env.handler.ServeHTTP(recOld, reqOld)
	if recOld.Code != http.StatusUnauthorized {
		t.Fatalf("expected old expired token to stay rejected, got %d", recOld.Code)
	}

	recJ2New := httptest.NewRecorder()
	reqJ2New := httptest.NewRequest(http.MethodPost, "/api/exams/join", strings.NewReader(fmt.Sprintf(`{"token_ujian":"%s"}`, rotOut.Token)))
	reqJ2New.AddCookie(c2)
	env.handler.ServeHTTP(recJ2New, reqJ2New)
	if recJ2New.Code != http.StatusOK {
		t.Fatalf("expected Student 2 to join with auto-rotated token %s, got %d %s", rotOut.Token, recJ2New.Code, recJ2New.Body.String())
	}

	// 5. Bulk delete all students requires exact confirmation phrase and keeps staff intact
	recBadDel := httptest.NewRecorder()
	reqBadDel := httptest.NewRequest(http.MethodDelete, "/api/panel/users/students", strings.NewReader(`{"confirm":"salah"}`))
	reqBadDel.AddCookie(adminCookie)
	reqBadDel.Header.Set("X-CAT-Client", "panel-test")
	env.handler.ServeHTTP(recBadDel, reqBadDel)
	if recBadDel.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when confirmation phrase wrong, got %d", recBadDel.Code)
	}

	recDelAll := httptest.NewRecorder()
	reqDelAll := httptest.NewRequest(http.MethodDelete, "/api/panel/users/students", strings.NewReader(`{"confirm":"HAPUS SEMUA"}`))
	reqDelAll.AddCookie(adminCookie)
	reqDelAll.Header.Set("X-CAT-Client", "panel-test")
	env.handler.ServeHTTP(recDelAll, reqDelAll)
	if recDelAll.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting all students, got %d %s", recDelAll.Code, recDelAll.Body.String())
	}
	studentsLeft, _ := env.st.ListUsers(context.Background(), "murid", "")
	staffLeft, _ := env.st.ListUsers(context.Background(), "staff", "")
	if len(studentsLeft) != 0 || len(staffLeft) == 0 {
		t.Fatalf("expected 0 students and >0 staff remaining, got students=%d staff=%d", len(studentsLeft), len(staffLeft))
	}
}
