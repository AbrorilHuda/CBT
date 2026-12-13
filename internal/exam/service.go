package exam

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"cat-aida/internal/store"
)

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
