// Package soundcloud queries SoundCloud's public web API (api-v2) for tracks,
// URLs, and streamable audio (progressive MP3 or HLS) using a client_id
// discovered from SoundCloud's web player bundles.
package soundcloud

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"vinyl/internal/spotify"
)

// Endpoints; tests swap them to point at httptest servers.
var (
	apiBase = "https://api-v2.soundcloud.com"
	webBase = "https://soundcloud.com"
)

// ClientIDFile, when set, caches the discovered SoundCloud client_id on disk
// so cold starts avoid re-scraping SoundCloud's JS bundles.
var ClientIDFile string

var (
	idMu       sync.Mutex
	cachedID   string
	lastScrape time.Time
)

var (
	scriptSrcRe = regexp.MustCompile(`<script[^>]+src="(https://[^"]+sndcdn\.com/assets/[^"]+\.js)"`)
	clientIDRe  = regexp.MustCompile(`client_id\s*[:=]\s*["']([a-zA-Z0-9]{20,40})["']`)
)

// ErrUnavailable is returned when a SoundCloud track has no playable stream.
var ErrUnavailable = errors.New("soundcloud: track unavailable")

// IsURL reports whether s looks like a SoundCloud web URL.
func IsURL(s string) bool {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "soundcloud.com" || host == "www.soundcloud.com" || host == "m.soundcloud.com" || host == "on.soundcloud.com"
}

// LoadClientID reads a previously cached client_id from ClientIDFile if present.
func LoadClientID() {
	if ClientIDFile == "" {
		return
	}
	b, err := os.ReadFile(ClientIDFile)
	if err != nil {
		return
	}
	if id := strings.TrimSpace(string(b)); len(id) >= 20 {
		idMu.Lock()
		cachedID = id
		idMu.Unlock()
	}
}

func saveClientID(id string) {
	if ClientIDFile == "" || id == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(ClientIDFile), 0o755)
	_ = os.WriteFile(ClientIDFile, []byte(id), 0o600)
}

func clientID(forceRefresh bool) (string, error) {
	idMu.Lock()
	if !forceRefresh && cachedID != "" {
		id := cachedID
		idMu.Unlock()
		return id, nil
	}
	if forceRefresh && time.Since(lastScrape) < 30*time.Second && cachedID != "" {
		id := cachedID
		idMu.Unlock()
		return id, nil
	}
	idMu.Unlock()

	id, err := scrapeClientID()
	if err != nil {
		return "", err
	}
	idMu.Lock()
	cachedID = id
	lastScrape = time.Now()
	idMu.Unlock()
	saveClientID(id)
	return id, nil
}

func scrapeClientID() (string, error) {
	html, err := httpGet(webBase)
	if err != nil {
		return "", fmt.Errorf("soundcloud: fetch home: %w", err)
	}
	matches := scriptSrcRe.FindAllStringSubmatch(string(html), -1)
	// SoundCloud puts the app bundle containing client_id near the end.
	for i := len(matches) - 1; i >= 0 && i >= len(matches)-8; i-- {
		jsURL := matches[i][1]
		body, err := httpGet(jsURL)
		if err != nil {
			continue
		}
		if m := clientIDRe.FindSubmatch(body); len(m) == 2 {
			return string(m[1]), nil
		}
	}
	// Fallback: check inline scripts in the HTML itself (also handy in tests).
	if m := clientIDRe.FindSubmatch(html); len(m) == 2 {
		return string(m[1]), nil
	}
	return "", errors.New("soundcloud: client_id not found in web bundles")
}

func httpGet(rawURL string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", spotify.UserAgent)
	res, err := spotify.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, &httpStatusError{code: res.StatusCode, url: rawURL}
	}
	return body, nil
}

type httpStatusError struct {
	code int
	url  string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("soundcloud: HTTP %d (%s)", e.code, e.url)
}

// apiGet calls api-v2 with client_id attached, retrying once with a freshly
// scraped client_id on HTTP 401/403.
func apiGet(endpoint string) ([]byte, error) {
	for attempt := range 2 {
		id, err := clientID(attempt == 1)
		if err != nil {
			return nil, err
		}
		sep := "?"
		if strings.Contains(endpoint, "?") {
			sep = "&"
		}
		body, err := httpGet(endpoint + sep + "client_id=" + url.QueryEscape(id))
		if err == nil {
			return body, nil
		}
		var se *httpStatusError
		if attempt == 0 && errors.As(err, &se) && (se.code == http.StatusUnauthorized || se.code == http.StatusForbidden) {
			continue
		}
		return nil, err
	}
	return nil, errors.New("soundcloud: request failed")
}

type scUser struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	AvatarURL string `json:"avatar_url"`
}

type scTranscoding struct {
	URL    string `json:"url"`
	Preset string `json:"preset"`
	Format struct {
		Protocol string `json:"protocol"`
		MimeType string `json:"mime_type"`
	} `json:"format"`
}

type scTrack struct {
	ID                 int64  `json:"id"`
	Kind               string `json:"kind"`
	Title              string `json:"title"`
	Duration           int64  `json:"duration"`
	FullDuration       int64  `json:"full_duration"`
	ArtworkURL         string `json:"artwork_url"`
	PermalinkURL       string `json:"permalink_url"`
	Policy             string `json:"policy"`
	Streamable         *bool  `json:"streamable"`
	TrackAuthorization string `json:"track_authorization"`
	User               scUser `json:"user"`
	Media              struct {
		Transcodings []scTranscoding `json:"transcodings"`
	} `json:"media"`
}

type scPlaylist struct {
	ID           int64     `json:"id"`
	Kind         string    `json:"kind"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	ArtworkURL   string    `json:"artwork_url"`
	PermalinkURL string    `json:"permalink_url"`
	User         scUser    `json:"user"`
	Tracks       []scTrack `json:"tracks"`
}

func highResArt(artworkURL, avatarURL string) string {
	u := artworkURL
	if u == "" {
		u = avatarURL
	}
	if u == "" {
		return ""
	}
	// SoundCloud serves -large.jpg (100x100) by default; -t500x500 is crisp.
	return strings.Replace(u, "-large.", "-t500x500.", 1)
}

func (t *scTrack) toSpotifyTrack() spotify.Track {
	dur := t.Duration
	if dur <= 0 {
		dur = t.FullDuration
	}
	unplayable := t.Policy == "BLOCK" || (t.Streamable != nil && !*t.Streamable)
	if len(t.Media.Transcodings) == 0 && t.Kind == "track" {
		// Some stub track objects inside playlists omit media until resolved;
		// only mark unplayable when explicitly blocked or not streamable.
		unplayable = t.Policy == "BLOCK" || (t.Streamable != nil && !*t.Streamable)
	}
	art := highResArt(t.ArtworkURL, t.User.AvatarURL)
	var artists []spotify.Artist
	if t.User.Username != "" {
		artists = []spotify.Artist{{Name: t.User.Username}}
	}
	return spotify.Track{
		ID:         "sc:" + strconv.FormatInt(t.ID, 10),
		Name:       t.Title,
		Artists:    artists,
		Album:      spotify.Album{Name: "SoundCloud", PicURL: art},
		Duration:   dur,
		Unplayable: unplayable,
		Permalink:  t.PermalinkURL,
	}
}

// SearchTracks searches SoundCloud for tracks matching query.
func SearchTracks(query string, limit int) ([]spotify.Track, error) {
	if limit <= 0 {
		limit = 20
	}
	endpoint := fmt.Sprintf("%s/search/tracks?q=%s&limit=%d&offset=0", apiBase, url.QueryEscape(query), limit)
	body, err := apiGet(endpoint)
	if err != nil {
		return nil, err
	}
	var res struct {
		Collection []scTrack `json:"collection"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, err
	}
	out := make([]spotify.Track, 0, len(res.Collection))
	for i := range res.Collection {
		t := &res.Collection[i]
		if t.ID == 0 || t.Title == "" {
			continue
		}
		out = append(out, t.toSpotifyTrack())
	}
	return out, nil
}

// ResolveURL resolves a SoundCloud track or playlist URL into playable tracks
// (and a Playlist when the URL points to a set/playlist).
func ResolveURL(rawURL string) ([]spotify.Track, *spotify.Playlist, error) {
	endpoint := fmt.Sprintf("%s/resolve?url=%s", apiBase, url.QueryEscape(strings.TrimSpace(rawURL)))
	body, err := apiGet(endpoint)
	if err != nil {
		return nil, nil, err
	}
	var probe struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return nil, nil, err
	}
	switch probe.Kind {
	case "track":
		var tr scTrack
		if err := json.Unmarshal(body, &tr); err != nil {
			return nil, nil, err
		}
		if tr.ID == 0 {
			return nil, nil, ErrUnavailable
		}
		return []spotify.Track{tr.toSpotifyTrack()}, nil, nil
	case "playlist":
		var pl scPlaylist
		if err := json.Unmarshal(body, &pl); err != nil {
			return nil, nil, err
		}
		tracks := hydrateTracks(pl.Tracks)
		art := highResArt(pl.ArtworkURL, pl.User.AvatarURL)
		if art == "" && len(tracks) > 0 {
			art = tracks[0].Album.PicURL
		}
		out := &spotify.Playlist{
			ID:          "soundcloud:playlist:" + strconv.FormatInt(pl.ID, 10),
			Name:        pl.Title,
			Description: pl.Description,
			CoverURL:    art,
			TrackCount:  len(tracks),
			Tracks:      tracks,
		}
		out.Creator.Nickname = pl.User.Username
		return tracks, out, nil
	default:
		return nil, nil, ErrUnavailable
	}
}

// hydrateTracks fetches full metadata for stub track IDs returned in SoundCloud playlists.
func hydrateTracks(raw []scTrack) []spotify.Track {
	var missing []string
	byID := map[int64]scTrack{}
	for _, t := range raw {
		if t.Title != "" {
			byID[t.ID] = t
		} else if t.ID != 0 {
			missing = append(missing, strconv.FormatInt(t.ID, 10))
		}
	}
	for i := 0; i < len(missing); i += 50 {
		chunk := missing[i:min(len(missing), i+50)]
		body, err := apiGet(apiBase + "/tracks?ids=" + strings.Join(chunk, ","))
		if err != nil {
			continue
		}
		var fetched []scTrack
		if json.Unmarshal(body, &fetched) == nil {
			for _, t := range fetched {
				if t.ID != 0 {
					byID[t.ID] = t
				}
			}
		}
	}
	out := make([]spotify.Track, 0, len(raw))
	for _, t := range raw {
		if full, ok := byID[t.ID]; ok && full.Title != "" {
			out = append(out, full.toSpotifyTrack())
		}
	}
	return out
}

// ResolveMedia resolves a soundcloud:track:<id> URI into a playable spotify.Media
// (progressive MP3 via File, or HLS manifest via Manifest).
func ResolveMedia(uri string) (*spotify.Media, error) {
	id, ok := strings.CutPrefix(uri, "soundcloud:track:")
	if !ok || id == "" {
		return nil, fmt.Errorf("soundcloud: invalid uri %q", uri)
	}
	body, err := apiGet(apiBase + "/tracks/" + url.PathEscape(id))
	if err != nil {
		return nil, err
	}
	var tr scTrack
	if err := json.Unmarshal(body, &tr); err != nil {
		return nil, err
	}
	if tr.Policy == "BLOCK" || len(tr.Media.Transcodings) == 0 {
		return nil, ErrUnavailable
	}
	candidates := rankTranscodings(tr.Media.Transcodings)
	if len(candidates) == 0 {
		return nil, ErrUnavailable
	}
	var lastErr error
	for _, tc := range candidates {
		tcURL := tc.URL
		if tr.TrackAuthorization != "" {
			sep := "?"
			if strings.Contains(tcURL, "?") {
				sep = "&"
			}
			tcURL += sep + "track_authorization=" + url.QueryEscape(tr.TrackAuthorization)
		}
		streamJSON, err := apiGet(tcURL)
		if err != nil {
			lastErr = err
			continue
		}
		var stream struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(streamJSON, &stream); err != nil || stream.URL == "" {
			lastErr = ErrUnavailable
			continue
		}
		dur := time.Duration(tr.Duration) * time.Millisecond
		bitrate := 128000
		if strings.Contains(tc.Preset, "160k") {
			bitrate = 160000
		} else if strings.Contains(tc.Preset, "96k") {
			bitrate = 96000
		}
		if tc.Format.Protocol == "progressive" {
			return &spotify.Media{
				File:     stream.URL,
				Duration: dur,
				Bitrate:  bitrate,
			}, nil
		}
		manifest, err := httpGet(stream.URL)
		if err != nil {
			lastErr = err
			continue
		}
		return &spotify.Media{
			Manifest: string(manifest),
			Duration: dur,
			Bitrate:  bitrate,
		}, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, ErrUnavailable
}

// rankTranscodings orders playable transcodings by reliability and quality:
// progressive MP3 first, then AAC-in-MP4 HLS (160k before 96k), then MP3 HLS,
// avoiding audio/mpegurl ABR stubs that require different parameters.
func rankTranscodings(list []scTranscoding) []*scTranscoding {
	var prog, aacHQ, aacOther, hlsMP3, hlsOther []*scTranscoding
	for i := range list {
		tc := &list[i]
		if tc.URL == "" {
			continue
		}
		mime := strings.ToLower(tc.Format.MimeType)
		if strings.Contains(mime, "mpegurl") || strings.HasPrefix(tc.Preset, "abr_") {
			continue
		}
		switch tc.Format.Protocol {
		case "progressive":
			prog = append(prog, tc)
		case "hls":
			switch {
			case strings.Contains(mime, "audio/mp4") && strings.Contains(tc.Preset, "160k"):
				aacHQ = append(aacHQ, tc)
			case strings.Contains(mime, "audio/mp4"):
				aacOther = append(aacOther, tc)
			case strings.HasPrefix(mime, "audio/mpeg"):
				hlsMP3 = append(hlsMP3, tc)
			default:
				hlsOther = append(hlsOther, tc)
			}
		}
	}
	out := make([]*scTranscoding, 0, len(list))
	out = append(out, prog...)
	out = append(out, aacHQ...)
	out = append(out, aacOther...)
	out = append(out, hlsMP3...)
	out = append(out, hlsOther...)
	return out
}
