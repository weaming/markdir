package main

import (
	"bytes"
	"compress/gzip"
	"embed"
	"log"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 内置前端依赖，避免页面依赖外部 CDN。
// 升级方式：
//
//	curl -L -o assets/mermaid.min.js https://cdn.jsdelivr.net/npm/mermaid@<version>/dist/mermaid.min.js
//	curl -L -o assets/html-to-image.js https://cdn.jsdelivr.net/npm/html-to-image@<version>/dist/html-to-image.js
//	KaTeX: 从 katex@<version> 提取 dist/katex.min.js、dist/katex.min.css（仅保留 woff2 字体声明）与 dist/fonts/*.woff2
//
//go:embed assets/mermaid.min.js
var mermaidJS []byte

//go:embed assets/html-to-image.js
var htmlToImageJS []byte

//go:embed assets/katex/katex.min.js
var katexJS []byte

//go:embed assets/katex/katex.min.css
var katexCSS []byte

//go:embed assets/katex/fonts/*.woff2
var katexFontsFS embed.FS

// 资源带版本号查询串，升级文件时同步改这里，避免 immutable 缓存长期吃旧版
const (
	mermaidVersion     = "11.17.2"
	htmlToImageVersion = "1.11.11"
	katexVersion       = "0.19.1"
)

var (
	gzipOnce    sync.Once
	mermaidGzip []byte
	htmlToImgGz []byte
	katexJSGz   []byte
	katexCSSGz  []byte
)

// compressAssets 首次请求时压缩一次，之后复用同一份字节
func compressAssets() {
	gzipOnce.Do(func() {
		mermaidGzip = gzipBytes(mermaidJS)
		htmlToImgGz = gzipBytes(htmlToImageJS)
		katexJSGz = gzipBytes(katexJS)
		katexCSSGz = gzipBytes(katexCSS)
	})
}

func gzipBytes(source []byte) []byte {
	var buf bytes.Buffer
	writer := gzip.NewWriter(&buf)
	if _, err := writer.Write(source); err != nil {
		log.Printf("compress asset: %v", err)
		return nil
	}
	if err := writer.Close(); err != nil {
		log.Printf("compress asset: %v", err)
		return nil
	}
	return buf.Bytes()
}

// assetBody 返回资源原始字节、gzip 字节和 Content-Type
func assetBody(reqPath string) (raw, compressed []byte, contentType string, ok bool) {
	compressAssets()
	switch reqPath {
	case "/-/mermaid.min.js":
		return mermaidJS, mermaidGzip, "application/javascript; charset=utf-8", true
	case "/-/html-to-image.js":
		return htmlToImageJS, htmlToImgGz, "application/javascript; charset=utf-8", true
	case "/-/katex/katex.min.js":
		return katexJS, katexJSGz, "application/javascript; charset=utf-8", true
	case "/-/katex/katex.min.css":
		return katexCSS, katexCSSGz, "text/css; charset=utf-8", true
	}

	if strings.HasPrefix(reqPath, "/-/katex/fonts/") && strings.HasSuffix(reqPath, ".woff2") {
		name := path.Base(reqPath)
		if name != "" && name != "." && name != "/" && !strings.Contains(name, "/") {
			data, err := katexFontsFS.ReadFile("assets/katex/fonts/" + name)
			if err == nil {
				// woff2 已内置 Brotli 压缩，无需重复 gzip
				return data, nil, "font/woff2", true
			}
		}
	}

	return nil, nil, "", false
}

// serveAsset 提供内嵌资源，路径以 /-/ 开头，优先于文档目录
func serveAsset(rw http.ResponseWriter, req *http.Request) {
	raw, compressed, contentType, ok := assetBody(req.URL.Path)
	if !ok {
		http.NotFound(rw, req)
		return
	}

	body := raw
	if strings.Contains(req.Header.Get("Accept-Encoding"), "gzip") && compressed != nil {
		rw.Header().Set("Content-Encoding", "gzip")
		body = compressed
	}

	rw.Header().Set("Content-Type", contentType)
	rw.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if compressed != nil {
		rw.Header().Set("Vary", "Accept-Encoding")
	}
	http.ServeContent(rw, req, filepath.Base(req.URL.Path), time.Time{}, bytes.NewReader(body))
}
