package httpapi

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"palla/internal/auth"
)

const userIDKey = "userID"

// requireUser rejects requests without a valid session and stores the user's ID
// on the Gin context for the handlers that follow.
func requireUser(s *auth.Sessions) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, ok := s.Lookup(c.Request)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthenticated"})
			return
		}
		c.Set(userIDKey, uid)
		c.Next()
	}
}

// optionalUser stores the user's ID when the request carries a valid session and
// carries on either way; a missing, invalid or expired cookie is not an error.
func optionalUser(s *auth.Sessions) gin.HandlerFunc {
	return func(c *gin.Context) {
		if uid, ok := s.Lookup(c.Request); ok {
			c.Set(userIDKey, uid)
		}
		c.Next()
	}
}

// userFrom returns the user stored by optionalUser or requireUser, if any.
func userFrom(c *gin.Context) (uuid.UUID, bool) {
	v, ok := c.Get(userIDKey)
	if !ok {
		return uuid.UUID{}, false
	}
	uid, ok := v.(uuid.UUID)
	return uid, ok
}

// currentUser returns the user stored by requireUser. Only call it from handlers
// mounted behind requireUser.
func currentUser(c *gin.Context) uuid.UUID {
	return c.MustGet(userIDKey).(uuid.UUID)
}

// abortJSON ends the request with {"error": code}.
func abortJSON(c *gin.Context, status int, code string) {
	c.AbortWithStatusJSON(status, gin.H{"error": code})
}

// securityHeaders sets the headers every response carries.
func securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		c.Next()
	}
}

// originOf reduces a URL to scheme://host[:port], lower-cased, with the
// scheme's default port dropped. It reports false for anything that isn't an
// http(s) origin with a host.
func originOf(u *url.URL) (string, bool) {
	if u == nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", false
	}
	port := u.Port()
	if port == "80" && scheme == "http" || port == "443" && scheme == "https" {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return scheme + "://" + host, true
}

// originCheck refuses POST, PUT, PATCH and DELETE requests that don't come
// from PUBLIC_URL's own site. page reports whether a route answers HTML; those
// refusals go through refusePage, the others are JSON bad_origin.
func originCheck(publicURL *url.URL, page func(c *gin.Context) bool, refusePage func(c *gin.Context)) gin.HandlerFunc {
	want, _ := originOf(publicURL)
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			c.Next()
			return
		}
		if originAllowed(c.Request, want) {
			c.Next()
			return
		}
		if page != nil && refusePage != nil && page(c) {
			c.Abort()
			refusePage(c)
			return
		}
		abortJSON(c, http.StatusForbidden, "bad_origin")
	}
}

func originAllowed(r *http.Request, want string) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Path != "" || u.User != nil {
			return false
		}
		got, ok := originOf(u)
		return ok && want != "" && got == want
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true
	}
	return false
}
