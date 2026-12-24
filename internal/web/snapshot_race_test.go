package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
)

// TestSnapshotJSONSafeWhileTogglingChecked guards against a data race between
// snapshot() consumers that serialize the snapshot outside the state lock
// (e.g. writeJSON encoding /api/state responses) and list edits that write
// Candidate.Checked inside the lock. snapshot must hand out deep copies.
func TestSnapshotJSONSafeWhileTogglingChecked(t *testing.T) {
	dir := t.TempDir()
	a := newState(&fakeProcessor{}, nil)
	for i := 0; i < 50; i++ {
		addCandidate(t, a, dir, fmt.Sprintf("clip-%03d.png", i), int64(1024+i))
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// Reader: snapshot under the lock, then encode outside it — exactly what
	// the /api/state handler does via writeJSON.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			snap := a.snapshot()
			var buf bytes.Buffer
			if err := json.NewEncoder(&buf).Encode(snap); err != nil {
				t.Errorf("encode snapshot: %v", err)
				return
			}
			_ = buf.Len()
		}
	}()

	// Writers: toggle per-file and select-all under the state lock.
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			id := fmt.Sprintf("c%d", (i%50)+1)
			a.mu.Lock()
			a.setChecked([]string{id}, i%2 == 0)
			a.mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			a.mu.Lock()
			a.setAllChecked(i%2 == 0)
			a.mu.Unlock()
		}
	}()

	// Let the interleaving run, then stop everything.
	for i := 0; i < 2000; i++ {
		snap := a.snapshot()
		if snap.CheckedCount < 0 || snap.CheckedCount > len(snap.Candidates) {
			t.Fatalf("checked count out of range: %d", snap.CheckedCount)
		}
	}
	close(stop)
	wg.Wait()
}
