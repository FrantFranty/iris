// debug.go — diagnostics for the search stage. Set SEARCH_DEBUG=1 in
// .env to see, per request, exactly what every source fetched, how it
// was parsed, and why it failed.
package search

import "log"

// searchDebug enables verbose per-source logging.
var searchDebug bool

// SetSearchDebug toggles verbose search logging (called from config).
func SetSearchDebug(v bool) { searchDebug = v }

// dbgf logs a search-stage diagnostic line when debugging is enabled.
func dbgf(format string, args ...any) {
	if searchDebug {
		log.Printf("[search] "+format, args...)
	}
}

// dbgAlways logs unconditionally (source-level outcome summaries).
func dbgAlways(format string, args ...any) {
	log.Printf("[search] "+format, args...)
}
