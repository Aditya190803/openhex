package apps

// Big data and small data: which of an app's storage slots hold the person's
// own files (photos, uploads, a media library, documents, downloads, backups,
// models) and which hold the app's own small data (settings, a database, a
// cache). Big data is asked about in the install sheet ("Where should Immich
// keep your photos?"); small data stays on the app's drive.

import (
	"regexp"
	"strings"
)

// bulkOverride names the big-data slot of apps whose slot names do not say
// it ("data" means the uploads for Immich but settings for most apps), with
// the word for what it holds.
var bulkOverride = map[string]string{
	"immich/data":           "photos",
	"nextcloud/data":        "files",
	"seafile/data":          "files",
	"ollama/data":           "models",
	"storj/data":            "files",
	"seaweedfs/data":        "files",
	"seaweedfs/volume_data": "files",
	"media-manager/data":    "media",
	"minio/data":            "files",
	"garage/data":           "files",
	"syncthing/data":        "files",
}

// notBulk marks slots that sound big but hold the app's own small data.
var notBulk = map[string]bool{
	"photoprism/storage": true, // thumbnails and sidecar files
}

// smallWordRE: words that mean the app's own data, whatever else the name says.
var smallWordRE = regexp.MustCompile(`(?i)\b(config|configs|configuration|settings|db|database|databases|postgres|postgresql|mariadb|mysql|mongo|mongodb|redis|valkey|sqlite|cache|caches|tmp|temp|temps|temporary|transcode|transcodes|transcoding|thumbnail|thumbnails|metadata|log|logs|index|keys?|keystore|certs?|certificates?|ssh|secrets?|state|session|sessions|plugins?|extensions?|themes?|templates?|translations?|scratch|socket|run|lib|html|appdata|assets|icons?|avatars?|binaries|workspace|staging|cron|queue|static|staticfiles)\b`)

// scratchRE: a label that says the files are passing through, whatever they are.
var scratchRE = regexp.MustCompile(`(?i)\b(scratch|cache|temp|temporary|tmp|transcode|thumbnails?)\b`)

// bulkWords maps a word in a slot's name or label to what the slot holds, in
// the order they are tried (the first match wins).
var bulkWords = []struct {
	re   *regexp.Regexp
	what string
}{
	{regexp.MustCompile(`(?i)\b(photos?|pictures?|originals|gallery)\b`), "photos"},
	{regexp.MustCompile(`(?i)\b(documents?|consume)\b`), "documents"},
	{regexp.MustCompile(`(?i)\bmusic\b`), "music"},
	{regexp.MustCompile(`(?i)\b(movies?|films?)\b`), "movies"},
	{regexp.MustCompile(`(?i)\b(recordings?|dvr)\b`), "recordings"},
	{regexp.MustCompile(`(?i)\b(videos?|clips)\b`), "videos"},
	{regexp.MustCompile(`(?i)\b(games?|roms?)\b`), "games"},
	{regexp.MustCompile(`(?i)\bplots\b`), "plots"},
	{regexp.MustCompile(`(?i)\b(audiobooks?|podcasts?)\b`), "audiobooks"},
	{regexp.MustCompile(`(?i)\b(books?|ebooks?|comics?|manga)\b`), "books"},
	{regexp.MustCompile(`(?i)\b(downloads?|downloads complete|completed downloads)\b`), "downloads"},
	{regexp.MustCompile(`(?i)\b(backups?|borg repository)\b`), "backups"},
	{regexp.MustCompile(`(?i)\b(models?|ngrams)\b`), "models"},
	{regexp.MustCompile(`(?i)\b(media|library|libraries)\b`), "media"},
	{regexp.MustCompile(`(?i)\b(uploads?|upload location|user data|files)\b`), "files"},
}

var photoApps = map[string]bool{"immich": true, "photoprism": true, "photoview": true, "piwigo": true, "lychee": true,
	"librephotos": true, "ente": true, "pigallery2": true, "photostructure": true, "lumenaureum": true}
var documentApps = map[string]bool{"paperless-ngx": true, "docspell": true, "papra": true, "ablago": true, "mayan-edms": true,
	"teedy": true, "docuseal": true}

// slotWords is the text a slot's name says: its key with _ as spaces and its
// label without the app's name and "Storage".
func slotWords(s StorageSlot, title string) string {
	label := s.Label
	if title != "" {
		label = strings.ReplaceAll(label, title, " ")
	}
	label = regexp.MustCompile(`(?i)\bstorage( location)?\b`).ReplaceAllString(label, " ")
	return strings.ReplaceAll(s.Key, "_", " ") + " | " + label
}

// BulkKind reports whether a storage slot holds the person's own files and,
// if so, what they are in one or two words ("photos", "documents",
// "downloads", "files"). app is the catalog app's name, title its title.
func BulkKind(app, title string, s StorageSlot) (bool, string) {
	key := s.Key
	if w, ok := bulkOverride[app+"/"+key]; ok {
		return true, w
	}
	if notBulk[app+"/"+key] {
		return false, ""
	}
	// Only the key and the label: a description often lists the database
	// and the files together ("the SQLite database, attachments and logs").
	words := slotWords(s, title)
	keyWords := strings.ReplaceAll(key, "_", " ")
	if smallWordRE.MatchString(keyWords) || scratchRE.MatchString(s.Label) {
		return false, ""
	}
	// "Data" alone is the app's own data, unless the label says whose.
	for _, b := range bulkWords {
		if !b.re.MatchString(words) {
			continue
		}
		// A label like "Media Cache Storage" names a cache, not media.
		if smallWordRE.MatchString(words) && !b.re.MatchString(keyWords) {
			return false, ""
		}
		what := b.what
		switch {
		case photoApps[app] && (what == "files" || what == "media"):
			what = "photos"
		case documentApps[app] && (what == "files" || what == "media"):
			what = "documents"
		}
		return true, what
	}
	return false, ""
}

// MarkBulk sets Bulk and What on the form's storage slots.
func MarkBulk(f *Form, app, title string) {
	for i := range f.Storage {
		f.Storage[i].Bulk, f.Storage[i].What = BulkKind(app, title, f.Storage[i])
		if f.Storage[i].DefaultMode == "keep" {
			// Temporary space stays temporary unless the person says otherwise.
			f.Storage[i].Bulk, f.Storage[i].What = false, ""
		}
	}
}

// bulkRank orders big-data slots: the one the sheet asks about comes first.
func bulkRank(what string) int {
	for i, w := range []string{"photos", "documents", "music", "movies", "media", "books", "audiobooks", "recordings", "files", "downloads", "videos", "games", "models", "backups", "plots"} {
		if w == what {
			return i
		}
	}
	return 99
}
