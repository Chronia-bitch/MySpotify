package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"vinyl/internal/spotify"
)

// Local playlists hold both Spotify and SoundCloud tracks, support add,
// reorder, remove with undo, rename, and survive saving and reloading on disk.
func TestLocalMixedPlaylistCRUDAndPersistence(t *testing.T) {
	file := filepath.Join(t.TempDir(), "local-playlists.json")
	a := newTestApp()
	a.settings = defaultSettings()
	a.localPlaylistsFile = file

	spTrack := spotify.Track{ID: "sp123", Name: "Weak", Artists: []spotify.Artist{{Name: "AJR"}}, Duration: 201000}
	scTrack := spotify.Track{ID: "sc:998877", Name: "Midnight Demo (Unreleased)", Artists: []spotify.Artist{{Name: "indie"}}, Album: spotify.Album{Name: "SoundCloud"}, Duration: 185000, Permalink: "https://soundcloud.com/indie/midnight-demo"}

	a.createLocalPlaylist("Late Night Mix", []spotify.Track{spTrack})
	if len(a.localPlaylists) != 1 {
		t.Fatalf("got %d local playlists, want 1", len(a.localPlaylists))
	}
	pid := a.localPlaylists[0].ID
	if !isLocalPlaylist(pid) {
		t.Fatalf("unexpected local playlist id %q", pid)
	}
	a.addTo(pid, []spotify.Track{scTrack})
	pl := a.playlists[pid]
	if pl == nil || len(pl.Tracks) != 2 {
		t.Fatalf("expected 2 mixed tracks, got %v", pl)
	}

	// Reorder: move track 2 (row 2) before track 1 (row 1).
	a.moveTracks(pid, []int{2}, 1)
	if pl.Tracks[0].ID != scTrack.ID || pl.Tracks[1].ID != spTrack.ID {
		t.Fatalf("reorder failed: got [%s, %s]", pl.Tracks[0].ID, pl.Tracks[1].ID)
	}

	// Remove and undo.
	a.removeFrom(pid, []spotify.Track{pl.Tracks[0]})
	if len(pl.Tracks) != 1 {
		t.Fatalf("expected 1 track after remove, got %d", len(pl.Tracks))
	}
	if a.undo.undo == nil {
		t.Fatal("missing undo callback after removing from local playlist")
	}
	a.undo.undo()
	if len(pl.Tracks) != 2 || pl.Tracks[0].ID != scTrack.ID {
		t.Fatalf("undo did not restore track: %+v", pl.Tracks)
	}

	// Reload into a fresh app from disk.
	b := newTestApp()
	b.localPlaylistsFile = file
	b.loadLocalPlaylists()
	if len(b.localPlaylists) != 1 || len(b.localPlaylists[0].Tracks) != 2 {
		t.Fatalf("reload failed: %+v", b.localPlaylists)
	}
	if !b.localPlaylists[0].Tracks[0].IsSoundCloud() || b.localPlaylists[0].Tracks[0].Permalink != scTrack.Permalink {
		t.Fatalf("reloaded SoundCloud track lost metadata: %+v", b.localPlaylists[0].Tracks[0])
	}
}

// Switching to the SoundCloud search chip shows SoundCloud results and clicking
// one starts playing it.
func TestSoundCloudSearchTabAndPlay(t *testing.T) {
	testLanguage(t, "en")
	a := newTestApp()
	a.settings = defaultSettings()
	a.route = route{page: pageSearch}
	a.searched = "midnight"
	a.results = []spotify.Track{
		{ID: "sp1", Name: "Midnight City", Artists: []spotify.Artist{{Name: "M83"}}, Duration: 243000},
	}
	a.scResults = []spotify.Track{
		{ID: "sc:555111", Name: "Midnight Flip (Unreleased)", Artists: []spotify.Artist{{Name: "dj"}}, Album: spotify.Album{Name: "SoundCloud"}, Duration: 192000, Permalink: "https://soundcloud.com/dj/midnight-flip"},
	}

	tt := ui.NewTester(a.view, 1200, 800)
	tt.SetDark(true)
	tt.Frame()
	if err := tt.Click("SoundCloud"); err != nil {
		t.Fatalf("could not click SoundCloud tab: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Midnight Flip (Unreleased)"); err != nil {
		t.Fatalf("could not click SoundCloud track: %v", err)
	}
	tt.Frame()
	cur := a.pl.Current()
	if cur == nil || !cur.IsSoundCloud() || cur.ID != "sc:555111" {
		t.Fatalf("expected SoundCloud track playing, got %+v", cur)
	}
}

// With NM_FRAMES set, saves screenshots of SoundCloud search and a mixed local
// playlist in the Hazy UI for visual review.
func TestSoundCloudFrames(t *testing.T) {
	dir := os.Getenv("NM_FRAMES")
	if dir == "" {
		t.Skip()
	}
	testLanguage(t, "en")
	a := newTestApp()
	a.settings = defaultSettings()
	a.profile = &spotify.Profile{UserID: "u1", Nickname: "Astromations", AvatarColor: 0x30bf63}
	cov := makeTestCover()
	for _, px := range []int{80, 96, 120, 200, 400, 600} {
		a.art.art[spotify.Sized("hazy-cover", px)] = cov
		a.art.art[spotify.Sized("hazy-cover", px)+"#backdrop"] = cov
	}
	spTrack := spotify.Track{ID: "t3", Name: "Weak", Artists: []spotify.Artist{{Name: "AJR"}}, Album: spotify.Album{Name: "The Click", PicURL: "hazy-cover"}, Duration: 201000}
	scTrack1 := spotify.Track{ID: "sc:101", Name: "Midnight Flip (Unreleased)", Artists: []spotify.Artist{{Name: "khai dreams"}}, Album: spotify.Album{Name: "SoundCloud", PicURL: "hazy-cover"}, Duration: 184000, Permalink: "https://soundcloud.com/khai/midnight-flip"}
	scTrack2 := spotify.Track{ID: "sc:102", Name: "Lo-Fi Sunset Tape", Artists: []spotify.Artist{{Name: "Atwood"}}, Album: spotify.Album{Name: "SoundCloud", PicURL: "hazy-cover"}, Duration: 218000, Permalink: "https://soundcloud.com/atwood/sunset-tape"}

	a.createLocalPlaylist("Mixed Favorites", []spotify.Track{spTrack, scTrack1, scTrack2})
	a.pl.Cue([]spotify.Track{scTrack1, spTrack})
	a.pl.Hold(42 * time.Second)

	tt := ui.NewTester(a.view, 1280, 760)
	tt.SetDark(true)
	save := func(name string) {
		tt.Frame()
		tt.Advance(500 * time.Millisecond)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}

	save("sc_1_local_playlist")

	a.route = route{page: pageSearch}
	a.searched = "midnight"
	a.results = []spotify.Track{spTrack}
	a.scResults = []spotify.Track{scTrack1, scTrack2}
	a.searchSource = 2
	save("sc_2_search")
}
