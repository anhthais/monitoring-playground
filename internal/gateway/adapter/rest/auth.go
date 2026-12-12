package rest

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	paymentv1 "paylens/gen/paylens/payment/v1"
	"paylens/internal/platform/apierr"
	"paylens/internal/platform/authjwt"
	"paylens/internal/platform/sign"
)

const userIDKey = "user_id"

// appKeys caches merchant apps so MAC checks don't call payment-svc on
// every request. Unknown app ids are not cached.
type appKeys struct {
	client paymentv1.PaymentServiceClient
	ttl    time.Duration
	mu     sync.Mutex
	cache  map[string]cachedApp
}

type cachedApp struct {
	app     *paymentv1.App
	expires time.Time
}

func newAppKeys(client paymentv1.PaymentServiceClient, ttl time.Duration) *appKeys {
	return &appKeys{client: client, ttl: ttl, cache: map[string]cachedApp{}}
}

func (k *appKeys) get(ctx context.Context, appID string) (*paymentv1.App, error) {
	k.mu.Lock()
	c, ok := k.cache[appID]
	k.mu.Unlock()
	if ok && time.Now().Before(c.expires) {
		return c.app, nil
	}
	resp, err := k.client.GetApp(ctx, &paymentv1.GetAppRequest{AppId: appID})
	if err != nil {
		return nil, err
	}
	k.mu.Lock()
	k.cache[appID] = cachedApp{app: resp.GetApp(), expires: time.Now().Add(k.ttl)}
	k.mu.Unlock()
	return resp.GetApp(), nil
}

// verifyMAC writes the error response itself and returns false on failure.
func (h *handler) verifyMAC(c *gin.Context, appID, mac string, fields []string) bool {
	app, err := h.keys.get(c.Request.Context(), appID)
	if err != nil {
		if apierr.ReasonOf(err) == apierr.AppNotFound {
			// Never label with an arbitrary client-supplied id.
			h.metrics.MACFailed("unknown")
		}
		writeError(c, err)
		return false
	}
	if !sign.Verify(app.GetKey1(), mac, fields...) {
		h.metrics.MACFailed(appID)
		writeOutcome(c, outcomeInvalidMAC)
		return false
	}
	return true
}

// requireUser verifies the bearer token locally and stores the user id.
func (h *handler) requireUser(c *gin.Context) {
	token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	userID, err := h.verifier.Verify(token)
	if err != nil {
		reason := authjwt.ReasonInvalid
		var ve *authjwt.VerifyError
		if errors.As(err, &ve) {
			reason = ve.Reason
		}
		h.metrics.JWTFailed(reason)
		writeOutcome(c, outcomeUnauthenticated)
		c.Abort()
		return
	}
	c.Set(userIDKey, userID)
	c.Next()
}
