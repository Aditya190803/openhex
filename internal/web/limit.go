package web

import (
	"net/http"
	"strings"
	"sync"
	"time"
)

// Limiter slows down guessing (passwords, two-step codes). It counts
// failures per key over a sliding window; after Free failures a key must
// wait before its next try, and the wait doubles with each further failure.
//
// Attempts are reserved before the slow check runs (Begin), so many parallel
// requests cannot all slip through before the first failure is counted.
type Limiter struct {
	// Free is how many failures a key gets before it has to wait.
	Free int
	// Window is how long a failure counts.
	Window time.Duration
	// FirstWait is the wait after the first failure past Free; it doubles
	// with each further failure, up to MaxWait.
	FirstWait, MaxWait time.Duration

	mu   sync.Mutex
	keys map[string]*limitKey
	now  func() time.Time
}

type limitKey struct {
	fails    []time.Time
	inFlight int
}

// NewLimiter returns a limiter with OpenHex's sign-in settings: 5 free
// failures in 15 minutes, then 15 s, 30 s, 1 min ... up to 15 min.
func NewLimiter() *Limiter {
	return &Limiter{Free: 5, Window: 15 * time.Minute, FirstWait: 15 * time.Second, MaxWait: 15 * time.Minute,
		keys: map[string]*limitKey{}, now: time.Now}
}

// Attempt is one reserved try. Finish it with exactly one of Fail, Success
// or Done; extra calls do nothing, so `defer a.Done()` is always safe.
type Attempt struct {
	l    *Limiter
	keys []string
	once sync.Once
}

// Begin reserves a try for every key (for example the client's address and
// the account name). It returns how long to wait when any key may not try
// now; the attempt is then nil.
func (l *Limiter) Begin(keys ...string) (*Attempt, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var wait time.Duration
	for _, k := range keys {
		if w := l.waitLocked(k, now); w > wait {
			wait = w
		}
	}
	if wait > 0 {
		return nil, wait
	}
	for _, k := range keys {
		l.entry(k).inFlight++
	}
	return &Attempt{l: l, keys: keys}, 0
}

func (l *Limiter) entry(k string) *limitKey {
	e := l.keys[k]
	if e == nil {
		e = &limitKey{}
		l.keys[k] = e
	}
	return e
}

// waitLocked prunes old failures and says how long key k must wait. Tries
// already in flight count as failures, so the limit holds for parallel
// requests.
func (l *Limiter) waitLocked(k string, now time.Time) time.Duration {
	e := l.keys[k]
	if e == nil {
		return 0
	}
	recent := e.fails[:0]
	for _, t := range e.fails {
		if now.Sub(t) < l.Window {
			recent = append(recent, t)
		}
	}
	e.fails = recent
	if len(recent) == 0 && e.inFlight == 0 {
		delete(l.keys, k)
		return 0
	}
	n := len(recent) + e.inFlight
	if n < l.Free {
		return 0
	}
	if e.inFlight > 0 {
		// Past the free tries, one at a time.
		return time.Second
	}
	if len(recent) < l.Free {
		return 0
	}
	d := l.FirstWait
	for i := l.Free; i < len(recent) && d < l.MaxWait; i++ {
		d *= 2
	}
	if d > l.MaxWait {
		d = l.MaxWait
	}
	if left := d - now.Sub(recent[len(recent)-1]); left > 0 {
		return left
	}
	return 0
}

// Fail counts a failure on every key.
func (a *Attempt) Fail() {
	if a == nil {
		return
	}
	a.once.Do(func() {
		a.l.mu.Lock()
		defer a.l.mu.Unlock()
		now := a.l.now()
		for _, k := range a.keys {
			e := a.l.entry(k)
			e.inFlight--
			e.fails = append(e.fails, now)
		}
	})
}

// Success clears the failures of every key. Call it only when the whole
// check passed (for a two-step sign-in: after the code, not the password).
func (a *Attempt) Success() {
	if a == nil {
		return
	}
	a.once.Do(func() {
		a.l.mu.Lock()
		defer a.l.mu.Unlock()
		for _, k := range a.keys {
			delete(a.l.keys, k)
		}
	})
}

// Done ends the attempt without counting it either way.
func (a *Attempt) Done() {
	if a == nil {
		return
	}
	a.once.Do(func() {
		a.l.mu.Lock()
		defer a.l.mu.Unlock()
		for _, k := range a.keys {
			if e := a.l.keys[k]; e != nil {
				e.inFlight--
			}
		}
	})
}

// prune drops keys with nothing left to remember.
func (l *Limiter) prune() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k := range l.keys {
		l.waitLocked(k, now)
	}
}

// sharedLimiter backs RateLimit for every handler.
var sharedLimiter = NewLimiter()

// RateLimit guards a handler that checks a secret (for example the current
// password before a change). It keys on the scope plus the client's address
// and plus the signed-in account, and returns an HTTP 429 error when either
// has failed too often:
//
//	a, err := web.RateLimit(c, "password")
//	if err != nil {
//		return nil, err
//	}
//	defer a.Done()
//	if wrong {
//		a.Fail()
//		return nil, web.Fail(400, "...")
//	}
//	a.Success()
func RateLimit(c *Ctx, scope string) (*Attempt, error) {
	keys := []string{scope + "|ip|" + c.ip}
	if c.User != "" {
		keys = append(keys, scope+"|user|"+c.server+"/"+strings.ToLower(c.User))
	}
	a, wait := sharedLimiter.Begin(keys...)
	if a == nil {
		return nil, Fail(http.StatusTooManyRequests, tooMany(wait))
	}
	return a, nil
}

func tooMany(wait time.Duration) string {
	if wait < time.Second {
		wait = time.Second
	}
	return "Too many tries. Wait " + wait.Round(time.Second).String() + " and try again."
}
