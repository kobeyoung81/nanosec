package engine

import (
	"errors"
	"fmt"
	"sync"
)

// ErrReadOnlyLocator is returned when a task tries to write an asset whose
// locator cannot be written (a remote URI). Publishing rejects the definition
// for the same reason; this is the runtime half.
var ErrReadOnlyLocator = errors.New("read_only_locator")

// ErrMissingWrite is returned when a submit omits a declared output.
var ErrMissingWrite = errors.New("outputs_missing")

// AssetBook allocates revisions. Revision numbers are monotonic per asset and
// never reused; the same content for the same task is idempotent, so a retried
// submit does not create a second revision.
type AssetBook struct {
	mu     sync.Mutex
	next   map[string]int
	byHash map[string]map[string]int // asset -> "task|hash" -> revision
	owner  map[string]string         // asset -> revision's task (last writer)
}

// NewAssetBook returns an empty book.
func NewAssetBook() *AssetBook {
	return &AssetBook{next: map[string]int{}, byHash: map[string]map[string]int{}, owner: map[string]string{}}
}

// Put records a revision for asset. The same (asset, task, hash) returns the
// revision already assigned; anything else gets the next number.
func (b *AssetBook) Put(asset, task, hash string) (int, error) {
	if asset == "" {
		return 0, fmt.Errorf("asset id is empty")
	}
	if hash == "" {
		hash = task
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key := task + "|" + hash
	if b.byHash[asset] == nil {
		b.byHash[asset] = map[string]int{}
	}
	if rev, ok := b.byHash[asset][key]; ok {
		return rev, nil
	}
	b.next[asset]++
	rev := b.next[asset]
	b.byHash[asset][key] = rev
	b.owner[asset] = task
	return rev, nil
}

// Revision reports the current revision (0 = never written).
func (b *AssetBook) Revision(asset string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.next[asset]
}

// All returns a copy of the current revisions, for assertions and evidence.
func (b *AssetBook) All() map[string]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]int, len(b.next))
	for k, v := range b.next {
		out[k] = v
	}
	return out
}

// checkWrites enforces the two rules the card pins: a write must be delivered,
// and an asset whose locator is read-only cannot be a write target.
func checkWrites(defWrites []string, provided []string, locators map[string]string) error {
	given := map[string]bool{}
	for _, a := range provided {
		given[a] = true
	}
	for _, want := range defWrites {
		if !given[want] {
			return fmt.Errorf("%w: %s", ErrMissingWrite, want)
		}
		if locators[want] == "uri" {
			return fmt.Errorf("%w: %s", ErrReadOnlyLocator, want)
		}
	}
	return nil
}
