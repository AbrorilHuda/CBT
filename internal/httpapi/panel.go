package httpapi

import (
	"crypto/rand"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"cat-aida/internal/auth"
	"cat-aida/internal/exam"
	"cat-aida/internal/store"
)

const maxPanelMediaBytes = 2 << 20 // 2 MB max uploaded image per file

func (s *Server) registerPanelRoutes() {
	staff := func(name string, fn http.HandlerFunc) http.Handler {
		return s.instrument(name, s.requireAdminCIDR(s.requirePanelStaff(fn)))
	}
	proktor := func(name string, fn http.HandlerFunc) http.Handler {
		return s.instrument(name, s.requireAdminCIDR(s.requireProktor(fn)))
	}
	guru := func(name string, fn http.HandlerFunc) http.Handler {
		return s.instrument(name, s.requireAdminCIDR(s.requireGuruOrAdmin(fn)))
	}
	adminOnly := func(name string, fn http.HandlerFunc) http.Handler {
		return s.instrument(name, s.requireAdminCIDR(s.requireAdmin(fn)))
	}

	// Shared panel metadata (admin, guru, proktor)
	s.mux.Handle("GET /api/panel/overview", staff("panel_overview", s.handlePanelOverview))
	s.mux.Handle("GET /api/panel/exams", staff("panel_exams_list", s.handlePanelListExams))

	// Student & PIN management (admin & proktor; staff creation & deletion are admin only)
	s.mux.Handle("GET /api/panel/users", proktor("panel_users_list", s.handlePanelListUsers))
	s.mux.Handle("POST /api/panel/users", proktor("panel_users_create", s.handlePanelCreateUser))
	s.mux.Handle("PUT /api/panel/users/{id}", proktor("panel_users_update", s.handlePanelUpdateStudent))
	s.mux.Handle("POST /api/panel/users/import", proktor("panel_users_import", s.handlePanelImportStudents))
	s.mux.Handle("POST /api/panel/users/assign-shifts", proktor("panel_users_assign_shifts", s.handlePanelAssignShifts))
	s.mux.Handle("POST /api/panel/users/{id}/reset-pin", proktor("panel_users_reset_pin", s.handlePanelResetStudentPIN))
	s.mux.Handle("DELETE /api/panel/users/students", adminOnly("panel_users_delete_all_students", s.handlePanelDeleteAllStudents))
	s.mux.Handle("DELETE /api/panel/users/{id}", adminOnly("panel_users_delete", s.handlePanelDeleteUser))

	// Live Proctor Monitor & Violation Logs (admin & proktor)
	s.mux.Handle("GET /api/panel/exams/{id}/monitor", proktor("panel_exams_monitor", s.handlePanelExamMonitor))
	s.mux.Handle("GET /api/panel/sessions/{id}/violations", proktor("panel_session_violations", s.handlePanelListSessionViolations))

	// Exam authoring, Question Bank (contains answer keys), & Media Upload (admin & guru)
	s.mux.Handle("POST /api/panel/exams", guru("panel_exams_create", s.handlePanelCreateExam))
	s.mux.Handle("PUT /api/panel/exams/{id}", guru("panel_exams_update", s.handlePanelUpdateExam))
	s.mux.Handle("DELETE /api/panel/exams/{id}", adminOnly("panel_exams_delete", s.handlePanelDeleteExam))
	s.mux.Handle("GET /api/panel/exams/{id}/questions", guru("panel_questions_list", s.handlePanelListQuestions))
	s.mux.Handle("POST /api/panel/exams/{id}/questions", guru("panel_questions_create", s.handlePanelCreateQuestion))
	s.mux.Handle("PUT /api/panel/questions/{id}", guru("panel_questions_update", s.handlePanelUpdateQuestion))
	s.mux.Handle("DELETE /api/panel/questions/{id}", guru("panel_questions_delete", s.handlePanelDeleteQuestion))
	s.mux.Handle("POST /api/panel/media", guru("panel_media_upload", s.handlePanelUploadMedia))

	// Manual Essay Grading & Results Export (admin & guru)
	s.mux.Handle("GET /api/panel/exams/{id}/essays", guru("panel_essays_list", s.handlePanelListEssays))
	s.mux.Handle("PUT /api/panel/sessions/{sessionId}/answers/{questionId}/grade", guru("panel_essay_grade", s.handlePanelGradeEssay))
	s.mux.Handle("GET /api/panel/exams/{id}/results", guru("panel_results_list", s.handlePanelExamResults))
	s.mux.Handle("GET /api/panel/exams/{id}/results.csv", guru("panel_results_csv", s.handlePanelExamResultsCSV))
}

func (s *Server) handlePanelOverview(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.GetOverviewStats(r.Context())
	if err != nil {
		s.logger.Error("panel overview failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	s.gladiMu.RLock()
	gladiEnabled := s.gladiEnabled
	gladiExamID := s.gladiExamID
	s.gladiMu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"stats":       stats,
		"sqlite_sync": s.store.SyncMode(),
		"lan_ips":     DetectLANIPs(),
		"server_time": time.Now().Unix(),
		"gladi": map[string]any{
			"enabled": gladiEnabled,
			"exam_id": gladiExamID,
		},
	})
}

// --- Users ---

func (s *Server) handlePanelListUsers(w http.ResponseWriter, r *http.Request) {
	actor := userFromContext(r.Context())
	role := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("role")))
	if actor == nil || actor.Role != "admin" {
		if role != "" && role != "murid" {
			writeErrorCode(w, http.StatusForbidden, "forbidden", "hanya admin yang dapat melihat daftar akun staf")
			return
		}
		role = "murid"
	}
	q := r.URL.Query().Get("q")
	users, err := s.store.ListUsers(r.Context(), role, q)
	if err != nil {
		s.logger.Error("panel list users failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

type panelCreateUserReq struct {
	NIS      string `json:"nis"`
	Nama     string `json:"nama"`
	Role     string `json:"role"`
	Kelas    string `json:"kelas"`
	Sesi     int    `json:"sesi"`
	Password string `json:"password"`
}

func (s *Server) handlePanelCreateUser(w http.ResponseWriter, r *http.Request) {
	actor := userFromContext(r.Context())
	var req panelCreateUserReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	req.NIS = strings.TrimSpace(req.NIS)
	req.Nama = strings.TrimSpace(req.Nama)
	req.Role = strings.ToLower(strings.TrimSpace(req.Role))
	if req.Role == "" {
		req.Role = "murid"
	}
	if req.NIS == "" || req.Nama == "" || !store.ValidRole(req.Role) {
		writeError(w, http.StatusBadRequest, "nis, nama, dan role valid wajib diisi")
		return
	}

	if req.Role == "murid" {
		rawPIN, err := auth.GenerateUnambiguousCode(8)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "gagal membuat PIN")
			return
		}
		pinHMAC := s.authSvc.ComputePinHMAC(rawPIN)
		user, err := s.store.CreateStudent(r.Context(), req.NIS, req.Nama, req.Kelas, req.Sesi, pinHMAC)
		if err != nil {
			if errors.Is(err, store.ErrConflict) {
				writeErrorCode(w, http.StatusConflict, "duplicate_nis", "NIS sudah terdaftar")
				return
			}
			s.logger.Error("create student failed", "err", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"user": user,
			"pin":  rawPIN,
		})
		return
	}

	// Creating admin/guru/proktor requires admin role
	if actor == nil || actor.Role != "admin" {
		writeErrorCode(w, http.StatusForbidden, "forbidden", "hanya admin yang boleh menambah akun staf")
		return
	}
	if len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "password staf minimal 8 karakter")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "gagal mengenkripsi password")
		return
	}
	user, err := s.store.CreateStaff(r.Context(), req.NIS, req.Nama, req.Role, hash)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeErrorCode(w, http.StatusConflict, "duplicate_nis", "username/NIS sudah terdaftar")
			return
		}
		s.logger.Error("create staff failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

type panelImportStudentsReq struct {
	Students []struct {
		NIS   string `json:"nis"`
		Nama  string `json:"nama"`
		Kelas string `json:"kelas"`
		Sesi  int    `json:"sesi"`
	} `json:"students"`
}

func (s *Server) handlePanelImportStudents(w http.ResponseWriter, r *http.Request) {
	var req panelImportStudentsReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if len(req.Students) == 0 {
		writeError(w, http.StatusBadRequest, "daftar santri tidak boleh kosong")
		return
	}
	if len(req.Students) > 2000 {
		writeError(w, http.StatusBadRequest, "maksimal 2000 peserta per impor")
		return
	}

	rows := make([]store.StudentImportRow, 0, len(req.Students))
	for _, st := range req.Students {
		nis := strings.TrimSpace(st.NIS)
		nama := strings.TrimSpace(st.Nama)
		if nis == "" || nama == "" {
			continue
		}
		pin, err := auth.GenerateUnambiguousCode(8)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "gagal membuat PIN")
			return
		}
		rows = append(rows, store.StudentImportRow{
			NIS:     nis,
			Nama:    nama,
			Kelas:   strings.TrimSpace(st.Kelas),
			Sesi:    st.Sesi,
			RawPIN:  pin,
			PinHMAC: s.authSvc.ComputePinHMAC(pin),
		})
	}
	if len(rows) == 0 {
		writeError(w, http.StatusBadRequest, "tidak ada baris valid (butuh nis dan nama)")
		return
	}

	created, skipped, err := s.store.ImportStudents(r.Context(), rows)
	if err != nil {
		s.logger.Error("import students failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"created":       created,
		"skipped":       skipped,
		"created_count": len(created),
		"skipped_count": len(skipped),
	})
}

func (s *Server) handlePanelResetStudentPIN(w http.ResponseWriter, r *http.Request) {
	userID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	rawPIN, err := auth.GenerateUnambiguousCode(8)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "gagal membuat PIN")
		return
	}
	user, err := s.store.UpdateStudentPinHMAC(r.Context(), userID, s.authSvc.ComputePinHMAC(rawPIN))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "murid tidak ditemukan")
			return
		}
		s.logger.Error("reset student pin failed", "user_id", userID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": user,
		"pin":  rawPIN,
	})
}

type panelUpdateStudentReq struct {
	Nama  string `json:"nama"`
	Kelas string `json:"kelas"`
	Sesi  int    `json:"sesi"`
}

func (s *Server) handlePanelUpdateStudent(w http.ResponseWriter, r *http.Request) {
	userID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var req panelUpdateStudentReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	user, err := s.store.UpdateStudentMeta(r.Context(), userID, req.Nama, req.Kelas, req.Sesi)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "murid tidak ditemukan")
			return
		}
		s.logger.Error("update student meta failed", "user_id", userID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

type panelAssignShiftsReq struct {
	UserIDs   []int64 `json:"user_ids"`
	NumShifts int     `json:"num_shifts"` // > 0: auto split evenly into Sesi 1..N
	Sesi      int     `json:"sesi"`       // used when NumShifts == 0 (0 = bebas, >=1 = Sesi N)
}

func (s *Server) handlePanelAssignShifts(w http.ResponseWriter, r *http.Request) {
	var req panelAssignShiftsReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	updated, err := s.store.BulkAssignStudentShifts(r.Context(), req.UserIDs, req.NumShifts, req.Sesi)
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, "parameter pembagian sesi tidak valid (1..20)")
			return
		}
		s.logger.Error("assign shifts failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated_count": updated})
}

func (s *Server) handlePanelDeleteUser(w http.ResponseWriter, r *http.Request) {
	actor := userFromContext(r.Context())
	userID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	if actor != nil && actor.ID == userID {
		writeErrorCode(w, http.StatusBadRequest, "cannot_delete_self", "tidak dapat menghapus akun sendiri")
		return
	}
	if err := s.store.DeleteUser(r.Context(), userID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "pengguna tidak ditemukan")
			return
		}
		s.logger.Error("delete user failed", "user_id", userID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": userID})
}

type panelDeleteAllStudentsReq struct {
	Confirm string `json:"confirm"`
}

func (s *Server) handlePanelDeleteAllStudents(w http.ResponseWriter, r *http.Request) {
	var req panelDeleteAllStudentsReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "konfirmasi penghapusan wajib dikirim")
		return
	}
	if strings.ToUpper(strings.TrimSpace(req.Confirm)) != "HAPUS SEMUA" {
		writeErrorCode(w, http.StatusBadRequest, "confirmation_required", "ketik persis 'HAPUS SEMUA' untuk mengonfirmasi penghapusan seluruh santri")
		return
	}
	deleted, err := s.store.DeleteAllStudents(r.Context())
	if err != nil {
		s.logger.Error("delete all students failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":       true,
		"deleted_count": deleted,
	})
}

// --- Exams ---

func (s *Server) handlePanelListExams(w http.ResponseWriter, r *http.Request) {
	actor := userFromContext(r.Context())
	exams, err := s.store.ListPanelExams(r.Context())
	if err != nil {
		s.logger.Error("panel list exams failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	// Hide exam gate token from guru role (only admin/proktor control the exam token gate)
	if actor != nil && actor.Role == "guru" {
		for i := range exams {
			exams[i].Token = ""
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"exams": exams})
}

type panelExamReq struct {
	Judul       string                 `json:"judul"`
	DurasiMenit int                    `json:"durasi_menit"`
	Mulai       int64                  `json:"mulai"`
	Selesai     int64                  `json:"selesai"`
	Token           string                 `json:"token"`
	TokenActive     bool                   `json:"token_active"`
	TokenTTLSeconds int64                  `json:"token_ttl_seconds"`
	Aturan          string                 `json:"aturan"`
	AntiCheat   *store.AntiCheatConfig `json:"anti_cheat"`
	Shifts      *[]store.ExamShift     `json:"shifts"`
}

func (s *Server) handlePanelCreateExam(w http.ResponseWriter, r *http.Request) {
	actor := userFromContext(r.Context())
	var req panelExamReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	req.Judul = strings.TrimSpace(req.Judul)
	// Guru cannot open/set the proctor token gate directly; server generates a closed token until proktor/admin opens it.
	if actor != nil && actor.Role == "guru" {
		req.Token = ""
		req.TokenActive = false
	}
	req.Token = strings.ToUpper(strings.TrimSpace(req.Token))
	if req.Token == "" {
		tok, err := auth.GenerateUnambiguousCode(6)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "gagal membuat token")
			return
		}
		req.Token = tok
	}
	if req.Mulai <= 0 {
		req.Mulai = time.Now().Unix() - 300
	}
	if req.Selesai <= req.Mulai {
		req.Selesai = req.Mulai + 86400
	}
	ac := store.DefaultAntiCheatConfig()
	if req.AntiCheat != nil {
		ac = *req.AntiCheat
	}
	settingsJSON := store.MergeAntiCheatIntoSettings("", ac)
	if req.Shifts != nil {
		settingsJSON = store.MergeShiftsIntoSettings(settingsJSON, *req.Shifts)
	}
	if req.TokenActive && req.TokenTTLSeconds > 0 {
		settingsJSON = store.MergeTokenExpiresAtIntoSettings(settingsJSON, time.Now().Unix()+req.TokenTTLSeconds)
	}
	ex, err := s.store.CreateExam(r.Context(), store.Exam{
		Judul:        req.Judul,
		DurasiMenit:  req.DurasiMenit,
		Mulai:        req.Mulai,
		Selesai:      req.Selesai,
		Token:        req.Token,
		TokenActive:  req.TokenActive,
		Aturan:       exam.SanitizeQuestionHTML(req.Aturan),
		SettingsJSON: settingsJSON,
	})
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, "judul, durasi (>0), dan jadwal valid wajib diisi")
			return
		}
		s.logger.Error("create exam failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":           ex.ID,
		"judul":        ex.Judul,
		"durasi_menit": ex.DurasiMenit,
		"mulai":        ex.Mulai,
		"selesai":      ex.Selesai,
		"token":        ex.Token,
		"token_active": ex.TokenActive,
		"aturan":       ex.Aturan,
		"anti_cheat":   store.ParseAntiCheatConfig(ex.SettingsJSON),
		"shifts":       store.ParseExamShifts(ex.SettingsJSON),
	})
}

func (s *Server) handlePanelUpdateExam(w http.ResponseWriter, r *http.Request) {
	actor := userFromContext(r.Context())
	examID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid exam id")
		return
	}
	var req panelExamReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	cur, err := s.store.GetExamByID(r.Context(), examID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "ujian tidak ditemukan")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if actor != nil && actor.Role == "guru" {
		// Preserve existing proctor token and active state when guru edits exam metadata/rules
		req.Token = cur.Token
		req.TokenActive = cur.TokenActive
	}
	settingsJSON := cur.SettingsJSON
	if req.AntiCheat != nil {
		settingsJSON = store.MergeAntiCheatIntoSettings(cur.SettingsJSON, *req.AntiCheat)
	}
	if req.Shifts != nil {
		settingsJSON = store.MergeShiftsIntoSettings(settingsJSON, *req.Shifts)
	}
	if !req.TokenActive {
		settingsJSON = store.MergeTokenExpiresAtIntoSettings(settingsJSON, 0)
	} else if req.TokenTTLSeconds > 0 {
		settingsJSON = store.MergeTokenExpiresAtIntoSettings(settingsJSON, time.Now().Unix()+req.TokenTTLSeconds)
	}
	ex, err := s.store.UpdateExam(r.Context(), store.Exam{
		ID:           examID,
		Judul:        req.Judul,
		DurasiMenit:  req.DurasiMenit,
		Mulai:        req.Mulai,
		Selesai:      req.Selesai,
		Token:        req.Token,
		TokenActive:  req.TokenActive,
		Aturan:       exam.SanitizeQuestionHTML(req.Aturan),
		SettingsJSON: settingsJSON,
	})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "ujian tidak ditemukan")
			return
		}
		if errors.Is(err, store.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, "judul, durasi (>0), dan jadwal selesai > mulai wajib valid")
			return
		}
		s.logger.Error("update exam failed", "exam_id", examID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	s.examSvc.InvalidateExamCache(examID)
	writeJSON(w, http.StatusOK, map[string]any{
		"id":           ex.ID,
		"judul":        ex.Judul,
		"durasi_menit": ex.DurasiMenit,
		"mulai":        ex.Mulai,
		"selesai":      ex.Selesai,
		"token":        ex.Token,
		"token_active": ex.TokenActive,
		"aturan":       ex.Aturan,
		"anti_cheat":   store.ParseAntiCheatConfig(ex.SettingsJSON),
		"shifts":       store.ParseExamShifts(ex.SettingsJSON),
	})
}

func (s *Server) handlePanelDeleteExam(w http.ResponseWriter, r *http.Request) {
	examID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid exam id")
		return
	}
	force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"
	if err := s.store.DeleteExam(r.Context(), examID, force); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "ujian tidak ditemukan")
			return
		}
		if errors.Is(err, store.ErrHasSessions) {
			writeErrorCode(w, http.StatusConflict, "exam_has_sessions", "ujian sudah memiliki sesi peserta; kirim ?force=1 jika tetap ingin menghapus")
			return
		}
		s.logger.Error("delete exam failed", "exam_id", examID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	s.examSvc.InvalidateExamCache(examID)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": examID})
}

func (s *Server) handlePanelExamMonitor(w http.ResponseWriter, r *http.Request) {
	examID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid exam id")
		return
	}
	ex, err := s.store.GetExamByID(r.Context(), examID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "ujian tidak ditemukan")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	nowUnix := time.Now().Unix()
	rows, err := s.store.ListExamMonitor(r.Context(), examID, s.authSvc.ActiveWindowSec(), nowUnix)
	if err != nil {
		s.logger.Error("panel monitor failed", "exam_id", examID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	tokExp := store.ParseTokenExpiresAt(ex.SettingsJSON)
	var tokRem int64
	if ex.TokenActive && tokExp > 0 {
		if d := tokExp - nowUnix; d > 0 {
			tokRem = d
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"exam": map[string]any{
			"id":                      ex.ID,
			"judul":                   ex.Judul,
			"durasi_menit":            ex.DurasiMenit,
			"token":                   ex.Token,
			"token_active":            ex.TokenActive,
			"token_expires_at":        tokExp,
			"token_remaining_seconds": tokRem,
			"anti_cheat":              store.ParseAntiCheatConfig(ex.SettingsJSON),
			"shifts":                  store.ParseExamShifts(ex.SettingsJSON),
		},
		"participants": rows,
		"server_time":  nowUnix,
	})
}

func (s *Server) handlePanelListSessionViolations(w http.ResponseWriter, r *http.Request) {
	sessionID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	list, err := s.store.ListSessionViolations(r.Context(), sessionID)
	if err != nil {
		s.logger.Error("list session violations failed", "session_id", sessionID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"violations": list})
}

// --- Questions & Media ---

type panelQuestionDTO struct {
	ID      int64           `json:"id"`
	ExamID  int64           `json:"exam_id"`
	Tipe    string          `json:"tipe"`
	Isi     string          `json:"isi"`
	Opsi    json.RawMessage `json:"opsi"`
	Kunci   string          `json:"kunci"`
	Poin    float64         `json:"poin"`
	GroupID string          `json:"group_id"`
	Media   string          `json:"media"`
}

func toPanelQuestionDTO(q store.Question) panelQuestionDTO {
	tipe := q.Tipe
	if tipe == "pg" || tipe == "" {
		tipe = store.QuestionTypePG
	}
	opsi := json.RawMessage("[]")
	if strings.TrimSpace(q.OpsiJSON) != "" && strings.TrimSpace(q.OpsiJSON) != "null" {
		opsi = json.RawMessage(q.OpsiJSON)
	}
	gid := ""
	if q.GroupID.Valid {
		gid = q.GroupID.String
	}
	return panelQuestionDTO{
		ID:      q.ID,
		ExamID:  q.ExamID,
		Tipe:    tipe,
		Isi:     q.Isi,
		Opsi:    opsi,
		Kunci:   q.Kunci,
		Poin:    q.Poin,
		GroupID: gid,
		Media:   q.Media,
	}
}

func (s *Server) handlePanelListQuestions(w http.ResponseWriter, r *http.Request) {
	examID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid exam id")
		return
	}
	qs, err := s.store.ListQuestionsByExam(r.Context(), examID)
	if err != nil {
		s.logger.Error("panel list questions failed", "exam_id", examID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	out := make([]panelQuestionDTO, 0, len(qs))
	for _, q := range qs {
		out = append(out, toPanelQuestionDTO(q))
	}
	writeJSON(w, http.StatusOK, map[string]any{"questions": out})
}

type panelQuestionReq struct {
	Tipe string `json:"tipe"`
	Isi  string `json:"isi"`
	Opsi []struct {
		Kode string `json:"kode"`
		Teks string `json:"teks"`
	} `json:"opsi"`
	Kunci   string  `json:"kunci"`
	Poin    float64 `json:"poin"`
	GroupID string  `json:"group_id"`
	Media   string  `json:"media"`
}

func buildSanitizedQuestion(examID, qID int64, req panelQuestionReq) (store.Question, error) {
	tipe := strings.TrimSpace(req.Tipe)
	if tipe == "" || tipe == "pg" {
		tipe = store.QuestionTypePG
	}
	if !store.ValidQuestionType(tipe) {
		return store.Question{}, store.ErrInvalidInput
	}
	isi := exam.SanitizeQuestionHTML(req.Isi)
	if strings.TrimSpace(isi) == "" {
		return store.Question{}, store.ErrInvalidInput
	}
	opsiJSON := "[]"
	if tipe != store.QuestionTypeEsai {
		if len(req.Opsi) < 2 {
			return store.Question{}, store.ErrInvalidInput
		}
		raw, err := json.Marshal(req.Opsi)
		if err != nil {
			return store.Question{}, err
		}
		cleanOpsi, err := exam.SanitizeOptionsJSON(string(raw))
		if err != nil {
			return store.Question{}, err
		}
		opsiJSON = cleanOpsi
	}
	kunci := strings.TrimSpace(req.Kunci)
	if tipe == store.QuestionTypePG {
		kunci = strings.ToUpper(kunci)
		if kunci == "" {
			return store.Question{}, store.ErrInvalidInput
		}
	}
	poin := req.Poin
	if poin <= 0 {
		poin = 1
	}
	var gid sql.NullString
	if g := strings.TrimSpace(req.GroupID); g != "" {
		gid = sql.NullString{String: g, Valid: true}
	}
	media := exam.NormalizeMediaName(req.Media)
	return store.Question{
		ID:           qID,
		ExamID:       examID,
		Tipe:         tipe,
		Isi:          isi,
		OpsiJSON:     opsiJSON,
		Kunci:        kunci,
		Poin:         poin,
		GroupID:      gid,
		Media:        media,
		MetadataJSON: "{}",
	}, nil
}

func (s *Server) handlePanelCreateQuestion(w http.ResponseWriter, r *http.Request) {
	examID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid exam id")
		return
	}
	var req panelQuestionReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	qModel, err := buildSanitizedQuestion(examID, 0, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "isi soal, tipe, pilihan (>=2 untuk PG), dan kunci wajib valid")
		return
	}
	created, err := s.store.CreateQuestion(r.Context(), qModel)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "ujian tidak ditemukan")
			return
		}
		s.logger.Error("create question failed", "exam_id", examID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	s.examSvc.InvalidateExamCache(examID)
	writeJSON(w, http.StatusCreated, toPanelQuestionDTO(*created))
}

func (s *Server) handlePanelUpdateQuestion(w http.ResponseWriter, r *http.Request) {
	qID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid question id")
		return
	}
	var req panelQuestionReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	qModel, err := buildSanitizedQuestion(0, qID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "isi soal, tipe, pilihan (>=2 untuk PG), dan kunci wajib valid")
		return
	}
	updated, err := s.store.UpdateQuestion(r.Context(), qModel)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "soal tidak ditemukan")
			return
		}
		s.logger.Error("update question failed", "question_id", qID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	s.examSvc.InvalidateExamCache(updated.ExamID)
	writeJSON(w, http.StatusOK, toPanelQuestionDTO(*updated))
}

func (s *Server) handlePanelDeleteQuestion(w http.ResponseWriter, r *http.Request) {
	qID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid question id")
		return
	}
	examID, err := s.store.DeleteQuestion(r.Context(), qID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "soal tidak ditemukan")
			return
		}
		s.logger.Error("delete question failed", "question_id", qID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	s.examSvc.InvalidateExamCache(examID)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": qID})
}

func (s *Server) handlePanelUploadMedia(w http.ResponseWriter, r *http.Request) {
	if s.mediaDir == "" {
		writeError(w, http.StatusInternalServerError, "media directory not configured")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPanelMediaBytes+64*1024)
	if err := r.ParseMultipartForm(maxPanelMediaBytes); err != nil {
		writeError(w, http.StatusBadRequest, "berkas gambar maksimal 2 MB")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "field multipart 'file' wajib diisi")
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	switch ext {
	case ".webp", ".png", ".jpg", ".jpeg", ".gif":
	default:
		writeError(w, http.StatusBadRequest, "format gambar harus .webp, .png, .jpg, .jpeg, atau .gif")
		return
	}

	data, err := io.ReadAll(io.LimitReader(file, maxPanelMediaBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "gagal membaca berkas gambar")
		return
	}
	if len(data) == 0 || len(data) > maxPanelMediaBytes {
		writeError(w, http.StatusBadRequest, "ukuran gambar harus antara 1 byte dan 2 MB")
		return
	}

	if err := os.MkdirAll(s.mediaDir, 0o755); err != nil {
		s.logger.Error("mkdir media failed", "err", err)
		writeError(w, http.StatusInternalServerError, "gagal membuat folder media")
		return
	}

	var rnd [6]byte
	_, _ = rand.Read(rnd[:])
	fileName := fmt.Sprintf("img-%s-%s%s", time.Now().Format("20060102-150405"), hex.EncodeToString(rnd[:]), ext)
	dst := filepath.Join(s.mediaDir, fileName)
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		s.logger.Error("write media file failed", "err", err)
		writeError(w, http.StatusInternalServerError, "gagal menyimpan berkas gambar")
		return
	}
	s.examSvc.InvalidateExamCache(0)

	writeJSON(w, http.StatusCreated, map[string]any{
		"name":  fileName,
		"url":   "/media/" + fileName,
		"bytes": len(data),
	})
}

// --- Manual Essay Grading & Results ---

func (s *Server) handlePanelListEssays(w http.ResponseWriter, r *http.Request) {
	examID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid exam id")
		return
	}
	essays, err := s.store.ListExamEssays(r.Context(), examID)
	if err != nil {
		s.logger.Error("panel list essays failed", "exam_id", examID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"essays": essays})
}

type panelGradeEssayReq struct {
	NilaiManual    float64 `json:"nilai_manual"`
	CatatanKoreksi string  `json:"catatan_koreksi"`
}

func (s *Server) handlePanelGradeEssay(w http.ResponseWriter, r *http.Request) {
	sessionID, err1 := strconv.ParseInt(r.PathValue("sessionId"), 10, 64)
	questionID, err2 := strconv.ParseInt(r.PathValue("questionId"), 10, 64)
	if err1 != nil || sessionID <= 0 || err2 != nil || questionID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid session_id or question_id")
		return
	}
	var req panelGradeEssayReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	totalSkor, nextStatus, err := s.store.GradeEssayAnswer(
		r.Context(), sessionID, questionID, req.NilaiManual, req.CatatanKoreksi, time.Now().Unix(),
	)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "sesi atau soal esai tidak ditemukan")
			return
		}
		if errors.Is(err, store.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Error("grade essay failed", "session_id", sessionID, "question_id", questionID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id":     sessionID,
		"question_id":    questionID,
		"nilai_manual":   req.NilaiManual,
		"session_skor":   totalSkor,
		"session_status": nextStatus,
	})
}

func (s *Server) handlePanelExamResults(w http.ResponseWriter, r *http.Request) {
	examID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid exam id")
		return
	}
	results, err := s.store.ListExamResults(r.Context(), examID)
	if err != nil {
		s.logger.Error("panel list results failed", "exam_id", examID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handlePanelExamResultsCSV(w http.ResponseWriter, r *http.Request) {
	examID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid exam id")
		return
	}
	ex, err := s.store.GetExamByID(r.Context(), examID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "ujian tidak ditemukan")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	results, err := s.store.ListExamResults(r.Context(), examID)
	if err != nil {
		s.logger.Error("panel results csv failed", "exam_id", examID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	safeName := fmt.Sprintf("rekap-nilai-ujian-%d.csv", ex.ID)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	// UTF-8 BOM so Microsoft Excel opens Indonesian characters cleanly
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"NIS", "Nama", "Kelas", "Sesi", "Status", "Terjawab", "Total Soal", "Skor", "Waktu Mulai"})
	for _, row := range results {
		skorStr := ""
		if row.Skor != nil {
			skorStr = fmt.Sprintf("%.2f", *row.Skor)
		}
		startStr := ""
		if row.StartedAt != nil && *row.StartedAt > 0 {
			startStr = time.Unix(*row.StartedAt, 0).Format("2006-01-02 15:04:05")
		}
		sesiStr := ""
		if row.Sesi > 0 {
			sesiStr = fmt.Sprintf("Sesi %d", row.Sesi)
		}
		_ = cw.Write([]string{
			row.NIS,
			row.Nama,
			row.Kelas,
			sesiStr,
			row.Status,
			strconv.Itoa(row.AnsweredCount),
			strconv.Itoa(row.TotalQuestions),
			skorStr,
			startStr,
		})
	}
	cw.Flush()
}
