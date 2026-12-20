package apps

// The plan: what installing an app with no questions will do, in words, for
// the one-tap install sheet.

import (
	"fmt"
	"sort"
	"strings"
)

// Plan says where an app will live and what OpenHex fills in for it.
type Plan struct {
	// Pool the app installs on. When apps are not set up yet and the NAS has
	// exactly one pool, it is that pool and NeedsPool is true (the sheet sets
	// it up first). With several pools, Pool is "" and Pools lists them.
	Pool      string   `json:"pool"`
	NeedsPool bool     `json:"needs_pool"`
	Pools     []string `json:"pools,omitempty"`
	// Folder is the dataset OpenHex makes for the app's own files ("" if none).
	Folder string `json:"folder,omitempty"`
	// Address is where the app opens, http://nas:port.
	Address string `json:"address,omitempty"`
	// Media: the app wants the person's own files; Shared lists their shared
	// folders, with likely ones selected.
	Media    bool         `json:"media"`
	Shared   []PlanFolder `json:"shared"`
	ReadOnly bool         `json:"read_only"`
	// Filled says what OpenHex filled in, in words ("your time zone", "2 passwords").
	Filled []string `json:"filled"`
	// Lines is the plan in 2 to 4 short sentences.
	Lines []string `json:"lines"`
}

// PlanFolder is a shared folder the app may see.
type PlanFolder struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Leaf      string `json:"leaf"`
	MountPath string `json:"mount_path"`
	Selected  bool   `json:"selected"`
}

// mediaApps want the person's own files even outside the Media and Photos
// categories, with the folder names they usually want.
var mediaApps = map[string][]string{
	"jellyfin":  {"movies", "films", "tv", "shows", "series", "music", "videos", "media"},
	"plex":      {"movies", "films", "tv", "shows", "series", "music", "videos", "media"},
	"emby":      {"movies", "films", "tv", "shows", "series", "music", "videos", "media"},
	"kodi":      {"movies", "films", "tv", "shows", "series", "music", "videos", "media"},
	"navidrome": {"music"}, "airsonic-advanced": {"music"}, "lidarr": {"music"}, "beets": {"music"},
	"audiobookshelf": {"audiobooks", "podcasts", "books"},
	"immich":         {"photos", "pictures", "images", "camera"},
	"photoprism":     {"photos", "pictures", "images", "camera"},
	"photoview":      {"photos", "pictures", "images"},
	"piwigo":         {"photos", "pictures", "images"},
	"lychee":         {"photos", "pictures", "images"},
	"calibre":        {"books", "ebooks"}, "calibre-web": {"books", "ebooks"}, "kavita": {"books", "ebooks", "comics", "manga"},
	"komga":     {"comics", "manga", "books"},
	"nextcloud": {}, "syncthing": {}, "filebrowser": {}, "resilio-sync": {}, "seafile": {},
	"sonarr": {"tv", "shows", "series", "downloads"}, "radarr": {"movies", "films", "downloads"},
	"bazarr": {"movies", "tv", "shows", "series"},
}

// Apps that change the files they are given (sync, downloads, libraries
// that write); the rest see shared folders read only.
var writeApps = map[string]bool{"syncthing": true, "nextcloud": true, "filebrowser": true, "resilio-sync": true,
	"seafile": true, "qbittorrent": true, "transmission": true, "deluge": true, "sabnzbd": true, "nzbget": true,
	"sonarr": true, "radarr": true, "lidarr": true, "readarr": true, "bazarr": true, "jdownloader2": true,
	"calibre": true, "beets": true}

var defaultMediaWords = []string{"media", "movies", "films", "tv", "shows", "series", "music", "videos", "photos", "pictures"}

// IsMediaApp reports whether an app should offer the person's shared folders up front.
func IsMediaApp(name string, categories []string) bool {
	if _, ok := mediaApps[name]; ok {
		return true
	}
	for _, c := range categories {
		switch strings.ToLower(c) {
		case "media", "photos", "multimedia":
			return true
		}
	}
	return false
}

func likelyFolder(app, leaf string) bool {
	words, ok := mediaApps[app]
	if !ok {
		words = defaultMediaWords
	}
	l := strings.ToLower(leaf)
	for _, w := range words {
		if l == w || strings.HasPrefix(l, w) || strings.HasSuffix(l, w) {
			return true
		}
	}
	return false
}

// PlanInput is what MakePlan needs besides the form.
type PlanInput struct {
	CatalogApp string
	Title      string
	Categories []string
	AppName    string
	Pool       string   // the apps pool, "" when not set up
	Pools      []string // the NAS's pools
	Host       string
	Shared     []SharedFolder
	TimeZone   string
	MovedPort  bool
}

// MakePlan describes the install with every answer at its default.
func MakePlan(f Form, in PlanInput) Plan {
	p := Plan{Pool: in.Pool, Shared: []PlanFolder{}, Filled: []string{}, Lines: []string{}}
	if p.Pool == "" {
		p.NeedsPool = true
		if len(in.Pools) == 1 {
			p.Pool = in.Pools[0]
		} else {
			p.Pools = append([]string{}, in.Pools...)
			sort.Strings(p.Pools)
		}
	}
	eff := map[string]any{}
	for _, fl := range f.allFields() {
		eff[fl.Path] = fl.Default
	}
	newFolders := 0
	for _, s := range f.Storage {
		if shown(s.ShowIf, eff) && s.DefaultMode == "new" {
			newFolders++
		}
	}
	if newFolders > 0 && p.Pool != "" {
		p.Folder = AppFolderDataset(p.Pool, in.AppName)
	}
	if port := WebPort(&f); port != 0 {
		p.Address = SelfURL(in.Host, port)
	}
	p.Media = f.ExtraStorage != "" && IsMediaApp(in.CatalogApp, in.Categories)
	p.ReadOnly = !writeApps[in.CatalogApp]
	if p.Media {
		for _, s := range in.Shared {
			p.Shared = append(p.Shared, PlanFolder{Path: s.Path, Name: s.Name, Leaf: s.Leaf,
				MountPath: "/media/" + s.Leaf, Selected: likelyFolder(in.CatalogApp, s.Leaf)})
		}
	}

	// What OpenHex filled in.
	secrets, keys := 0, 0
	var url, user, email, name, tz bool
	for _, fl := range f.allFields() {
		if !shown(fl.ShowIf, eff) {
			continue
		}
		if fl.Ref == "timezone" && in.TimeZone != "" {
			tz = true
		}
		if fl.AutoSecret && fl.Required && isEmpty(fl.Default) {
			if strings.Contains(strings.ToLower(fl.Path), "pass") {
				secrets++
			} else {
				keys++
			}
		}
		if !fl.Filled {
			continue
		}
		switch fl.Auto {
		case AutoURL, AutoHost, AutoHostPort:
			url = true
		case AutoUser:
			user = true
		case AutoEmail:
			email = true
		case AutoName:
			name = true
		}
	}
	if tz {
		p.Filled = append(p.Filled, "your time zone")
	}
	if in.MovedPort {
		p.Filled = append(p.Filled, "a free port")
	}
	if url {
		p.Filled = append(p.Filled, "its web address")
	}
	if user {
		p.Filled = append(p.Filled, "an admin account")
	}
	if email {
		p.Filled = append(p.Filled, "your email")
	}
	if name {
		p.Filled = append(p.Filled, "its database name")
	}
	switch {
	case secrets == 1:
		p.Filled = append(p.Filled, "a strong password")
	case secrets > 1:
		p.Filled = append(p.Filled, fmt.Sprintf("%d strong passwords", secrets))
	}
	switch {
	case keys == 1:
		p.Filled = append(p.Filled, "a secret key")
	case keys > 1:
		p.Filled = append(p.Filled, fmt.Sprintf("%d secret keys", keys))
	}

	// In words.
	switch {
	case p.Pool != "" && p.Folder != "":
		p.Lines = append(p.Lines, fmt.Sprintf("Installs on the %s pool, with its files in %s.", p.Pool, p.Folder))
	case p.Pool != "":
		p.Lines = append(p.Lines, fmt.Sprintf("Installs on the %s pool.", p.Pool))
	}
	if p.NeedsPool && p.Pool != "" {
		p.Lines = append(p.Lines, fmt.Sprintf("Apps are not set up yet, so OpenHex sets them up on %s first.", p.Pool))
	}
	if p.Address != "" {
		p.Lines = append(p.Lines, "Opens at "+p.Address+".")
	}
	if p.Media {
		var sel []string
		for _, s := range p.Shared {
			if s.Selected {
				sel = append(sel, s.Leaf)
			}
		}
		access := "read only"
		if !p.ReadOnly {
			access = "and can change them"
		}
		switch {
		case len(sel) > 0 && p.ReadOnly:
			p.Lines = append(p.Lines, fmt.Sprintf("Can see your %s %s, read only.", joinWords(sel), plural(len(sel), "folder", "folders")))
		case len(sel) > 0:
			p.Lines = append(p.Lines, fmt.Sprintf("Can see your %s %s %s.", joinWords(sel), plural(len(sel), "folder", "folders"), access))
		case len(p.Shared) > 0:
			p.Lines = append(p.Lines, "Sees none of your shared folders until you tick them.")
		}
	}
	if len(p.Filled) > 0 {
		p.Lines = append(p.Lines, "OpenHex fills in "+joinWords(p.Filled)+".")
	}
	return p
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// joinWords joins "a", "b" and "c" as "a, b and c".
func joinWords(w []string) string {
	switch len(w) {
	case 0:
		return ""
	case 1:
		return w[0]
	}
	return strings.Join(w[:len(w)-1], ", ") + " and " + w[len(w)-1]
}
