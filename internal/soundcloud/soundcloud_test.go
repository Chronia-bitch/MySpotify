package soundcloud

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"vinyl/internal/spotify"
)

func setupMockServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	oldAPI, oldWeb, oldFile := apiBase, webBase, ClientIDFile
	apiBase, webBase, ClientIDFile = srv.URL, srv.URL, ""
	idMu.Lock()
	cachedID = ""
	idMu.Unlock()
	t.Cleanup(func() {
		apiBase, webBase, ClientIDFile = oldAPI, oldWeb, oldFile
		idMu.Lock()
		cachedID = ""
		idMu.Unlock()
	})
}

// SearchTracks scrapes client_id, upgrades artwork to t500x500, and prefixes IDs with sc:.
func TestSearchTracks(t *testing.T) {
	const testID = "AbCdEfGhIjKlMnOpQrStUvWxYz123456"
	setupMockServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprintf(w, `<html><script>var x={client_id:"%s"};</script></html>`, testID)
		case "/search/tracks":
			if got := r.URL.Query().Get("client_id"); got != testID {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"collection":[{
				"id": 424242,
				"kind": "track",
				"title": "Midnight Demo (Unreleased)",
				"duration": 185000,
				"artwork_url": "https://i1.sndcdn.com/artworks-abc-large.jpg",
				"permalink_url": "https://soundcloud.com/indie/midnight-demo",
				"policy": "ALLOW",
				"user": {"id": 7, "username": "indie"}
			}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	tracks, err := SearchTracks("midnight", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 {
		t.Fatalf("got %d tracks, want 1", len(tracks))
	}
	tr := tracks[0]
	if tr.ID != "sc:424242" || !tr.IsSoundCloud() {
		t.Errorf("unexpected ID %q", tr.ID)
	}
	if tr.URI() != "soundcloud:track:424242" {
		t.Errorf("unexpected URI %q", tr.URI())
	}
	if tr.URL() != "https://soundcloud.com/indie/midnight-demo" {
		t.Errorf("unexpected URL %q", tr.URL())
	}
	if tr.Album.PicURL != "https://i1.sndcdn.com/artworks-abc-t500x500.jpg" {
		t.Errorf("artwork not upgraded: %q", tr.Album.PicURL)
	}
}

// ResolveMedia prefers progressive MP3 (Media.File) and falls back to HLS (Media.Manifest).
func TestResolveMedia(t *testing.T) {
	const testID = "AbCdEfGhIjKlMnOpQrStUvWxYz123456"
	var srvURL string
	setupMockServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprintf(w, `<script>client_id:"%s"</script>`, testID)
		case "/tracks/100":
			fmt.Fprintf(w, `{"id":100,"title":"Prog","duration":120000,"policy":"ALLOW","media":{"transcodings":[
				{"url":"%s/stream/hls","format":{"protocol":"hls","mime_type":"audio/mpeg"}},
				{"url":"%s/stream/prog","format":{"protocol":"progressive","mime_type":"audio/mpeg"}}
			]}}`, srvURL, srvURL)
		case "/tracks/200":
			fmt.Fprintf(w, `{"id":200,"title":"HLSOnly","duration":90000,"policy":"ALLOW","media":{"transcodings":[
				{"url":"%s/stream/hls","format":{"protocol":"hls","mime_type":"audio/mpeg"}}
			]}}`, srvURL)
		case "/stream/prog":
			fmt.Fprintf(w, `{"url":"%s/audio.mp3"}`, srvURL)
		case "/stream/hls":
			fmt.Fprintf(w, `{"url":"%s/playlist.m3u8"}`, srvURL)
		case "/playlist.m3u8":
			w.Write([]byte("#EXTM3U\n#EXTINF:10,\nhttps://cf-hls-media.sndcdn.com/seg1.mp3\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	srvURL = apiBase

	m, err := ResolveMedia("soundcloud:track:100")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(m.File, "/audio.mp3") || m.Manifest != "" {
		t.Errorf("progressive track: got File=%q Manifest=%q", m.File, m.Manifest)
	}

	m2, err := ResolveMedia("soundcloud:track:200")
	if err != nil {
		t.Fatal(err)
	}
	if m2.File != "" || !strings.Contains(m2.Manifest, "#EXTM3U") {
		t.Errorf("HLS track: got File=%q Manifest=%q", m2.File, m2.Manifest)
	}
}

// Live test against real SoundCloud servers; skipped unless LIVE is set.
func TestLiveSoundCloud(t *testing.T) {
	if os.Getenv("LIVE") == "" {
		t.Skip("set LIVE=1 to run live SoundCloud test")
	}
	tracks, err := SearchTracks("lofi hip hop", 5)
	if err != nil {
		t.Fatalf("SearchTracks: %v", err)
	}
	if len(tracks) == 0 {
		t.Fatal("SearchTracks returned 0 tracks")
	}
	for i, tr := range tracks {
		t.Logf("[%d] %s — %s (%s) dur=%dms playable=%v", i, tr.Name, tr.ArtistNames(), tr.URI(), tr.Duration, tr.Playable())
	}
	var resolved *spotify.Media
	for _, tr := range tracks {
		m, err := ResolveMedia(tr.URI())
		if err != nil {
			t.Logf("ResolveMedia(%s): %v", tr.URI(), err)
			continue
		}
		resolved = m
		t.Logf("Resolved %s: File=%q ManifestLen=%d Duration=%v", tr.URI(), m.File, len(m.Manifest), m.Duration)
		break
	}
	if resolved == nil {
		t.Fatal("could not resolve any SoundCloud track")
	}
	if resolved.File != "" {
		req, _ := http.NewRequest(http.MethodGet, resolved.File, nil)
		req.Header.Set("Range", "bytes=0-1023")
		res, err := spotify.Client.Do(req)
		if err != nil {
			t.Fatalf("stream fetch: %v", err)
		}
		res.Body.Close()
		t.Logf("Stream HTTP %s (%s)", res.Status, res.Header.Get("Content-Type"))
		if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent {
			t.Fatalf("unexpected stream HTTP status: %s", res.Status)
		}
	} else if !strings.Contains(resolved.Manifest, "#EXTM3U") {
		t.Fatalf("invalid HLS manifest: %.120q", resolved.Manifest)
	} else {
		preview := resolved.Manifest
		if len(preview) > 500 {
			preview = preview[:500]
		}
		t.Logf("HLS manifest preview:\n%s", preview)
	}
}
