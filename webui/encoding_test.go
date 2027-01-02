package webui

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func TestStaticEncoding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	files := fstest.MapFS{
		"dist/index.html":          {Data: []byte("<script id=\"boot\">a()\r\nb()</script>")},
		"dist/index.html.br":       {Data: []byte("compressed html")},
		"dist/assets/main.js":      {Data: []byte("plain")},
		"dist/assets/main.js.br":   {Data: []byte("brotli")},
		"dist/assets/main.js.gz":   {Data: []byte("gzip")},
		"dist/assets/theme.css":    {Data: []byte("plain")},
		"dist/assets/theme.css.gz": {Data: []byte("gzip")},
		"dist/assets/logos.svg":    {Data: []byte("plain")},
		"dist/assets/logos.svg.br": {Data: []byte("brotli")},
	}
	if err := Register(engine, files, "dist"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, accept, encoding, body, mime string }{
		{"/assets/main.js", "gzip, br", "br", "brotli", "javascript"},
		{"/assets/main.js", "gzip;q=0.9, br;q=0.2", "gzip", "gzip", "javascript"},
		{"/assets/main.js", "br;q=0, *;q=1", "gzip", "gzip", "javascript"},
		{"/assets/main.js", "br;q=0, gzip;q=0", "", "plain", "javascript"},
		{"/assets/main.js", "identity", "", "plain", "javascript"},
		{"/assets/theme.css", "br, gzip", "gzip", "gzip", "text/css"},
		{"/assets/theme.css", "br", "", "plain", "text/css"},
		{"/assets/logos.svg", "br, gzip", "br", "brotli", "image/svg+xml"},
		{"/assets/logos.svg", "identity", "", "plain", "image/svg+xml"},
		{"/dashboard", "br", "br", "compressed html", "text/html"},
	} {
		for _, method := range []string{"GET", "HEAD"} {
			req := httptest.NewRequest(method, tc.path, nil)
			req.Header.Set("Accept-Encoding", tc.accept)
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			h := rec.Header()
			if rec.Code != 200 || h.Get("Content-Encoding") != tc.encoding || h.Get("Vary") != "Accept-Encoding" || !strings.Contains(h.Get("Content-Type"), tc.mime) {
				t.Errorf("%s %+v: %d %v", method, tc, rec.Code, h)
			}
			if method == "GET" && rec.Body.String() != tc.body || method == "HEAD" && rec.Body.Len() != 0 {
				t.Errorf("%s %+v body=%q", method, tc, rec.Body.String())
			}
			if tc.mime == "text/html" {
				hash := sha256.Sum256([]byte("a()\nb()"))
				if !strings.Contains(h.Get("Content-Security-Policy"), "script-src 'self' 'sha256-"+base64.StdEncoding.EncodeToString(hash[:])+"'") || h.Get("Cache-Control") != cacheIndex {
					t.Errorf("index headers: %v", h)
				}
			} else if h.Get("Cache-Control") != cacheImmutable {
				t.Errorf("asset headers: %v", h)
			}
		}
	}
	if rec := doRequest(engine, http.MethodGet, "/assets/main.js.br"); rec.Code != 404 {
		t.Errorf("compressed file served directly: %d", rec.Code)
	}
}
