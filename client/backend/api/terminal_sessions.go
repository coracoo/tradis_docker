package api

import (
	"context"
	"errors"
	"sync"
	"time"
)

var (
	errTerminalSessionInvalid = errors.New("terminal session is expired or revoked")
	errTerminalSessionLimit   = errors.New("terminal session limit reached")
	clientTerminalSessions    = newTerminalSessionRegistry(32, 8)
)

type terminalSessionRegistration struct {
	userID, version int
	cancel          context.CancelFunc
}

// Terminal leases are separate from short Docker API clients. Canceled leases
// retain their quota until the handler releases its network resources.
// All files in this module are shared by Full and Community.
type terminalSessionRegistry struct {
	mu                   sync.Mutex
	nextID               uint64
	sessions             map[uint64]terminalSessionRegistration
	minimumVersions      map[int]int
	maxTotal, maxPerUser int
}

func newTerminalSessionRegistry(total, perUser int) *terminalSessionRegistry {
	return &terminalSessionRegistry{sessions: make(map[uint64]terminalSessionRegistration), minimumVersions: make(map[int]int), maxTotal: total, maxPerUser: perUser}
}

func (r *terminalSessionRegistry) register(parent context.Context, userID, version int, expiresAt time.Time) (context.Context, context.CancelFunc, func(), error) {
	if err := parent.Err(); err != nil {
		return nil, nil, nil, err
	}
	if userID <= 0 || version <= 0 || !expiresAt.After(time.Now()) {
		return nil, nil, nil, errTerminalSessionInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// Remember the new generation even when no terminal was open. Otherwise a
	// handshake authenticated just before a password change could register late.
	if version < r.minimumVersions[userID] {
		return nil, nil, nil, errTerminalSessionInvalid
	}
	count := 0
	for _, session := range r.sessions {
		if session.userID == userID {
			count++
		}
	}
	if len(r.sessions) >= r.maxTotal || count >= r.maxPerUser {
		return nil, nil, nil, errTerminalSessionLimit
	}
	ctx, cancel := context.WithDeadline(parent, expiresAt)
	r.nextID++
	id := r.nextID
	r.sessions[id] = terminalSessionRegistration{userID: userID, version: version, cancel: cancel}
	var once sync.Once
	release := func() { once.Do(func() { cancel(); r.mu.Lock(); delete(r.sessions, id); r.mu.Unlock() }) }
	return ctx, cancel, release, nil
}

func (r *terminalSessionRegistry) revokeBefore(userID, version int) {
	r.mu.Lock()
	if version > r.minimumVersions[userID] {
		r.minimumVersions[userID] = version
	}
	minimum := r.minimumVersions[userID]
	cancels := make([]context.CancelFunc, 0)
	for _, session := range r.sessions {
		if session.userID == userID && session.version < minimum {
			cancels = append(cancels, session.cancel)
		}
	}
	r.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// Recheck covers credential changes outside this process (for example the
// administrator CLI). In-process password/username changes cancel immediately.
func watchTerminalSession(ctx context.Context, cancel context.CancelFunc, validate func(context.Context) error, interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		checkCtx, stop := context.WithTimeout(ctx, 3*time.Second)
		err := validate(checkCtx)
		stop()
		if err != nil {
			cancel()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
