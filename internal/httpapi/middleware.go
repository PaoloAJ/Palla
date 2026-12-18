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

// currentUser returns the user stored by requireUser. Only call it from handlers
// mounted behind requireUser.
func currentUser(c *gin.Context) uuid.UUID {
	return c.MustGet(userIDKey).(uuid.UUID)
}

// abortJSON ends the request with {"error": code}.
func abortJSON(c *gin.Context, status int, code string) {
	c.AbortWithStatusJSON(status, gin.H{"error": code})
}
