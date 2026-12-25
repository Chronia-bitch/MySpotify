package app

import (
	"fmt"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"

	"vinyl/internal/l10n"
	"vinyl/internal/lyrics"
	"vinyl/internal/spotify"
)

const (
	rightPanelWidth    = 300
	rightPanelMinWidth = 1120
)

// showRightPanel reports whether the floating right-side Now Playing + Lyrics
// panel should be shown at window width w.
func (a *app) showRightPanel(w float32) bool {
	return a.pl.Current() != nil && !a.rightPanelHidden && w >= rightPanelMinWidth
}

// rightPanelInset returns the horizontal width consumed by the right panel
// (including its gap) so page grids reflow cleanly beside it.
func (a *app) rightPanelInset(w float32) float32 {
	if !a.showRightPanel(w) {
		return 0
	}
	return rightPanelWidth + panelGap
}

// rightPanel renders Hazy's floating right-side Now Playing panel: header with
// context title and close button, large album artwork, track title/artist with
// like and menu actions, and a translucent synced Lyrics card underneath.
func (a *app) rightPanel(c *ui.Context) {
	p := a.pal
	pl := a.pl
	tr := pl.Current()
	if tr == nil {
		return
	}

	// Leave clear space below the Windows/Linux caption buttons at top-right.
	topPad := float32(14)
	if runtime.GOOS != "darwin" {
		topPad = topBar(c) + 2
	}

	panel := ui.Column(c.Key("right-panel")).Width(rightPanelWidth).Radius(panelRadius).
		Background(p.sidebar).Border(1, p.hairline).Clip().Padding(topPad, 16, 16, 16).Gap(14)

	panel.Children(func() {
		// Header: context / album name + close button.
		headerTitle := tr.Album.Name
		if headerTitle == "" {
			headerTitle = l10n.T("正在播放")
		}
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, headerTitle).FontSize(13.5).FontWeight(700).TextColor(p.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if iconButton(c.Key("close-right"), iconClose, 14, p.muted, l10n.T("关闭")).Clicked() {
				a.rightPanelHidden = true
			}
		})

		// Large square album artwork (clicking opens fullscreen Now Playing).
		covBtn := ui.ButtonBase(c.Key("right-cover")).AspectRatio(1).Radius(10).FocusRing(false).Label(l10n.T("打开正在播放")).
			Shadow(0, 12, 28, -8, p.cardShade)
		covBtn.Children(func() {
			a.coverFill(c, tr.Album.PicURL, 600, 10)
		})
		if covBtn.Clicked() {
			a.nowPlaying = true
		}

		// Track title, artist, and actions (heart + more).
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, tr.Name).FontSize(17).FontWeight(800).LetterSpacing(-0.3).TextColor(p.text).SingleLine()
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if tr.IsSoundCloud() {
						scBadge(c)
					}
					a.artistLinks(c.Key("right-by"), tr.Artists, 13, p.muted, p.text)
				})
			})
			a.likeButton(c.Key("right-like"), tr, 16, p.muted)
			a.songMenu(c.Key("right-more"), tr, 16, p.muted)
		})

		// Translucent Lyrics card underneath.
		a.rightLyricsCard(c, tr)
	})
}

func (a *app) rightLyricsCard(c *ui.Context, tr *spotify.Track) {
	p := a.pal
	pl := a.pl
	lines, loaded := pl.Lyrics()

	card := ui.Column(c.Key("right-lyrics-card")).Grow(1).MinHeight(120).Radius(12).
		Background(p.panelDark).Border(1, p.hairline).Padding(12, 14, 12, 14).Gap(10)

	card.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, lyricsName(tr)).FontSize(13.5).FontWeight(700).TextColor(p.text).Label("right-lyrics-heading").Grow(1)
			if iconButton(c.Key("expand-lyrics"), iconLyrics, 14, p.muted, l10n.T("打开正在播放")).Clicked() {
				a.nowPlaying, a.npPane = true, paneLyrics
			}
		})

		if len(lines) == 0 {
			ui.Column(c).Grow(1).Center().Children(func() {
				msg := l10n.T("正在加载…")
				if loaded {
					msg = fmt.Sprintf(l10n.T("暂无%s"), lyricsName(tr))
				}
				ui.Text(c, msg).FontSize(13).FontWeight(500).TextColor(p.muted)
			})
			return
		}

		if a.rightLyricTrack != tr.ID {
			a.rightLyricTrack, a.rightLyricAt = tr.ID, -2
			a.rightLyricScroll = ui.ScrollState{}
		}

		if lines[0].Unsynced {
			ui.Scroll(c.Key("right-plain-lyrics")).Grow(1).TrackScroll(&a.rightLyricScroll).Children(func() {
				ui.Column(c).Gap(10).Padding(2, 0, 16, 0).Children(func() {
					for _, l := range lines {
						ui.Text(c, l.Text).FontSize(15).FontWeight(700).LineHeight(1.35).TextColor(p.text.Alpha(0.82))
					}
				})
			})
			return
		}

		pos := pl.SongPosition()
		cur := lyrics.Index(lines, pos)
		if pl.Playing() && cur+1 < len(lines) {
			c.After(time.Duration(float64(lines[cur+1].At-pos)/pl.Rate()) + 20*time.Millisecond)
		}

		// Render a compact window around the active line for long transcripts.
		lo, hi := 0, len(lines)
		if len(lines) > 120 {
			center := max(0, cur)
			lo = max(0, center-40)
			hi = min(len(lines), center+80)
		}

		var active ui.Element
		hasActive := false
		scroll := ui.Scroll(c.Key("right-lyrics-scroll")).Grow(1).TrackScroll(&a.rightLyricScroll)
		scroll.Children(func() {
			ui.Column(c).Gap(8).Padding(2, 4, 48, 0).Children(func() {
				for i := lo; i < hi; i++ {
					l := lines[i]
					on := i == cur
					row := ui.ButtonBase(c.Key(i)).Column().AlignItems(ui.Start).Padding(4, 6).Radius(7).Gap(2).FocusRing(false).Label(l.Text)
					if row.Hovered() {
						row.Background(p.hover)
					}
					color := p.text.Alpha(0.46)
					if on {
						color = p.text
					} else if i > cur {
						color = p.text.Alpha(0.56)
					}
					row.Children(func() {
						ui.Text(c, l.Text).FontSize(16).FontWeight(800).LineHeight(1.3).TextColor(color)
						if l.Translation != "" {
							ui.Text(c, l.Translation).FontSize(12.5).FontWeight(500).LineHeight(1.35).TextColor(color.Alpha(0.75))
						}
					})
					if row.Clicked() {
						pl.Seek(l.At)
					}
					if on {
						active, hasActive = row, true
					}
				}
			})
		})

		if cur != a.rightLyricAt && hasActive {
			a.rightLyricAt = cur
			box := scroll.Bounds()
			if r := active.LayoutBounds(); box.H > 0 && r.H > 0 {
				target := max(0, r.Y-box.Y+a.rightLyricScroll.Y-box.H*0.28)
				a.rightLyricScroll.ScrollTo(0, target, ui.Smooth)
			}
		}
	})
}
