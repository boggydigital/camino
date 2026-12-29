package backup

import (
	"slices"
	"strings"
	"time"
)

// Policy controls which backups Select marks for pruning.
//
// A backup is selected when either rule fires:
//
//   - MaxAge > 0 and the backup is strictly older than MaxAge;
//   - Keep > 0 and the backup is not among the newest Keep.
//
// Zero or negative values disable the corresponding rule. The newest
// backup is never selected, regardless of policy.
type Policy struct {
	// MaxAge prunes backups strictly older than MaxAge.
	MaxAge time.Duration
	// Keep retains the newest Keep backups.
	Keep int
}

// Select returns the names in names that p selects for pruning, sorted
// chronologically (oldest first). It is pure and permutation-invariant.
//
// Only names of the form backupPrefix + timestamp + backupExt with a
// parseable UTC timestamp are candidates; every other name is ignored
// and never selected. Candidates are ranked newest first (ties broken
// by name, descending); the newest candidate is never selected — this
// replaces the old "rename last backup to now" hack, so old backups
// are genuinely deleted instead of renamed.
func Select(names []string, now time.Time, p Policy) []string {

	type candidate struct {
		name string
		ts   time.Time
	}

	seen := make(map[string]candidate, len(names))
	for _, name := range names {
		if ts, ok := parseName(name); ok {
			seen[name] = candidate{name: name, ts: ts}
		}
	}

	ranked := make([]candidate, 0, len(seen))
	for _, c := range seen {
		ranked = append(ranked, c)
	}

	// Newest first; ties broken by name descending.
	slices.SortFunc(ranked, func(a, b candidate) int {
		if c := b.ts.Compare(a.ts); c != 0 {
			return c
		}
		return strings.Compare(b.name, a.name)
	})

	var selected []string
	for i, c := range ranked {
		if i == 0 {
			continue // newest never selected
		}
		if (p.MaxAge > 0 && now.Sub(c.ts) > p.MaxAge) ||
			(p.Keep > 0 && i >= p.Keep) {
			selected = append(selected, c.name)
		}
	}

	// Chronological output: oldest first, name ascending.
	slices.SortFunc(selected, func(a, b string) int {
		if c := seen[a].ts.Compare(seen[b].ts); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})

	return selected
}
