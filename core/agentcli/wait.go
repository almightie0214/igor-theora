package agentcli

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

// agy 1.6.7 closes MCP calls at three minutes even after the SSE response starts.
const agyReplyLimit = 170 * time.Second
const waitTool = "wait_result"

func waitSpec() codex.ToolSpec {
	return codex.ToolSpec{Name: waitTool, Description: lang.Say("아직 실행 중인 Theora 도구의 결과를 받습니다. 안내받은 번호를 그대로 쓰세요."), Parameters: json.RawMessage(`{"type":"object","properties":{"id":{"type":"integer","minimum":1}},"required":["id"],"additionalProperties":false}`)}
}

// A hostCall belongs to the prompt, not to any one of the HTTP requests waiting for it.
type hostCall struct {
	id     int
	cancel context.CancelFunc
	done   <-chan struct{}
	result ToolResult
}

func (j *hostCall) notice() ToolResult {
	return ToolResult{Text: lang.Say("아직 실행 중이며 결과가 없습니다. 원래 도구를 다시 실행하지 말고 바로 theora MCP의 wait_result를 {\"id\":%d}로 호출해 결과를 받으세요.", j.id)}
}

func (h *host) endCalls() {
	h.mu.Lock()
	h.cancel()
	h.mu.Unlock()
	h.jobs.Wait()
}

func (h *host) execute(ctx context.Context, name, args string) ToolResult {
	result, err := h.invoke(ctx, name, args)
	if err != nil {
		return ToolResult{Failed: true, Text: "error: " + lang.Say("도구 실행 중단")}
	}
	return result
}

// Native permission cards and host tools share one session. Schedule both in order, never
// holding the callback lock across a card or tool, including while the next request queues.
func (h *host) enqueue(run func()) <-chan struct{} {
	previous, done := h.last, make(chan struct{})
	h.last = done
	h.jobs.Go(func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		run()
	})
	return done
}

// A wait claims its number exclusively. Reply timers include time in the queue.
func (h *host) acquire(name, args string) *hostCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.life.Err() != nil {
		return nil
	}
	if name == waitTool {
		var p struct{ ID int }
		if json.Unmarshal([]byte(args), &p) != nil {
			return nil
		}
		j := h.waiting[p.ID]
		delete(h.waiting, p.ID)
		return j
	}
	h.next++
	ctx, cancel := context.WithCancel(h.life)
	j := &hostCall{id: h.next, cancel: cancel}
	j.done = h.enqueue(func() {
		defer cancel()
		j.result = h.execute(ctx, name, args)
	})
	return j
}

func (h *host) call(ctx context.Context, name, args string) any {
	if h.cancel == nil {
		return h.execute(ctx, name, args).mcp()
	}
	timer := time.NewTimer(agyReplyLimit)
	defer timer.Stop()
	j := h.acquire(name, args)
	if j == nil {
		return ToolResult{Failed: true, Text: lang.Say("알 수 없거나 이미 사용한 대기 번호입니다.")}.mcp()
	}
	select {
	case <-j.done:
		return j.result.mcp()
	case <-timer.C:
		if ctx.Err() == nil {
			h.mu.Lock()
			h.waiting[j.id] = j
			h.mu.Unlock()
			return j
		}
	case <-ctx.Done():
	case <-h.life.Done():
	}
	j.cancel()
	return ToolResult{Failed: true, Text: lang.Say("도구 실행 중단")}.mcp()
}

// Keep draining stdout while a tool owns the session. Only callbacks that touch the transcript wait;
// pending calls and host approvals (including wait_result) are processed immediately.
func (c *client) publish(f func() error) error {
	if !c.invoking {
		return f()
	}
	c.afterInvoke = append(c.afterInvoke, f)
	return nil
}

func (c *client) sequenceStream() {
	if stream := c.turn.Request.Stream; stream != nil {
		c.turn.Request.Stream = func(delta codex.StreamEvent) {
			_ = c.publish(func() error { stream(delta); return nil })
		}
	}
}

// release lends the session to a queued job and returns how to take it back.
func (c *client) release() func() {
	c.invoking = true
	c.callbacks.Unlock()
	return func() {
		c.callbacks.Lock()
		c.invoking = false
		for _, f := range c.afterInvoke {
			if err := f(); err != nil {
				c.deliveryErr = errors.Join(c.deliveryErr, err)
			}
		}
		c.afterInvoke = nil
	}
}

// A native permission request can also outlive the prompt (for example, when another
// parallel call is rejected). The reply and its card both belong to this prompt.
func (c *client) queuePermission(id json.RawMessage, p params, call ToolCall) {
	h := c.agyHost
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.life.Err() != nil {
		return
	}
	h.enqueue(func() {
		c.callbacks.Lock()
		defer c.callbacks.Unlock()
		if !c.active || h.life.Err() != nil {
			return
		}
		allow, err := c.ask(true, call)
		if !c.active || h.life.Err() != nil {
			return
		}
		sent := c.send(object{"id": id, "result": p.permissionOutcome(allow)})
		c.deliveryErr = errors.Join(c.deliveryErr, err, sent)
	})
}
