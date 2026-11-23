package shortlink

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
)

// Block rule fields, match modes and logic modes. The values are part of the
// stored JSON, the API contract and the translated frontend labels, so they
// must stay stable.
const (
	BlockFieldIP      = "ip"
	BlockFieldUA      = "ua"
	BlockFieldReferer = "referer"

	BlockMatchExact   = "exact"
	BlockMatchContain = "contains"
	BlockMatchPrefix  = "prefix"

	BlockLogicAll = "all"
	BlockLogicAny = "any"

	// Rule kinds: black rules block matching visitors, white rules exempt
	// them. White always wins over black, and a scope-wide deny-all switch
	// inverts the default: without a white match everything is blocked.
	BlockKindBlack = "black"
	BlockKindWhite = "white"

	// maxBlockConditions bounds one rule: five conditions are plenty for a
	// share guard and keep the JSON small.
	maxBlockConditions = 5
	// maxBlocksPerOwner keeps one account (or the admin) from filling the
	// table with rules.
	maxBlocksPerOwner = 50
	// maxBlockSummary length matches the rule_summary column.
	maxBlockSummary = 255

	blocksCacheTTL = 30 * time.Second
)

// BlockCondition is one comparison inside a rule.
type BlockCondition struct {
	Field string `json:"field"`
	Match string `json:"match"`
	Value string `json:"value"`
}

// BlockRule is one user or admin block rule. Logic "all" requires every
// condition to match, "any" matches when one does; several rules are ORed.
// Kind white exempts matching visitors before the black rules are evaluated.
type BlockRule struct {
	ID         int              `json:"id"`
	OwnerID    int              `json:"owner_id"`
	Kind       string           `json:"kind"`
	Name       string           `json:"name"`
	Logic      string           `json:"logic"`
	Conditions []BlockCondition `json:"conditions"`
	CreatedAt  time.Time        `json:"created_at"`
	UpdatedAt  time.Time        `json:"updated_at"`
}

// BlockRuleInput carries one rule from the API.
type BlockRuleInput struct {
	Kind       string
	Name       string
	Logic      string
	Conditions []BlockCondition
}

// BlockHit is one blocked access attempt.
type BlockHit struct {
	ID          int       `json:"id"`
	OwnerID     int       `json:"owner_id"`
	RuleID      int       `json:"rule_id"`
	RuleSummary string    `json:"rule_summary"`
	Slug        string    `json:"slug"`
	ShortLinkID int       `json:"short_link_id"`
	IP          string    `json:"ip"`
	UserAgent   string    `json:"user_agent"`
	Referer     string    `json:"referer"`
	CreatedAt   time.Time `json:"created_at"`
}

// BlockHitResult is the paginated hit payload.
type BlockHitResult struct {
	Items    []*BlockHit `json:"items"`
	Total    int         `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
}

const blockColumns = `SELECT id, owner_id, kind, name, logic, conditions, created_at, updated_at`

func validateBlockCondition(c BlockCondition) error {
	if c.Field != BlockFieldIP && c.Field != BlockFieldUA && c.Field != BlockFieldReferer {
		return fmt.Errorf("unknown block field %q", c.Field)
	}
	if c.Match != BlockMatchExact && c.Match != BlockMatchContain && c.Match != BlockMatchPrefix {
		return fmt.Errorf("unknown block match %q", c.Match)
	}
	if strings.TrimSpace(c.Value) == "" {
		return fmt.Errorf("block condition value is required")
	}
	if len([]rune(c.Value)) > 512 {
		return fmt.Errorf("block condition value is too long")
	}
	return nil
}

func decodeConditions(raw string) []BlockCondition {
	var out []BlockCondition
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func encodeConditions(conds []BlockCondition) string {
	data, err := json.Marshal(conds)
	if err != nil {
		return "[]"
	}
	return string(data)
}

// ruleSummary renders a short human readable description stored with every
// hit: rules can be deleted later and the log must stay explainable.
func ruleSummary(r *BlockRule) string {
	name := strings.TrimSpace(r.Name)
	if name != "" {
		return truncateRunes(name, maxBlockSummary)
	}
	parts := make([]string, 0, len(r.Conditions))
	for _, c := range r.Conditions {
		parts = append(parts, c.Field+":"+truncateRunes(c.Value, 60))
	}
	joiner := " OR "
	if r.Logic == BlockLogicAll {
		joiner = " AND "
	}
	return truncateRunes(strings.Join(parts, joiner), maxBlockSummary)
}

func scanBlock(rows entsql.Rows) (*BlockRule, error) {
	r := &BlockRule{}
	var raw string
	if err := rows.Scan(&r.ID, &r.OwnerID, &r.Kind, &r.Name, &r.Logic, &raw, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return nil, fmt.Errorf("failed to scan block rule: %w", err)
	}
	if r.Kind != BlockKindWhite {
		r.Kind = BlockKindBlack
	}
	r.Conditions = decodeConditions(raw)
	if r.Conditions == nil {
		r.Conditions = []BlockCondition{}
	}
	return r, nil
}

// ListBlocks returns the rules of one owner (0 = admin global rules).
func ListBlocks(ctx context.Context, dep dependency.Dep, ownerID int) ([]*BlockRule, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return []*BlockRule{}, nil
	}
	query := rebind(drv.Dialect(), blockColumns+` FROM short_link_blocks WHERE owner_id = ? ORDER BY id DESC`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{ownerID}, &rows); err != nil {
		return nil, fmt.Errorf("failed to list block rules: %w", err)
	}
	defer rows.Close()
	out := make([]*BlockRule, 0, 8)
	for rows.Next() {
		r, err := scanBlock(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read block rules: %w", err)
	}
	return out, nil
}

// countBlocks returns the number of rules one owner already has.
func countBlocks(ctx context.Context, dep dependency.Dep, ownerID int) (int, error) {
	drv := dep.DBClient().Driver()
	var rows entsql.Rows
	query := rebind(drv.Dialect(), `SELECT COUNT(*) FROM short_link_blocks WHERE owner_id = ?`)
	if err := drv.Query(ctx, query, []any{ownerID}, &rows); err != nil {
		return 0, fmt.Errorf("failed to count block rules: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, nil
	}
	var n int
	if err := rows.Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to scan block rule count: %w", err)
	}
	return n, nil
}

// SaveBlock creates or updates one rule (id 0 = create). The owner is implied
// by the caller: users save onto their own id, the admin onto 0.
func SaveBlock(ctx context.Context, dep dependency.Dep, ownerID int, id int, in BlockRuleInput) (*BlockRule, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return nil, fmt.Errorf("short link schema is not ready")
	}

	logic := in.Logic
	if logic != BlockLogicAll && logic != BlockLogicAny {
		logic = BlockLogicAny
	}
	kind := in.Kind
	if kind != BlockKindWhite {
		kind = BlockKindBlack
	}
	name := truncateRunes(strings.TrimSpace(in.Name), 128)
	if len(in.Conditions) == 0 {
		return nil, fmt.Errorf("a block rule needs at least one condition")
	}
	if len(in.Conditions) > maxBlockConditions {
		in.Conditions = in.Conditions[:maxBlockConditions]
	}
	for _, c := range in.Conditions {
		if err := validateBlockCondition(c); err != nil {
			return nil, err
		}
	}
	// Whitespace inside the value never matches: trim it so a copied UA with a
	// stray space still compares against the request header cleanly.
	for i := range in.Conditions {
		in.Conditions[i].Value = strings.TrimSpace(in.Conditions[i].Value)
	}

	now := time.Now()
	// Idempotent save: an identical rule (same kind, logic and conditions) is
	// echoed back instead of duplicated by a double click.
	existingRules, listErr := ListBlocks(ctx, dep, ownerID)
	if listErr == nil {
		serialized := encodeConditions(in.Conditions)
		for _, r := range existingRules {
			if r.Kind == kind && r.Logic == logic && encodeConditions(r.Conditions) == serialized {
				return r, nil
			}
		}
	}
	if id <= 0 {
		if count, countErr := countBlocks(ctx, dep, ownerID); countErr != nil {
			return nil, countErr
		} else if count >= maxBlocksPerOwner {
			return nil, fmt.Errorf("at most %d block rules can be stored", maxBlocksPerOwner)
		}
		var res sql.Result
		insert := rebind(drv.Dialect(), `INSERT INTO short_link_blocks
(owner_id, kind, name, logic, conditions, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`)
		if err := drv.Exec(ctx, insert, []any{ownerID, kind, name, logic, encodeConditions(in.Conditions), now, now}, &res); err != nil {
			return nil, fmt.Errorf("failed to save block rule: %w", err)
		}
		// A new rule has no id yet: read back the auto-increment id so the
		// final BlockByID loads the freshly inserted row instead of returning
		// nil (id <= 0 short-circuits there).
		if lastID, lastErr := res.LastInsertId(); lastErr == nil && lastID > 0 {
			id = int(lastID)
		}
	} else {
		var res sql.Result
		update := rebind(drv.Dialect(), `UPDATE short_link_blocks
SET kind = ?, name = ?, logic = ?, conditions = ?, updated_at = ? WHERE id = ? AND owner_id = ?`)
		if err := drv.Exec(ctx, update, []any{kind, name, logic, encodeConditions(in.Conditions), now, id, ownerID}, &res); err != nil {
			return nil, fmt.Errorf("failed to save block rule: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, fmt.Errorf("block rule not found")
		}
	}

	InvalidateBlockRules()
	return BlockByID(ctx, dep, ownerID, id)
}

// BlockByID loads one rule of an owner; nil when it does not exist.
func BlockByID(ctx context.Context, dep dependency.Dep, ownerID, id int) (*BlockRule, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if id <= 0 || !Ready() {
		return nil, nil
	}
	query := rebind(drv.Dialect(), blockColumns+` FROM short_link_blocks WHERE id = ? AND owner_id = ? LIMIT 1`)
	var rows entsql.Rows
	if err := drv.Query(ctx, query, []any{id, ownerID}, &rows); err != nil {
		return nil, fmt.Errorf("failed to read block rule: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, nil
	}
	return scanBlock(rows)
}

// DeleteBlocks removes rules of one owner and drops the evaluation cache.
func DeleteBlocks(ctx context.Context, dep dependency.Dep, ownerID int, ids []int) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	args := make([]any, 0, len(ids)+1)
	args = append(args, ownerID)
	for _, id := range ids {
		args = append(args, id)
	}
	query := rebind(drv.Dialect(), `DELETE FROM short_link_blocks WHERE owner_id = ? AND id IN (`+placeholders(len(ids))+`)`)
	var res sql.Result
	if err := drv.Exec(ctx, query, args, &res); err != nil {
		return 0, fmt.Errorf("failed to delete block rules: %w", err)
	}
	InvalidateBlockRules()
	affected, _ := res.RowsAffected()
	return affected, nil
}

// blockField returns the request value a condition compares against.
func blockField(field, ip, ua, referer string) string {
	switch field {
	case BlockFieldIP:
		return ip
	case BlockFieldUA:
		return ua
	case BlockFieldReferer:
		return referer
	}
	return ""
}

func conditionMatches(c BlockCondition, ip, ua, referer string) bool {
	value := blockField(c.Field, ip, ua, referer)
	if value == "" {
		return false
	}
	switch c.Match {
	case BlockMatchExact:
		return strings.EqualFold(value, c.Value)
	case BlockMatchPrefix:
		return len(value) >= len(c.Value) && strings.EqualFold(value[:len(c.Value)], c.Value)
	default: // contains
		return strings.Contains(strings.ToLower(value), strings.ToLower(c.Value))
	}
}

// ruleMatches evaluates one rule against the request. An empty IP never
// matches an ip condition: a request without a resolvable address must not be
// blocked by a rule that asks for one.
func ruleMatches(r *BlockRule, ip, ua, referer string) bool {
	if len(r.Conditions) == 0 {
		return false
	}
	if r.Logic == BlockLogicAll {
		for _, c := range r.Conditions {
			if !conditionMatches(c, ip, ua, referer) {
				return false
			}
		}
		return true
	}
	for _, c := range r.Conditions {
		if conditionMatches(c, ip, ua, referer) {
			return true
		}
	}
	return false
}

var (
	blockRulesMu    sync.RWMutex
	blockAdminCache []*BlockRule
	blockUserCache  = map[int][]*BlockRule{}
	blockRulesAt    time.Time
)

func blockCacheFresh() bool {
	return blockRulesAt.Add(blocksCacheTTL).After(time.Now())
}

// cachedAdminRules returns the global admin rules through the short TTL cache.
// The evaluation runs on the redirect hot path, so the tables must not be
// queried per hit.
func cachedAdminRules(ctx context.Context, dep dependency.Dep) []*BlockRule {
	blockRulesMu.RLock()
	cached := blockAdminCache
	fresh := blockCacheFresh()
	blockRulesMu.RUnlock()
	if cached != nil && fresh {
		return cached
	}

	out, err := ListBlocks(ctx, dep, 0)
	if err != nil || out == nil {
		// A failed read keeps the previous snapshot instead of switching every
		// rule off for a whole TTL.
		blockRulesMu.RLock()
		stale := blockAdminCache
		blockRulesMu.RUnlock()
		return stale
	}
	blockRulesMu.Lock()
	blockAdminCache = out
	blockRulesAt = time.Now()
	blockRulesMu.Unlock()
	return out
}

// cachedUserRules returns the rules of one user through the same cache.
func cachedUserRules(ctx context.Context, dep dependency.Dep, userID int) []*BlockRule {
	if userID <= 0 {
		return nil
	}
	blockRulesMu.RLock()
	cached := blockUserCache[userID]
	fresh := blockCacheFresh()
	blockRulesMu.RUnlock()
	if cached != nil && fresh {
		return cached
	}

	out, err := ListBlocks(ctx, dep, userID)
	if err != nil || out == nil {
		blockRulesMu.RLock()
		stale := blockUserCache[userID]
		blockRulesMu.RUnlock()
		return stale
	}
	blockRulesMu.Lock()
	// Keep the per-user map from growing without bound on a site with many
	// users: the entries are small but every link owner gets one eventually.
	if len(blockUserCache) > 20000 {
		blockUserCache = map[int][]*BlockRule{}
	}
	blockUserCache[userID] = out
	blockRulesAt = time.Now()
	blockRulesMu.Unlock()
	return out
}

// InvalidateBlockRules drops the evaluation cache after any rule change.
func InvalidateBlockRules() {
	blockRulesMu.Lock()
	blockAdminCache = nil
	blockUserCache = map[int][]*BlockRule{}
	blockRulesAt = time.Time{}
	blockRulesMu.Unlock()
}

// blockedBy evaluates every rule and returns the first matching one; nil when
// nothing blocks the request.
func blockedBy(rules []*BlockRule, ip, ua, referer string) *BlockRule {
	for _, r := range rules {
		if ruleMatches(r, ip, ua, referer) {
			return r
		}
	}
	return nil
}

// evaluateBlocks applies the white-over-black order: a matching white rule
// exempts the visitor immediately, a matching black rule blocks them, and with
// denyAll the absence of a white match is a block too. The returned summary
// describes the reason for the log ("black:<rule summary>" or "default-deny").
func evaluateBlocks(rules []*BlockRule, ip, ua, referer string, denyAll bool) (summary string, blocked bool) {
	var black *BlockRule
	for _, r := range rules {
		if r.Kind == BlockKindWhite {
			if ruleMatches(r, ip, ua, referer) {
				// Whitelisted: exempt before any black rule or the default
				// deny can take effect.
				return "", false
			}
			continue
		}
		if black == nil && ruleMatches(r, ip, ua, referer) {
			black = r
		}
	}
	if black != nil {
		return "black:" + ruleSummary(black), true
	}
	if denyAll {
		return "default-deny", true
	}
	return "", false
}

// --- scope-wide deny-all mode ---

var (
	blockModesMu     sync.RWMutex
	blockModesCache  = map[int]bool{}
	blockModesLoaded = map[int]bool{}
	blockModesAt     time.Time
)

func blockModesFresh() bool {
	return blockModesAt.Add(blocksCacheTTL).After(time.Now())
}

// cachedDenyAll reports whether the scope-wide "only allow whitelisted
// visitors" switch is on for one owner (0 = admin global scope).
func cachedDenyAll(ctx context.Context, dep dependency.Dep, ownerID int) bool {
	blockModesMu.RLock()
	loaded, cached := blockModesLoaded[ownerID], blockModesCache[ownerID]
	fresh := blockModesFresh()
	blockModesMu.RUnlock()
	if loaded && fresh {
		return cached
	}

	drv := dep.DBClient().Driver()
	denyAll := false
	haveValue := false
	if drv != nil && Ready() {
		var rows entsql.Rows
		query := rebind(drv.Dialect(), `SELECT deny_all FROM short_link_block_modes WHERE owner_id = ? LIMIT 1`)
		if err := drv.Query(ctx, query, []any{ownerID}, &rows); err == nil {
			if rows.Next() {
				var v int
				if rows.Scan(&v) == nil {
					denyAll = v == 1
					haveValue = true
				}
			}
			rows.Close()
		}
		// A missing row means the switch is off; a failed read keeps the
		// previous cached value instead of silently flipping the scope off.
		if !haveValue {
			blockModesMu.RLock()
			haveValue = blockModesLoaded[ownerID]
			denyAll = blockModesCache[ownerID]
			blockModesMu.RUnlock()
		}
	}
	blockModesMu.Lock()
	blockModesCache[ownerID] = denyAll
	blockModesLoaded[ownerID] = true
	blockModesAt = time.Now()
	blockModesMu.Unlock()
	return denyAll
}

// CachedDenyAll is the exported form of the cached deny-all check for the
// controllers.
func CachedDenyAll(ctx context.Context, dep dependency.Dep, ownerID int) bool {
	return cachedDenyAll(ctx, dep, ownerID)
}

// SetDenyAll flips the scope-wide "only allow whitelisted visitors" switch of
// one owner (0 = admin global scope).
func SetDenyAll(ctx context.Context, dep dependency.Dep, ownerID int, denyAll bool) error {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return fmt.Errorf("short link schema is not ready")
	}
	// Upsert: MySQL supports it through ON DUPLICATE KEY, SQLite/Postgres
	// through ON CONFLICT; the plain delete+insert keeps one statement for all
	// three dialects.
	del := rebind(drv.Dialect(), `DELETE FROM short_link_block_modes WHERE owner_id = ?`)
	var res sql.Result
	if err := drv.Exec(ctx, del, []any{ownerID}, &res); err != nil {
		return fmt.Errorf("failed to update the block mode: %w", err)
	}
	if denyAll {
		ins := rebind(drv.Dialect(), `INSERT INTO short_link_block_modes (owner_id, deny_all) VALUES (?, 1)`)
		if err := drv.Exec(ctx, ins, []any{ownerID}, &res); err != nil {
			return fmt.Errorf("failed to update the block mode: %w", err)
		}
	}
	blockModesMu.Lock()
	blockModesCache[ownerID] = denyAll
	blockModesLoaded[ownerID] = true
	blockModesAt = time.Now()
	blockModesMu.Unlock()
	return nil
}

// --- blocked access log ---

const (
	blockHitBatch  = 200
	blockHitPage   = 200
	blockHitExport = 10000
	// purgeBlockHitsBatch bounds one purge round like the visit trail.
	purgeBlockHitsBatch = 2000
)

var blockHitCh = make(chan *BlockHit, 1024)

// recordBlockHit queues a blocked attempt; a full queue drops the log entry
// rather than blocking the redirect.
func recordBlockHit(dep dependency.Dep, h *BlockHit) {
	select {
	case blockHitCh <- h:
	default:
	}
}

// startBlockHitWriter folds queued hits into the log every ten seconds.
func startBlockHitWriter(dep dependency.Dep) {
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			batch := drainBlockHits(512)
			if len(batch) > 0 {
				insertBlockHits(dep, batch)
			}
		}
	}()
}

func drainBlockHits(limit int) []*BlockHit {
	out := make([]*BlockHit, 0, 8)
	for len(out) < limit {
		select {
		case h := <-blockHitCh:
			out = append(out, h)
		default:
			return out
		}
	}
	return out
}

func insertBlockHits(dep dependency.Dep, batch []*BlockHit) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return
	}
	for start := 0; start < len(batch); start += blockHitBatch {
		end := start + blockHitBatch
		if end > len(batch) {
			end = len(batch)
		}
		chunk := batch[start:end]
		var query strings.Builder
		query.WriteString(`INSERT INTO short_link_block_hits
(owner_id, rule_id, rule_summary, slug, short_link_id, ip, user_agent, referer, created_at) VALUES `)
		args := make([]any, 0, len(chunk)*9)
		for i, h := range chunk {
			if i > 0 {
				query.WriteString(",")
			}
			query.WriteString("(?, ?, ?, ?, ?, ?, ?, ?, ?)")
			args = append(args, h.OwnerID, h.RuleID, truncateRunes(h.RuleSummary, maxBlockSummary),
				h.Slug, h.ShortLinkID, h.IP, truncateRunes(h.UserAgent, 512), truncateRunes(h.Referer, 512), h.CreatedAt)
		}
		var res sql.Result
		if err := drv.Exec(context.Background(), rebind(drv.Dialect(), query.String()), args, &res); err != nil {
			dep.Logger().Debug("Failed to insert blocked access log: %s", err)
			continue
		}
	}
}

// ListBlockHits returns the blocked attempts of one owner (0 = all, admin).
func ListBlockHits(ctx context.Context, dep dependency.Dep, ownerID int, page, pageSize int) (*BlockHitResult, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return nil, fmt.Errorf("database driver is unavailable")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > blockHitPage {
		pageSize = blockHitPage
	}
	if !Ready() {
		return &BlockHitResult{Items: []*BlockHit{}, Page: page, PageSize: pageSize}, nil
	}

	cond := "1 = 1"
	args := []any{}
	if ownerID > 0 {
		cond = "owner_id = ?"
		args = append(args, ownerID)
	}

	var rows entsql.Rows
	countQuery := rebind(drv.Dialect(), `SELECT COUNT(*) FROM short_link_block_hits WHERE `+cond)
	if err := drv.Query(ctx, countQuery, args, &rows); err != nil {
		return nil, fmt.Errorf("failed to count blocked accesses: %w", err)
	}
	total := 0
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to scan blocked access count: %w", err)
		}
	}
	rows.Close()

	listQuery := rebind(drv.Dialect(), `SELECT id, owner_id, rule_id, rule_summary, slug, short_link_id, ip, user_agent, referer, created_at
FROM short_link_block_hits WHERE `+cond+` ORDER BY id DESC LIMIT ? OFFSET ?`)
	args = append(args, pageSize, (page-1)*pageSize)
	if err := drv.Query(ctx, listQuery, args, &rows); err != nil {
		return nil, fmt.Errorf("failed to list blocked accesses: %w", err)
	}
	defer rows.Close()

	items := make([]*BlockHit, 0, pageSize)
	for rows.Next() {
		h := &BlockHit{}
		if err := rows.Scan(&h.ID, &h.OwnerID, &h.RuleID, &h.RuleSummary, &h.Slug, &h.ShortLinkID,
			&h.IP, &h.UserAgent, &h.Referer, &h.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan blocked access: %w", err)
		}
		items = append(items, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read blocked accesses: %w", err)
	}
	return &BlockHitResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// ExportBlockHits returns up to limit hits in one query for a JSON download.
func ExportBlockHits(ctx context.Context, dep dependency.Dep, ownerID int, limit int) ([]*BlockHit, error) {
	if limit <= 0 || limit > blockHitExport {
		limit = blockHitExport
	}
	res, err := ListBlockHits(ctx, dep, ownerID, 1, limit)
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

// ClearBlockHits deletes the log of one owner (0 = all, admin) and reports the
// number of removed rows.
func ClearBlockHits(ctx context.Context, dep dependency.Dep, ownerID int) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil {
		return 0, fmt.Errorf("database driver is unavailable")
	}
	if !Ready() {
		return 0, nil
	}
	query := "DELETE FROM short_link_block_hits"
	args := []any{}
	if ownerID > 0 {
		query += " WHERE owner_id = ?"
		args = append(args, ownerID)
	}
	var res sql.Result
	if err := drv.Exec(ctx, rebind(drv.Dialect(), query), args, &res); err != nil {
		return 0, fmt.Errorf("failed to clear blocked access log: %w", err)
	}
	affected, _ := res.RowsAffected()
	return affected, nil
}

// PurgeBlockHits drops log rows older than the visit retention window in
// batches, so the log cannot grow without bound on a busy site.
func PurgeBlockHits(ctx context.Context, dep dependency.Dep) (int64, error) {
	drv := dep.DBClient().Driver()
	if drv == nil || !Ready() {
		return 0, nil
	}
	settings := LoadSettings(ctx, dep)
	cutoff := time.Now().Add(-time.Duration(settings.RetentionDays) * 24 * time.Hour)

	var total int64
	for round := 0; round < 500; round++ {
		var rows entsql.Rows
		query := rebind(drv.Dialect(), `SELECT id FROM short_link_block_hits WHERE created_at < ? ORDER BY id ASC LIMIT ?`)
		if err := drv.Query(ctx, query, []any{cutoff, purgeBlockHitsBatch}, &rows); err != nil {
			return total, fmt.Errorf("failed to list expired block hits: %w", err)
		}
		ids := make([]int, 0, 256)
		for rows.Next() {
			var id int
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return total, fmt.Errorf("failed to scan expired block hit: %w", err)
			}
			ids = append(ids, id)
		}
		rows.Close()
		if len(ids) == 0 {
			return total, nil
		}
		del := rebind(drv.Dialect(), `DELETE FROM short_link_block_hits WHERE id IN (`+placeholders(len(ids))+`)`)
		var res sql.Result
		if err := drv.Exec(ctx, del, idsToArgs(ids), &res); err != nil {
			return total, fmt.Errorf("failed to purge blocked access log: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil {
			total += n
		}
	}
	return total, nil
}

func idsToArgs(ids []int) []any {
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	return args
}
