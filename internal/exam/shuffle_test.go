package exam

import (
	"database/sql"
	"reflect"
	"testing"

	"cat-aida/internal/store"
)

func TestShuffleQuestionsPreservesGroupBlocks(t *testing.T) {
	var questions []store.Question
	for i := int64(1); i <= 20; i++ {
		var gid sql.NullString
		switch {
		case i >= 3 && i <= 6:
			gid = sql.NullString{String: "grp-a", Valid: true}
		case i >= 11 && i <= 13:
			gid = sql.NullString{String: "grp-b", Valid: true}
		}
		questions = append(questions, store.Question{
			ID:      i,
			ExamID:  1,
			GroupID: gid,
		})
	}

	expectedGrpA := []int64{3, 4, 5, 6}
	expectedGrpB := []int64{11, 12, 13}

	seenOrders := make(map[string]bool)
	for run := 0; run < 50; run++ {
		order, err := ShuffleQuestions(questions)
		if err != nil {
			t.Fatalf("ShuffleQuestions failed: %v", err)
		}
		if len(order) != len(questions) {
			t.Fatalf("expected %d questions, got %d", len(questions), len(order))
		}

		// Verify all IDs are unique and in range 1..20
		seen := make(map[int64]bool, len(order))
		for _, id := range order {
			if seen[id] {
				t.Fatalf("duplicate question id %d in order %v", id, order)
			}
			seen[id] = true
		}

		// Verify grp-a is contiguous and in exact order [3,4,5,6]
		idxA := indexOf(order, 3)
		if idxA < 0 || idxA+len(expectedGrpA) > len(order) || !reflect.DeepEqual(order[idxA:idxA+len(expectedGrpA)], expectedGrpA) {
			t.Fatalf("grp-a block broken in order: %v", order)
		}

		// Verify grp-b is contiguous and in exact order [11,12,13]
		idxB := indexOf(order, 11)
		if idxB < 0 || idxB+len(expectedGrpB) > len(order) || !reflect.DeepEqual(order[idxB:idxB+len(expectedGrpB)], expectedGrpB) {
			t.Fatalf("grp-b block broken in order: %v", order)
		}

		key := ""
		for _, id := range order {
			key += string(rune('A' + id))
		}
		seenOrders[key] = true
	}

	if len(seenOrders) < 5 {
		t.Fatalf("expected diverse shuffled orders, only saw %d unique orders", len(seenOrders))
	}
}

func indexOf(s []int64, target int64) int {
	for i, v := range s {
		if v == target {
			return i
		}
	}
	return -1
}
