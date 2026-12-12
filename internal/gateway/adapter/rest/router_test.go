package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	paymentv1 "paylens/gen/paylens/payment/v1"
	"paylens/internal/platform/apierr"
	"paylens/internal/platform/authjwt"
	"paylens/internal/platform/sign"
)

type fakePayment struct {
	paymentv1.PaymentServiceClient
	payErr error
}

func (f *fakePayment) GetApp(_ context.Context, in *paymentv1.GetAppRequest, _ ...grpc.CallOption) (*paymentv1.GetAppResponse, error) {
	if in.GetAppId() != "1001" {
		return nil, apierr.New(codes.NotFound, apierr.AppNotFound, "no app")
	}
	return &paymentv1.GetAppResponse{App: &paymentv1.App{AppId: "1001", Key1: "k1-test"}}, nil
}

func (f *fakePayment) CreateOrder(_ context.Context, in *paymentv1.CreateOrderRequest, _ ...grpc.CallOption) (*paymentv1.CreateOrderResponse, error) {
	return &paymentv1.CreateOrderResponse{Order: &paymentv1.Order{
		OrderToken: "tok-1", AppId: in.GetAppId(), AppTransId: in.GetAppTransId(), Amount: in.GetAmount(),
		Status: paymentv1.OrderStatus_ORDER_STATUS_PENDING,
	}}, nil
}

func (f *fakePayment) PayOrder(_ context.Context, _ *paymentv1.PayOrderRequest, _ ...grpc.CallOption) (*paymentv1.PayOrderResponse, error) {
	if f.payErr != nil {
		return nil, f.payErr
	}
	return &paymentv1.PayOrderResponse{Order: &paymentv1.Order{OrderToken: "tok-1", Status: paymentv1.OrderStatus_ORDER_STATUS_SUCCEEDED}}, nil
}

type fakeMetrics struct {
	mu  sync.Mutex
	mac map[string]int
	jwt map[string]int
}

func (m *fakeMetrics) MACFailed(appID string)  { m.mu.Lock(); m.mac[appID]++; m.mu.Unlock() }
func (m *fakeMetrics) JWTFailed(reason string) { m.mu.Lock(); m.jwt[reason]++; m.mu.Unlock() }

type harness struct {
	engine  *gin.Engine
	metrics *fakeMetrics
	token   string
}

func newHarness(t *testing.T, fp *fakePayment) harness {
	t.Helper()
	priv, pub, err := authjwt.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	iss, _ := authjwt.NewIssuer(priv, time.Minute)
	ver, _ := authjwt.NewVerifier(pub)
	tok, _, _ := iss.Issue("user-1")

	gin.SetMode(gin.TestMode)
	e := gin.New()
	m := &fakeMetrics{mac: map[string]int{}, jwt: map[string]int{}}
	Register(e.Group(""), Deps{Payment: fp, Verifier: ver, Metrics: m, AppKeyTTL: time.Minute, RequestTimeout: time.Second})
	return harness{engine: e, metrics: m, token: tok}
}

func (h harness) do(t *testing.T, method, path string, body any, token string) (int, envelope) {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.engine.ServeHTTP(rec, req)
	var env envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return rec.Code, env
}

type envelope struct {
	ReturnCode    int            `json:"return_code"`
	SubReturnCode int            `json:"sub_return_code"`
	Data          map[string]any `json:"data"`
}

func orderBody(appID, mac string) map[string]any {
	return map[string]any{"app_id": appID, "app_trans_id": "261211_o1", "app_user": "u1",
		"amount": 30000, "description": "coffee", "mac": mac}
}

func TestCreateOrderWithValidMAC(t *testing.T) {
	h := newHarness(t, &fakePayment{})
	mac := sign.MAC("k1-test", sign.CreateOrderFields("1001", "261211_o1", "u1", 30000, "coffee")...)
	code, env := h.do(t, http.MethodPost, "/merchant/v2/orders", orderBody("1001", mac), "")
	if code != 200 || env.ReturnCode != 1 || env.Data["order_token"] != "tok-1" || env.Data["status"] != "PENDING" {
		t.Fatalf("%d %+v", code, env)
	}
}

func TestCreateOrderRejectsBadMAC(t *testing.T) {
	h := newHarness(t, &fakePayment{})
	code, env := h.do(t, http.MethodPost, "/merchant/v2/orders", orderBody("1001", "deadbeef"), "")
	if code != 400 || env.ReturnCode != 2 || env.SubReturnCode != subInvalidMAC {
		t.Fatalf("%d %+v", code, env)
	}
	if h.metrics.mac["1001"] != 1 {
		t.Fatalf("mac failures = %v", h.metrics.mac)
	}
}

func TestCreateOrderUnknownAppIsLabelledUnknown(t *testing.T) {
	h := newHarness(t, &fakePayment{})
	code, env := h.do(t, http.MethodPost, "/merchant/v2/orders", orderBody("9999", "deadbeef"), "")
	if code != 400 || env.SubReturnCode != subAppNotFound {
		t.Fatalf("%d %+v", code, env)
	}
	if h.metrics.mac["unknown"] != 1 || h.metrics.mac["9999"] != 0 {
		t.Fatalf("mac failures = %v, want only \"unknown\"", h.metrics.mac)
	}
}

func TestPayRequiresToken(t *testing.T) {
	h := newHarness(t, &fakePayment{})
	code, env := h.do(t, http.MethodPost, "/app/v1/orders/tok-1/pay", map[string]any{}, "")
	if code != 401 || env.SubReturnCode != subUnauthenticated {
		t.Fatalf("%d %+v", code, env)
	}
	if h.metrics.jwt[authjwt.ReasonMissing] != 1 {
		t.Fatalf("jwt failures = %v", h.metrics.jwt)
	}
}

func TestPayOutcomes(t *testing.T) {
	tests := []struct {
		name       string
		payErr     error
		httpStatus int
		rc, sub    int
	}{
		{"success", nil, 200, rcSuccess, subSuccess},
		{"insufficient funds is a business decline", apierr.New(codes.FailedPrecondition, apierr.InsufficientFunds, ""), 200, rcFail, subInsufficientFunds},
		{"already paid", apierr.New(codes.FailedPrecondition, apierr.OrderFinalized, ""), 409, rcFail, subOrderFinalized},
		{"payment-svc down means result unknown", status.Error(codes.Unavailable, "down"), 503, rcProcessing, subSystemError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, &fakePayment{payErr: tt.payErr})
			code, env := h.do(t, http.MethodPost, "/app/v1/orders/tok-1/pay", map[string]any{}, h.token)
			if code != tt.httpStatus || env.ReturnCode != tt.rc || env.SubReturnCode != tt.sub {
				t.Fatalf("%d %+v", code, env)
			}
		})
	}
}
