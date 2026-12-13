package exam

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"cat-aida/internal/store"
)

type cachedExamBundle struct {
	exam             store.Exam
	questions        []store.Question
	studentQuestions map[int64]StudentQuestion
	mediaManifest    []MediaManifestItem
	gladiPlain       []byte
	gladiGzip        []byte
}

type examCache struct {
	mu      sync.RWMutex
	bundles map[int64]*cachedExamBundle
}

func newExamCache() *examCache {
	return &examCache{bundles: make(map[int64]*cachedExamBundle)}
}

func (c *examCache) Invalidate(examID int64) {
	c.mu.Lock()
	if examID <= 0 {
		c.bundles = make(map[int64]*cachedExamBundle)
	} else {
		delete(c.bundles, examID)
	}
	c.mu.Unlock()
}

func (s *Service) InvalidateExamCache(examID int64) {
	if s.cache != nil {
		s.cache.Invalidate(examID)
	}
}

func (s *Service) loadExamBundle(ctx context.Context, examID int64) (*cachedExamBundle, error) {
	if s.cache != nil {
		s.cache.mu.RLock()
		b, ok := s.cache.bundles[examID]
		s.cache.mu.RUnlock()
		if ok {
			return b, nil
		}
	}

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

	sqMap := make(map[int64]StudentQuestion, len(questions))
	sqList := make([]StudentQuestion, 0, len(questions))
	mediaSet := make(map[string]struct{})
	for _, q := range questions {
		sq := toStudentQuestion(q, s.maxEssayLen)
		sqMap[q.ID] = sq
		sqList = append(sqList, sq)
		for _, name := range ExtractMediaNames(sq.Media, sq.Isi, string(sq.Opsi)) {
			mediaSet[name] = struct{}{}
		}
	}

	mediaNames := make([]string, 0, len(mediaSet))
	for name := range mediaSet {
		mediaNames = append(mediaNames, name)
	}
	sort.Strings(mediaNames)

	manifest := make([]MediaManifestItem, 0, len(mediaNames))
	for _, name := range mediaNames {
		var sz int64
		if s.mediaDir != "" {
			if stInfo, statErr := os.Stat(filepath.Join(s.mediaDir, filepath.FromSlash(name))); statErr == nil && !stInfo.IsDir() {
				sz = stInfo.Size()
			}
		}
		manifest = append(manifest, MediaManifestItem{Name: name, Bytes: sz})
	}

	gladiResp := GladiPackResponse{
		ExamID:        ex.ID,
		Judul:         ex.Judul,
		DurasiDetik:   durasiDetik(ex),
		Questions:     sqList,
		MediaManifest: manifest,
	}
	plainBytes, err := json.Marshal(gladiResp)
	if err != nil {
		return nil, err
	}
	var gzBuf bytes.Buffer
	gzw, _ := gzip.NewWriterLevel(&gzBuf, gzip.BestSpeed)
	_, _ = gzw.Write(plainBytes)
	_ = gzw.Close()

	b := &cachedExamBundle{
		exam:             *ex,
		questions:        questions,
		studentQuestions: sqMap,
		mediaManifest:    manifest,
		gladiPlain:       plainBytes,
		gladiGzip:        gzBuf.Bytes(),
	}
	if s.cache != nil {
		s.cache.mu.Lock()
		s.cache.bundles[examID] = b
		s.cache.mu.Unlock()
	}
	return b, nil
}
