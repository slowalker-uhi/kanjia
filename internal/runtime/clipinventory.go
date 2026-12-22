package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ClipInventory is a bounded, read-only snapshot of what event clips actually
// exist on disk (KJ-R42-007). It is built from a paged scan of the event rows
// with clip references and a stat per distinct file, cached so opening the
// settings page does not re-stat the whole library every time.
type ClipInventory struct {
	// Scanned is the number of event rows examined in this snapshot.
	Scanned int `json:"scanned"`
	// Truncated is true when the scan hit its row ceiling before the end.
	Truncated bool `json:"truncated"`
	// RefCount is the number of rows that reference a clip path.
	RefCount int `json:"ref_count"`
	// Verified is the number of referenced files that exist as non-empty
	// regular files. File existence is not a whole-library decode proof; it is
	// the strongest cheap evidence this snapshot claims.
	Verified int `json:"verified"`
	// KnownBytes is the total size of the verified files (stat size), covering
	// legacy rows whose DB bytes column is 0.
	KnownBytes int64 `json:"known_bytes"`
	// Missing is referenced paths that do not exist or are empty.
	Missing int `json:"missing"`
	// Unknown is references that could not be checked (permission, not a
	// regular file, outside the allowed roots).
	Unknown int `json:"unknown"`
	// Pending/Failed/Unavailable/Blocked/NoRef are rows without a usable file,
	// split by clip lifecycle state.
	Pending     int `json:"pending"`
	Failed      int `json:"failed"`
	Unavailable int `json:"unavailable"`
	Blocked     int `json:"blocked"`
	NoRef       int `json:"no_ref"`
	// Unverified counts rows whose file could not be confirmed (unknown +
	// pending + failed + unavailable + blocked).
	Unverified int `json:"unverified"`
	// SampledMS is when the snapshot was built (Unix ms).
	SampledMS int64 `json:"sampled_ms"`
}

const (
	clipInventoryMaxRows = 60000
	clipInventoryPage    = 500
	clipInventoryTTL     = 60 * time.Second
)

var clipInventoryCache = struct {
	sync.Mutex
	at    time.Time
	cache ClipInventory
	valid bool
}{}

// ClipInventory returns a cached, bounded snapshot of real clip files. It never
// takes more than one scan per TTL and never runs ffprobe or a decode.
func (r *Runtime) ClipInventory(ctx context.Context) (ClipInventory, error) {
	clipInventoryCache.Lock()
	if clipInventoryCache.valid && time.Since(clipInventoryCache.at) < clipInventoryTTL {
		c := clipInventoryCache.cache
		clipInventoryCache.Unlock()
		return c, nil
	}
	clipInventoryCache.Unlock()

	inv := ClipInventory{}
	now := time.Now().UnixMilli()
	var afterID int64
	type clipFile struct {
		kind string
		size int64
	}
	seen := map[string]clipFile{}
	for inv.Scanned < clipInventoryMaxRows {
		if ctx.Err() != nil {
			return inv, ctx.Err()
		}
		rows, err := r.st.ClipRows(ctx, afterID, clipInventoryPage)
		if err != nil {
			return inv, err
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			afterID = row.ID
			inv.Scanned++
			if row.ClipPath == "" {
				switch row.ClipStatus {
				case "pending", "collecting", "processing", "queued":
					inv.Pending++
				case "failed", "recoverable":
					inv.Failed++
				case "unavailable":
					inv.Unavailable++
				case "blocked":
					inv.Blocked++
				case "missing":
					inv.Missing++
					inv.RefCount++
				default:
					inv.NoRef++
				}
				continue
			}
			inv.RefCount++
			file, ok := seen[row.ClipPath]
			if !ok {
				kind, size := r.clipFileState(row.ClipPath)
				file = clipFile{kind: kind, size: size}
				seen[row.ClipPath] = file
			}
			// A shared path is counted once for bytes but every referencing row
			// belongs to a real event; verified/missing/unknown count references
			// so RefCount == Verified + Missing + Unknown + Missing(no path) holds.
			switch file.kind {
			case "ok":
				inv.Verified++
				if !ok {
					inv.KnownBytes += file.size
				}
			case "missing":
				inv.Missing++
			default:
				inv.Unknown++
			}
		}
		if len(rows) < clipInventoryPage {
			break
		}
	}
	if inv.Scanned >= clipInventoryMaxRows {
		inv.Truncated = true
	}
	inv.Unverified = inv.Pending + inv.Failed + inv.Unavailable + inv.Blocked + inv.Unknown
	inv.SampledMS = now
	clipInventoryCache.Lock()
	clipInventoryCache.at = time.Now()
	clipInventoryCache.cache = inv
	clipInventoryCache.valid = true
	clipInventoryCache.Unlock()
	return inv, nil
}

// clipFileState classifies one referenced clip file without decoding it.
func (r *Runtime) clipFileState(path string) (kind string, size int64) {
	// Only regular files inside the clips directory are trusted as verified.
	root := r.cfg.ClipsDir()
	if root == "" {
		return "unknown", 0
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "unknown", 0
	}
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "missing", 0
		}
		return "unknown", 0
	}
	if !fi.Mode().IsRegular() {
		return "unknown", 0
	}
	if fi.Size() <= 0 {
		return "missing", 0
	}
	return "ok", fi.Size()
}
