package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func TestNormalizeCountryCode(t *testing.T) {
	tests := map[string]string{
		" cn ": "CN",
		"us":   "US",
		"XX":   "",
		"T1":   "",
		"1A":   "",
		"":     "",
	}
	for input, want := range tests {
		if got := normalizeCountryCode(input); got != want {
			t.Errorf("normalizeCountryCode(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestIsFrontendPageRequest(t *testing.T) {
	tests := []struct {
		method string
		path   string
		want   bool
	}{
		{http.MethodGet, "/", true},
		{http.MethodGet, "/login", true},
		{http.MethodGet, "/console/token", true},
		{http.MethodGet, "/pricing", true},
		{http.MethodGet, "/index.html", true},
		{http.MethodHead, "/", true},
		{http.MethodPost, "/", false},
		{http.MethodGet, "/assets/app.js", false},
		{http.MethodGet, "/logo.png", false},
		{http.MethodGet, "/api/status", false},
		{http.MethodGet, "/api/user/self", false},
		{http.MethodGet, "/v1/chat/completions", false},
		{http.MethodGet, "/v1beta/models", false},
		{http.MethodGet, "/pg/chat/completions", false},
		{http.MethodGet, "/mj/task/1/fetch", false},
		{http.MethodGet, "/dashboard/billing/subscription", false},
		{http.MethodGet, "/.well-known/acme-challenge/token", false},
	}
	for _, tt := range tests {
		if got := isFrontendPageRequest(tt.method, tt.path); got != tt.want {
			t.Errorf("isFrontendPageRequest(%s, %s) = %v, want %v", tt.method, tt.path, got, tt.want)
		}
	}
}

func TestChinaIPAccessBlock(t *testing.T) {
	previous := operation_setting.ChinaIPAccessBlockEnabled
	operation_setting.ChinaIPAccessBlockEnabled = true
	t.Cleanup(func() { operation_setting.ChinaIPAccessBlockEnabled = previous })

	engine := gin.New()
	engine.GET("/api/status", func(c *gin.Context) {
		c.String(http.StatusOK, "api-ok")
	})
	engine.NoRoute(ChinaIPAccessBlock(), func(c *gin.Context) {
		c.String(http.StatusOK, "web-ok")
	})

	cases := []struct {
		name       string
		path       string
		headers    map[string]string
		remoteAddr string
		wantStatus int
		wantBody   string
	}{
		{"china country header blocks page", "/", map[string]string{"CF-IPCountry": "CN"}, "", http.StatusForbidden, ""},
		{"US country header allows page", "/login", map[string]string{"CF-IPCountry": "US"}, "", http.StatusOK, "web-ok"},
		{"unknown country falls back to IP", "/console", map[string]string{"CF-IPCountry": "XX"}, "223.5.5.5:12345", http.StatusForbidden, ""},
		{"non-china IP allows page", "/", nil, "8.8.8.8:12345", http.StatusOK, "web-ok"},
		{"api route unaffected", "/api/status", map[string]string{"CF-IPCountry": "CN"}, "223.5.5.5:12345", http.StatusOK, "api-ok"},
		{"static asset unaffected", "/assets/app.js", map[string]string{"CF-IPCountry": "CN"}, "223.5.5.5:12345", http.StatusOK, "web-ok"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.remoteAddr != "" {
				request.RemoteAddr = tc.remoteAddr
			}
			for key, value := range tc.headers {
				request.Header.Set(key, value)
			}
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d, body=%s", recorder.Code, tc.wantStatus, recorder.Body.String())
			}
			if tc.wantBody != "" && recorder.Body.String() != tc.wantBody {
				t.Fatalf("body = %q, want %q", recorder.Body.String(), tc.wantBody)
			}
		})
	}
}

func TestChinaIPAccessBlockDisabled(t *testing.T) {
	previous := operation_setting.ChinaIPAccessBlockEnabled
	operation_setting.ChinaIPAccessBlockEnabled = false
	t.Cleanup(func() { operation_setting.ChinaIPAccessBlockEnabled = previous })

	engine := gin.New()
	engine.NoRoute(ChinaIPAccessBlock(), func(c *gin.Context) {
		c.String(http.StatusOK, "web-ok")
	})
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("CF-IPCountry", "CN")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("disabled feature must allow page, status=%d", recorder.Code)
	}
}
