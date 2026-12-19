package httpapi

import (
	"net/http"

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
