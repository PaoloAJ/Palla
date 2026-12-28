// Package httpapi wires Palla's HTTP routes.
package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"

	"palla/internal/account"
	"palla/internal/auth"
	"palla/internal/clientpage"
	"palla/internal/db"
	"palla/internal/gallery"
	"palla/internal/google"
)

// Deps holds everything the HTTP layer needs.
type Deps struct {
	Q         *db.Queries
	Sessions  *auth.Sessions
	SignIn    *google.SignIn
	Web       fs.FS
	Galleries *gallery.Service
	Accounts  *account.Service
	Client    *clientpage.Pages
	// GalleryCookies is required whenever Client is set.
	GalleryCookies *auth.GalleryCookies
	// PublicURL is the site's address; writes must come from its origin.
	PublicURL *url.URL

	// limitClock drives the rate limiters; nil means time.Now.
	limitClock func() time.Time
}

// New returns the root handler.
func New(d Deps) http.Handler {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	engine.Use(recoverJSON())
	engine.Use(securityHeaders(d.PublicURL != nil && d.PublicURL.Scheme == "https"))
	engine.Use(httpsOnly(d.PublicURL))
	engine.Use(originCheck(d.PublicURL, isUnlock, d.refuseOrigin))
	engine.HandleMethodNotAllowed = true

	healthz := func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
	engine.GET("/healthz", healthz)
	engine.HEAD("/healthz", healthz) // uptime monitors often probe with HEAD

	// Rate limits are per client IP key (favorites: per visitor). They run
	// before the session lookup and the handler.
	now := d.limitClock
	if now == nil {
		now = time.Now
	}
	limit := func(every time.Duration, burst int) *keyedLimiter {
		return &keyedLimiter{every: every, burst: burst, idle: limitIdle, now: now}
	}

	// Photographer sign-in. The handlers are plain net/http functions, so the
	// google package doesn't depend on Gin.
	authGroup := engine.Group("/auth")
	authGroup.POST("/logout", d.logout)
	if d.SignIn != nil {
		// Separate buckets, so a sign-in (start, then callback) costs one
		// token from each.
		authGroup.GET("/google", rateLimit(limit(signInEvery, signInBurst), d.refuseTooMany), gin.WrapF(d.SignIn.Start))
		authGroup.GET("/google/callback", rateLimit(limit(signInEvery, signInBurst), d.refuseTooMany), gin.WrapF(d.SignIn.Callback))
	}

	// Everything under /api needs a signed-in photographer.
	api := engine.Group("/api", requireUser(d.Sessions))
	api.GET("/me", d.me)
	api.DELETE("/me", d.deleteAccount)
	api.GET("/galleries", d.listGalleries)
	api.POST("/galleries", d.createGallery)
	api.GET("/galleries/:id", d.getGallery)
	api.PATCH("/galleries/:id", d.patchGallery)
	api.DELETE("/galleries/:id", d.deleteGallery)
	api.POST("/galleries/:id/link", d.newGalleryLink)
	api.GET("/galleries/:id/favorites", d.galleryFavorites)
	api.POST("/galleries/:id/favorites/seen", d.markPicksSeen)
	api.POST("/galleries/:id/photos", d.registerPhoto)
	api.PUT("/photos/:id/sizes/:size", d.putSize)
	api.POST("/photos/:id/complete", d.completePhoto)
	api.DELETE("/photos/:id", d.deletePhoto)
	api.POST("/photos/:id/recheck", d.recheckPhoto)

	// Web-sized copies sit outside /api so <img> tags can use them. Owners see
	// their own ready photos; anyone else, including a request with an invalid
	// session, goes through the gallery visitor check. Every refusal is the
	// same 404.
	engine.GET("/img/:photoId/:size", optionalUser(d.Sessions), d.serveImg)

	// The landing page, the privacy policy and the client gallery pages,
	// rendered on the server. The owner's session lets
	// them past their own gallery's password.
	if d.Client != nil {
		home := func(c *gin.Context) {
			_, signedIn := userFrom(c)
			d.Client.Home(c.Writer, c.Request, signedIn)
		}
		engine.GET("/", optionalUser(d.Sessions), home)
		engine.HEAD("/", optionalUser(d.Sessions), home)
		engine.GET("/privacy", gin.WrapF(d.Client.Privacy))
		engine.HEAD("/privacy", gin.WrapF(d.Client.Privacy))
		viewer := optionalUser(d.Sessions)
		client := engine.Group("/g/:slug")
		client.GET("", viewer, d.galleryPage)
		client.HEAD("", viewer, d.galleryPage)
		client.POST("/unlock", viewer, d.unlock(newUnlockLimiter(now)))
		client.GET("/unlock", viewer, d.unlockGet)
		client.HEAD("/unlock", viewer, d.unlockGet)
		// JSON endpoints for the gallery page's script. Joins are keyed by
		// IP. Favorites are keyed by visitor, so guests sharing a venue's IP
		// don't share a bucket, and then capped per IP, so minting visitors
		// doesn't multiply the limit. The visitor check runs first: a toggle
		// it refuses costs the IP nothing.
		client.POST("/visitor", rateLimit(limit(joinEvery, joinBurst), refuseJSON), viewer, d.joinGallery)
		perVisitor := rateLimitBy(limit(favoriteEvery, favoriteBurst), d.visitorKey, refuseJSON)
		perIP := rateLimit(limit(favoriteIPEvery, favoriteIPBurst), refuseJSON)
		client.PUT("/favorites/:photoId", perVisitor, perIP, viewer, d.setFavorite(true))
		client.DELETE("/favorites/:photoId", perVisitor, perIP, viewer, d.setFavorite(false))
	}

	// Original files. Pages a browser navigates to, so refusals are HTML.
	if d.Client != nil {
		viewer := optionalUser(d.Sessions)
		dl := engine.Group("/dl")
		dl.GET("/photo/:photoId", rateLimit(limit(photoDLEvery, photoDLBurst), d.refuseTooMany), viewer, d.downloadPhoto)
		// The gate comes first, so a zip refused for being a third at once
		// costs no token.
		dl.GET("/gallery/:file", zipLimit(&zipGate{max: zipsAtOnce}, d.refuseTooMany),
			rateLimit(limit(zipEvery, zipBurst), d.refuseTooMany), viewer, d.downloadGallery)
		// A HEAD would fetch from Drive for nothing.
		dl.HEAD("/photo/:photoId", d.dlOnlyGet)
		dl.HEAD("/gallery/:file", d.dlOnlyGet)
	}

	engine.NoMethod(func(c *gin.Context) {
		if d.Client != nil && underPrefix(c.Request.URL.Path, "/dl/") {
			d.dlOnlyGet(c)
			return
		}
		abortJSON(c, http.StatusMethodNotAllowed, "method_not_allowed")
	})
	engine.NoRoute(spa(d.Web, d.Client))
	return engine
}

type meResponse struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
	// Storage is the disk space of their web copies.
	Storage *storageJSON `json:"storage,omitempty"`
}

type storageJSON struct {
	Used int64 `json:"used"`
	// Limit is 0 when there is none.
	Limit int64 `json:"limit"`
	// Galleries that take any, largest first.
	Galleries []galleryStorageJSON `json:"galleries"`
}

type galleryStorageJSON struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Used  int64  `json:"used"`
}

func (d Deps) me(c *gin.Context) {
	u, err := d.Q.GetUser(c.Request.Context(), currentUser(c))
	if err != nil {
		slog.Error("get user", "err", err)
		abortJSON(c, http.StatusInternalServerError, "internal")
		return
	}
	me := meResponse{ID: u.ID.String(), Email: u.Email, Name: u.Name}
	if d.Galleries != nil {
		st, err := d.Galleries.Storage(c.Request.Context(), u.ID)
		if err != nil {
			slog.Error("storage used", "err", err)
			abortJSON(c, http.StatusInternalServerError, "internal")
			return
		}
		rows, err := d.Galleries.StorageByGallery(c.Request.Context(), u.ID)
		if err != nil {
			slog.Error("storage by gallery", "err", err)
			abortJSON(c, http.StatusInternalServerError, "internal")
			return
		}
		me.Storage = &storageJSON{Used: st.Used, Limit: st.Limit, Galleries: make([]galleryStorageJSON, len(rows))}
		for i, g := range rows {
			me.Storage.Galleries[i] = galleryStorageJSON{ID: g.ID.String(), Title: g.Title, Used: g.Used}
		}
	}
	c.JSON(http.StatusOK, me)
}

func (d Deps) logout(c *gin.Context) {
	if err := d.Sessions.End(c.Request.Context(), c.Writer, c.Request); err != nil {
		slog.Error("end session", "err", err)
		abortJSON(c, http.StatusInternalServerError, "internal")
		return
	}
	c.Status(http.StatusNoContent)
}

const tooManyRequests = "Too many requests. Try again in a minute."

// refuseTooMany answers a rate-limited page request (/dl, /auth).
func (d Deps) refuseTooMany(c *gin.Context, retryAfter time.Duration) {
	setRetryAfter(c, retryAfter)
	if d.Client == nil {
		c.String(http.StatusTooManyRequests, tooManyRequests)
		return
	}
	d.Client.Message(c.Writer, c.Request, http.StatusTooManyRequests, "", "Slow down", tooManyRequests)
}

// refuseJSON answers a rate-limited JSON request.
func refuseJSON(c *gin.Context, retryAfter time.Duration) {
	setRetryAfter(c, retryAfter)
	abortJSON(c, http.StatusTooManyRequests, "rate_limited")
}

func isUnlock(c *gin.Context) bool { return c.FullPath() == "/g/:slug/unlock" }

// refuseOrigin answers a cross-site unlock POST with a page.
func (d Deps) refuseOrigin(c *gin.Context) {
	if d.Client == nil {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "bad_origin"})
		return
	}
	d.Client.Message(c.Writer, c.Request, http.StatusForbidden, c.Param("slug"), "Request refused", "This request came from another site.")
}
