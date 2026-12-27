package sdk

import (
	"context"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const maxAttempts = 3

// RetryPolicy controls retry delays and the number of attempts for eligible
// requests. Zero fields use the defaults. Set MaxAttempts to 1 to disable retries.
type RetryPolicy struct {
	// ShouldRetry replaces the status and transport rules. It runs only on
	// requests that are both safe to repeat and have a replayable body.
	ShouldRetry func(status int, header http.Header, err error) bool
	MaxAttempts int           // Defaults to 3 and is capped at 3.
	BaseDelay   time.Duration // Defaults to 100 ms.
	// MaxDelay caps backoff and governs how long the client can wait on a
	// Retry-After response. A longer server delay ends the call with that
	// response. Defaults to 2 seconds.
	MaxDelay time.Duration
}

func retryPolicy(input *RetryPolicy) (RetryPolicy, error) {
	var policy RetryPolicy
	if input != nil {
		policy = *input
	}
	if policy.MaxAttempts < 0 || policy.BaseDelay < 0 || policy.MaxDelay < 0 {
		return RetryPolicy{}, errors.New("retry policy values must be nonnegative")
	}
	if policy.MaxAttempts == 0 || policy.MaxAttempts > maxAttempts {
		policy.MaxAttempts = maxAttempts
	}
	if policy.BaseDelay == 0 {
		policy.BaseDelay = 100 * time.Millisecond
	}
	if policy.MaxDelay == 0 {
		policy.MaxDelay = 2 * time.Second
	}
	return policy, nil
}

func safeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}

func retryStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func retryTransportError(err error) bool {
	var netErr net.Error
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EPIPE) ||
		(errors.As(err, &netErr) && (netErr.Timeout() || netErr.Temporary()))
}

func (p RetryPolicy) delay(attempt int) time.Duration {
	limit := min(p.BaseDelay, p.MaxDelay)
	if attempt > 1 {
		limit += min(limit, p.MaxDelay-limit)
	}
	return rand.N(limit)
}

// RetryAfterDelay parses HTTP Retry-After seconds or dates relative to now.
// Invalid and past values return zero. Oversized delays saturate at the maximum duration.
func RetryAfterDelay(header string, now time.Time) time.Duration {
	header = strings.TrimSpace(header)
	if seconds, err := strconv.ParseUint(header, 10, 64); err == nil {
		if seconds > math.MaxInt64/uint64(time.Second) {
			return time.Duration(math.MaxInt64)
		}
		return time.Duration(seconds) * time.Second
	} else if errors.Is(err, strconv.ErrRange) {
		return time.Duration(math.MaxInt64)
	}
	if timestamp, err := http.ParseTime(header); err == nil {
		return max(timestamp.Sub(now), 0)
	}
	return 0
}

func waitRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p RetryPolicy) retry(status int, header http.Header, err error) bool {
	if p.ShouldRetry != nil {
		return p.ShouldRetry(status, header, err)
	}
	if err != nil {
		return retryTransportError(err)
	}
	return retryStatus(status)
}
