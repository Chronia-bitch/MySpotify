package app

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"vinyl/internal/lyrics"
	"vinyl/internal/spotify"
)

// makeTestCover builds a vivid sunset/twilight test album cover and its blurred backdrop.
func makeTestCover() *artwork {
	const n = 200
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			fx, fy := float64(x)/n, float64(y)/n
			// Rich twilight sky with magenta/indigo nebula and warm golden horizon glow.
			dx, dy := fx-0.55, fy-0.42
			sun := math.Exp(-(dx*dx + dy*dy) * 7.5)
			r := 38 + 145*sun + 75*(1-fy)*fx
			g := 28 + 95*sun + 42*(1-fx)*(1-fy)
			b := 92 + 70*(1-fy) + 60*sun
			if fy > 0.68+0.06*math.Sin(fx*7) {
				r *= 0.28
				g *= 0.25
				b *= 0.42
			}
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(min(255, max(0, r))),
				G: uint8(min(255, max(0, g))),
				B: uint8(min(255, max(0, b))),
				A: 255,
			})
		}
	}
	pal := paletteOf(img)
	return &artwork{
		bmp:      ui.NewBitmap(img),
		backdrop: ui.NewBitmap(blurImage(img)),
		tint:     pal.c1,
		pal:      &pal,
		used:     time.Now(),
	}
}

// Switching tracks crossfades Hazy's full-window blurred backdrop and stops
// asking for frames once the fade completes.
func TestHazyBackdropFadeEnds(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	c1 := makeTestCover()
	c2 := makeTestCover()
	a.art.art[spotify.Sized("cover-a", 600)+"#backdrop"] = c1
	a.art.art[spotify.Sized("cover-b", 600)+"#backdrop"] = c2
	a.pl.Cue([]spotify.Track{
		{ID: "1", Name: "Weak", Artists: []spotify.Artist{{Name: "AJR"}}, Album: spotify.Album{Name: "The Click", PicURL: "cover-a"}, Duration: 201000},
		{ID: "2", Name: "Karma", Artists: []spotify.Artist{{Name: "AJR"}}, Album: spotify.Album{Name: "Neotheater", PicURL: "cover-b"}, Duration: 245000},
	})
	tt := ui.NewTester(a.view, 1200, 760)
	tt.SetDark(true)
	tt.Frame()
	if a.hazyBackdropCache.canvas == nil {
		t.Fatal("hazy backdrop canvas was not rendered")
	}
	a.pl.Next()
	tt.Frame()
	if a.hazyBackdropCache.before == nil {
		t.Fatal("changing track did not start hazy backdrop crossfade")
	}
	tt.Advance(hazyFade + 100*time.Millisecond)
	tt.Frame()
	if a.hazyBackdropCache.before != nil {
		t.Error("hazy backdrop crossfade did not settle")
	}
}

// Clicking the right panel's close button hides it, the player bar toggle
// brings it back, and clicking a synced lyric line in the right panel seeks.
func TestRightPanelToggleAndLyricSeek(t *testing.T) {
	testLanguage(t, "en")
	a := newTestApp()
	a.settings = defaultSettings()
	tr := spotify.Track{ID: "t1", Name: "KICK BACK", Artists: []spotify.Artist{{Name: "Kenshi Yonezu"}}, Album: spotify.Album{Name: "LOST CORNER"}, Duration: 193000}
	a.pl.Cue([]spotify.Track{tr})
	a.pl.Hold(10 * time.Second)
	a.pl.SetLyrics(lyrics.Build("[00:10.00]doryoku mirai a beautiful star\n[00:45.00]randori kyo wa gara aki de rakkidei\n", "", ""))

	tt := ui.NewTester(a.view, 1280, 760)
	tt.SetDark(true)
	tt.Frame()
	if !tt.HasText("doryoku mirai a beautiful star") {
		t.Fatal("right panel lyrics not shown")
	}
	if err := tt.Click("randori kyo wa gara aki de rakkidei"); err != nil {
		t.Fatalf("could not click lyric line in right panel: %v", err)
	}
	tt.Frame()
	if got := a.pl.Position(); got < 44*time.Second || got > 46*time.Second {
		t.Fatalf("clicking lyric line sought to %v, want ~45s", got)
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatalf("could not close right panel: %v", err)
	}
	tt.Frame()
	if !a.rightPanelHidden || tt.HasText("doryoku mirai a beautiful star") {
		t.Fatal("right panel stayed open after clicking Close")
	}
	if err := tt.Click("Now Playing"); err != nil {
		t.Fatalf("could not reopen right panel from player bar: %v", err)
	}
	tt.Frame()
	if a.rightPanelHidden || !tt.HasText("doryoku mirai a beautiful star") {
		t.Fatal("right panel did not reopen from player bar toggle")
	}
}

// With NM_FRAMES set, saves dark Hazy screenshots of Home, Playlist, Now
// Playing, and Settings for visual inspection.
func TestHazyFrames(t *testing.T) {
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
	tracks := []spotify.Track{
		{ID: "t1", Name: "Find My Way", Artists: []spotify.Artist{{Name: "khai dreams"}, {Name: "Atwood"}}, Album: spotify.Album{Name: "Nice Colors", PicURL: "hazy-cover"}, Duration: 164000},
		{ID: "t2", Name: "Burn the House Down", Artists: []spotify.Artist{{Name: "AJR"}}, Album: spotify.Album{Name: "The Click (Deluxe Edition)", PicURL: "hazy-cover"}, Duration: 213000},
		{ID: "t3", Name: "Weak", Artists: []spotify.Artist{{Name: "AJR"}}, Album: spotify.Album{Name: "The Click", PicURL: "hazy-cover"}, Duration: 201000},
		{ID: "t4", Name: "Karma", Artists: []spotify.Artist{{Name: "AJR"}}, Album: spotify.Album{Name: "Neotheater", PicURL: "hazy-cover"}, Duration: 245000},
		{ID: "t5", Name: "Daydreams", Artists: []spotify.Artist{{Name: "again&again"}}, Album: spotify.Album{Name: "Daydreams", PicURL: "hazy-cover"}, Duration: 135000},
	}
	pl := &spotify.Playlist{
		ID:          "spotify:playlist:hazy",
		Name:        "That One Playlist",
		Description: "that one playlist i have",
		CoverURL:    "hazy-cover",
		Tracks:      tracks,
	}
	pl.Creator.Nickname = "Astromations"
	a.playlists[pl.ID] = pl
	a.mine = []spotify.Playlist{
		{ID: spotify.LikedURI, Name: "Liked Songs"},
		*pl,
		{ID: "spotify:playlist:chill", Name: "Midnight Haze", CoverURL: "hazy-cover"},
	}
	a.liked = map[string]bool{"t1": true, "t2": true, "t3": true, "t4": true}
	a.homeShortcuts = []spotify.HomeItem{
		{List: &a.mine[0]},
		{List: pl},
		{List: &a.mine[2]},
		{List: &spotify.Playlist{ID: "spotify:playlist:mix1", Name: "Daily Mix 1", CoverURL: "hazy-cover"}},
	}
	a.homeSections = []spotify.HomeSection{
		{Title: "Made For You", Items: a.homeShortcuts},
		{Title: "Jump Back In", Items: a.homeShortcuts},
	}
	a.pl.Cue(tracks)
	a.pl.Next()
	a.pl.Next()
	a.pl.Hold(61 * time.Second)
	a.pl.SetLyrics(lyrics.Build("[00:50.00]You just say the word (say the word)\n[00:55.00]And we'll get away\n[01:00.00]Oh, baby, you've been makin' me crazy\n[01:08.00]The way my heart has been racin'\n[01:14.00]I've been feelin' you lately, lately\n", "", ""))

	tt := ui.NewTester(a.view, 1280, 760)
	tt.SetDark(true)
	save := func(name string) {
		tt.Frame()
		tt.Advance(700 * time.Millisecond)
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

	save("hazy_1_home")
	a.open(route{page: pagePlaylist, playlist: pl.ID})
	save("hazy_2_playlist")
	a.open(route{page: pageSettings})
	save("hazy_3_settings")
	a.nowPlaying, a.npPane = true, paneLyrics
	save("hazy_4_nowplaying")
}
