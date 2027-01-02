package webui

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// 只协商构建时生成的编码。相同权重优先 br，显式 q=0 覆盖通配符。
func acceptedEncodings(header string) []string {
	weights := map[string]float64{}
	for _, item := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.ToLower(item), ";")
		q := 1.0
		for _, param := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(param, "=")
			if ok && strings.TrimSpace(k) == "q" {
				n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
				if err != nil || !(n >= 0 && n <= 1) {
					q = 0
				} else {
					q = n
				}
			}
		}
		weights[strings.TrimSpace(name)] = q
	}
	weight := func(name string) float64 {
		if q, ok := weights[name]; ok {
			return q
		}
		return weights["*"]
	}
	names := []string{"br", "gzip"}
	if weight("gzip") > weight("br") {
		names[0], names[1] = names[1], names[0]
	}
	var result []string
	for _, name := range names {
		if q := weight(name); q > 0 && q >= weights["identity"] {
			result = append(result, name)
		}
	}
	return result
}

// 返回原始 URL 对应的压缩文件，保留类型、缓存和 CSP。缺失时回退原文件。
func (h *handler) serveCompressed(c *gin.Context, name string) bool {
	header := c.Writer.Header()
	header.Add("Vary", "Accept-Encoding")
	if c.GetHeader("Range") != "" {
		return false
	}
	for _, encoding := range acceptedEncodings(strings.Join(c.Request.Header.Values("Accept-Encoding"), ",")) {
		suffix := ".br"
		if encoding == "gzip" {
			suffix = ".gz"
		}
		file, err := http.FS(h.fs).Open("/" + name + suffix)
		if err != nil {
			continue
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		header.Set("Content-Encoding", encoding)
		header.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		switch {
		case strings.HasSuffix(name, ".js"):
			header.Set("Content-Type", "text/javascript; charset=utf-8")
		case strings.HasSuffix(name, ".svg"):
			header.Set("Content-Type", "image/svg+xml")
		case strings.HasSuffix(name, ".css"):
			header.Set("Content-Type", "text/css; charset=utf-8")
		}
		http.ServeContent(c.Writer, c.Request, name, time.Time{}, file)
		return true
	}
	return false
}
