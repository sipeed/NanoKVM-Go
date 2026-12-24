package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestHidRouterRegistersPointerModeEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	hidRouter(router)

	found := map[string]bool{}
	for _, route := range router.Routes() {
		if route.Path != "/api/hid/pointer-mode" {
			continue
		}
		if route.Method != http.MethodGet && route.Method != http.MethodPost {
			t.Fatalf("pointer-mode route method = %s, want GET or POST", route.Method)
		}
		found[route.Method] = true
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if !found[method] {
			t.Fatalf("authenticated HID router did not register pointer-mode %s route", method)
		}
	}
}

func TestStopTypingNeedsLogin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	// Read the handlers of the route without running them: the login check would
	// load the configuration of this machine.
	var handlers string
	router.Use(func(c *gin.Context) {
		handlers = strings.Join(c.HandlerNames(), " ")
		c.Abort()
	})
	hidRouter(router)

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/hid/typing/stop", nil))
	login, stop := strings.Index(handlers, "CheckToken"), strings.Index(handlers, "(*Service).StopTyping")
	if login < 0 || stop < login {
		t.Fatalf("handlers = %q, want the login check before StopTyping", handlers)
	}
}
