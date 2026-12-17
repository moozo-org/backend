package api

import (
	"errors"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"moozo/internal/api/middleware"
	"moozo/internal/api/openapi/generated"
	"moozo/moozo"
)

// Limit allows Requests per Window from one client.
type Limit struct {
	Requests int
	Window   time.Duration
}

// RateLimits are the per-client limits of the operations whose spec documents
// a 429, by operation ID; TestRateLimitsMatchSpec keeps the two in step. They
// cap the volume one client can send. Brute force against one account is
// stopped by the per-code attempt limit, and mail flooding by the
// per-address mail limit, both in internal/app/command.
var RateLimits = map[string]Limit{
	"register":               {Requests: 10, Window: time.Hour},
	"login":                  {Requests: 20, Window: 15 * time.Minute},
	"verifyEmail":            {Requests: 20, Window: 15 * time.Minute},
	"resendVerification":     {Requests: 5, Window: 15 * time.Minute},
	"forgotPassword":         {Requests: 5, Window: 15 * time.Minute},
	"resetPassword":          {Requests: 20, Window: 15 * time.Minute},
	"changePassword":         {Requests: 10, Window: 15 * time.Minute},
	"deleteMe":               {Requests: 10, Window: 15 * time.Minute},
	"requestEmailChange":     {Requests: 5, Window: 15 * time.Minute},
	"confirmEmailChange":     {Requests: 20, Window: 15 * time.Minute},
	"respondRsvp":            {Requests: 20, Window: 15 * time.Minute},
	"requestGuestAccessCode": {Requests: 5, Window: 15 * time.Minute},
	"createGuestSession":     {Requests: 20, Window: 15 * time.Minute},
}

var errRateLimited = errors.New("rate limit exceeded")

// RateLimit answers 429, with Retry-After, once a client exceeds its limit
// on an operation of limits. It runs before ogen so it can set the header,
// and finds the operation with the server's router.
func RateLimit(srv *generated.Server, limiter moozo.RateLimiter, limits map[string]Limit, clientIP func(*http.Request) string, logger *zap.Logger, production bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route, ok := srv.FindRoute(r.Method, r.URL.Path)
		limit, limited := limits[route.OperationID()]
		if !ok || !limited {
			srv.ServeHTTP(w, r)
			return
		}

		key := "ip:" + route.OperationID() + ":" + clientIP(r)
		allowed, retryAfter, err := limiter.Allow(r.Context(), key, limit.Requests, limit.Window)
		if err != nil {
			code := http.StatusInternalServerError
			middleware.LogAt(middleware.WithTrace(r.Context(), logger), code, "rate limit check failed",
				zap.String("operation_id", route.OperationID()), zap.Error(err))
			writeError(w, code, errorBody(code, err, production))
			return
		}
		if !allowed {
			code := http.StatusTooManyRequests
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retryAfter.Seconds()))))
			writeError(w, code, errorBody(code, errRateLimited, production))
			return
		}
		srv.ServeHTTP(w, r)
	})
}

// ClientIP returns the function that identifies a client for rate limiting.
// With trustedProxies at 0 it is the connection's address. Behind proxies
// that each append to X-Forwarded-For, it is the entry trustedProxies from
// the right: entries further left are whatever the client sent, so trusting
// them would let anyone pick their own IP.
//
// IPv6 clients are grouped by /64, the block a single host usually gets.
func ClientIP(trustedProxies int) func(*http.Request) string {
	return func(r *http.Request) string {
		addr := remoteHost(r.RemoteAddr)
		if trustedProxies > 0 {
			var hops []string
			for _, h := range r.Header.Values("X-Forwarded-For") {
				for part := range strings.SplitSeq(h, ",") {
					hops = append(hops, strings.TrimSpace(part))
				}
			}
			if i := len(hops) - trustedProxies; i >= 0 {
				addr = hops[i]
			}
		}

		ip, err := netip.ParseAddr(addr)
		if err != nil {
			return addr
		}
		ip = ip.Unmap()
		if ip.Is6() {
			p, _ := ip.Prefix(64)
			return p.String()
		}
		return ip.String()
	}
}

func remoteHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}
