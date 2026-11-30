package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image/gif"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed index.html default.gif
var assets embed.FS
var dir string

func writeAtomic(p string, b []byte) error {
	f, e := os.CreateTemp(dir, "tmp-")
	if e != nil {
		return e
	}
	n := f.Name()
	defer os.Remove(n)
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(n, p)
}
func main() {
	base, e := os.UserConfigDir()
	if e != nil {
		log.Fatal(e)
	}
	dir = filepath.Join(base, "FoodRating")
	if e = os.MkdirAll(dir, 0700); e != nil {
		log.Fatal(e)
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		log.Fatal(e)
	}
	host := l.Addr().String()
	url := "http://" + host
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, _ := assets.ReadFile("index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
	mux.HandleFunc("/api/data", func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dir, "reviews.json")
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case "GET":
			b, e := os.ReadFile(p)
			if os.IsNotExist(e) {
				w.Write([]byte("[]"))
				return
			}
			if e != nil {
				http.Error(w, e.Error(), 500)
				return
			}
			w.Write(b)
		case "POST":
			b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 100<<20))
			if e != nil || !json.Valid(b) || !strings.HasPrefix(strings.TrimSpace(string(b)), "[") {
				http.Error(w, "Invalid data", 400)
				return
			}
			if e = writeAtomic(p, b); e != nil {
				http.Error(w, e.Error(), 500)
				return
			}
			w.Write([]byte("{}"))
		default:
			http.Error(w, "Method", 405)
		}
	})
	mux.HandleFunc("/api/emote", func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dir, "emote-v2.gif")
		switch r.Method {
		case "GET":
			b, e := os.ReadFile(p)
			if os.IsNotExist(e) {
				b, _ = assets.ReadFile("default.gif")
			} else if e != nil {
				http.Error(w, e.Error(), 500)
				return
			}
			w.Header().Set("Content-Type", http.DetectContentType(b))
			w.Header().Set("Cache-Control", "no-store")
			w.Write(b)
		case "POST":
			b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 24<<20))
			if e == nil {
				e = saveEmote(b)
			}
			if e != nil {
				http.Error(w, e.Error(), 400)
				return
			}
			w.Write([]byte("{}"))
		default:
			http.Error(w, "Method", 405)
		}
	})
	mux.HandleFunc("/api/original", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method", 405)
			return
		}
		if e := os.Remove(filepath.Join(dir, "emote-v2.gif")); e != nil && !os.IsNotExist(e) {
			http.Error(w, e.Error(), 500)
			return
		}
		w.Write([]byte("{}"))
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method", 405)
			return
		}
		w.Write([]byte("{}"))
		go func() { time.Sleep(250 * time.Millisecond); os.Exit(0) }()
	})
	srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || (r.Method == "POST" && r.Header.Get("Origin") != url) {
			http.Error(w, "Forbidden", 403)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		mux.ServeHTTP(w, r)
	}), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if e := srv.Serve(l); e != nil {
			log.Print(e)
		}
	}()
	fmt.Println(url)
	if os.Getenv("FOOD_NO_OPEN") == "" {
		launch(url)
	}
	select {}
}
func saveEmote(b []byte) error {
	cfg, e := gif.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width > 1024 || cfg.Height > 1024 || cfg.Width < 1 || cfg.Height < 1 {
		return errors.New("Animated GIF required (max 1024px)")
	}
	anim, e := gif.DecodeAll(bytes.NewReader(b))
	if e != nil || len(anim.Image) < 2 {
		return errors.New("GIF must have multiple frames")
	}
	anim.LoopCount = 0
	var out bytes.Buffer
	if e = gif.EncodeAll(&out, anim); e != nil {
		return e
	}
	b = out.Bytes()
	return writeAtomic(filepath.Join(dir, "emote-v2.gif"), b)
}
func launch(url string) {
	if runtime.GOOS == "windows" {
		for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if root == "" {
				continue
			}
			for _, rel := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
				p := filepath.Join(root, rel)
				if _, e := os.Stat(p); e == nil {
					if exec.Command(p, "--app="+url, "--start-maximized", "--window-size=1800,1000").Start() == nil {
						return
					}
				}
			}
		}
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	} else {
		exec.Command("xdg-open", url).Start()
	}
}
