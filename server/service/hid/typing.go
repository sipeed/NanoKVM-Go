package hid

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"

	"NanoKVM-Server/proto"
)

// ErrTypingStopped is the cancel cause when the user stops typing. MCP clients see it.
var ErrTypingStopped = errors.New("the user pressed Stop before all text was typed; do not send it again without asking")

type typingJob struct {
	id     string
	cancel context.CancelCauseFunc
}

// The page sends a paste and its stop as separate requests, so the stop can arrive
// first. Remember its id for this long.
const (
	earlyStopLifetime = time.Minute
	maxEarlyStops     = 100
)

var typing = struct {
	sync.Mutex
	jobs       map[*typingJob]struct{}
	earlyStops map[string]time.Time
}{jobs: make(map[*typingJob]struct{}), earlyStops: make(map[string]time.Time)}

// TypingContext returns a context that ends when the user stops typing. Call it
// before waiting for the keyboard, so that queued text is stopped as well. The
// optional id lets StopTyping stop only this text.
func TypingContext(parent context.Context, id string) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	job := &typingJob{id: id, cancel: cancel}
	typing.Lock()
	defer typing.Unlock()
	typing.jobs[job] = struct{}{}
	if at, stopped := typing.earlyStops[id]; stopped {
		delete(typing.earlyStops, id)
		if time.Since(at) <= earlyStopLifetime {
			cancel(ErrTypingStopped)
		}
	}

	return ctx, func() {
		cancel(nil)
		typing.Lock()
		defer typing.Unlock()
		delete(typing.jobs, job)
	}
}

// TypingLock is a mutex whose waiters can give up. The zero value is unlocked.
type TypingLock struct {
	once sync.Once
	held chan struct{}
}

func (l *TypingLock) Lock() { l.LockContext(context.Background()) }

func (l *TypingLock) Unlock() { <-l.held }

// LockContext returns false without the lock if ctx ends first.
func (l *TypingLock) LockContext(ctx context.Context) bool {
	l.once.Do(func() { l.held = make(chan struct{}, 1) })
	select {
	case l.held <- struct{}{}:
		if ctx.Err() == nil {
			return true
		}
		l.Unlock()
	case <-ctx.Done():
	}
	return false
}

// keyPress is held from the down to the up of each key that is typed.
var keyPress TypingLock

// OneKeyPress runs press, which sends a key down and up, while no other paste or
// agent sends one. Otherwise, when one of them ends, the input router would press
// the key that the other one still holds again. It returns the cause without
// running press if ctx ends first.
func OneKeyPress(ctx context.Context, press func() error) error {
	if !keyPress.LockContext(ctx) {
		return context.Cause(ctx)
	}
	defer keyPress.Unlock()
	return press()
}

func validTypingID(id string) bool {
	return id != "" && len(id) <= 64 && !strings.ContainsFunc(id, func(r rune) bool { return r > unicode.MaxASCII })
}

// stopTyping stops the paste with this id, or all text if all is true. It returns
// false if it cannot remember a stop that arrived early.
func stopTyping(id string, all bool) bool {
	typing.Lock()
	defer typing.Unlock()
	found := false
	for job := range typing.jobs {
		if all || job.id == id {
			job.cancel(ErrTypingStopped)
			found = true
		}
	}
	if all || found {
		return true
	}
	for earlyID, at := range typing.earlyStops {
		if time.Since(at) > earlyStopLifetime {
			delete(typing.earlyStops, earlyID)
		}
	}
	if _, known := typing.earlyStops[id]; !known && len(typing.earlyStops) >= maxEarlyStops {
		return false
	}
	typing.earlyStops[id] = time.Now()
	return true
}

// StopTyping asks all text being typed or waiting to be typed to stop, whether
// it was pasted in the web page or sent by an agent. A key that is already being
// sent still finishes, down and up. With an id in the query, it stops only the
// paste that was sent with that id, so each paste needs its own.
func (s *Service) StopTyping(c *gin.Context) {
	var rsp proto.Response
	// Only an empty request stops all text. A mistake, such as an id in the body, must not.
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	onlyOne := c.Request.URL.RawQuery != ""
	id := query.Get("id")
	if err != nil || c.Request.ContentLength != 0 || onlyOne && (len(query) != 1 || len(query["id"]) != 1 || !validTypingID(id)) {
		rsp.ErrRsp(c, -1, "invalid arguments")
		return
	}
	if !stopTyping(id, !onlyOne) {
		rsp.ErrRsp(c, -2, "too many stops are waiting for their paste")
		return
	}
	rsp.OkRsp(c)
}
