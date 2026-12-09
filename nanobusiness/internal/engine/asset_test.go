package engine

import (
	"errors"
	"sync"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

func TestAssets_ConcurrentRevisionsAreUnique(t *testing.T) {
	book := NewAssetBook()
	const n = 50
	var wg sync.WaitGroup
	seen := make([]int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rev, err := book.Put("a", "task", string(rune('a'+i%26))+"-"+string(rune('a'+i/26)))
			if err != nil {
				t.Errorf("put: %v", err)
				return
			}
			seen[i] = rev
		}(i)
	}
	wg.Wait()
	unique := map[int]bool{}
	for _, r := range seen {
		if r == 0 || unique[r] {
			t.Fatalf("revision %d is zero or duplicated", r)
		}
		unique[r] = true
	}
	if book.Revision("a") != n {
		t.Fatalf("final revision %d, want %d", book.Revision("a"), n)
	}
}

func TestAssets_SameContentSameTaskIsIdempotent(t *testing.T) {
	book := NewAssetBook()
	first, _ := book.Put("a", "T1", "hash1")
	again, _ := book.Put("a", "T1", "hash1")
	if first != again {
		t.Fatalf("retry produced revision %d, first was %d", again, first)
	}
	next, _ := book.Put("a", "T1", "hash2")
	if next != first+1 {
		t.Fatalf("new content revision %d, want %d", next, first+1)
	}
}

func TestAssets_ReadOnlyLocatorRejected(t *testing.T) {
	bu := loadFixture(t, "minimal")
	loop := NewLoop(bu.Workflows[0])
	loop.Locators = map[string]string{"a": "uri"}
	loop.tasks["T1"].state = store.TaskInProgress

	err := loop.SubmitWith("T1", "cli", "done", []string{"a"}, "")
	if !errors.Is(err, ErrReadOnlyLocator) {
		t.Fatalf("want read_only_locator, got %v", err)
	}
}

func TestAssets_MissingWriteRejected(t *testing.T) {
	bu := loadFixture(t, "minimal")
	loop := NewLoop(bu.Workflows[0])
	loop.tasks["T1"].state = store.TaskInProgress

	err := loop.SubmitWith("T1", "cli", "done", nil, "")
	if !errors.Is(err, ErrMissingWrite) {
		t.Fatalf("want outputs_missing, got %v", err)
	}
}

func TestAssets_FailedSubmitDoesNotCreateARevision(t *testing.T) {
	bu := loadFixture(t, "minimal")
	loop := NewLoop(bu.Workflows[0])
	loop.tasks["T1"].state = store.TaskInProgress
	_ = loop.SubmitWith("T1", "cli", "done", nil, "")
	if got := loop.Facts().AssetRevision("a"); got != 0 {
		t.Fatalf("revision %d after a refused submit", got)
	}
}

func TestAssets_IntentReadsTheBook(t *testing.T) {
	bu := loadFixture(t, "minimal")
	wf := bu.Workflows[0]
	loop := NewLoop(wf)
	if v, _ := loop.Intent(); v != NotMet {
		t.Fatalf("before any write: %s", v)
	}
	if _, err := loop.Run("cli"); err != nil {
		t.Fatal(err)
	}
	if v, reason := loop.Intent(); v != Met {
		t.Fatalf("after the run: %s (%s)", v, reason)
	}
}

var _ = spec.End
