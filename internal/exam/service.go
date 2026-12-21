package exam

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"cat-aida/internal/store"
)

const (
	DeadlineToleranceSeconds int64 = 5
	DefaultWaitingTimeout          = 30 * time.Minute
	DefaultMaxEssayLength          = 5000
)

var (
	ErrExamNotFound    = errors.New("exam not found")
	ErrSessionNotFound = errors.New("session not found")
	ErrForbidden       = errors.New("forbidden")
	ErrSessionClosed   = errors.New("session already finished or deadline passed")
	ErrSessionNotReady = errors.New("session not ready: call /ready first")
	ErrExamNotOpen     = errors.New("exam is outside its allowed time window")
	ErrAnswerTooLong   = errors.New("answer exceeds maximum allowed length")
	ErrInvalidSeq      = errors.New("answer seq must be >= 1")
	ErrSessionLocked   = errors.New("session locked by anti-cheat: ask proctor to unlock")
)

// StudentQuestion is the student-facing projection of a question.
// It intentionally omits the `kunci` (answer key) field so it can never leak.
type StudentQuestion struct {
	ID        int64           `json:"id"`
	Tipe      string          `json:"tipe"`
	Isi       string          `json:"isi"`
	Opsi      json.RawMessage `json:"opsi,omitempty"`
	Poin      float64         `json:"poin"`
	GroupID   *string         `json:"group_id,omitempty"`
	Media     string          `json:"media,omitempty"`
	MaxLength int             `json:"max_length,omitempty"`
}

func toStudentQuestion(q store.Question, maxEssayLen int) StudentQuestion {
	var gid *string
	if q.GroupID.Valid && q.GroupID.String != "" {
		v := q.GroupID.String
		gid = &v
	}
	tipe := q.Tipe
	if tipe == "pg" || tipe == "" {
		tipe = store.QuestionTypePG
	}
	var opsi json.RawMessage
	var cleanOpsi string
	if tipe != store.QuestionTypeEsai && q.OpsiJSON != "" && q.OpsiJSON != "[]" && q.OpsiJSON != "null" {
		if sanitized, err := SanitizeOptionsJSON(q.OpsiJSON); err == nil {
			cleanOpsi = sanitized
			opsi = json.RawMessage(sanitized)
		} else {
			cleanOpsi = q.OpsiJSON
			opsi = json.RawMessage(q.OpsiJSON)
		}
	}
	_ = cleanOpsi
	maxLen := 0
	if tipe == store.QuestionTypeEsai {
		maxLen = maxEssayLen
	}
	return StudentQuestion{
		ID:        q.ID,
		Tipe:      tipe,
		Isi:       SanitizeQuestionHTML(q.Isi),
		Opsi:      opsi,
		Poin:      q.Poin,
		GroupID:   gid,
		Media:     NormalizeMediaName(q.Media),
		MaxLength: maxLen,
	}
}

type SavedAnswer struct {
	QuestionID int64  `json:"question_id"`
	Jawaban    string `json:"jawaban"`
	Seq        int64  `json:"seq"`
}

// MediaManifestItem describes a media asset referenced by an exam bundle (column, inline HTML, or options).
type MediaManifestItem struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// ExamInfo holds exam metadata for the student instruction screen (login & /api/me).
type ExamInfo struct {
	ID          int64  `json:"id"`
	Judul       string `json:"judul"`
	DurasiDetik int64  `json:"durasi_detik"`
	Aturan      string `json:"aturan"`
	Mulai       int64  `json:"mulai"`
	Selesai     int64  `json:"selesai"`
}

// ToExamInfo builds a sanitized student-safe ExamInfo DTO.
func ToExamInfo(ex *store.Exam) ExamInfo {
	if ex == nil {
		return ExamInfo{}
	}
	return ExamInfo{
		ID:          ex.ID,
		Judul:       ex.Judul,
		DurasiDetik: durasiDetik(ex),
		Aturan:      SanitizeQuestionHTML(ex.Aturan),
		Mulai:       ex.Mulai,
		Selesai:     ex.Selesai,
	}
}

// MeSessionSummary describes a student's existing exam session on GET /api/me.
type MeSessionSummary struct {
	SessionID        int64  `json:"session_id"`
	Status           string `json:"status"`
	StartedAt        *int64 `json:"started_at"`
	DeadlineAt       *int64 `json:"deadline_at"`
	RemainingSeconds int64  `json:"remaining_seconds"`
}

// StartResponse is returned by POST /api/exams/{id}/start. While status is 'menunggu_siap'
// started_at and deadline_at are null and the timer is NOT running; remaining_seconds then equals durasi_detik.
// Questions are already ordered in the student's shuffled sequence; urutan_soal is provided for reference only.
type StartResponse struct {
	SessionID        int64                 `json:"session_id"`
	ExamID           int64                 `json:"exam_id"`
	Judul            string                `json:"judul"`
	Status           string                `json:"status"`
	DurasiDetik      int64                 `json:"durasi_detik"`
	StartedAt        *int64                `json:"started_at"`
	DeadlineAt       *int64                `json:"deadline_at"`
	RemainingSeconds int64                 `json:"remaining_seconds"`
	AntiCheat        store.AntiCheatConfig `json:"anti_cheat"`
	ViolationCount   int                   `json:"violation_count"`
	Locked           bool                  `json:"locked"`
	LockedReason     string                `json:"locked_reason,omitempty"`
	UrutanSoal       []int64               `json:"urutan_soal"`
	Questions        []StudentQuestion     `json:"questions"`
	MediaManifest    []MediaManifestItem   `json:"media_manifest"`
	Answers          []SavedAnswer         `json:"answers"`
}

type Service struct {
	store          *store.Store
	now            func() time.Time
	waitingTimeout time.Duration
	maxEssayLen    int
	mediaDir       string
	cache          *examCache
}

func NewService(st *store.Store) *Service {
	return &Service{
		store:          st,
		now:            time.Now,
		waitingTimeout: DefaultWaitingTimeout,
		maxEssayLen:    DefaultMaxEssayLength,
		cache:          newExamCache(),
	}
}

// SetNowFunc overrides the clock for deterministic tests.
func (s *Service) SetNowFunc(fn func() time.Time) {
	s.now = fn
}

// SetWaitingTimeout configures how long a session may stay in 'menunggu_siap' before it is cancelled.
func (s *Service) SetWaitingTimeout(d time.Duration) {
	if d > 0 {
		s.waitingTimeout = d
	}
}

// SetMaxEssayLen configures the maximum character (rune) length for essay/text answers.
func (s *Service) SetMaxEssayLen(n int) {
	if n > 0 {
		s.maxEssayLen = n
		s.InvalidateExamCache(0)
	}
}

// SetMediaDir configures the media directory used to compute byte sizes in media_manifest.
func (s *Service) SetMediaDir(dir string) {
	if dir != s.mediaDir {
		s.mediaDir = dir
		s.InvalidateExamCache(0)
	}
}

// GetMeExamAndSession loads the exam info and optional existing student session for GET /api/me.
func (s *Service) GetMeExamAndSession(ctx context.Context, examID, userID int64) (*ExamInfo, *MeSessionSummary, int64, error) {
	nowUnix := s.now().Unix()
	if examID <= 0 {
		return nil, nil, nowUnix, nil
	}
	bundle, err := s.loadExamBundle(ctx, examID)
	if err != nil {
		if errors.Is(err, ErrExamNotFound) {
			return nil, nil, nowUnix, nil
		}
		return nil, nil, nowUnix, err
	}
	info := ToExamInfo(&bundle.exam)

	sess, err := s.store.GetExamSession(ctx, examID, userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return &info, nil, nowUnix, nil
		}
		return nil, nil, nowUnix, err
	}
	summary := &MeSessionSummary{
		SessionID:        sess.ID,
		Status:           sess.Status,
		StartedAt:        int64Ptr(sess.StartedAt.Int64, sess.StartedAt.Valid),
		DeadlineAt:       int64Ptr(sess.DeadlineAt.Int64, sess.DeadlineAt.Valid),
		RemainingSeconds: remainingSeconds(sess, durasiDetik(&bundle.exam), nowUnix),
	}
	return &info, summary, nowUnix, nil
}

func int64Ptr(n int64, valid bool) *int64 {
	if !valid {
		return nil
	}
	v := n
	return &v
}

// remainingSeconds is always computed by the server: the full duration while waiting, the time left to the
// deadline while running, and 0 otherwise.
func remainingSeconds(sess *store.ExamSession, durasiDetik, nowUnix int64) int64 {
	switch sess.Status {
	case store.StatusMenungguSiap:
		return durasiDetik
	case store.StatusBerjalan:
		if !sess.DeadlineAt.Valid {
			return 0
		}
		if r := sess.DeadlineAt.Int64 - nowUnix; r > 0 {
			return r
		}
	}
	return 0
}

func durasiDetik(ex *store.Exam) int64 { return int64(ex.DurasiMenit) * 60 }

// StartExam idempotently creates or resumes an exam session for (examID, userID).
// A new session starts in 'menunggu_siap' (timer not running) and requires the exam window to be open.
// Question definitions are served from the per-exam in-memory cache; only student order and answers are per-request.
func (s *Service) StartExam(ctx context.Context, examID, userID int64) (*StartResponse, error) {
	bundle, err := s.loadExamBundle(ctx, examID)
	if err != nil {
		return nil, err
	}
	ex := &bundle.exam

	sess, err := s.store.GetExamSession(ctx, examID, userID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	nowUnix := s.now().Unix()
	if sess == nil {
		var studentSesi int
		if u, uErr := s.store.GetUserByID(ctx, userID); uErr == nil && u != nil {
			studentSesi = u.Sesi
		}
		if winErr := store.CheckExamAccessWindow(ex.Mulai, ex.Selesai, ex.SettingsJSON, studentSesi, nowUnix); winErr != nil {
			return nil, mapStoreErr(winErr)
		}
		order, err := ShuffleQuestions(bundle.questions)
		if err != nil {
			return nil, err
		}
		orderBytes, err := json.Marshal(order)
		if err != nil {
			return nil, fmt.Errorf("marshal question order: %w", err)
		}
		sess, err = s.store.CreateExamSession(ctx, store.ExamSession{
			ExamID:         examID,
			UserID:         userID,
			CreatedAt:      nowUnix,
			UrutanSoalJSON: string(orderBytes),
		})
		if err != nil {
			return nil, err
		}
	}

	var order []int64
	if err := json.Unmarshal([]byte(sess.UrutanSoalJSON), &order); err != nil {
		return nil, fmt.Errorf("unmarshal urutan_soal_json: %w", err)
	}

	orderedQuestions := make([]StudentQuestion, 0, len(order))
	for _, qid := range order {
		if sq, ok := bundle.studentQuestions[qid]; ok {
			orderedQuestions = append(orderedQuestions, sq)
		}
	}

	saved, err := s.store.ListAnswersBySession(ctx, sess.ID)
	if err != nil {
		return nil, err
	}
	savedDTO := make([]SavedAnswer, 0, len(saved))
	for _, a := range saved {
		savedDTO = append(savedDTO, SavedAnswer{QuestionID: a.QuestionID, Jawaban: a.Jawaban, Seq: a.Seq})
	}

	return &StartResponse{
		SessionID:        sess.ID,
		ExamID:           sess.ExamID,
		Judul:            ex.Judul,
		Status:           sess.Status,
		DurasiDetik:      durasiDetik(ex),
		StartedAt:        int64Ptr(sess.StartedAt.Int64, sess.StartedAt.Valid),
		DeadlineAt:       int64Ptr(sess.DeadlineAt.Int64, sess.DeadlineAt.Valid),
		RemainingSeconds: remainingSeconds(sess, durasiDetik(ex), nowUnix),
		AntiCheat:        store.ParseAntiCheatConfig(ex.SettingsJSON),
		ViolationCount:   sess.ViolationCount,
		Locked:           sess.LockedReason != "",
		LockedReason:     sess.LockedReason,
		UrutanSoal:       order,
		Questions:        orderedQuestions,
		MediaManifest:    bundle.mediaManifest,
		Answers:          savedDTO,
	}, nil
}

type ReadyResponse struct {
	SessionID        int64                 `json:"session_id"`
	Status           string                `json:"status"`
	DurasiDetik      int64                 `json:"durasi_detik"`
	StartedAt        *int64                `json:"started_at"`
	DeadlineAt       *int64                `json:"deadline_at"`
	RemainingSeconds int64                 `json:"remaining_seconds"`
	ServerTime       int64                 `json:"server_time"`
	AntiCheat        store.AntiCheatConfig `json:"anti_cheat"`
	ViolationCount   int                   `json:"violation_count"`
	Locked           bool                  `json:"locked"`
	LockedReason     string                `json:"locked_reason,omitempty"`
}

// Ready starts the exam timer. Idempotent: the first call fixes started_at/deadline_at, later calls return the same values.
func (s *Service) Ready(ctx context.Context, sessionID, userID int64) (*ReadyResponse, error) {
	nowUnix := s.now().Unix()
	sess, err := s.store.MarkSessionReady(ctx, sessionID, userID, nowUnix)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	ex, err := s.store.GetExamByID(ctx, sess.ExamID)
	if err != nil {
		return nil, err
	}
	return &ReadyResponse{
		SessionID:        sess.ID,
		Status:           sess.Status,
		DurasiDetik:      durasiDetik(ex),
		StartedAt:        int64Ptr(sess.StartedAt.Int64, sess.StartedAt.Valid),
		DeadlineAt:       int64Ptr(sess.DeadlineAt.Int64, sess.DeadlineAt.Valid),
		RemainingSeconds: remainingSeconds(sess, durasiDetik(ex), nowUnix),
		ServerTime:       nowUnix,
		AntiCheat:        store.ParseAntiCheatConfig(ex.SettingsJSON),
		ViolationCount:   sess.ViolationCount,
		Locked:           sess.LockedReason != "",
		LockedReason:     sess.LockedReason,
	}, nil
}

func mapStoreErr(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return ErrSessionNotFound
	case errors.Is(err, store.ErrForbidden):
		return ErrForbidden
	case errors.Is(err, store.ErrSessionClosed):
		return ErrSessionClosed
	case errors.Is(err, store.ErrSessionNotReady):
		return ErrSessionNotReady
	case errors.Is(err, store.ErrExamNotOpen):
		return ErrExamNotOpen
	case errors.Is(err, store.ErrShiftNotOpen):
		return err
	case errors.Is(err, store.ErrAnswerTooLong):
		return ErrAnswerTooLong
	case errors.Is(err, store.ErrInvalidSeq):
		return ErrInvalidSeq
	case errors.Is(err, store.ErrSessionLocked):
		return ErrSessionLocked
	}
	return err
}

type GladiPackResponse struct {
	ExamID        int64               `json:"exam_id"`
	Judul         string              `json:"judul"`
	DurasiDetik   int64               `json:"durasi_detik"`
	Questions     []StudentQuestion   `json:"questions"`
	MediaManifest []MediaManifestItem `json:"media_manifest"`
}

// GetGladiPackEncoded returns the cached pre-encoded (and optionally pre-gzipped) gladi bundle.
func (s *Service) GetGladiPackEncoded(ctx context.Context, examID int64, wantGzip bool) (payload []byte, isGzip bool, err error) {
	targetID := examID
	if targetID <= 0 {
		exams, lErr := s.store.ListExams(ctx)
		if lErr != nil {
			return nil, false, lErr
		}
		if len(exams) == 0 {
			return nil, false, ErrExamNotFound
		}
		targetID = exams[0].ID
	}
	bundle, err := s.loadExamBundle(ctx, targetID)
	if err != nil {
		return nil, false, err
	}
	if wantGzip && len(bundle.gladiGzip) > 0 {
		return bundle.gladiGzip, true, nil
	}
	return bundle.gladiPlain, false, nil
}

// GetGladiPack returns the student-safe question bundle (strictly without `kunci`)
// matching the selected exam's question count and media payload for field rehearsal.
func (s *Service) GetGladiPack(ctx context.Context, examID int64) (*GladiPackResponse, error) {
	plain, _, err := s.GetGladiPackEncoded(ctx, examID, false)
	if err != nil {
		return nil, err
	}
	var out GladiPackResponse
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GladiDurasiDetik returns the duration (seconds) of the exam used for the rehearsal, so /api/gladi/ready can
// mimic the real "paket siap" step without creating any session.
func (s *Service) GladiDurasiDetik(ctx context.Context, examID int64) (int64, error) {
	pack, err := s.GetGladiPack(ctx, examID)
	if err != nil {
		return 0, err
	}
	return pack.DurasiDetik, nil
}

type SaveAnswersResponse struct {
	Saved            int                       `json:"saved"`
	Results          []store.AnswerApplyResult `json:"results"`
	RemainingSeconds int64                     `json:"remaining_seconds"`
}

func (s *Service) SaveAnswers(ctx context.Context, sessionID, userID int64, items []store.AnswerInput) (*SaveAnswersResponse, error) {
	results, saved, remaining, err := s.store.UpsertAnswers(ctx, sessionID, userID, items, s.now().Unix(), DeadlineToleranceSeconds, s.maxEssayLen)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	return &SaveAnswersResponse{Saved: saved, Results: results, RemainingSeconds: remaining}, nil
}

type HeartbeatResponse struct {
	RemainingSeconds int64  `json:"remaining_seconds"`
	Status           string `json:"status"`
	ServerTime       int64  `json:"server_time"`
	ViolationCount   int    `json:"violation_count"`
	Locked           bool   `json:"locked"`
	LockedReason     string `json:"locked_reason,omitempty"`
}

func (s *Service) Heartbeat(ctx context.Context, sessionID, userID int64, tokenHash string) (*HeartbeatResponse, error) {
	sess, err := s.store.GetExamSessionByID(ctx, sessionID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if sess.UserID != userID {
		return nil, ErrForbidden
	}

	nowUnix := s.now().Unix()
	if err := s.store.UpdateLastSeen(ctx, tokenHash, userID, nowUnix); err != nil {
		return nil, err
	}

	var dur int64
	if sess.Status == store.StatusMenungguSiap {
		ex, err := s.store.GetExamByID(ctx, sess.ExamID)
		if err != nil {
			return nil, err
		}
		dur = durasiDetik(ex)
	}
	return &HeartbeatResponse{
		RemainingSeconds: remainingSeconds(sess, dur, nowUnix),
		Status:           sess.Status,
		ServerTime:       nowUnix,
		ViolationCount:   sess.ViolationCount,
		Locked:           sess.LockedReason != "",
		LockedReason:     sess.LockedReason,
	}, nil
}

func (s *Service) RecordViolation(ctx context.Context, sessionID, userID int64, kind string, durationSec int, detail string) (*store.ViolationRecordResult, error) {
	res, err := s.store.RecordViolation(ctx, sessionID, userID, kind, durationSec, detail, s.now().Unix())
	if err != nil {
		return nil, mapStoreErr(err)
	}
	return res, nil
}

type SubmitResponse struct {
	SessionID          int64                     `json:"session_id"`
	Status             string                    `json:"status"`
	Skor               float64                   `json:"skor"`
	NeedsManualGrading bool                      `json:"needs_manual_grading"`
	RemainingSeconds   int64                     `json:"remaining_seconds"`
	Results            []store.AnswerApplyResult `json:"results,omitempty"`
}

func (s *Service) SubmitExam(ctx context.Context, sessionID, userID int64, finalAnswers []store.AnswerInput) (*SubmitResponse, error) {
	skor, status, results, err := s.store.SubmitSession(ctx, sessionID, userID, true, finalAnswers, s.now().Unix(), DeadlineToleranceSeconds, s.maxEssayLen)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	return &SubmitResponse{
		SessionID:          sessionID,
		Status:             status,
		Skor:               skor,
		NeedsManualGrading: status == store.StatusMenungguKoreksi,
		RemainingSeconds:   0,
		Results:            results,
	}, nil
}

// AutoSubmitExpired finds all RUNNING sessions (timer started) whose deadline (+ tolerance) has passed
// and submits them via the single batch writer. Sessions in 'menunggu_siap' are never touched here.
func (s *Service) AutoSubmitExpired(ctx context.Context) (int, error) {
	cutoff := s.now().Unix() - DeadlineToleranceSeconds
	ids, err := s.store.ListExpiredRunningSessions(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	submitted := 0
	for _, id := range ids {
		if _, _, _, err := s.store.SubmitSession(ctx, id, 0, false, nil, s.now().Unix(), DeadlineToleranceSeconds, s.maxEssayLen); err != nil {
			if errors.Is(err, store.ErrWriterClosed) {
				return submitted, err
			}
			continue
		}
		submitted++
	}
	return submitted, nil
}

// CancelStaleWaiting cancels sessions that stayed in 'menunggu_siap' longer than the configured timeout.
func (s *Service) CancelStaleWaiting(ctx context.Context) (int64, error) {
	return s.store.DeleteStaleWaitingSessions(ctx, s.now().Add(-s.waitingTimeout).Unix())
}

// StartAutoSubmitLoop periodically submits expired sessions and cancels stale waiting ones until ctx is canceled.
func (s *Service) StartAutoSubmitLoop(ctx context.Context, interval time.Duration, logger *slog.Logger) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := s.AutoSubmitExpired(ctx)
			if err != nil {
				if ctx.Err() == nil {
					logger.Error("auto-submit scan failed", "err", err)
				}
			} else if n > 0 {
				logger.Info("auto-submitted expired sessions", "count", n)
			}
			c, err := s.CancelStaleWaiting(ctx)
			if err != nil {
				if ctx.Err() == nil {
					logger.Error("cancel stale waiting sessions failed", "err", err)
				}
			} else if c > 0 {
				logger.Info("cancelled stale waiting sessions", "count", c)
			}
		}
	}
}
