package site

import (
	"net/http"
	"path"
	"strconv"
	"strings"
)

func RequestFile(urlPath string) (name, media string) {
	name = strings.TrimPrefix(urlPath, "/")
	if name == "" || strings.HasSuffix(name, "/") {
		name += "index.html"
	}
	parts := strings.Split(name, "/")
	if len(parts) > DepthLimit+1 {
		return "", ""
	}
	for _, part := range parts {
		if !validName(part) {
			return "", ""
		}
	}
	return name, mediaTypes[strings.ToLower(path.Ext(name))]
}

func WriteFile(w http.ResponseWriter, r *http.Request, media, origin string, content []byte) {
	headers := w.Header()
	headers.Set("Content-Type", media)
	headers.Set("Content-Length", strconv.Itoa(len(content)))
	headers.Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src "+origin+" 'unsafe-inline'; img-src "+origin+
		"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("Cache-Control", "no-store")
	if strings.HasPrefix(media, "text/html") {
		headers.Set("Cross-Origin-Resource-Policy", "same-origin")
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		w.Write(content)
	}
}
