package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"vinyl/internal/spotify"
)

// hazyFade is how long the full-window blurred album art crossfades between tracks.
const hazyFade = 450 * time.Millisecond

// hazyBackdropCache caches the pre-rendered Hazy backdrop in a small offscreen
// canvas (1/8th window resolution) so each frame draws a single scaled bitmap
// instead of re-rasterizing full-window gradients and blurred artwork.
type hazyBackdropCache struct {
	canvas *ui.Canvas
	before *ui.Canvas
	fadeAt time.Time
	art    *artwork
	dark   bool
}

// hazyBackdrop paints Hazy's signature full-window translucent backdrop behind
// the floating glass panels and player bar: a deep atmospheric twilight base
// with the currently playing track's blurred album cover softly overlaid and
// crossfading smoothly between songs.
func (a *app) hazyBackdrop(c *ui.Context) {
	dark := a.pal.dark
	var art *artwork
	if tr := a.pl.Current(); tr != nil && tr.Album.PicURL != "" {
		art = a.art.get(spotify.Sized(tr.Album.PicURL, 600), true)
	}
	shown := art
	if shown == nil && a.hazyArt != nil {
		shown = a.hazyArt
	}
	if shown != nil && !shown.failed && shown.backdrop != nil {
		a.hazyArt = shown
	}
	var current *ui.Bitmap
	if shown != nil && !shown.failed {
		current = shown.backdrop
	}

	ui.Box(c.Key("hazy-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
		cw, ch := max(1, int(r.W/8)+1), max(1, int(r.H/8)+1)
		hc := &a.hazyBackdropCache
		if hc.canvas != nil {
			if w, h := hc.canvas.Size(); w != cw || h != ch {
				hc.canvas, hc.before = nil, nil
			}
		}
		now := p.Now()
		if hc.canvas != nil && hc.art != shown && shown != nil && shown.backdrop != nil && hc.dark == dark {
			hc.canvas, hc.before, hc.fadeAt = hc.before, hc.canvas, now
		}
		if hc.canvas == nil || hc.art != shown || hc.dark != dark {
			if hc.canvas == nil {
				hc.canvas = ui.NewCanvas(cw, ch)
			}
			hc.art, hc.dark = shown, dark
			hc.canvas.Draw(p, func(cp *ui.Painter) {
				box := ui.Rect{W: float32(cw), H: float32(ch)}
				drawHazyCanvas(cp, box, current, dark)
			})
		}
		p.Image(hc.canvas.Bitmap(), r, ui.FillBox)
		if hc.before != nil {
			k := float32(now.Sub(hc.fadeAt)) / float32(hazyFade)
			if k < 1 {
				k = 1 - (1-k)*(1-k)*(1-k)
				p.ImageRegion(hc.before.Bitmap(), ui.Rect{}, r, ui.ImageOptions{Tint: white.Alpha(1 - k)})
				p.AnimationFrame()
			} else {
				hc.before = nil
			}
		}
	})
}

func drawHazyCanvas(p *ui.Painter, r ui.Rect, cover *ui.Bitmap, dark bool) {
	if dark {
		p.Fill(r, ui.Hex("#0a0a0a"), 0)
		p.FillGradient(r, ui.LinearGradient{Angle: 145, Stops: []ui.GradientStop{
			{Color: ui.Hex("#1a1c32"), At: 0},
			{Color: ui.Hex("#2c2038"), At: 0.45},
			{Color: ui.Hex("#211a2c"), At: 0.78},
			{Color: ui.Hex("#0d0f18"), At: 1},
		}}, 0)
	} else {
		p.Fill(r, ui.Hex("#eef1f5"), 0)
		p.FillGradient(r, ui.LinearGradient{Angle: 145, Stops: []ui.GradientStop{
			{Color: ui.Hex("#dfe6f5"), At: 0},
			{Color: ui.Hex("#ebe2f0"), At: 0.5},
			{Color: ui.Hex("#dce7ec"), At: 1},
		}}, 0)
	}

	if cover != nil {
		alpha := float32(0.58)
		if !dark {
			alpha = 0.36
		}
		src := ui.Rect{W: backdropArtSize, H: backdropArtSize}
		dst := coverRect(r, backdropArtSize, backdropArtSize)
		p.ImageRegion(cover, src, dst, ui.ImageOptions{Tint: white.Alpha(alpha)})
	}

	// Soft vignette to keep controls and text effortlessly legible over bright covers.
	if dark {
		p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: ui.RGBA(10, 10, 10, 0.16), At: 0},
			{Color: ui.RGBA(10, 10, 10, 0.08), At: 0.55},
			{Color: ui.RGBA(10, 10, 10, 0.38), At: 1},
		}}, 0)
	} else {
		p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: ui.RGBA(255, 255, 255, 0.25), At: 0},
			{Color: ui.RGBA(255, 255, 255, 0.18), At: 0.6},
			{Color: ui.RGBA(255, 255, 255, 0.38), At: 1},
		}}, 0)
	}
}
