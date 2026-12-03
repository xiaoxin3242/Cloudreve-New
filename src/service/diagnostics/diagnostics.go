package diagnostics

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/gin-gonic/gin"
)

// Bounds for the asynchronous writer: a busy site can produce many errors, and
// the request path must never wait for the database because of a diagnostics
// write. When the queue is full entries are dropped instead of blocking.
const (
	queueSize     = 1024
	flushInterval = 3 * time.Second
	flushBatch    = 50
	maxMessageLen = 500
	maxDetailLen  = 6000
	maxFieldLen   = 500
	// maxKeywordLen bounds the free-text filters: an unbounded LIKE pattern can
	// exceed the driver/packet limit and turns a typo into a 500.
	maxKeywordLen = 200
)

// Entry is one recorded server-side error.
type Entry struct {
	ID        int       `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Code      int       `json:"code"`
	Message   string    `json:"message"`
	Detail    string    `json:"detail,omitempty"`
	Path      string    `json:"path,omitempty"`
	Method    string    `json:"method,omitempty"`
	UserID    int       `json:"user_id,omitempty"`
	// UserEmail and UserNick are resolved when the entry is read, so the admin
	// page can jump from a log to the matching account without a second request.
	UserEmail     string `json:"user_email,omitempty"`
	UserNick      string `json:"user_nick,omitempty"`
	CorrelationID string `json:"correlation_id,omitempty"`
	IP            string `json:"ip,omitempty"`
	UserAgent     string `json:"user_agent,omitempty"`
	// Source tells where the entry came from: http (a serializer error response),
	// logger (internal Warn/Error/Panic log) or panic (recovered HTTP panic).
	Source string `json:"source,omitempty"`
	Level  string `json:"level,omitempty"`
	// Stack is only filled for panics; it is the full goroutine stack.
	Stack string `json:"stack,omitempty"`
	// Query is the redacted request query string, kept for reproducing failures.
	Query string `json:"query,omitempty"`
}

// Filter narrows the admin list.
type Filter struct {
	Code  int
	Level string
	// Source narrows to one origin: http / logger / panic / webdav / ftp.
	// WebDAV and FTP entries both carry an HTTP-ish status in Code, so without
	// this filter "show me only FTP failures" is impossible from the UI.
	Source   string
	Keyword  string
	Since    *time.Time
	Until    *time.Time
	UserID   int
	Username string
	Email    string
	Page     int
	PageSize int
}

// ListResult is the paginated payload.
type ListResult struct {
	Items    []*Entry `json:"items"`
	Total    int      `json:"total"`
	Page     int      `json:"page"`
	PageSize int      `json:"page_size"`
}

var (
	globalCollector *collector
	initOnce        sync.Once

	// Deduplication keeps a hot failing path from flooding the table. Warnings get a
	// longer window than errors: they are far more numerous and usually describe a
	// repeating condition rather than a single incident.
	dedupeMu      sync.Mutex
	dedupe        = map[string]time.Time{}
	dedupeWindow  = 60 * time.Second
	warningWindow = 5 * time.Minute

	idCardRe = regexp.MustCompile(`\b\d{17}[\dXx]\b`)
	emailRe  = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	secretRe = regexp.MustCompile(`(?i)\b(password|passwd|secret|token|api[_\-]?key|sign)\b\s*[=:]\s*[^\s,;&]+`)
)

// Init creates the table, starts the background writer and installs the
// serializer hook. It is safe to call more than once.
func Init(ctx context.Context, dep dependency.Dep) {
	initOnce.Do(func() {
		if err := EnsureSchema(ctx, dep.DBClient(), dep.Logger()); err != nil {
			dep.Logger().Warning("Failed to initialize error log schema: %s", err)
			return
		}
		// The redirect rules back the 404 statistics. A failure here only disables
		// the redirect feature, so the collector still starts.
		if err := EnsureRedirectSchema(ctx, dep, dep.Logger()); err != nil {
			dep.Logger().Warning("Failed to initialize redirect rule schema: %s", err)
		}
		// 404 hits live in their own table: the log is throttled, so it cannot
		// count requests. Backfill once, then fold the buffer in every 10s.
		if err := EnsureNotFoundHitsSchema(ctx, dep, dep.Logger()); err != nil {
			dep.Logger().Warning("Failed to initialize 404 hit table: %s", err)
		} else {
			go func() {
				// Restore counter rows for rules whose statistics were cleared before
				// this fix, then seed the legacy log and start the periodic flusher.
				if err := ensureRulePathsHaveHits(context.Background(), dep); err != nil {
					dep.Logger().Debug("Failed to seed hit rows for redirect rules: %s", err)
				}
				backfillNotFoundHits(context.Background(), dep)
				runNotFoundHitFlusher(dep, 10*time.Second)
			}()
		}
		globalCollector = newCollector(dep)
		go globalCollector.run()
		serializer.SetErrorReporter(Capture)
		logging.SetSink(CaptureLog)
		dep.Logger().Info("Error diagnostics collector is ready.")
	})
}

// Capture is the serializer error reporter: it snapshots the request context and
// enqueues the entry without blocking the response.
func Capture(c context.Context, res serializer.Response, raw error) {
	if globalCollector == nil {
		return
	}

	// Unauthenticated polling is a normal client state (expired session while a page
	// keeps polling); recording it would only bury real failures.
	if res.Code == serializer.CodeCheckLogin {
		return
	}

	entry := Entry{
		CreatedAt:     time.Now(),
		Code:          res.Code,
		Message:       truncate(res.Msg, maxMessageLen),
		CorrelationID: truncate(res.CorrelationID, maxFieldLen),
		Source:        "http",
		Level:         "error",
	}
	if res.Code > 0 && res.Code < 50000 {
		entry.Level = "warning"
	}
	if raw != nil {
		entry.Detail = truncate(scrub(raw.Error()), maxDetailLen)
	}
	if g, ok := c.(*gin.Context); ok && g != nil && g.Request != nil {
		entry.Path = truncate(g.Request.URL.Path, maxFieldLen)
		entry.Method = truncate(g.Request.Method, 16)
		entry.IP = truncate(g.ClientIP(), 64)
		entry.UserAgent = truncate(g.Request.UserAgent(), maxFieldLen)
		entry.Query = truncate(scrub(g.Request.URL.RawQuery), 1000)
	}
	if uid := inventory.UserIDFromContext(c); uid > 0 {
		entry.UserID = uid
	}
	// Count every 404 before the throttling check below: the log keeps at most
	// one entry per path every five minutes, but the 404 report needs the real
	// request count.
	if res.Code == 404 && entry.Path != "" {
		RecordNotFoundHit(entry.Path)
	}
	if !allow(entry) {
		return
	}

	globalCollector.push(entry)
}

// CaptureLog persists internal logger output. Many failures (provider calls in
// background jobs, payment callbacks, cron tasks) never produce an HTTP error
// response, so without this hook they would only exist in stdout.
func CaptureLog(level string, msg string) {
	if globalCollector == nil {
		return
	}

	lv := strings.ToLower(level)
	if lv == "warn" {
		lv = "warning"
	}
	// Scanners routinely send random Authorization headers. The resulting JWT
	// parse warning describes a client mistake, not a server fault, and would
	// otherwise bury real entries in the report. It still reaches stdout.
	if lv == "warning" && isAuthNoise(msg) {
		return
	}
	entry := Entry{
		CreatedAt: time.Now(),
		Source:    "logger",
		Level:     lv,
		Message:   truncate(scrub(msg), maxMessageLen),
		Detail:    truncate(scrub(msg), maxDetailLen),
	}
	if lv == "panic" {
		entry.Stack = truncate(string(debug.Stack()), maxDetailLen)
	}
	if !allow(entry) {
		return
	}

	globalCollector.push(entry)
}

// isAuthNoise reports logger warnings that only mean "the client sent a bad
// token". A missing or malformed credential is answered with a 4xx and is
// already visible in the access log, so keeping it out of the error report is
// safe and keeps the page usable.
func isAuthNoise(msg string) bool {
	return strings.Contains(msg, "Failed to parse jwt token")
}

// Report records a failure that never went through the HTTP error pipeline:
// protocol handlers (WebDAV, FTP) answer with a bare status code and a body of
// plain text, so without this hook a client's failed upload or download would
// leave no trace on the admin diagnostics page.
//
// It is intentionally cheap: the entry is enqueued and written asynchronously,
// and repeated identical failures are deduplicated by allow().
func Report(e Entry) {
	if globalCollector == nil {
		return
	}

	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	if e.Level == "" {
		e.Level = "error"
	}
	if e.Source == "" {
		e.Source = "protocol"
	}
	e.Message = truncate(scrub(e.Message), maxMessageLen)
	e.Detail = truncate(scrub(e.Detail), maxDetailLen)
	e.Path = truncate(e.Path, maxFieldLen)
	e.Method = truncate(e.Method, 16)
	e.UserAgent = truncate(e.UserAgent, maxFieldLen)

	if !allow(e) {
		return
	}
	globalCollector.push(e)
}

// CapturePanic persists a recovered HTTP panic with the goroutine stack.
func CapturePanic(c *gin.Context, recovered any) {
	if globalCollector == nil {
		return
	}

	stack := truncate(string(debug.Stack()), maxDetailLen)
	entry := Entry{
		CreatedAt: time.Now(),
		Code:      50000,
		Source:    "panic",
		Level:     "panic",
		Message:   truncate(scrub(fmt.Sprint(recovered)), maxMessageLen),
		Detail:    stack,
		Stack:     stack,
	}
	if c != nil && c.Request != nil {
		entry.Path = truncate(c.Request.URL.Path, maxFieldLen)
		entry.Method = truncate(c.Request.Method, 16)
		entry.IP = truncate(c.ClientIP(), 64)
		entry.UserAgent = truncate(c.Request.UserAgent(), maxFieldLen)
		entry.Query = truncate(scrub(c.Request.URL.RawQuery), 1000)
	}
	if uid := inventory.UserIDFromContext(c); uid > 0 {
		entry.UserID = uid
	}

	if !allow(entry) {
		return
	}

	globalCollector.push(entry)
}

// allow throttles repeated entries so a single failing request in a hot loop (or
// a client polling an endpoint that always fails) cannot flood the table. The
// request path is part of the key so the same message on different endpoints is
// still recorded separately.
func allow(e Entry) bool {
	key := fmt.Sprintf("%s|%s|%d|%s|%s", e.Source, e.Level, e.Code, e.Path, truncate(e.Message, 160))

	now := time.Now()
	window := dedupeWindow
	if e.Level == "warning" {
		window = warningWindow
	}
	dedupeMu.Lock()
	defer dedupeMu.Unlock()
	if seen, ok := dedupe[key]; ok && now.Sub(seen) < window {
		return false
	}
	dedupe[key] = now
	if len(dedupe) > 4096 {
		for k, seen := range dedupe {
			if now.Sub(seen) > warningWindow {
				delete(dedupe, k)
			}
		}
	}
	return true
}

type collector struct {
	dep  dependency.Dep
	ch   chan Entry
	stop chan struct{}
}

func newCollector(dep dependency.Dep) *collector {
	return &collector{
		dep:  dep,
		ch:   make(chan Entry, queueSize),
		stop: make(chan struct{}),
	}
}

func (c *collector) push(e Entry) {
	select {
	case c.ch <- e:
	default:
		// The queue is full: dropping is preferable to slowing down requests.
		c.dep.Logger().Debug("Error diagnostics queue is full, dropping entry (%d).", e.Code)
	}
}

func (c *collector) run() {
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	// Keep the table bounded without operator action.
	purge := time.NewTicker(6 * time.Hour)
	defer purge.Stop()

	buf := make([]Entry, 0, flushBatch)
	flush := func() {
		if len(buf) == 0 {
			return
		}
		if err := insertEntries(context.Background(), c.dep, buf); err != nil {
			// Write failures must not go back through the logger: its sink would
			// enqueue another entry and a broken database would then loop forever.
			_, _ = fmt.Fprintf(os.Stderr, "diagnostics: failed to persist %d error log(s): %s\n", len(buf), err)
		}
		buf = buf[:0]
	}

	for {
		select {
		case e := <-c.ch:
			buf = append(buf, e)
			if len(buf) >= flushBatch {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-purge.C:
			if n, err := DeleteBefore(context.Background(), c.dep, 30*24*time.Hour); err == nil && n > 0 {
				c.dep.Logger().Info("Purged %d error log(s) older than 30 days.", n)
			}
			// 404 counters have no age of their own; drop paths that went quiet for
			// half a year so random scans cannot grow the table forever.
			pruneNotFoundHits(context.Background(), c.dep, 180*24*time.Hour)
		case <-c.stop:
			flush()
			return
		}
	}
}

// EnsureSchema creates the error log table. Additive and idempotent, following
// the same pattern as the real-name schema so an existing installation upgrades
// on boot without a migration tool.
func EnsureSchema(ctx context.Context, client *ent.Client, l logging.Logger) error {
	drv := client.Driver()
	if drv == nil {
		return nil
	}

	var stmts []string
	switch drv.Dialect() {
	case dialect.MySQL:
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`error_logs`" + ` (
  ` + "`id`" + ` bigint NOT NULL AUTO_INCREMENT,
  ` + "`created_at`" + ` datetime NOT NULL,
  ` + "`code`" + ` int NOT NULL DEFAULT 0,
  ` + "`message`" + ` varchar(512) NOT NULL DEFAULT '',
  ` + "`detail`" + ` text NULL,
  ` + "`path`" + ` varchar(512) NOT NULL DEFAULT '',
  ` + "`method`" + ` varchar(16) NOT NULL DEFAULT '',
  ` + "`user_id`" + ` bigint NOT NULL DEFAULT 0,
  ` + "`correlation_id`" + ` varchar(64) NOT NULL DEFAULT '',
  ` + "`ip`" + ` varchar(64) NOT NULL DEFAULT '',
  ` + "`user_agent`" + ` varchar(512) NOT NULL DEFAULT '',
  ` + "`source`" + ` varchar(16) NOT NULL DEFAULT '',
  ` + "`level`" + ` varchar(16) NOT NULL DEFAULT '',
  ` + "`stack`" + ` text NULL,
  ` + "`query`" + ` varchar(1024) NOT NULL DEFAULT '',
  PRIMARY KEY (` + "`id`" + `),
  KEY ` + "`error_logs_created`" + ` (` + "`created_at`" + `),
  KEY ` + "`error_logs_code`" + ` (` + "`code`" + `, ` + "`created_at`" + `),
  KEY ` + "`error_logs_level`" + ` (` + "`level`" + `, ` + "`created_at`" + `)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			// Best-effort additions for installations created by an earlier build.
			"ALTER TABLE `error_logs` ADD COLUMN `source` varchar(16) NOT NULL DEFAULT ''",
			"ALTER TABLE `error_logs` ADD COLUMN `level` varchar(16) NOT NULL DEFAULT ''",
			"ALTER TABLE `error_logs` ADD COLUMN `stack` text NULL",
			"ALTER TABLE `error_logs` ADD COLUMN `query` varchar(1024) NOT NULL DEFAULT ''",
			"CREATE INDEX `error_logs_level` ON `error_logs` (`level`, `created_at`)",
		}
	case dialect.Postgres:
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS "error_logs" (
  "id" bigserial PRIMARY KEY,
  "created_at" timestamp NOT NULL,
  "code" integer NOT NULL DEFAULT 0,
  "message" varchar(512) NOT NULL DEFAULT '',
  "detail" text NULL,
  "path" varchar(512) NOT NULL DEFAULT '',
  "method" varchar(16) NOT NULL DEFAULT '',
  "user_id" bigint NOT NULL DEFAULT 0,
  "correlation_id" varchar(64) NOT NULL DEFAULT '',
  "ip" varchar(64) NOT NULL DEFAULT '',
  "user_agent" varchar(512) NOT NULL DEFAULT '',
  "source" varchar(16) NOT NULL DEFAULT '',
  "level" varchar(16) NOT NULL DEFAULT '',
  "stack" text NULL,
  "query" varchar(1024) NOT NULL DEFAULT ''
)`,
			`CREATE INDEX IF NOT EXISTS "error_logs_created" ON "error_logs" ("created_at")`,
			`CREATE INDEX IF NOT EXISTS "error_logs_code" ON "error_logs" ("code", "created_at")`,
			`CREATE INDEX IF NOT EXISTS "error_logs_level" ON "error_logs" ("level", "created_at")`,
			`ALTER TABLE "error_logs" ADD COLUMN IF NOT EXISTS "source" varchar(16) NOT NULL DEFAULT ''`,
			`ALTER TABLE "error_logs" ADD COLUMN IF NOT EXISTS "level" varchar(16) NOT NULL DEFAULT ''`,
			`ALTER TABLE "error_logs" ADD COLUMN IF NOT EXISTS "stack" text NULL`,
			`ALTER TABLE "error_logs" ADD COLUMN IF NOT EXISTS "query" varchar(1024) NOT NULL DEFAULT ''`,
		}
	default:
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS error_logs (
  id integer PRIMARY KEY AUTOINCREMENT,
  created_at datetime NOT NULL,
  code integer NOT NULL DEFAULT 0,
  message varchar(512) NOT NULL DEFAULT '',
  detail text NULL,
  path varchar(512) NOT NULL DEFAULT '',
  method varchar(16) NOT NULL DEFAULT '',
  user_id integer NOT NULL DEFAULT 0,
  correlation_id varchar(64) NOT NULL DEFAULT '',
  ip varchar(64) NOT NULL DEFAULT '',
  user_agent varchar(512) NOT NULL DEFAULT '',
  source varchar(16) NOT NULL DEFAULT '',
  level varchar(16) NOT NULL DEFAULT '',
  stack text NULL,
  query varchar(1024) NOT NULL DEFAULT ''
)`,
			`CREATE INDEX IF NOT EXISTS error_logs_created ON error_logs (created_at)`,
			`CREATE INDEX IF NOT EXISTS error_logs_code ON error_logs (code, created_at)`,
			`CREATE INDEX IF NOT EXISTS error_logs_level ON error_logs (level, created_at)`,
			`ALTER TABLE error_logs ADD COLUMN source varchar(16) NOT NULL DEFAULT ''`,
			`ALTER TABLE error_logs ADD COLUMN level varchar(16) NOT NULL DEFAULT ''`,
			`ALTER TABLE error_logs ADD COLUMN stack text NULL`,
			`ALTER TABLE error_logs ADD COLUMN query varchar(1024) NOT NULL DEFAULT ''`,
		}
	}

	for i, stmt := range stmts {
		var res sql.Result
		if err := drv.Exec(ctx, stmt, []any{}, &res); err != nil {
			// The first statement creates the table: if that fails the collector
			// would silently fail on every write, so surface it and disable the
			// module instead. Later statements are best-effort patches (duplicate
			// column, existing index) and are expected to fail on upgrades.
			if i == 0 {
				return fmt.Errorf("failed to create error log table: %w", err)
			}
			if l != nil {
				l.Debug("Error log schema statement skipped: %s", err)
			}
		}
	}
	return nil
}

// sanitizeLogString makes a log payload safe to insert into any charset:
// raw non-UTF-8 bytes (e.g. a request path echoed back by a mis-encoded
// GBK client) would abort the INSERT with MySQL error 1366 "Incorrect
// string value". Every invalid byte is replaced with U+FFFD instead, so
// the error log collector itself never fails on malformed requests.
func sanitizeLogString(s string) string {
	return strings.ToValidUTF8(s, "\uFFFD")
}

func insertEntries(ctx context.Context, dep dependency.Dep, entries []Entry) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}

	for _, e := range entries {
		query, args := rebind(drv.Dialect(), `INSERT INTO error_logs
(created_at, code, message, detail, path, method, user_id, correlation_id, ip, user_agent,
source, level, stack, query)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
			[]any{e.CreatedAt, e.Code, sanitizeLogString(e.Message), nullIfEmpty(sanitizeLogString(e.Detail)),
				sanitizeLogString(e.Path), e.Method,
				e.UserID, sanitizeLogString(e.CorrelationID), sanitizeLogString(e.IP), sanitizeLogString(e.UserAgent),
				e.Source, e.Level, nullIfEmpty(sanitizeLogString(e.Stack)), sanitizeLogString(e.Query)}

		var res sql.Result
		if err := drv.Exec(ctx, query, args, &res); err != nil {
			return fmt.Errorf("failed to insert error log: %w", err)
		}
	}
	return nil
}

// entryColumns is the projection shared by the list and single-record queries.
// It must stay in sync with scanEntry: a mismatch makes every detail request fail
// with "expected N destination arguments in Scan, not M". Keeping one copy is the
// point of this constant.
const entryColumns = `id, created_at, code, message,
COALESCE(detail, ''), COALESCE(path, ''), COALESCE(method, ''), COALESCE(user_id, 0),
COALESCE(correlation_id, ''), COALESCE(ip, ''), COALESCE(user_agent, ''),
COALESCE(source, ''), COALESCE(level, ''), COALESCE(stack, ''), COALESCE(query, '')`

func scanEntry(rows *entsql.Rows) (*Entry, error) {
	e := &Entry{}
	if err := rows.Scan(&e.ID, &e.CreatedAt, &e.Code, &e.Message, &e.Detail, &e.Path,
		&e.Method, &e.UserID, &e.CorrelationID, &e.IP, &e.UserAgent,
		&e.Source, &e.Level, &e.Stack, &e.Query); err != nil {
		return nil, fmt.Errorf("failed to scan error log: %w", err)
	}
	return e, nil
}

// fillUserInfo attaches the account email and nickname to the entries so the
// admin page can link a log row to the matching user. It is best-effort: a
// missing account (purged or soft-deleted) or a failed lookup only leaves the
// ids untouched and must never break the log view.
func fillUserInfo(ctx context.Context, dep dependency.Dep, entries []*Entry) {
	ids := make([]int, 0, len(entries))
	seen := make(map[int]struct{}, len(entries))
	for _, e := range entries {
		if e == nil || e.UserID <= 0 {
			continue
		}
		if _, ok := seen[e.UserID]; ok {
			continue
		}
		seen[e.UserID] = struct{}{}
		ids = append(ids, e.UserID)
	}
	if len(ids) == 0 {
		return
	}

	drv := dep.DBClient().Driver()
	if drv == nil {
		return
	}

	type userInfo struct{ email, nick string }
	found := make(map[int]userInfo, len(ids))

	// Chunk the IN list: an export can carry tens of thousands of ids, and one
	// statement with that many placeholders is slow and can hit packet limits.
	const userChunk = 500
	for start := 0; start < len(ids); start += userChunk {
		end := start + userChunk
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]

		placeholders := make([]string, len(chunk))
		args := make([]any, 0, len(chunk))
		for i, id := range chunk {
			placeholders[i] = "?"
			args = append(args, id)
		}
		query := rebind(drv.Dialect(), `SELECT id, email, nick FROM users WHERE deleted_at IS NULL AND id IN (`+
			strings.Join(placeholders, ",")+`)`)

		rows := new(entsql.Rows)
		if err := drv.Query(ctx, query, args, rows); err != nil {
			// Best-effort: the ids stay visible, the link is just not offered.
			return
		}
		for rows.Next() {
			var id int
			var email, nick string
			if err := rows.Scan(&id, &email, &nick); err != nil {
				rows.Close()
				return
			}
			found[id] = userInfo{email: email, nick: nick}
		}
		rows.Close()
	}

	for _, e := range entries {
		if e == nil {
			continue
		}
		if info, ok := found[e.UserID]; ok {
			e.UserEmail = info.email
			e.UserNick = info.nick
		}
	}
}

// buildWhere translates a Filter into the WHERE clause shared by the list, the
// JSON export and the 404 statistics, so the three views cannot drift apart.
func buildWhere(f Filter) (string, []any) {
	where := []string{"1 = 1"}
	var args []any
	if f.Code > 0 {
		where = append(where, "code = ?")
		args = append(args, f.Code)
	}
	if lv := strings.TrimSpace(f.Level); lv != "" {
		where = append(where, "level = ?")
		args = append(args, lv)
	}
	if src := strings.TrimSpace(f.Source); src != "" {
		where = append(where, "source = ?")
		args = append(args, src)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		kw = truncate(kw, maxKeywordLen)
		where = append(where, "(message LIKE ? OR detail LIKE ? OR path LIKE ?)")
		like := "%" + kw + "%"
		args = append(args, like, like, like)
	}
	if f.Since != nil {
		where = append(where, "created_at >= ?")
		args = append(args, *f.Since)
	}
	if f.Until != nil {
		where = append(where, "created_at <= ?")
		args = append(args, *f.Until)
	}
	if f.UserID > 0 {
		where = append(where, "user_id = ?")
		args = append(args, f.UserID)
	}
	// Nickname and email live on the user row: one subquery keeps the filter a
	// single round trip and lets either field match. Soft-deleted users are
	// ignored so the list cannot surface logs belonging to a purged account.
	var userConds []string
	var userArgs []any
	if name := strings.TrimSpace(f.Username); name != "" {
		userConds = append(userConds, "nick LIKE ?")
		userArgs = append(userArgs, "%"+truncate(name, 100)+"%")
	}
	if email := strings.TrimSpace(f.Email); email != "" {
		userConds = append(userConds, "email LIKE ?")
		userArgs = append(userArgs, "%"+truncate(email, 100)+"%")
	}
	if len(userConds) > 0 {
		where = append(where, "user_id IN (SELECT id FROM users WHERE deleted_at IS NULL AND ("+
			strings.Join(userConds, " OR ")+"))")
		args = append(args, userArgs...)
	}
	return strings.Join(where, " AND "), args
}

// exportLimit caps a JSON export: the browser has to hold the whole payload and
// an unbounded table would stall the admin page.
const exportLimit = 50000

// ExportResult is the payload returned to the admin JSON export.
type ExportResult struct {
	Items       []*Entry   `json:"items"`
	Total       int        `json:"total"`
	Truncated   bool       `json:"truncated"`
	GeneratedAt time.Time  `json:"generated_at"`
	Since       *time.Time `json:"since,omitempty"`
	Until       *time.Time `json:"until,omitempty"`
}

// Export returns every entry matching the filter, newest first.
func Export(ctx context.Context, dep dependency.Dep, f Filter) (*ExportResult, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	cond, args := buildWhere(f)

	rows := new(entsql.Rows)
	if err := drv.Query(ctx, rebind(drv.Dialect(), `SELECT COUNT(*) FROM error_logs WHERE `+cond), args, rows); err != nil {
		return nil, fmt.Errorf("failed to count error logs: %w", err)
	}
	var total int
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to scan error log count: %w", err)
		}
	}
	rows.Close()

	limit := exportLimit
	if total < limit {
		limit = total
	}
	items := make([]*Entry, 0, 128)
	if limit > 0 {
		query, qargs := rebind(drv.Dialect(), `SELECT `+entryColumns+`
FROM error_logs WHERE `+cond+` ORDER BY id DESC LIMIT ?`),
			append(append([]any{}, args...), limit)

		rows = new(entsql.Rows)
		if err := drv.Query(ctx, query, qargs, rows); err != nil {
			return nil, fmt.Errorf("failed to export error logs: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			e, err := scanEntry(rows)
			if err != nil {
				return nil, err
			}
			items = append(items, e)
		}
		// Release the cursor before the user lookup below uses another one.
		rows.Close()
	}

	fillUserInfo(ctx, dep, items)
	return &ExportResult{
		Items:       items,
		Total:       total,
		Truncated:   total > exportLimit,
		GeneratedAt: time.Now(),
		Since:       f.Since,
		Until:       f.Until,
	}, nil
}

// List returns a page of error logs, newest first.
func List(ctx context.Context, dep dependency.Dep, f Filter) (*ListResult, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	cond, args := buildWhere(f)

	page, size := f.Page, f.PageSize
	if page <= 0 {
		page = 1
	}
	if size <= 0 || size > 200 {
		size = 50
	}

	countQuery, countArgs := rebind(drv.Dialect(), `SELECT COUNT(*) FROM error_logs WHERE `+cond), args
	rows := new(entsql.Rows)
	if err := drv.Query(ctx, countQuery, countArgs, rows); err != nil {
		return nil, fmt.Errorf("failed to count error logs: %w", err)
	}
	var total int
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to scan error log count: %w", err)
		}
	}
	rows.Close()

	listQuery, listArgs := rebind(drv.Dialect(), `SELECT `+entryColumns+`
FROM error_logs WHERE `+cond+` ORDER BY id DESC LIMIT ? OFFSET ?`),
		append(append([]any{}, args...), size, (page-1)*size)

	rows = new(entsql.Rows)
	if err := drv.Query(ctx, listQuery, listArgs, rows); err != nil {
		return nil, fmt.Errorf("failed to list error logs: %w", err)
	}
	defer rows.Close()

	items := make([]*Entry, 0, size)
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	// Close before the extra user lookup: leaving the cursor open would hold a
	// connection while the second query runs and can deadlock a tiny pool.
	rows.Close()
	fillUserInfo(ctx, dep, items)
	return &ListResult{Items: items, Total: total, Page: page, PageSize: size}, nil
}

// Get returns one entry by id.
func Get(ctx context.Context, dep dependency.Dep, id int) (*Entry, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}

	query, args := rebind(drv.Dialect(), `SELECT `+entryColumns+` FROM error_logs WHERE id = ?`), []any{id}

	rows := new(entsql.Rows)
	if err := drv.Query(ctx, query, args, rows); err != nil {
		return nil, fmt.Errorf("failed to get error log: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, nil
	}
	entry, err := scanEntry(rows)
	if err != nil {
		return nil, err
	}
	rows.Close()
	fillUserInfo(ctx, dep, []*Entry{entry})
	return entry, nil
}

// DeleteBefore removes entries older than the given moment, or everything when
// olderThan is zero.
func DeleteBefore(ctx context.Context, dep dependency.Dep, olderThan time.Duration) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}

	var query string
	var args []any
	if olderThan <= 0 {
		query = `DELETE FROM error_logs`
	} else {
		query, args = rebind(drv.Dialect(), `DELETE FROM error_logs WHERE created_at < ?`),
			[]any{time.Now().Add(-olderThan)}
	}

	var res sql.Result
	if err := drv.Exec(ctx, query, args, &res); err != nil {
		return 0, fmt.Errorf("failed to delete error logs: %w", err)
	}
	affected, _ := res.RowsAffected()
	// "Clear everything" must also clear the 404 report: it reads its own
	// counter table, and leaving those numbers behind would look like the wipe
	// failed. A partial purge (older than N days) keeps the lifetime counters.
	// Paths that still have a redirect rule are kept: the rule is user
	// configuration and the report builds its rows from this table, so deleting
	// them would make every configured 302 disappear from the UI.
	if olderThan <= 0 {
		var counters sql.Result
		_ = drv.Exec(ctx, rebind(drv.Dialect(),
			`DELETE FROM not_found_hits WHERE path NOT IN (SELECT source_path FROM redirect_rules)`),
			[]any{}, &counters)
		// The rows kept for their rule must still look cleared, otherwise the
		// report would show old numbers right after a full wipe.
		_ = drv.Exec(ctx, rebind(drv.Dialect(),
			`UPDATE not_found_hits SET hits = 0 WHERE path IN (SELECT source_path FROM redirect_rules)`),
			[]any{}, &counters)
	}
	return affected, nil
}

// DeleteIDs removes the selected entries.
func DeleteIDs(ctx context.Context, dep dependency.Dep, ids []int) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}

	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	query, qargs := rebind(drv.Dialect(),
		`DELETE FROM error_logs WHERE id IN (`+strings.Join(placeholders, ",")+`)`), args

	var res sql.Result
	if err := drv.Exec(ctx, query, qargs, &res); err != nil {
		return 0, fmt.Errorf("failed to delete error logs: %w", err)
	}
	affected, _ := res.RowsAffected()
	return affected, nil
}

func rebind(d string, query string) string {
	if d != dialect.Postgres {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 8)
	n := 0
	for _, r := range query {
		if r == '?' {
			n++
			b.WriteString(fmt.Sprintf("$%d", n))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func truncate(s string, limit int) string {
	if limit <= 0 || len(s) <= limit {
		return s
	}
	return s[:limit] + "…"
}

// scrub removes the obvious personal data and credentials from an error string
// before it is stored: error chains can embed DSNs, request payloads or identity
// numbers, and the diagnostics page is meant to be safe to share.
func scrub(s string) string {
	s = idCardRe.ReplaceAllString(s, "[id-card]")
	s = emailRe.ReplaceAllString(s, "[email]")
	s = secretRe.ReplaceAllString(s, "$1=[redacted]")
	return s
}
