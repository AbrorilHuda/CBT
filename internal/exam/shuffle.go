package exam

import (
	"crypto/rand"
	"fmt"
	"math/big"

	"cat-aida/internal/store"
)

// ShuffleQuestions produces a cryptographically random ordering of question IDs.
// Questions sharing the same non-empty group_id stay contiguous in their original
// relative order as a single block; the blocks themselves are shuffled.
func ShuffleQuestions(questions []store.Question) ([]int64, error) {
	if len(questions) == 0 {
		return []int64{}, nil
	}

	var blocks [][]int64
	groupIdx := make(map[string]int)

	for _, q := range questions {
		if q.GroupID.Valid && q.GroupID.String != "" {
			gid := q.GroupID.String
			if idx, ok := groupIdx[gid]; ok {
				blocks[idx] = append(blocks[idx], q.ID)
			} else {
				groupIdx[gid] = len(blocks)
				blocks = append(blocks, []int64{q.ID})
			}
		} else {
			blocks = append(blocks, []int64{q.ID})
		}
	}

	// Fisher-Yates shuffle using crypto/rand.
	for i := len(blocks) - 1; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return nil, fmt.Errorf("crypto/rand shuffle: %w", err)
		}
		j := int(n.Int64())
		blocks[i], blocks[j] = blocks[j], blocks[i]
	}

	order := make([]int64, 0, len(questions))
	for _, b := range blocks {
		order = append(order, b...)
	}
	return order, nil
}
