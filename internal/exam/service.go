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

const DeadlineToleranceSeconds int64 = 5

var (
	ErrExamNotFound    = errors.New("exam not found")
	ErrSessionNotFound = errors.New("session not found")
	ErrForbidden       = errors.New("forbidden")
	ErrSessionClosed   = errors.New("session already finished or deadline passed")
)

// StudentQuestion is the student-facing projection of a question.
// It intentionally omits the `kunci` (answer key) field so it can never leak.
type StudentQuestion struct {
	ID      int64           `json:"id"`
	Tipe    string          `json:"tipe"`
	Isi     string          `json:"isi"`
	Opsi    json.RawMessage `json:"opsi"`
	Poin    float64         `json:"poin"`
	GroupID *string         `json:"group_id,omitempty"`
	Media   string          `json:"media,omitempty"`
}

type SavedAnswer struct {
	QuestionID int64  `json:"question_id"`
	Jawaban    string `json:"jawaban"`
}

type StartResponse struct {
	SessionID        int64             `json:"session_id"`
	ExamID           int64             `json:"exam_id"`
	Judul            string            `json:"judul"`
	Status           string            `json:"status"`
	StartedAt        int64             `json:"started_at"`
	DeadlineAt       int64             `json:"deadline_at"`
	RemainingSeconds int64             `json:"remaining_seconds"`
	Questions        []StudentQuestion `json:"questions"`
	Answers          []SavedAnswer     `json:"answers"`
}

type Service struct {
	store *store.Store
	now   func() time.Time
}

func NewService(st *store.Store) *Service {
	return &Service{
		store: st,
		now:   time.Now,
	}
}

// SetNowFunc overrides the clock for deterministic tests.
func (s *Service) SetNowFunc(fn func() time.Time) {
	s.now = fn
}

// StartExam idempotently creates or resumes an exam session for (examID, userID).
func (s *Service) StartExam(ctx context.Context, examID, userID int64) (*StartResponse, error) {
	ex, err := s.store.GetExamByID(ctx, examID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrExamNotFound
		}
		return nil, err
	}

	questions, err := s.store.ListQuestionsByExam(ctx, examID)
	if err != nil {
		return nil, err
	}

	sess, err := s.store.GetExamSession(ctx, examID, userID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	nowUnix := s.now().Unix()
	if sess == nil {
		order, err := ShuffleQuestions(questions)
		if err != nil {
			return nil, err
		}
		orderBytes, err := json.Marshal(order)
		if err != nil {
			return nil, fmt.Errorf("marshal question order: %w", err)
		}
		newSess := store.ExamSession{
			ExamID:         examID,
			UserID:         userID,
			StartedAt:      nowUnix,
			DeadlineAt:     nowUnix + int64(ex.DurasiMenit)*60,
			UrutanSoalJSON: string(orderBytes),
			Status:         "berjalan",
		}
		sess, err = s.store.CreateExamSession(ctx, newSess)
		if err != nil {
			return nil, err
		}
	}

	var order []int64
	if err := json.Unmarshal([]byte(sess.UrutanSoalJSON), &order); err != nil {
		return nil, fmt.Errorf("unmarshal urutan_soal_json: %w", err)
	}

	qMap := make(map[int64]store.Question, len(questions))
	for _, q := range questions {
		qMap[q.ID] = q
	}

	orderedQuestions := make([]StudentQuestion, 0, len(order))
	for _, qid := range order {
		q, ok := qMap[qid]
		if !ok {
			continue
		}
		var gid *string
		if q.GroupID.Valid && q.GroupID.String != "" {
			v := q.GroupID.String
			gid = &v
		}
		orderedQuestions = append(orderedQuestions, StudentQuestion{
			ID:      q.ID,
			Tipe:    q.Tipe,
			Isi:     q.Isi,
			Opsi:    json.RawMessage(q.OpsiJSON),
			Poin:    q.Poin,
			GroupID: gid,
			Media:   q.Media,
		})
	}

	saved, err := s.store.ListAnswersBySession(ctx, sess.ID)
	if err != nil {
		return nil, err
	}
	savedDTO := make([]SavedAnswer, 0, len(saved))
	for _, a := range saved {
		savedDTO = append(savedDTO, SavedAnswer{
			QuestionID: a.QuestionID,
			Jawaban:    a.Jawaban,
		})
	}

	remaining := sess.DeadlineAt - nowUnix
	if remaining < 0 || sess.Status == "selesai" {
		remaining = 0
	}

	return &StartResponse{
		SessionID:        sess.ID,
		ExamID:           sess.ExamID,
		Judul:            ex.Judul,
		Status:           sess.Status,
		StartedAt:        sess.StartedAt,
		DeadlineAt:       sess.DeadlineAt,
		RemainingSeconds: remaining,
		Questions:        orderedQuestions,
		Answers:          savedDTO,
	}, nil
}

type GladiPackResponse struct {
	ExamID    int64             `json:"exam_id"`
	Judul     string            `json:"judul"`
	Questions []StudentQuestion `json:"questions"`
}

// GetGladiPack returns the student-safe question bundle (strictly without `kunci`)
// matching the selected exam's question count and media payload for field rehearsal.
func (s *Service) GetGladiPack(ctx context.Context, examID int64) (*GladiPackResponse, error) {
	var ex *store.Exam
	var err error
	if examID > 0 {
		ex, err = s.store.GetExamByID(ctx, examID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, ErrExamNotFound
			}
			return nil, err
		}
	} else {
		exams, lErr := s.store.ListExams(ctx)
		if lErr != nil {
			return nil, lErr
		}
		if len(exams) == 0 {
			return nil, ErrExamNotFound
		}
		ex = &exams[0]
	}

	questions, err := s.store.ListQuestionsByExam(ctx, ex.ID)
	if err != nil {
		return nil, err
	}

	out := make([]StudentQuestion, 0, len(questions))
	for _, q := range questions {
		var gid *string
		if q.GroupID.Valid && q.GroupID.String != "" {
			v := q.GroupID.String
			gid = &v
		}
		out = append(out, StudentQuestion{
			ID:      q.ID,
			Tipe:    q.Tipe,
			Isi:     q.Isi,
			Opsi:    json.RawMessage(q.OpsiJSON),
			Poin:    q.Poin,
			GroupID: gid,
			Media:   q.Media,
		})
	}
	return &GladiPackResponse{
		ExamID:    ex.ID,
		Judul:     ex.Judul,
		Questions: out,
	}, nil
}

type SaveAnswersResponse struct {
	Saved            int   `json:"saved"`
	RemainingSeconds int64 `json:"remaining_seconds"`
}

func (s *Service) SaveAnswers(ctx context.Context, sessionID, userID int64, items []store.AnswerInput) (*SaveAnswersResponse, error) {
	saved, remaining, err := s.store.UpsertAnswers(ctx, sessionID, userID, items, s.now().Unix(), DeadlineToleranceSeconds)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, ErrSessionNotFound
		case errors.Is(err, store.ErrForbidden):
			return nil, ErrForbidden
		case errors.Is(err, store.ErrSessionClosed):
			return nil, ErrSessionClosed
		default:
			return nil, err
		}
	}
	return &SaveAnswersResponse{
		Saved:            saved,
		RemainingSeconds: remaining,
	}, nil
}

type HeartbeatResponse struct {
	RemainingSeconds int64  `json:"remaining_seconds"`
	Status           string `json:"status"`
	ServerTime       int64  `json:"server_time"`
}

func (s *Service) Heartbeat(ctx context.Context, sessionID, userID int64, tokenHash string) (*HeartbeatResponse, error) {
	sess, err := s.store.GetExamSessionByID(ctx, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrSessionNotFound
		}
		return nil, err
	}
	if sess.UserID != userID {
		return nil, ErrForbidden
	}

	nowUnix := s.now().Unix()
	if err := s.store.UpdateLastSeen(ctx, tokenHash, nowUnix); err != nil {
		return nil, err
	}

	remaining := sess.DeadlineAt - nowUnix
	if remaining < 0 || sess.Status == "selesai" {
		remaining = 0
	}
	return &HeartbeatResponse{
		RemainingSeconds: remaining,
		Status:           sess.Status,
		ServerTime:       nowUnix,
	}, nil
}

type SubmitResponse struct {
	SessionID int64   `json:"session_id"`
	Status    string  `json:"status"`
	Skor      float64 `json:"skor"`
}

func (s *Service) SubmitExam(ctx context.Context, sessionID, userID int64) (*SubmitResponse, error) {
	skor, status, err := s.store.SubmitSession(ctx, sessionID, userID, true)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, ErrSessionNotFound
		case errors.Is(err, store.ErrForbidden):
			return nil, ErrForbidden
		default:
			return nil, err
		}
	}
	return &SubmitResponse{
		SessionID: sessionID,
		Status:    status,
		Skor:      skor,
	}, nil
}

// AutoSubmitExpired finds all running sessions whose deadline (+ tolerance) has passed
// and submits them via the single batch writer.
func (s *Service) AutoSubmitExpired(ctx context.Context) (int, error) {
	cutoff := s.now().Unix() - DeadlineToleranceSeconds
	ids, err := s.store.ListExpiredRunningSessions(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	submitted := 0
	for _, id := range ids {
		if _, _, err := s.store.SubmitSession(ctx, id, 0, false); err != nil {
			if errors.Is(err, store.ErrWriterClosed) {
				return submitted, err
			}
			continue
		}
		submitted++
	}
	return submitted, nil
}

// StartAutoSubmitLoop periodically submits expired sessions until ctx is canceled.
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
				continue
			}
			if n > 0 {
				logger.Info("auto-submitted expired sessions", "count", n)
			}
		}
	}
}
