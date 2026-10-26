package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestConsoleAppManifest(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	h := uiHandler(s, dir, "127.0.0.1:7470", "")
	for _, base := range []string{"http://127.0.0.1:7470", "https://pc.tailnet.ts.net"} {
		t.Run(base, func(t *testing.T) {
			checkConsoleAppManifest(t, h, base)
		})
	}
	t.Run("request boundaries", func(t *testing.T) {
		for _, tc := range []struct {
			method, url string
			status      int
		}{
			{"GET", "http://127.0.0.1:7470/icon-100.png", 404},
			{"GET", "http://127.0.0.1:7470/icon-032.png", 404},
			{"POST", "http://127.0.0.1:7470/favicon.ico", 405},
			{"POST", "http://127.0.0.1:7470/manifest.webmanifest", 405},
			{"POST", "http://127.0.0.1:7470/icon-192.png", 405},
			{"GET", "http://foreign.test:7470/manifest.webmanifest", 403},
			{"GET", "http://foreign.test:7470/icon-192.png", 403},
		} {
			out := httptest.NewRecorder()
			h.ServeHTTP(out, httptest.NewRequest(tc.method, tc.url, nil))
			if out.Code != tc.status {
				t.Fatalf("%s %s: %d, want %d", tc.method, tc.url, out.Code, tc.status)
			}
			if tc.status == 405 && out.Header().Get("Allow") != "GET" {
				t.Fatalf("%s: Allow = %q", tc.url, out.Header().Get("Allow"))
			}
		}
	})
}

func checkConsoleAppManifest(t *testing.T, h http.Handler, base string) {
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", base+"/manifest.webmanifest", nil))
	if out.Code != 200 || out.Header().Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("manifest: %d %v %s", out.Code, out.Header(), out.Body)
	}
	if out.Header().Get("Content-Security-Policy") != "default-src 'self'" || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("manifest headers: %v", out.Header())
	}
	var manifest struct {
		ID              string   `json:"id"`
		DisplayOverride []string `json:"display_override"`
		Name            string
		ShortName       string `json:"short_name"`
		StartURL        string `json:"start_url"`
		Scope           string
		Display         string
		ThemeColor      string `json:"theme_color"`
		Icons           []struct{ Src, Sizes, Type, Purpose string }
	}
	if err := json.Unmarshal(out.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	for _, field := range []struct{ got, want string }{
		{manifest.Name, "Theora"}, {manifest.ShortName, "Theora"}, {manifest.ID, "/"},
		{manifest.StartURL, "/"}, {manifest.Scope, "/"}, {manifest.Display, "standalone"},
	} {
		if field.got != field.want {
			t.Fatalf("manifest: %+v", manifest)
		}
	}
	if len(manifest.DisplayOverride) != 1 || manifest.DisplayOverride[0] != "window-controls-overlay" {
		t.Fatalf("display_override: %q", manifest.DisplayOverride)
	}
	var listed []int
	for _, icon := range manifest.Icons {
		n := 0
		if _, err := fmt.Sscanf(icon.Sizes, "%dx%d", &n, &n); err != nil || icon.Sizes != fmt.Sprintf("%dx%d", n, n) ||
			icon.Src != fmt.Sprintf("/icon-%d.png", n) || icon.Type != "image/png" || icon.Purpose != "any" {
			t.Fatalf("icon: %+v", icon)
		}
		checkConsoleAppPNG(t, h, base+icon.Src, n)
		listed = append(listed, n)
	}
	if want := slices.DeleteFunc(slices.Clone(appIconSizes), func(n int) bool { return n == 180 }); !slices.Equal(listed, want) {
		t.Fatalf("manifest icons %v, want %v", listed, want)
	}
	checkConsoleAppPNG(t, h, base+"/icon-180.png", 180)
	checkConsoleAppFavicon(t, h, base)
	checkConsoleAppHead(t, h, base, manifest.ThemeColor)
}

func checkConsoleAppFavicon(t *testing.T, h http.Handler, base string) {
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", base+"/favicon.ico", nil))
	want, err := appICO()
	if err != nil || out.Code != 200 || out.Header().Get("Content-Type") != "image/x-icon" || !bytes.Equal(out.Body.Bytes(), want) {
		t.Fatalf("favicon: %d %v %v", out.Code, out.Header(), err)
	}
}

func checkConsoleAppPNG(t *testing.T, h http.Handler, url string, size int) {
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", url, nil))
	if out.Code != 200 || out.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("%s: %d %v", url, out.Code, out.Header())
	}
	if out.Header().Get("Content-Security-Policy") != "default-src 'self'" || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s headers: %v", url, out.Header())
	}
	picture, err := png.Decode(out.Body)
	if err != nil {
		t.Fatal(err)
	}
	if picture.Bounds().Dx() != size || picture.Bounds().Dy() != size {
		t.Fatalf("%s: size %v, want %dx%d", url, picture.Bounds(), size, size)
	}
}

func checkConsoleAppHead(t *testing.T, h http.Handler, base, theme string) {
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", base+"/", nil))
	if out.Code != 200 {
		t.Fatalf("index: %d %s", out.Code, out.Body)
	}
	decoder := xml.NewDecoder(out.Body)
	decoder.Strict = false
	inHead := false
	found := map[string]string{}
	for {
		token, err := decoder.RawToken()
		if err != nil {
			t.Fatalf("read head: %v", err)
		}
		if end, ok := token.(xml.EndElement); ok && end.Name.Local == "head" {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local == "head" {
			inHead = true
		}
		if !inHead {
			continue
		}
		attrs := map[string]string{}
		for _, attr := range start.Attr {
			attrs[attr.Name.Local] = attr.Value
		}
		switch start.Name.Local {
		case "link":
			found[attrs["rel"]] = attrs["href"]
		case "meta":
			found[attrs["name"]] = attrs["content"]
		}
	}
	if theme == "" {
		t.Fatal("manifest theme is missing")
	}
	for key, want := range map[string]string{"manifest": "/manifest.webmanifest", "icon": "/favicon.ico", "apple-touch-icon": "/icon-180.png", "theme-color": theme} {
		if found[key] != want {
			t.Fatalf("head %s: got %q, want %q", key, found[key], want)
		}
	}
}
