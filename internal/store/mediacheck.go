package store

// Media verification ("录像抽查", KJ-R57-001). This is a transient, in-memory
// diagnostic attached to event responses; it is never persisted. A restart
// therefore returns to unverified, which is the honest state.
type MediaCheckSample struct {
	ID            int    `json:"id"`
	Role          string `json:"role"`
	Segment       int    `json:"segment"`
	PlannedFromMS int64  `json:"planned_from_ms"`
	PlannedToMS   int64  `json:"planned_to_ms"`
	Result        string `json:"result"` // decoded | failed | unknown | skipped
	MediaTimeMS   int64  `json:"media_time_ms,omitempty"`
	Mapping       string `json:"mapping,omitempty"` // estimated | unverified
	Error         string `json:"error,omitempty"`
}

type MediaCheckShadow struct {
	Engine string `json:"engine"`
	Status string `json:"status"` // matched | diverged | unavailable
	Detail string `json:"detail,omitempty"`
}

type MediaCheck struct {
	SchemaVersion  int                `json:"schema_version"`
	State          string             `json:"state"` // unverified | verifying | passed | partial | failed | unavailable | stale
	ReasonCode     string             `json:"reason_code,omitempty"`
	CheckedAtMS    int64              `json:"checked_at_ms,omitempty"`
	Scope          string             `json:"scope,omitempty"` // policy | event_body
	RequiredFromMS int64              `json:"required_from_ms,omitempty"`
	RequiredToMS   int64              `json:"required_to_ms,omitempty"`
	PlanCount      int                `json:"plan_count"`
	Attempted      int                `json:"attempted"`
	Decoded        int                `json:"decoded"`
	Failed         int                `json:"failed"`
	Unknown        int                `json:"unknown"`
	Skipped        int                `json:"skipped"`
	Samples        []MediaCheckSample `json:"samples,omitempty"`
	UncoveredMS    int64              `json:"uncovered_ms,omitempty"`
	IndexRevision  string             `json:"index_revision,omitempty"`
	Stale          bool               `json:"stale,omitempty"`
	Shadow         *MediaCheckShadow  `json:"shadow,omitempty"`
}
