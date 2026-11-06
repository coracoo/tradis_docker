package api

import (
	"crypto/sha256"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

// Shared by Full and Community. No raw account names or credentials are kept.
type loginLimiter struct {
	mu       sync.Mutex
	ips      map[string]loginRateState
	accounts map[[32]byte]loginRateState
	global   loginRateState
	ipLimit  int
	slots    chan struct{}
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{ips: make(map[string]loginRateState), accounts: make(map[[32]byte]loginRateState), ipLimit: 20, slots: make(chan struct{}, 4)}
}

func freshLoginWindow(state loginRateState, now time.Time) loginRateState {
	if state.windowStart.IsZero() || now.Sub(state.windowStart) >= time.Minute {
		return loginRateState{windowStart: now}
	}
	return state
}

func (l *loginLimiter) allow(ip, account string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(account))))
	global, perIP, perAccount := freshLoginWindow(l.global, now), freshLoginWindow(l.ips[ip], now), freshLoginWindow(l.accounts[key], now)
	if global.count >= 120 || perIP.count >= l.ipLimit || perAccount.count >= 20 {
		return false
	}
	if len(l.ips) >= 1024 {
		for key, state := range l.ips {
			if now.Sub(state.windowStart) >= time.Minute {
				delete(l.ips, key)
			}
		}
	}
	if len(l.accounts) >= 1024 {
		for key, state := range l.accounts {
			if now.Sub(state.windowStart) >= time.Minute {
				delete(l.accounts, key)
			}
		}
	}
	if _, exists := l.ips[ip]; !exists && len(l.ips) >= 1024 {
		return false
	}
	if _, exists := l.accounts[key]; !exists && len(l.accounts) >= 1024 {
		return false
	}
	global.count++
	perIP.count++
	perAccount.count++
	l.global, l.ips[ip], l.accounts[key] = global, perIP, perAccount
	return true
}

func bindLoginRequest(c *gin.Context, req *LoginRequest) error {
	return c.ShouldBindBodyWith(req, binding.JSON)
}

func rejectLoginBudget(c *gin.Context) {
	c.Header("Retry-After", strconv.Itoa(60))
	c.Header("Cache-Control", "no-store")
	respondError(c, http.StatusTooManyRequests, "Too many login attempts, please try again later", nil)
	c.Abort()
}

func loginRateLimitMiddleware() gin.HandlerFunc { return loginRateLimitWith(newLoginLimiter()) }

func loginRateLimitWith(limiter *loginLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		controller := http.NewResponseController(c.Writer)
		_ = controller.SetReadDeadline(time.Now().Add(5 * time.Second))
		select {
		case limiter.slots <- struct{}{}:
			defer func() { <-limiter.slots }()
		default:
			// The body is unread. Do not let HTTP keep-alive cleanup wait for
			// an attacker to finish sending it after the admission rejection.
			c.Header("Connection", "close")
			rejectLoginBudget(c)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var input LoginRequest
		err := bindLoginRequest(c, &input)
		if err == nil {
			_ = controller.SetReadDeadline(time.Time{})
		} else {
			c.Header("Connection", "close")
		}
		if !limiter.allow(strings.TrimSpace(c.ClientIP()), input.Username, time.Now()) {
			rejectLoginBudget(c)
			return
		}
		if err != nil {
			status := http.StatusBadRequest
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			respondError(c, status, "Invalid request", nil)
			c.Abort()
			return
		}
		c.Next()
	}
}
