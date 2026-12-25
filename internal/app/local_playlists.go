package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"vinyl/internal/l10n"
	"vinyl/internal/player"
	"vinyl/internal/spotify"
)

const localPlaylistPrefix = "local:playlist:"

// isLocalPlaylist reports whether id names a locally stored mixed playlist
// (which can hold both Spotify and SoundCloud tracks).
func isLocalPlaylist(id string) bool { return strings.HasPrefix(id, localPlaylistPrefix) }

type storedLocalPlaylist struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Tracks      []spotify.Track `json:"tracks"`
}

func (a *app) loadLocalPlaylists() {
	if a.localPlaylistsFile == "" {
		return
	}
	b, err := os.ReadFile(a.localPlaylistsFile)
	if err != nil {
		return
	}
	var saved []storedLocalPlaylist
	if json.Unmarshal(b, &saved) != nil {
		return
	}
	a.localPlaylists = make([]spotify.Playlist, 0, len(saved))
	for _, s := range saved {
		if !isLocalPlaylist(s.ID) || strings.TrimSpace(s.Name) == "" {
			continue
		}
		tracks := ensureLocalUIDs(s.Tracks)
		pl := spotify.Playlist{
			ID:          s.ID,
			Name:        s.Name,
			Description: s.Description,
			CoverURL:    firstCover(tracks),
			TrackCount:  len(tracks),
			Tracks:      tracks,
		}
		pl.Creator.Nickname = l10n.T("本地歌单")
		a.localPlaylists = append(a.localPlaylists, pl)
		cp := pl
		a.playlists[pl.ID] = &cp
	}
}

func (a *app) saveLocalPlaylists() {
	if a.localPlaylistsFile == "" {
		return
	}
	out := make([]storedLocalPlaylist, 0, len(a.localPlaylists))
	for _, lp := range a.localPlaylists {
		tracks := lp.Tracks
		if full := a.playlists[lp.ID]; full != nil {
			tracks = full.Tracks
		}
		out = append(out, storedLocalPlaylist{
			ID:          lp.ID,
			Name:        lp.Name,
			Description: lp.Description,
			Tracks:      tracks,
		})
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(a.localPlaylistsFile), 0o755)
	tmp := a.localPlaylistsFile + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, a.localPlaylistsFile)
	}
}

func ensureLocalUIDs(tracks []spotify.Track) []spotify.Track {
	out := slices.Clone(tracks)
	for i := range out {
		if out[i].UID == "" {
			out[i].UID = fmt.Sprintf("l:%s:%d", out[i].ID, i)
		}
	}
	return out
}

func firstCover(tracks []spotify.Track) string {
	for _, t := range tracks {
		if t.Album.PicURL != "" {
			return t.Album.PicURL
		}
	}
	return ""
}

func (a *app) syncLocalPlaylistSummary(id string) {
	full := a.playlists[id]
	if full == nil {
		return
	}
	full.CoverURL = firstCover(full.Tracks)
	full.TrackCount = len(full.Tracks)
	for i := range a.localPlaylists {
		if a.localPlaylists[i].ID == id {
			a.localPlaylists[i].Name = full.Name
			a.localPlaylists[i].CoverURL = full.CoverURL
			a.localPlaylists[i].TrackCount = full.TrackCount
			a.localPlaylists[i].Tracks = full.Tracks
			break
		}
	}
	a.saveLocalPlaylists()
}

// newLocalPlaylist opens the name dialog to create a local mixed playlist.
func (a *app) newLocalPlaylist(songs []spotify.Track) {
	a.naming = nameDialog{open: true, add: songs, local: true}
}

func (a *app) createLocalPlaylist(name string, songs []spotify.Track) {
	id := fmt.Sprintf("%s%d", localPlaylistPrefix, time.Now().UnixNano())
	pl := spotify.Playlist{
		ID:   id,
		Name: name,
	}
	pl.Creator.Nickname = l10n.T("本地歌单")
	cp := pl
	a.localPlaylists = slices.Insert(a.localPlaylists, 0, pl)
	a.playlists[id] = &cp
	if len(songs) > 0 {
		a.addToLocal(id, songs)
	} else {
		a.saveLocalPlaylists()
	}
	a.open(route{page: pagePlaylist, playlist: id})
}

func (a *app) addToLocal(pid string, songs []spotify.Track) {
	pl := a.playlists[pid]
	if pl == nil {
		for i := range a.localPlaylists {
			if a.localPlaylists[i].ID == pid {
				cp := a.localPlaylists[i]
				a.playlists[pid] = &cp
				pl = &cp
				break
			}
		}
	}
	if pl == nil {
		return
	}
	added := 0
	next := slices.Clone(pl.Tracks)
	for _, tr := range songs {
		if slices.ContainsFunc(next, func(t spotify.Track) bool { return t.ID == tr.ID }) {
			continue
		}
		tr.UID = fmt.Sprintf("l:%s:%d", tr.ID, time.Now().UnixNano()+int64(added))
		next = append(next, tr)
		added++
	}
	if added == 0 {
		a.toast = l10n.T("歌曲已在歌单中")
		return
	}
	pl.Tracks = next
	a.syncLocalPlaylistSummary(pid)
	a.toast = l10n.T("已添加到歌单")
}

func (a *app) removeFromLocal(pid string, songs []spotify.Track) {
	pl := a.playlists[pid]
	if pl == nil {
		return
	}
	uids := make([]string, len(songs))
	for i, tr := range songs {
		uids[i] = tr.UID
	}
	holes := holesOf(pl.Tracks, uids)
	pl.Tracks = slices.DeleteFunc(slices.Clone(pl.Tracks), func(t spotify.Track) bool {
		return slices.Contains(uids, t.UID)
	})
	a.syncLocalPlaylistSummary(pid)
	a.undo = undoToast{l10n.Count("removedSongCount", len(songs)), func() {
		if a.playlists[pid] == pl {
			pl.Tracks = putIn(pl.Tracks, holes)
			a.syncLocalPlaylistSummary(pid)
		}
	}}
}

func (a *app) moveLocalTracks(pid string, rows []int, to int) {
	pl := a.playlists[pid]
	if pl == nil {
		return
	}
	n := len(pl.Tracks)
	var from []int
	for _, r := range rows {
		if r >= 1 && r <= n {
			from = append(from, r-1)
		}
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	order = player.MovedOrder(order, -1, from, min(max(to-1, 0), n))
	if order == nil {
		return
	}
	pl.Tracks = tracksAt(pl.Tracks, order)
	a.syncLocalPlaylistSummary(pid)
}

func (a *app) deleteLocalPlaylist(id string) {
	i := slices.IndexFunc(a.localPlaylists, func(pl spotify.Playlist) bool { return pl.ID == id })
	if i < 0 {
		return
	}
	a.localPlaylists = slices.Delete(slices.Clone(a.localPlaylists), i, i+1)
	delete(a.playlists, id)
	a.saveLocalPlaylists()
	gone := func(r route) bool { return r.page == pagePlaylist && r.playlist == id }
	a.history = slices.DeleteFunc(a.history, gone)
	a.forward = slices.DeleteFunc(a.forward, gone)
	if gone(a.route) {
		r := route{page: pageHome}
		if n := len(a.history); n > 0 {
			r, a.history = a.history[n-1], a.history[:n-1]
		}
		a.showAgain(r)
	}
	a.toast = l10n.T("已删除歌单")
}
