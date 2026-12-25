package httpapi

import (
	"log/slog"
	"net/http"
	"sync"
	"time"

	"kanjia/internal/auth"
	"kanjia/internal/config"
	"kanjia/internal/logs"
	"kanjia/internal/mediaverify"
	"kanjia/internal/store"
	"kanjia/internal/web"
)

// Deps is everything the HTTP layer needs. It is a plain struct so tests can
// build one without a full process.
type Deps struct {
	Cfg     config.Config
	CfgPath string
	Store   *store.Store
	Auth    *auth.Service
	Log     *slog.Logger
	// Logs is the in-memory copy of what the daemon logged, for GET /api/logs.
	Logs    *logs.Sink
	Started time.Time
	Live    Live
	// Restarts answers "was the previous stop planned?" for /api/health. It is
	// optional so the handler keeps working in tests that only need liveness.
	Restarts RestartSource
}

// RestartSource is the runtime's account of the previous stop: the reason it
// wrote down before leaving, when that was, how long the process was away, and
// the version that left. `known` is false when the stop was not planned by the
// application — a crash, an upgrade or a host restart.
type RestartSource interface {
	LastRestart() (reason string, at time.Time, gap time.Duration, versionStr string, known bool)
}

// Server holds the dependencies and the handler methods.
type Server struct {
	d Deps

	// streamMu guards streams, the per-account count of open event streams.
	streamMu sync.Mutex
	streams  map[string]int

	// lease is the per-tab viewing intent behind the live streams
	// (KJ-UI-R23-001). It is the bound the socket cannot give us.
	lease *liveLease

	// mediaOnce/mediaV lazily create the single in-memory original-recording
	// verifier (KJ-R57-001). Results are never persisted.
	mediaOnce sync.Once
	mediaV    *mediaverify.Verifier

	// missSample rate limits the detail-404 database sample (KJ-R69-003).
	missSample missSampleLimiter
}

// New builds the full HTTP handler with routes mounted and middleware applied.
func New(d Deps) http.Handler {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Started.IsZero() {
		d.Started = time.Now()
	}
	s := &Server{d: d, streams: make(map[string]int), lease: newLiveLease(liveLeaseTTL)}
	go s.sweepLeases()

	mux := http.NewServeMux()

	// unauthenticated
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/version", s.handleVersion)
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)

	// authenticated
	mux.HandleFunc("POST /api/auth/logout", s.requireAuth(s.handleLogout))
	mux.HandleFunc("POST /api/auth/password", s.requireAuth(s.handleChangePassword))
	mux.HandleFunc("GET /api/auth/totp", s.requireAuth(s.handleTOTPStatus))
	mux.HandleFunc("POST /api/auth/totp/setup", s.requireAuth(s.handleTOTPSetup))
	mux.HandleFunc("POST /api/auth/totp/enable", s.requireAuth(s.handleTOTPEnable))
	mux.HandleFunc("POST /api/auth/totp/disable", s.requireAuth(s.handleTOTPDisable))
	mux.HandleFunc("GET /api/auth/sessions", s.requireAuth(s.handleListSessions))
	mux.HandleFunc("DELETE /api/auth/sessions/{id}", s.requireAuth(s.handleRevokeSession))

	// Accounts. Listing and every change is admin-only; viewers hit read_only in
	// requireAuth before reaching these.
	mux.HandleFunc("GET /api/users", s.requireAuth(s.requireAdmin(s.handleListUsers)))
	mux.HandleFunc("POST /api/users", s.requireAuth(s.requireAdmin(s.handleCreateUser)))
	mux.HandleFunc("PATCH /api/users/{id}", s.requireAuth(s.requireAdmin(s.handlePatchUser)))
	mux.HandleFunc("DELETE /api/users/{id}", s.requireAuth(s.requireAdmin(s.handleDeleteUser)))
	mux.HandleFunc("GET /api/system/info", s.requireAuth(s.handleSystemInfo))
	mux.HandleFunc("GET /api/system/disks", s.requireAuth(s.handleDisks))

	// The log ring is admin-only: it carries request paths, client addresses
	// and whatever an error message quoted.
	mux.HandleFunc("GET /api/logs", s.requireAuth(s.requireAdmin(s.handleLogs)))
	mux.HandleFunc("GET /api/audit", s.requireAuth(s.requireAdmin(s.handleAudit)))
	mux.HandleFunc("GET /api/audit/facets", s.requireAuth(s.requireAdmin(s.handleAuditFacets)))

	// Prometheus scraping. Authenticated on purpose: it exposes camera ids,
	// storage paths and counters, and a scraper can send a bearer token just as
	// easily as the UI can.
	mux.HandleFunc("GET /metrics", s.requireAuth(s.handleMetrics))
	mux.HandleFunc("POST /api/system/xiaomi", s.requireAuth(s.handleSetToken))
	mux.HandleFunc("GET /api/system/xiaomi", s.requireAuth(s.handleTokenStatus))
	mux.HandleFunc("POST /api/system/xiaomi/refresh", s.requireAuth(s.handleTokenRefresh))
	mux.HandleFunc("POST /api/system/xiaomi/login", s.requireAuth(s.handleLoginStart))
	mux.HandleFunc("GET /api/system/xiaomi/login", s.requireAuth(s.handleLoginStatus))
	mux.HandleFunc("DELETE /api/system/xiaomi/login", s.requireAuth(s.handleLoginCancel))
	mux.HandleFunc("GET /api/system/xiaomi/login/qr", s.requireAuth(s.handleLoginQR))

	// cameras and lenses
	mux.HandleFunc("GET /api/cameras", s.requireAuth(s.handleListCameras))
	mux.HandleFunc("GET /api/cameras/health", s.requireAuth(s.handleMediaHealth))
	mux.HandleFunc("POST /api/cameras", s.requireAuth(s.handleCreateCamera))
	mux.HandleFunc("GET /api/onvif/discover", s.requireAuth(s.handleONVIFDiscover))
	mux.HandleFunc("POST /api/onvif/stream", s.requireAuth(s.handleONVIFStream))
	mux.HandleFunc("POST /api/cameras/reload", s.requireAuth(s.handleReload))
	// Import: the picker lists what the Xiaomi account owns, then adds the
	// chosen ones in one call with the record/live choice attached.
	mux.HandleFunc("GET /api/xiaomi/devices", s.requireAuth(s.handleXiaomiDevices))
	mux.HandleFunc("POST /api/cameras/import", s.requireAuth(s.handleImportCameras))
	mux.HandleFunc("PATCH /api/cameras/{id}", s.requireAuth(s.handleUpdateCamera))
	mux.HandleFunc("DELETE /api/cameras/{id}", s.requireAuth(s.handleDeleteCamera))
	mux.HandleFunc("PATCH /api/lenses/{id}", s.requireAuth(s.handlePatchLens))
	mux.HandleFunc("GET /api/lenses/{id}/zones", s.requireAuth(s.handleGetZones))
	mux.HandleFunc("PUT /api/lenses/{id}/zones", s.requireAuth(s.handlePutZones))
	mux.HandleFunc("GET /api/lenses/{id}/settings", s.requireAuth(s.handleGetLensSettings))
	mux.HandleFunc("PUT /api/lenses/{id}/settings", s.requireAuth(s.handlePutLensSettings))
	mux.HandleFunc("GET /api/lenses/{id}/rules", s.requireAuth(s.handleGetLensRules))
	mux.HandleFunc("PUT /api/lenses/{id}/rules", s.requireAuth(s.handlePutLensRules))
	mux.HandleFunc("GET /api/lenses/{id}/record-policy", s.requireAuth(s.handleGetLensRecordPolicy))
	mux.HandleFunc("PUT /api/lenses/{id}/record-policy", s.requireAuth(s.handlePutLensRecordPolicy))
	mux.HandleFunc("GET /api/ptz/{lens}", s.requireAuth(s.handlePTZCaps))
	mux.HandleFunc("POST /api/ptz/{lens}", s.requireAuth(s.handlePTZ))

	// recordings
	mux.HandleFunc("GET /api/recordings", s.requireAuth(s.handleListRecordings))
	mux.HandleFunc("GET /api/recordings/stats", s.requireAuth(s.handleSegmentStats))
	mux.HandleFunc("GET /api/recordings/neighbors", s.requireAuth(s.handleRecordingNeighbors))
	mux.HandleFunc("GET /api/recordings/gaps", s.requireAuth(s.handleRecordingGaps))
	mux.HandleFunc("GET /api/recordings/days", s.requireAuth(s.handleRecordingDays))
	mux.HandleFunc("DELETE /api/recordings/{id}", s.requireAuth(s.handleDeleteRecording))
	mux.HandleFunc("POST /api/recordings/delete", s.requireAuth(s.handleBulkDeleteRecordings))
	mux.HandleFunc("GET /api/stats/series", s.requireAuth(s.handleSeries))
	mux.HandleFunc("GET /api/timeline", s.requireAuth(s.handleTimeline))
	mux.HandleFunc("GET /api/thumbs/strip", s.requireAuth(s.handleThumbStrip))
	mux.HandleFunc("GET /media/{id}", s.requireAuth(s.handleMedia))

	// events
	mux.HandleFunc("GET /api/events", s.requireAuth(s.handleListEvents))
	mux.HandleFunc("GET /api/detections", s.requireAuth(s.handleDetections))

	// Face library (M13): people, enrolled faces and a dry-run probe.
	mux.HandleFunc("GET /api/persons", s.requireAuth(s.handleListPersons))
	mux.HandleFunc("POST /api/persons", s.requireAuth(s.handleCreatePerson))
	mux.HandleFunc("PATCH /api/persons/{id}", s.requireAuth(s.handleUpdatePerson))
	mux.HandleFunc("DELETE /api/persons/{id}", s.requireAuth(s.handleDeletePerson))
	mux.HandleFunc("GET /api/persons/{id}/faces", s.requireAuth(s.handleListPersonFaces))
	mux.HandleFunc("GET /api/persons/{id}/faces/{fid}/thumb", s.requireAuth(s.handleFaceThumb))
	mux.HandleFunc("POST /api/persons/{id}/faces", s.requireAuth(s.handleAddPersonFace))
	mux.HandleFunc("GET /api/persons/{id}/faces/suggest", s.requireAuth(s.handlePersonFaceSuggest))
	mux.HandleFunc("POST /api/persons/{id}/faces/batch", s.requireAuth(s.handlePersonFaceBatch))
	mux.HandleFunc("DELETE /api/persons/{id}/faces/{fid}", s.requireAuth(s.handleDeletePersonFace))
	mux.HandleFunc("POST /api/faces/test", s.requireAuth(s.handleFaceTest))
	mux.HandleFunc("GET /api/faces/status", s.requireAuth(s.handleFaceStatus))
	mux.HandleFunc("GET /api/faces/consistency", s.requireAuth(s.handleFaceConsistency))
	// Recent detections the operator can name instead of uploading a photo.
	mux.HandleFunc("GET /api/faces/candidates", s.requireAuth(s.handleListFaceCandidates))
	mux.HandleFunc("GET /api/faces/candidates/{id}/thumb", s.requireAuth(s.handleFaceCandidateThumb))
	mux.HandleFunc("DELETE /api/faces/candidates/{id}", s.requireAuth(s.handleDeleteFaceCandidate))
	mux.HandleFunc("POST /api/faces/candidates/scan", s.requireAuth(s.handleScanFaceCandidates))
	mux.HandleFunc("POST /api/faces/scan", s.requireAuth(s.handleScanNativeFaces))
	// The queue drains in the background, so the operator needs a brake that is
	// not "stop the container": pause keeps every waiting row, resume wakes the
	// consumer instead of waiting for the next due time.
	mux.HandleFunc("POST /api/faces/scan/pause", s.requireAuth(s.handleFaceScanPause))
	mux.HandleFunc("POST /api/faces/scan/resume", s.requireAuth(s.handleFaceScanResume))
	mux.HandleFunc("POST /api/faces/scan/cancel", s.requireAuth(s.handleFaceScanCancel))
	mux.HandleFunc("POST /api/faces/files/reconcile", s.requireAuth(s.requireAdmin(s.handleReconcileFaceFiles)))
	mux.HandleFunc("POST /api/faces/model/adopt", s.requireAuth(s.requireAdmin(s.handleAdoptFaceModel)))
	mux.HandleFunc("POST /api/faces/rebuild", s.requireAuth(s.requireAdmin(s.handleRebuildFaces)))
	mux.HandleFunc("GET /api/faces/calibrate", s.requireAuth(s.handleCalibrateFaces))
	mux.HandleFunc("POST /api/faces/labels", s.requireAuth(s.handleFaceLabel))
	mux.HandleFunc("GET /api/faces/clusters", s.requireAuth(s.handleFaceClusters))
	// Weekly plans (M14): detection and notification windows per lens or global.
	mux.HandleFunc("GET /api/schedules", s.requireAuth(s.handleListSchedules))
	mux.HandleFunc("GET /api/schedules/now", s.requireAuth(s.handlePlanStates))
	mux.HandleFunc("POST /api/schedules", s.requireAuth(s.handleCreateSchedule))
	mux.HandleFunc("PATCH /api/schedules/{id}", s.requireAuth(s.handleUpdateSchedule))
	mux.HandleFunc("DELETE /api/schedules/{id}", s.requireAuth(s.handleDeleteSchedule))
	mux.HandleFunc("GET /api/events/stats", s.requireAuth(s.handleEventStats))
	// The stream lives under /api/events so the browser and the phone can both
	// find it next to the list they already call.
	mux.HandleFunc("GET /api/events/stream", s.requireAuth(s.handleEventStream))
	mux.HandleFunc("GET /api/events/{id}", s.requireAuth(s.handleGetEvent))
	mux.HandleFunc("GET /api/events/{id}/coverage-input", s.requireAuth(s.handleEventCoverageInput))
	mux.HandleFunc("GET /hls/{lens}/master.m3u8", s.requireAuth(s.handleHLSMaster))
	mux.HandleFunc("GET /hls/{lens}/{file}", s.requireAuth(s.handleHLS))
	mux.HandleFunc("GET /hls/{lens}/{profile}/{file}", s.requireAuth(s.handleHLSProfile))
	mux.HandleFunc("POST /api/events/{id}/handled", s.requireAuth(s.handleEventHandled))
	mux.HandleFunc("DELETE /api/events/{id}", s.requireAuth(s.handleDeleteEvent))
	mux.HandleFunc("GET /api/events/{id}/thumb", s.requireAuth(s.handleEventThumb))
	mux.HandleFunc("POST /api/events/{id}/thumb/retry", s.requireAuth(s.handleEventThumbRetry))
	mux.HandleFunc("POST /api/events/{id}/thumb/reselect", s.requireAuth(s.handleEventThumbReselect))
	mux.HandleFunc("GET /api/events/{id}/clip", s.requireAuth(s.handleEventClip))
	mux.HandleFunc("POST /api/events/{id}/clip", s.requireAuth(s.handleEventClipRetry))
	mux.HandleFunc("POST /api/events/{id}/media-check", s.requireAuth(s.handleEventMediaCheck))
	mux.HandleFunc("POST /api/events/{id}/cover-candidates", s.requireAuth(s.handleCoverCandidates))
	mux.HandleFunc("GET /api/events/{id}/cover-candidates/{job}", s.requireAuth(s.handleCoverJob))
	mux.HandleFunc("GET /api/events/{id}/cover-candidates/{job}/frames/{idx}", s.requireAuth(s.handleCoverFrame))
	mux.HandleFunc("POST /api/events/{id}/cover-candidates/{job}/apply", s.requireAuth(s.handleCoverApply))
	mux.HandleFunc("POST /api/events/{id}/cover-candidates/{job}/undo", s.requireAuth(s.handleCoverUndo))
	mux.HandleFunc("GET /api/preview", s.requireAuth(s.handlePreview))
	mux.HandleFunc("GET /api/ai/status", s.requireAuth(s.handleAIStatus))
	mux.HandleFunc("POST /api/ai/test", s.requireAuth(s.handleAITest))
	mux.HandleFunc("GET /api/storage", s.requireAuth(s.handleStorage))
	mux.HandleFunc("POST /api/storage/check", s.requireAuth(s.handleStorageCheck))
	mux.HandleFunc("GET /api/cache", s.requireAuth(s.handleCacheUsage))
	mux.HandleFunc("POST /api/cache/purge", s.requireAuth(s.handlePurgeCache))
	mux.HandleFunc("GET /api/export/plan", s.requireAuth(s.handleExportPlan))
	mux.HandleFunc("GET /api/export", s.requireAuth(s.handleExport))
	mux.HandleFunc("GET /api/settings", s.requireAuth(s.handleGetSettings))
	mux.HandleFunc("PUT /api/settings", s.requireAuth(s.handlePutSettings))
	mux.HandleFunc("GET /api/alerts", s.requireAuth(s.handleListAlerts))
	mux.HandleFunc("POST /api/alerts/{id}/ack", s.requireAuth(s.handleAckAlert))
	mux.HandleFunc("POST /api/notify/test", s.requireAuth(s.handleNotifyTest))
	mux.HandleFunc("GET /api/live/{lens}", s.requireAuth(s.handleLiveMP4))
	// Multiplexed live transport (Round 29, wired into the live page in Round
	// 44): one WebSocket carries every lens of a wall, so six lenses no longer
	// eat the browser's six-connection budget for the origin. The handler
	// authenticates the first message itself (a browser WebSocket cannot set an
	// Authorization header and a token must not go in a URL).
	mux.HandleFunc("GET /api/live/ws", s.handleLiveWS)
	// The viewing lease: renewed while the tab is on #/live, released when it
	// leaves (KJ-UI-R23-001). Both verbs answer JSON; the media endpoint takes
	// the same id as ?lease=.
	mux.HandleFunc("POST /api/live/lease", s.requireAuth(s.handleLiveLease))
	mux.HandleFunc("DELETE /api/live/lease", s.requireAuth(s.handleLiveLeaseRelease))

	// sharing: admin CRUD
	mux.HandleFunc("GET /api/boards", s.requireAuth(s.handleListBoards))
	mux.HandleFunc("POST /api/boards", s.requireAuth(s.handleCreateBoard))
	mux.HandleFunc("PATCH /api/boards/{id}", s.requireAuth(s.handleUpdateBoard))
	mux.HandleFunc("DELETE /api/boards/{id}", s.requireAuth(s.handleDeleteBoard))
	mux.HandleFunc("POST /api/boards/{id}/rotate", s.requireAuth(s.handleRotateBoard))

	// sharing: public viewer (the token in the path is the credential)
	mux.HandleFunc("GET /share/{token}", s.handleSharePage)
	mux.HandleFunc("GET /api/share/{token}", s.handleShareConfig)
	mux.HandleFunc("GET /api/share/{token}/events", s.handleShareEvents)
	mux.HandleFunc("GET /api/share/{token}/thumb/{id}", s.handleShareThumb)
	mux.HandleFunc("GET /api/share/{token}/preview", s.handleSharePreview)
	mux.HandleFunc("GET /api/share/{token}/live/{lens}", s.handleShareLive)
	mux.HandleFunc("GET /api/share/{token}/hls/{lens}/{file}", s.handleShareHLS)

	// machine credentials
	mux.HandleFunc("GET /api/apikeys", s.requireAuth(s.handleListAPIKeys))
	mux.HandleFunc("POST /api/apikeys", s.requireAuth(s.handleCreateAPIKey))
	mux.HandleFunc("DELETE /api/apikeys/{id}", s.requireAuth(s.handleDeleteAPIKey))

	// backup, restore and support bundles
	mux.HandleFunc("GET /api/backup", s.requireAuth(s.handleBackup))
	mux.HandleFunc("POST /api/backup/restore", s.requireAuth(s.handleRestore))
	mux.HandleFunc("GET /api/diagnostics", s.requireAuth(s.handleDiagnostics))
	mux.HandleFunc("GET /api/diagnostics/lens-states", s.requireAuth(s.handleLensStates))
	// Recordings tree vs index reconciliation (M15).
	mux.HandleFunc("GET /api/maintenance/reconcile", s.requireAuth(s.handleReconcileStatus))
	mux.HandleFunc("POST /api/maintenance/reconcile", s.requireAuth(s.handleReconcileRecordings))
	mux.HandleFunc("GET /api/maintenance/patrol", s.requireAuth(s.handlePatrolStorage))
	mux.HandleFunc("POST /api/maintenance/clips", s.requireAuth(s.handleBackfillClips))
	mux.HandleFunc("GET /api/maintenance/clips/inventory", s.requireAuth(s.handleClipInventory))
	mux.HandleFunc("GET /api/maintenance/housekeeping", s.requireAuth(s.handleHousekeepingSummary))
	// Motion governance diagnostics (KJ-R45): live detector counters plus
	// per-classification event counts for a short window; read-only.
	mux.HandleFunc("GET /api/motion/diagnostics", s.requireAuth(s.handleMotionDiagnostics))
	mux.HandleFunc("POST /api/maintenance/archive", s.requireAuth(s.handleArchive))
	mux.HandleFunc("POST /api/webrtc/{lens}", s.requireAuth(s.handleWebRTC))
	mux.HandleFunc("GET /api/webrtc/viewers", s.requireAuth(s.handleWebRTCViewers))

	// static frontend (SPA fallback). The multiplexed live transport and its
	// LAB page (/muxlab.html, assets/js/livews.js) are served from the embedded
	// tree like any other frontend asset.
	webH := web.Handler()
	mux.Handle("/", webH)

	// Unknown API paths must not fall through to the SPA: a typo should look
	// like a typo, not like a 200 with HTML.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, errNotFound("unknown endpoint"))
	})

	return chain(mux,
		recoverer(d.Log),
		withRequestID,
		logger(d.Log, d.Cfg.HTTP.TrustProxy),
		commonHeaders,
	)
}
