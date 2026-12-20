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
	// Pool is the app's drive: the pool its own small data (settings,
	// database) goes on. By default the apps pool; when apps are not set up
	// yet it is the pool OpenHex recommends for apps, and NeedsPool is true
	// (the sheet sets apps up there first).
	Pool      string `json:"pool"`
	AppsPool  string `json:"apps_pool"`
	NeedsPool bool   `json:"needs_pool"`
	// Pools lists the NAS's pools with their free space, for the choices.
	Pools []PlanPool `json:"pools,omitempty"`
	// Why says in one line why Pool is recommended for apps (only when apps
	// are not set up and there is a choice).
	Why string `json:"why,omitempty"`
	// Folder is the dataset OpenHex makes for the app's own files ("" if none).
	Folder string `json:"folder,omitempty"`
	// Bulk is the question about the person's own files, for apps that keep
	// them (photos, documents, downloads...), or nil.
	Bulk *PlanBulk `json:"bulk,omitempty"`
	// Resources are the app's processor and memory limits and what the NAS
	// has, or nil when the app has none.
	Resources *PlanResources `json:"resources,omitempty"`
	// GPU offers the NAS's graphics card, for apps that can use one, or nil.
	GPU *PlanGPU `json:"gpu,omitempty"`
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

// PlanPool is a pool the app (or its files) can go on.
type PlanPool struct {
	Name    string `json:"name"`
	Free    int64  `json:"free"`
	Kind    string `json:"kind,omitempty"` // SSD, HDD or ""
	Healthy bool   `json:"healthy"`
}

// PlanBulk asks where the app keeps the person's own files.
type PlanBulk struct {
	// Slots are the storage slots that hold them, the one asked about first;
	// the others follow it as new folders on the same pool.
	Slots    []string `json:"slots"`
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	What     string   `json:"what"`     // "photos"
	Question string   `json:"question"` // "Where should Immich keep your photos?"
	// Pool is where a new folder goes by default: the pool with the most free space.
	Pool string `json:"pool"`
}

// PlanResources are the app's processor and memory limits.
type PlanResources struct {
	CPUs      int `json:"cpus"`   // cores
	Memory    int `json:"memory"` // MB
	NASCores  int `json:"nas_cores,omitempty"`
	NASMemory int `json:"nas_memory,omitempty"` // MB
}

// PlanGPU is the "Use the graphics card" choice.
type PlanGPU struct {
	// Text names the cards apps can use now ("" when only an NVIDIA card
	// with its driver off is there).
	Text     string `json:"text"`
	NVIDIA   bool   `json:"nvidia"`
	DriverOn bool   `json:"driver_on"`
	// On is the choice the sheet starts with: on when a card can be used
	// right away.
	On bool `json:"on"`
	// Why says what the card is good for in this app.
	Why string `json:"why"`
}

// MakePlanGPU is the graphics card choice for an app, or nil when the app
// cannot use one or the NAS has none.
func MakePlanGPU(f Form, st GPUState, categories []string) *PlanGPU {
	if f.GPUs == "" || len(st.Cards) == 0 && !st.NVIDIA {
		return nil
	}
	why := "Lets it do heavy work, like converting video, much faster."
	for _, c := range categories {
		switch strings.ToLower(c) {
		case "media", "multimedia":
			why = "Lets it convert video for your devices much faster, with less load on the processor."
		case "photos":
			why = "Lets it recognise faces and objects and convert videos much faster."
		case "ai":
			why = "Lets it run AI models much faster than on the processor."
		}
	}
	return &PlanGPU{Text: st.Text, NVIDIA: st.NVIDIA, DriverOn: st.DriverOn, On: st.Usable(), Why: why}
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
	Pool       string     // the apps pool, "" when not set up
	Pools      []PlanPool // the NAS's pools
	NAS        NASSize
	Host       string
	Shared     []SharedFolder
	TimeZone   string
	MovedPort  bool
}

// RecommendAppsPool picks the pool apps should live on and says why: a
// healthy SSD pool with room (apps and their databases are small and many
// small reads), else the healthy pool with the most free space.
func RecommendAppsPool(pools []PlanPool) (string, string) {
	best := func(ok func(PlanPool) bool) *PlanPool {
		var b *PlanPool
		for i := range pools {
			if ok(pools[i]) && (b == nil || pools[i].Free > b.Free) {
				b = &pools[i]
			}
		}
		return b
	}
	if p := best(func(p PlanPool) bool { return p.Healthy && p.Kind == "SSD" && p.Free >= 32<<30 }); p != nil {
		hdd := false
		for _, o := range pools {
			hdd = hdd || o.Kind != "SSD"
		}
		if hdd {
			return p.Name, fmt.Sprintf("%s is an SSD, so apps start and respond quicker there.", p.Name)
		}
		return p.Name, fmt.Sprintf("%s has the most free space.", p.Name)
	}
	if p := best(func(p PlanPool) bool { return p.Healthy }); p != nil {
		return p.Name, fmt.Sprintf("%s has the most free space.", p.Name)
	}
	if p := best(func(PlanPool) bool { return true }); p != nil {
		return p.Name, ""
	}
	return "", ""
}

// roomiest is the healthy pool with the most free space (any pool if none is healthy).
func roomiest(pools []PlanPool) string {
	name, free, healthy := "", int64(-1), false
	for _, p := range pools {
		if p.Healthy && !healthy || p.Healthy == healthy && p.Free > free {
			name, free, healthy = p.Name, p.Free, p.Healthy
		}
	}
	return name
}

// MakePlan describes the install with every answer at its default.
func MakePlan(f Form, in PlanInput) Plan {
	p := Plan{Pool: in.Pool, AppsPool: in.Pool, Shared: []PlanFolder{}, Filled: []string{}, Lines: []string{}}
	p.Pools = append([]PlanPool{}, in.Pools...)
	sort.Slice(p.Pools, func(i, j int) bool { return p.Pools[i].Name < p.Pools[j].Name })
	if p.Pool == "" {
		p.NeedsPool = true
		p.Pool, p.Why = RecommendAppsPool(p.Pools)
		if len(p.Pools) < 2 {
			p.Why = ""
		}
	}
	eff := map[string]any{}
	for _, fl := range f.allFields() {
		eff[fl.Path] = fl.Default
	}
	newFolders := 0
	var bulk []StorageSlot
	for _, s := range f.Storage {
		if !shown(s.ShowIf, eff) {
			continue
		}
		if s.Bulk {
			bulk = append(bulk, s)
		} else if s.DefaultMode == "new" {
			newFolders++
		}
	}
	if newFolders > 0 && p.Pool != "" {
		p.Folder = AppFolderDataset(p.Pool, in.AppName)
	}
	if len(bulk) > 0 {
		sort.SliceStable(bulk, func(i, j int) bool { return bulkRank(bulk[i].What) < bulkRank(bulk[j].What) })
		title := in.Title
		if title == "" {
			title = in.AppName
		}
		b := &PlanBulk{Key: bulk[0].Key, Label: bulk[0].Label, What: bulk[0].What, Pool: roomiest(p.Pools),
			Question: fmt.Sprintf("Where should %s keep your %s?", title, bulk[0].What)}
		if b.Pool == "" {
			b.Pool = p.Pool
		}
		for _, s := range bulk {
			b.Slots = append(b.Slots, s.Path)
		}
		p.Bulk = b
	}
	if r := ResourcesOf(f); r != nil {
		p.Resources = &PlanResources{CPUs: r.CPUs, Memory: r.Memory, NASCores: in.NAS.Cores, NASMemory: in.NAS.Memory}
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
	if p.Bulk != nil && p.Bulk.Pool != "" {
		p.Lines = append(p.Lines, fmt.Sprintf("Keeps your %s in a new folder, %s.", p.Bulk.What,
			AppFolderDataset(p.Bulk.Pool, in.AppName)+"/"+p.Bulk.Key))
	}
	if p.Resources != nil {
		p.Lines = append(p.Lines, fmt.Sprintf("Uses up to %d %s and %s of memory.", p.Resources.CPUs,
			plural(p.Resources.CPUs, "core", "cores"), memText(p.Resources.Memory)))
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
