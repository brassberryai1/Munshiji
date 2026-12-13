//go:build !console

package main

import (
	"embed"
	"net/http"
	"path"
	"strconv"
	"strings"
)

// Phone ka pura app PC ke andar hi rehta hai. Phone usi PC se page kholta hai,
// to pata type karne ki zaroorat nahi - sirf 4 ank ka code.
//
//go:embed phone
var phoneFS embed.FS

func phoneWebHandler(w http.ResponseWriter, r *http.Request) {
	// /phone par slash zaroori hai, warna page ke andar ke file naam
	// (data.js, manifest, icons) galat jagah dhoonde jaate hain.
	if r.URL.Path == "/phone" {
		http.Redirect(w, r, "/phone/", http.StatusFound)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/phone")
	p = strings.TrimPrefix(p, "/")
	if p == "" || strings.HasSuffix(p, "/") {
		p += "index.html"
	}
	p = path.Clean(p)
	if strings.HasPrefix(p, "..") || strings.Contains(p, "..") {
		http.NotFound(w, r)
		return
	}
	b, err := phoneFS.ReadFile("phone/" + p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch {
	case strings.HasSuffix(p, ".html"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case strings.HasSuffix(p, ".js"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case strings.HasSuffix(p, ".webmanifest"):
		w.Header().Set("Content-Type", "application/manifest+json")
	case strings.HasSuffix(p, ".png"):
		w.Header().Set("Content-Type", "image/png")
	case strings.HasSuffix(p, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	}
	// Phone ke browser ko har baar taaza file mile, purani nahi.
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Service-Worker-Allowed", "/phone/")
	w.Write(b)
}

// phoneServeURL: jo address phone ke Chrome me kholega.
func phoneServeURL() string {
	ip := lanIP()
	if ip == "" {
		return ""
	}
	return "http://" + ip + ":" + strconv.Itoa(APPPORT) + "/phone"
}
