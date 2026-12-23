package taskloop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type invocation struct {
	Receipt *codex.Usage `json:"receipt,omitempty"`
	codex.Destination
	Round                   int
	Piece, Role, ResponseID string
	Session                 int64
}
type meter struct {
	Tokens    int64                 `json:"tokens"`
	Cost      string                `json:"cost_usd"`
	Elapsed   time.Duration         `json:"elapsed_ns"`
	Started   time.Time             `json:"started_at,omitzero"`
	Estimated bool                  `json:"estimated,omitempty"`
	Calls     map[string]invocation `json:"calls,omitempty"`
	Missing   int                   `json:"missing,omitempty"`
	Limits    []string              `json:"limits,omitempty"`
	Unpriced  bool                  `json:"unpriced,omitempty"`
}
type budget struct {
	mu sync.Mutex
	meter
	db      *store.Store
	id      string
	policy  config.Controls
	prices  config.Prices
	start   time.Time
	timer   *time.Timer
	cancel  context.CancelCauseFunc
	failure error
	problem string
	reason  string
}

var errLimit = lang.Errorf("Task 상한 또는 사용량 확인으로 중단")

func (b *budget) elapsed() time.Duration {
	if b.start.IsZero() {
		return b.Elapsed
	}
	return b.Elapsed + time.Since(b.start)
}
func (b *budget) costLimit() int64 { n, _ := config.Micros(b.policy.Cost); return n }
func (b *budget) check() error {
	b.Limits = nil
	if b.policy.Tokens > 0 && b.Tokens >= b.policy.Tokens {
		b.Limits = append(b.Limits, "token_limit")
	}
	if limit := b.costLimit(); limit > 0 {
		cost, _ := new(big.Rat).SetString(b.Cost)
		if cost.Cmp(big.NewRat(limit, 1000000)) >= 0 {
			b.Limits = append(b.Limits, "cost_limit")
		}
	}
	if b.policy.Seconds > 0 && b.elapsed() >= time.Duration(b.policy.Seconds)*time.Second {
		b.Limits = append(b.Limits, "time_limit")
	}
	if len(b.Limits) > 0 && b.reason != "usage_unknown" && b.reason != "usage_pending" {
		b.reason = b.Limits[0]
	}
	if b.failure != nil {
		return b.failure
	}
	if b.reason != "" {
		return errLimit
	}
	return nil
}
func (b *budget) allowed() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.check()
}
func (b *budget) halt(err error) error {
	if err != nil {
		if !errors.Is(err, errLimit) {
			b.failure = err
		}
		b.cancel(errLimit)
	}
	return err
}
func (b *budget) begin(call invocation) (func(*codex.Response) error, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.check(); err != nil {
		return nil, b.halt(err)
	}
	key := call.Provider + "/" + call.Model
	if b.costLimit() > 0 && !pricedProtocol(call.Provider) {
		b.reason = "price_missing"
		b.problem = fmt.Sprintf("%s 제공자의 비용 계산에 필요한 사용량 형식이 정의되지 않았습니다", key)
		return nil, b.halt(errLimit)
	}
	if _, ok := b.prices[key]; !ok && b.costLimit() > 0 {
		b.reason = "price_missing"
		b.problem = fmt.Sprintf("%s 단가가 없습니다. task_prices에 추가한 뒤 상한을 다시 저장하세요", key)
		return nil, b.halt(errLimit)
	}
	id := rand.Text()
	next := b.clone()
	next.Calls[id] = call
	if err := b.persist(next); err != nil {
		return nil, b.halt(err)
	}
	return func(resp *codex.Response) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.halt(b.record(id, resp, false))
	}, nil
}

func (m meter) clone() meter {
	m.Calls = maps.Clone(m.Calls)
	return m
}

func (b *budget) persist(next meter) error {
	if err := b.db.SaveMeter(b.id, next); err != nil {
		return err
	}
	b.meter = next
	return nil
}

func (b *budget) record(id string, resp *codex.Response, lookup bool) error {
	call := b.Calls[id]
	next := b.clone()
	delete(next.Calls, id)
	if resp == nil {
		return b.persist(next)
	}
	u := resp.Usage
	price, priced := b.prices[call.Provider+"/"+call.Model]
	if call.Provider == "google" {
		u.Known.Output = true
	}
	counts, cache := validCounts(u, call.Provider, price)
	if !counts && b.limited() || !cache && b.costLimit() > 0 {
		return b.unreported(id, call, resp, lookup, next)
	}
	if !counts {
		next.Missing++
	}
	next.Tokens += uncachedTokens(int64(u.Input), int64(u.CachedInput), int64(u.Output))
	if priced && cache && counts {
		next.charge(price, u)
	} else {
		next.Unpriced = true
	}
	return b.postUsage(id, call, u, next)
}

func uncachedTokens(input, cached, output int64) int64 {
	return max(0, input-max(0, cached)) + output
}

func (b *budget) limited() bool { return b.policy.Tokens > 0 || b.costLimit() > 0 }

func (b *budget) unknown(next meter) error {
	next.Missing++
	if err := b.db.UnknownUsage(b.id, next); err != nil {
		return err
	}
	b.meter = next
	b.reason = "usage_unknown"
	return errLimit
}

func (b *budget) postUsage(id string, call invocation, u codex.Usage, next meter) error {
	// Keep the receipt on the outstanding call until the usage insert and
	// its removal commit together. A failed insert can be replayed locally.
	if call.Receipt == nil {
		pending := b.clone()
		call.Receipt = &u
		pending.Calls[id] = call
		if err := b.persist(pending); err != nil {
			return err
		}
	}
	if err := b.db.Usage(b.id, call.Round, call.Piece, call.Role, call.Session, call.Provider, call.Model, call.Account, u, next); err != nil {
		return err
	}
	b.meter = next
	return b.check()
}

func (b *meter) charge(p config.Price, u codex.Usage) {
	total, _ := new(big.Rat).SetString(b.Cost)
	for i, n := range []int{u.Input - u.CachedInput - u.CacheWrite, u.CachedInput, u.CacheWrite, u.Output} {
		rate, _ := config.Micros([]string{p.Input, p.Cached, p.Write, p.Output}[i])
		total.Add(total, new(big.Rat).Mul(big.NewRat(int64(n), 1000000), big.NewRat(rate, 1000000)))
	}
	b.Cost = total.FloatString(12)
}

func (b *budget) recover(ctx context.Context, opts Options) error {
	if b.Missing > 0 && b.limited() {
		b.reason = "usage_unknown"
		return errLimit
	}
	for id, call := range b.Calls {
		if err := b.recoverCall(ctx, opts, id, call); err != nil && !errors.Is(err, errLimit) {
			b.reason = "usage_pending"
			return err
		}
		if b.reason == "usage_unknown" {
			return errLimit
		}
	}
	return nil
}

func (b *budget) recoverCall(ctx context.Context, opts Options, id string, call invocation) error {
	if call.Receipt != nil {
		return b.record(id, &codex.Response{Usage: *call.Receipt}, true)
	}
	if call.ResponseID == "" {
		next := b.clone()
		delete(next.Calls, id)
		if b.limited() {
			return b.unknown(next)
		}
		next.Missing++
		next.Unpriced = true
		return b.persist(next)
	}
	if err := opts.configure(); err != nil {
		return err
	}
	u, found, err := opts.roles.LookupUsage(ctx, call.Destination, call.ResponseID)
	if err != nil {
		return err
	}
	if !found {
		next := b.clone()
		delete(next.Calls, id)
		return b.unknown(next)
	}
	return b.record(id, &codex.Response{Usage: u}, true)
}
func (m *meter) interrupt() {
	if !m.Started.IsZero() {
		m.Elapsed += max(0, time.Since(m.Started))
		m.Estimated = true
		m.Started = time.Time{}
	}
}

func (b *budget) open(ctx context.Context, opts Options, prev *store.TaskRun) error {
	var task Task
	if err := task.restoreSpec(prev.Spec); err != nil {
		return err
	}
	b.policy, b.prices = task.policy, task.prices
	if err := json.Unmarshal(prev.Meter, &b.meter); err != nil {
		return err
	}
	b.interrupt()
	if b.Calls == nil {
		b.Calls = map[string]invocation{}
	}
	if err := b.meter.recount(b.db, b.id, b.prices); err != nil {
		return err
	}
	b.start = time.Now()
	b.Started = b.start.UTC()
	if err := b.db.SaveMeter(b.id, b.meter); err != nil {
		return err
	}
	if prev.Pending {
		// Resolve an interrupted publication before allowing further work.
		if prev.EndReason == "usage_unknown" {
			b.reason = "usage_unknown"
		} else if len(b.Calls) > 0 {
			b.reason = "usage_pending"
		}
		return nil
	}
	if err := b.recover(ctx, opts); err != nil {
		return err
	}
	if prev.Landed {
		return nil
	}
	if err := b.check(); err != nil {
		return err
	}
	if b.policy.Seconds > 0 {
		b.timer = time.AfterFunc(time.Duration(b.policy.Seconds)*time.Second-b.elapsed(), func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.halt(b.check())
		})
	}
	return nil
}
func (b *budget) close(result *Result) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer != nil {
		b.timer.Stop()
	}
	b.Elapsed = b.elapsed()
	b.start = time.Time{}
	b.Started = time.Time{}
	b.check()
	if b.reason == "usage_unknown" {
		b.Calls = nil
	}
	if b.reason != "usage_unknown" && len(b.Calls) > 0 {
		b.reason = "usage_pending"
	}
	if b.reason == "usage_unknown" || b.reason == "usage_pending" || b.reason != "" && result.Reason != "passed" {
		result.Reason = b.reason
		result.Detail = fmt.Sprintf("%s · 캐시 제외 토큰 %d개 · 환산 %s달러 · 누적 %.3f초 · 미확인 %d건", b.explanation(), b.Tokens, b.Cost, b.Elapsed.Seconds(), b.Missing+len(b.Calls))
	}
	result.Meter = b.meter
	return errors.Join(b.failure, b.db.SaveMeter(b.id, b.meter))
}

var ErrLimitInput = lang.Errorf("잘못된 상한 설정")

func ChangeLimits(db *store.Store, home, id string, raw json.RawMessage) (err error) {
	release, err := db.StartTask(id)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	state, err := db.TaskRun(id)
	if err != nil {
		return err
	}
	if state == nil || state.Pending {
		return lang.Errorf("이 Task의 상한을 변경할 수 없습니다")
	}
	if err = state.Finished(id); err != nil {
		return err
	}
	var task Task
	if err = task.restoreSpec(state.Spec); err != nil {
		return err
	}
	return updateLimits(db, home, id, task, raw, state)
}
func updateLimits(db *store.Store, home, id string, task Task, raw json.RawMessage, state *store.TaskRun) (err error) {
	old := task.policy
	if err = task.SetControls(raw); err != nil {
		return fmt.Errorf("%w: %v", ErrLimitInput, err)
	}
	if old.Landing != task.policy.Landing || old.Conflict != task.policy.Conflict {
		return lang.Errorf("%w: 반영 정책은 등록할 때만 변경할 수 있습니다", ErrLimitInput)
	}
	var m meter
	if err = json.Unmarshal(state.Meter, &m); err != nil {
		return err
	}
	cost, _ := config.Micros(task.policy.Cost)
	oldCost, _ := config.Micros(old.Cost)
	if len(m.Calls) > 0 && cost == 0 && (task.policy.Tokens == 0 || oldCost > 0) {
		return lang.Errorf("사용량 확인 전에는 상한을 해제할 수 없습니다")
	}

	_, prices, err := config.TaskSettings(home)
	if err != nil {
		return err
	}
	for k, v := range prices {
		if _, ok := task.prices[k]; !ok {
			task.prices[k] = v
		}
	}
	return saveLimits(db, id, task, m, cost)
}
func saveLimits(db *store.Store, id string, task Task, m meter, cost int64) error {
	if err := m.recount(db, id, task.prices); err != nil {
		return err
	}
	if cost > 0 && m.Unpriced {
		return lang.Errorf("이전 사용량 또는 단가를 확인할 수 없어 비용 상한을 적용할 수 없습니다")
	}
	if task.policy.Tokens > 0 && m.Missing > 0 {
		return lang.Errorf("이전 사용량을 확인할 수 없어 토큰 상한을 적용할 수 없습니다")
	}
	m.Limits = nil
	return db.ChangeLimits(id, task.StoredSpec(), m, string(task.Controls))
}

// Chat Completions, Gemini and OpenAI do not request separate cache creation. A missing
// hit count is priceable only when a hit and a fresh input cost the same.
func validCounts(u codex.Usage, provider string, p config.Price) (bool, bool) {
	counts := u.Known.Input && u.Known.Output && u.Input >= 0 && u.Output >= 0
	if provider == "google" || provider == "typesafe" {
		return counts, true
	}
	read := u.Known.CachedInput
	if !read && p.Input != "" {
		input, _ := config.Micros(p.Input)
		hit, _ := config.Micros(p.Cached)
		read = input == hit
	}
	writes := u.Known.CacheWrite || implicitCacheWrites(provider)
	return counts, read && writes && u.CachedInput >= 0 && u.CacheWrite >= 0 && u.CachedInput <= u.Input-u.CacheWrite
}

func (b *budget) explanation() string {
	switch b.reason {
	case "usage_unknown":
		return "제공자 응답에 사용량이 없거나 호출과 연결할 수 없어 종료했습니다"
	case "usage_pending":
		return "제공자 사용량 확인 대기 중입니다. 다시 실행하면 확인합니다"
	case "price_missing":
		return b.problem
	}
	var labels []string
	for _, limit := range b.Limits {
		labels = append(labels, map[string]string{"token_limit": "토큰", "cost_limit": "비용", "time_limit": "실행 시간"}[limit])
	}
	return strings.Join(labels, ", ") + " 상한에 도달했습니다. 누계보다 높게 설정한 뒤 재개하세요"
}

func recordInterruption(db *store.Store, id string, state *store.TaskRun) error {
	var m meter
	if err := json.Unmarshal(state.Meter, &m); err != nil {
		return err
	}
	if m.Started.IsZero() {
		return nil
	}
	m.interrupt()
	if err := db.SaveMeter(id, m); err != nil {
		return err
	}
	return db.Decision(id, store.Decision{Kind: "decision", Actor: "harness", Situation: "비정상 종료", Choice: "실행 시간 추정", Reason: "중단을 발견한 시각까지 포함하여 실제보다 길 수 있습니다", RecordedAt: time.Now().UTC().Format(time.RFC3339Nano)})
}

// The usage ledger is authoritative across restarts and rate supplements.
func (m *meter) recount(db *store.Store, id string, prices config.Prices) error {
	rows, err := db.TaskUsage(id)
	if err != nil {
		return err
	}
	m.Tokens, m.Cost, m.Unpriced = 0, "0", m.Missing > 0
	for _, row := range rows {
		v := row.Usage
		m.Tokens += uncachedTokens(v.Input, v.CachedInput, v.Output)
		u := codex.Usage{Input: int(v.Input), Output: int(v.Output), CachedInput: int(v.CachedInput), CacheWrite: int(v.CacheWrite)}
		u.Known.CachedInput = v.CacheUnknown == 0
		u.Known.CacheWrite = v.CacheWriteUnknown == 0
		rate, ok := prices[row.Provider+"/"+row.Key]
		_, cache := validCounts(u, row.Provider, rate)
		if !ok || !cache {
			m.Unpriced = true
			continue
		}
		m.charge(rate, u)
	}
	return nil
}

func (b *budget) unreported(id string, call invocation, resp *codex.Response, lookup bool, next meter) error {
	if !lookup && resp.ResponseID != "" && call.Provider == "openai" {
		call.ResponseID = resp.ResponseID
		next.Calls[id] = call
		if err := b.persist(next); err != nil {
			return err
		}
		if b.reason != "usage_unknown" {
			b.reason = "usage_pending"
		}
		return errLimit
	}
	return b.unknown(next)
}

// Compatible APIs use the same accounting as their native protocols. The
// Messages decoder already requires cache creation counts for known input.
func implicitCacheWrites(provider string) bool {
	switch provider {
	case "openai", "hive", "vertex", "gemini":
		return true
	}
	return strings.HasPrefix(provider, "custom:")
}

func pricedProtocol(provider string) bool {
	_, known := codex.ProviderByID(provider)
	return known || strings.HasPrefix(provider, "custom:")
}
