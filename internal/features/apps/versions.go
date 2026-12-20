package apps

// Updating an installed app and going back a version. TrueNAS keeps the
// folder of each version an app ran before an update, so app.rollback can
// put an app back on one of them (app.rollback_versions lists them); it
// also rolls the app's own TrueNAS-made volumes back to the snapshot taken
// at the update, when there is one. app.upgrade_summary tells the version
// an update goes to, with the catalog's release notes when it has some.

import (
	"fmt"
	"net/http"
	"sort"

	"github.com/Aditya190803/openhex/internal/web"
)

func init() {
	web.Handle("GET /api/apps/installed/{name}/versions", appVersions)
}

// VersionInfo is one version of an installed app in words.
type VersionInfo struct {
	Version string `json:"version"` // the app's own version, "10.10.7"
	Package string `json:"package"` // TrueNAS's version of the app package, "1.2.3"
	Notes   string `json:"notes,omitempty"`
}

func appVersions(c *web.Ctx) (any, error) {
	name := c.Path("name")
	a, err := findApp(c, name, false)
	if err != nil {
		return nil, err
	}
	cur := VersionInfo{Version: appVersion(a.HumanVersion, a.Version), Package: a.Version}
	out := map[string]any{"current": cur, "update": nil, "rollback": []VersionInfo{}, "custom": a.CustomApp}
	if a.CustomApp {
		return out, nil
	}
	// Human versions of the catalog's versions, to name older ones.
	humans := map[string]string{}
	if app := a.meta("name"); app != "" {
		if row, err := findTrain(c, app, a.meta("train")); err == nil {
			var d tnDetails
			if c.Call("catalog.get_app_details", &d, app, map[string]any{"train": row.Train}) == nil {
				for k, v := range d.Versions {
					humans[k] = v.HumanVersion
				}
			}
		}
	}
	if a.UpgradeAvailable {
		var sum struct {
			Version   string  `json:"upgrade_version"`
			Human     string  `json:"upgrade_human_version"`
			Changelog *string `json:"changelog"`
		}
		if err := c.Call("app.upgrade_summary", &sum, name, map[string]any{"app_version": "latest"}); err == nil {
			u := VersionInfo{Version: appVersion(sum.Human, sum.Version), Package: sum.Version}
			if sum.Changelog != nil {
				u.Notes = ReadmeText(*sum.Changelog)
			}
			out["update"] = u
		} else if a.LatestVersion != nil {
			out["update"] = VersionInfo{Version: appVersion(humans[*a.LatestVersion], *a.LatestVersion), Package: *a.LatestVersion}
		}
	}
	var back []string
	if err := c.Call("app.rollback_versions", &back, name); err == nil {
		list := []VersionInfo{}
		sort.Slice(back, func(i, j int) bool { return CompareVersions(back[i], back[j]) > 0 }) // newest first
		for _, v := range back {
			list = append(list, VersionInfo{Version: appVersion(humans[v], v), Package: v})
		}
		out["rollback"] = list
	}
	return out, nil
}

// rollbackApp puts an app back on an earlier version (app.rollback).
func rollbackApp(c *web.Ctx, a *tnApp) (any, error) {
	var in struct {
		Version string `json:"version"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if a.CustomApp {
		return nil, web.Fail(http.StatusBadRequest, "Custom apps do not keep earlier versions to go back to.")
	}
	var back []string
	if err := c.Call("app.rollback_versions", &back, a.Name); err != nil {
		return nil, err
	}
	ok := false
	for _, v := range back {
		ok = ok || v == in.Version
	}
	if !ok {
		return nil, web.Fail(http.StatusBadRequest, fmt.Sprintf("%s cannot go back to version %q.", viewOf(*a).Title, in.Version))
	}
	if a.State == "STOPPED" {
		return nil, web.Fail(http.StatusConflict, fmt.Sprintf("Start %s first: TrueNAS only goes back a version while the app runs.", viewOf(*a).Title))
	}
	return c.StartJob("app.rollback", a.Name, map[string]any{"app_version": in.Version, "rollback_snapshot": true})
}
