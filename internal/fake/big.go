package fake

// A big, messy NAS for checking layouts: `openhex --demo-big`.
//
// SeedBig fills a stand-in TrueNAS with what a well-used box looks like after a
// few years: three pools (one degraded, one 92% full), 40-odd disks of which
// some are failing, hot or report no temperature, very long and non-English
// names, dozens of shared folders, people, apps, virtual machines, backup
// plans, alerts and network ports. Nothing here is used by the tests.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// TB is 10^12 bytes, the unit disk makers use.
const TB = int64(1_000_000_000_000)

// call runs a registered method with Mu held, as the wire would.
func (s *Server) bigCall(sess *Session, method string, args ...any) (any, error) {
	registryMu.Lock()
	m := registry[method]
	registryMu.Unlock()
	if m == nil {
		return nil, fmt.Errorf("no method %s", method)
	}
	params := make([]json.RawMessage, len(args))
	for i, a := range args {
		b, _ := json.Marshal(a)
		params[i] = b
	}
	return m(s, sess, params)
}

// SeedBig turns the demo box into a big, messy one. Call it right after New.
func (s *Server) SeedBig() {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	now := time.Now()
	sess := &Session{User: "truenas_admin"}
	must := func(_ any, err error) {
		if err != nil {
			panic("fake: big demo: " + err.Error())
		}
	}

	s.Hostname = "nas-basement-rack-01"

	// ---- disks ----
	rot := 7200
	s.Disks = nil
	letters := func(i int) string {
		if i < 26 {
			return string(rune('a' + i))
		}
		return "a" + string(rune('a'+i-26))
	}
	addDisk := func(name, model, serial string, size int64, typ, bus string, temp float64) *Disk {
		d := &Disk{Identifier: "{serial}" + serial, Name: name, Devname: "/dev/" + name, Serial: serial, Size: size,
			Model: model, Type: typ, Bus: bus, Temp: temp}
		if typ == "HDD" {
			d.Rotation = &rot
		}
		s.Disks = append(s.Disks, d)
		return d
	}
	n := 0
	var tankDisks, archiveDisks, freeDisks []string
	for i := 0; i < 12; i++ {
		name := "sd" + letters(n)
		n++
		addDisk(name, "WDC WD240KFGX-68CJBN0", fmt.Sprintf("WD-WX12D24%05d", 4100+i), 24*TB, "HDD", "SATA", 33+float64(i%5))
		tankDisks = append(tankDisks, name)
	}
	for i := 0; i < 27; i++ {
		name := "sd" + letters(n)
		n++
		temp := 38 + float64(i%7)
		addDisk(name, "ST36000NM003J-3NF101", fmt.Sprintf("ZXA0%04dK", 7300+i), 36*TB, "HDD", "SAS", temp)
		archiveDisks = append(archiveDisks, name)
	}
	// Spares and loose disks: one USB disk without a temperature, an old one
	// with a long model name, a brand new one.
	for _, d := range []struct {
		model, serial string
		size          int64
		typ, bus      string
		temp          float64
	}{
		{"Seagate Expansion Desk USB 3.0 External Hard Drive Enclosure", "NAAB12CD", 18 * TB, "HDD", "USB", 0},
		{"HGST HUS726T4TALA6L4", "V6G1X2YR", 4 * TB, "HDD", "SATA", 41},
		{"TOSHIBA MG10ACA20TE", "X1Q0A0F9FDUG", 20 * TB, "HDD", "SATA", 0},
	} {
		name := "sd" + letters(n)
		n++
		addDisk(name, d.model, d.serial, d.size, d.typ, d.bus, d.temp)
		freeDisks = append(freeDisks, name)
	}
	addDisk("nvme0n1", "Samsung SSD 990 PRO 2TB", "S7HENJ0X123456A", 2*TB, "SSD", "NVME", 47)
	addDisk("nvme1n1", "Samsung SSD 990 PRO 2TB", "S7HENJ0X123457B", 2*TB, "SSD", "NVME", 71)
	boot := "boot-pool"
	b := addDisk("nvme2n1", "KINGSTON SNV2S250G", "50026B7686B2C3D4", 250_000_000_000, "SSD", "NVME", 39)
	b.Pool = &boot

	// Health trouble: a hot disk, warm ones, a wearing-out one, a bad cable.
	s.FindDisk(archiveDisks[4]).Temp = 58
	s.FindDisk(archiveDisks[11]).Temp = 49
	s.FindDisk(archiveDisks[19]).Temp = 0
	s.FindDisk(tankDisks[7]).ReadErrs, s.FindDisk(tankDisks[7]).WriteErrs = 19, 4
	s.FindDisk(tankDisks[2]).CksumErrs = 3
	s.FindDisk("nvme1n1").Faulted = true

	// ---- pools ----
	s.Pools = nil
	s.Datasets = nil
	mkPool := func(name string, vdevs []Vdev, spares []string, scrubbed time.Time) *Pool {
		p := &Pool{ID: s.NextID("pool"), Name: name, Data: vdevs, Spares: spares, Scrubbed: scrubbed}
		s.Pools = append(s.Pools, p)
		for _, v := range vdevs {
			for _, d := range v.Disks {
				s.FindDisk(d).Pool = &p.Name
			}
		}
		for _, d := range spares {
			s.FindDisk(d).Pool = &p.Name
		}
		s.Datasets = append(s.Datasets, &Dataset{ID: name, Pool: name, ShareType: "GENERIC", Used: 1 << 20, Props: map[string]string{}})
		return p
	}
	tank := mkPool("tank", []Vdev{{Type: "RAIDZ2", Disks: tankDisks[:6]}, {Type: "RAIDZ2", Disks: tankDisks[6:]}}, nil, now.Add(-9*24*time.Hour))
	archiveName := "media_archive_2019_to_present_offsite_copy"
	archive := mkPool(archiveName, []Vdev{
		{Type: "RAIDZ2", Disks: archiveDisks[:9]}, {Type: "RAIDZ2", Disks: archiveDisks[9:18]}, {Type: "RAIDZ2", Disks: archiveDisks[18:]},
	}, []string{freeDisks[1]}, now.Add(-61*24*time.Hour))
	fast := mkPool("fast-apps-nvme", []Vdev{{Type: "MIRROR", Disks: []string{"nvme0n1", "nvme1n1"}}}, nil, now.Add(-2*24*time.Hour))
	s.ClearAlert("NoPools")
	s.Ext["docker.pool"] = fast.Name

	// ---- shared folders (40) ----
	st := s.shares() // seeds Family and Media on tank
	type shareSpec struct {
		name, pool, comment string
		used, quota         int64
		nfs, readonly, off  bool
		acl                 string // "", "READ" (everyone may look), "PRIVATE"
	}
	GB := int64(1_000_000_000)
	specs := []shareSpec{
		{"Família", "tank", "Fotos e documentos da família toda", 812 * GB, 0, false, false, false, ""},
		{"写真", "tank", "家族の写真アルバム", 2_400 * GB, 0, false, false, false, "READ"},
		{"Documents", "tank", "Scans, letters, tax papers", 96 * GB, 500 * GB, false, false, false, ""},
		{"Quarterly financial reports and audit working papers 2019–2026 (finance team only)", "tank",
			"Read by the finance team and the external auditors during the yearly audit window; please do not reorganise the folder structure", 1_320 * GB, 2 * TB, false, false, false, "PRIVATE"},
		{"Time Machine", "tank", "Mac backups", 3_900 * GB, 4 * TB, false, false, false, "PRIVATE"},
		{"Kids", "tank", "", 41 * GB, 100 * GB, false, false, false, ""},
		{"Software", "tank", "Installers and ISO images", 640 * GB, 0, true, true, false, "READ"},
		{"Scans", "tank", "From the office scanner", 12 * GB, 0, false, false, false, ""},
		{"Projects", "tank", "Client projects", 7_800 * GB, 8 * TB, true, false, false, ""},
		{"Recipes", "tank", "", 210_000_000, 0, false, false, false, ""},
		{"Musik & Hörbücher", "tank", "Musiksammlung und Hörbücher", 1_150 * GB, 0, false, false, false, "READ"},
		{"Älteres Zeug", "tank", "Alte Laufwerke, unsortiert", 4_200 * GB, 0, false, false, true, ""},
		{"Фотографии", "tank", "Семейный архив", 920 * GB, 0, false, false, false, ""},
		{"homework-and-school-projects-for-every-kid-in-the-house", "tank", "", 18 * GB, 0, false, false, false, ""},
		{"Downloads", "tank", "", 380 * GB, 0, false, false, false, ""},
		{"Surveillance", "tank", "Camera recordings, kept 30 days", 5_600 * GB, 6 * TB, true, false, false, "PRIVATE"},
		{"Public", "tank", "Anyone on the network can read and write", 4 * GB, 0, false, false, false, ""},
		{"Empty", "tank", "", 0, 0, false, false, false, ""},
		{"Films", archiveName, "Blu-ray rips", 182 * TB, 0, true, false, false, "READ"},
		{"TV", archiveName, "Series", 211 * TB, 0, true, false, false, "READ"},
		{"Raw footage", archiveName, "Camera originals, never delete", 140 * TB, 150 * TB, false, true, false, ""},
		{"Photo archive", archiveName, "Every photo since 2003", 61 * TB, 0, false, false, false, ""},
		{"Old backups", archiveName, "Copies of old laptops", 33 * TB, 0, false, true, false, ""},
		{"Audiobooks", archiveName, "", 2 * TB, 0, false, false, false, ""},
		{"Podcasts", archiveName, "", 900 * GB, 0, false, false, true, ""},
		{"Game installers", archiveName, "", 6 * TB, 0, false, false, false, ""},
		{"Machine learning datasets", archiveName, "Training data", 49 * TB, 50 * TB, true, false, false, ""},
		{"Vinyl rips (FLAC 24-bit, needle drops, catalogued by label and year)", archiveName, "", 3_100 * GB, 0, false, false, false, ""},
		{"Mirror of the family website", archiveName, "", 12 * GB, 0, false, true, false, ""},
		{"Home videos", archiveName, "VHS and MiniDV transfers", 8 * TB, 0, false, false, false, ""},
		{"Restore here", archiveName, "", 0, 0, false, false, false, ""},
		{"Exports", archiveName, "", 400 * GB, 0, true, false, false, ""},
		{"Docker", fast.Name, "Config files of the apps", 34 * GB, 0, false, false, false, "PRIVATE"},
		{"VM images", fast.Name, "", 410 * GB, 500 * GB, false, false, false, "PRIVATE"},
		{"Scratch", fast.Name, "Fast space for editing", 380 * GB, 400 * GB, false, false, false, ""},
		{"Lightroom catalog", fast.Name, "", 96 * GB, 0, false, false, false, ""},
		{"Build cache", fast.Name, "", 52 * GB, 0, false, false, true, ""},
		{"Shared calendar", fast.Name, "", 120_000_000, 0, false, false, false, ""},
	}
	for _, sp := range specs {
		id := sp.pool + "/" + sp.name
		s.Datasets = append(s.Datasets, &Dataset{ID: id, Pool: sp.pool, ShareType: "SMB", Used: sp.used, Quota: sp.quota,
			Comments: sp.comment, Props: map[string]string{}})
		sh := &SMBShare{ID: s.NextID("smbshare"), Purpose: "DEFAULT_SHARE", Name: sp.name, Path: "/mnt/" + id, Enabled: !sp.off,
			Comment: sp.comment, Readonly: sp.readonly, Browsable: true, Audit: map[string]any{"enable": false, "watch_list": []string{}, "ignore_list": []string{}},
			Options: map[string]any{"aapl_name_mangling": false, "hostsallow": []string{}, "hostsdeny": []string{}}}
		st.SMB = append(st.SMB, sh)
		switch sp.acl {
		case "READ":
			st.ACL[strings.ToLower(sp.name)] = []map[string]any{everyoneACE("READ")}
		case "PRIVATE":
			st.ACL[strings.ToLower(sp.name)] = []map[string]any{}
		}
		if sp.nfs {
			st.NFS = append(st.NFS, &NFSShare{ID: s.NextID("nfsshare"), Path: "/mnt/" + id, Aliases: []string{}, Networks: []string{"192.168.1.0/24"},
				Hosts: []string{}, Security: []string{}, Enabled: !sp.off, Ro: sp.readonly})
		}
	}
	// The rest of each pool is apps, VMs and snapshots.
	tank.Used = 61 * TB
	archive.Used = 0
	var archUsed int64
	for _, d := range s.Datasets {
		if d.Pool == archive.Name {
			archUsed += d.Used
		}
	}
	if want := s.PoolSize(archive) * 92 / 100; want > archUsed {
		archive.Used = want - archUsed
	}
	fast.Used = 110 * GB

	// ---- people (30) and groups (8) ----
	groupNames := []string{"family", "photographers-and-videographers-collective", "finance", "guests", "kids",
		"media-team", "backup-operators", "contractors-2026-q4-temporary-access"}
	groupIDs := map[string]int{}
	for _, gname := range groupNames {
		if g := s.peopleGroupByName(gname); g != nil {
			groupIDs[gname] = g.ID
			continue
		}
		id, err := s.bigCall(sess, "group.create", map[string]any{"name": gname})
		must(id, err)
		groupIDs[gname] = id.(int)
	}
	users := []struct {
		user, full, email string
		groups            []string
		admin, locked     bool
	}{
		{"maria.goncalves", "Maria da Conceição Gonçalves-Ribeiro", "maria@familia.example", []string{"family", "finance"}, true, false},
		{"xiaoming", "王小明", "xiaoming@example.cn", []string{"family", "media-team"}, false, false},
		{"olafur", "Ólafur Ragnar Grímsson", "", []string{"guests"}, false, false},
		{"jeanbaptiste.emmanuel.zorg3rd", "Jean-Baptiste Emmanuel Zorg, Third of His Name and Keeper of the Spreadsheets", "jean-baptiste.emmanuel.zorg@a-very-long-company-domain-name.example.com", []string{"finance", "contractors-2026-q4-temporary-access"}, false, false},
		{"priya", "Priya Raghunathan", "priya@example.com", []string{"photographers-and-videographers-collective", "media-team"}, false, false},
		{"tomasz", "Tomasz Wójcik", "tomasz@example.pl", []string{"backup-operators"}, true, false},
		{"amelie", "Amélie Poulain", "", []string{"family", "kids"}, false, false},
		{"kenji", "山田 健二", "kenji@example.jp", []string{"photographers-and-videographers-collective"}, false, true},
		{"sofia", "Sofía Hernández", "sofia@example.es", []string{"family"}, false, false},
		{"liam", "Liam O'Connor", "liam@example.ie", []string{"kids"}, false, false},
		{"noah", "Noah", "", []string{"kids"}, false, false},
		{"emma", "Emma Johansson", "emma@example.se", []string{"family", "media-team"}, false, false},
		{"guest", "Guest account", "", []string{"guests"}, false, true},
		{"accountant", "External accountant (seasonal)", "books@accounting-firm.example", []string{"finance", "contractors-2026-q4-temporary-access"}, false, false},
		{"camera-uploader", "Camera upload service", "", []string{"media-team"}, false, false},
		{"ahmed", "Ahmed Al-Farsi", "ahmed@example.ae", []string{"photographers-and-videographers-collective"}, false, false},
		{"zoe", "Zoë Kravitz-Lindqvist", "", []string{"family"}, false, false},
		{"grandma", "Oma Hildegard", "hildegard@example.de", []string{"family"}, false, false},
		{"printer", "Office scanner", "", []string{}, false, false},
		{"dmitri", "Дмитрий Иванович Соколов", "dmitri@example.ru", []string{"media-team"}, false, false},
		{"chloe", "Chloé Dubois", "chloe@example.fr", []string{"family", "kids"}, false, false},
		{"ravi", "Ravi Shankar", "ravi@example.in", []string{"backup-operators"}, false, false},
		{"fatima", "Fatima Zahra Benali", "", []string{"finance"}, false, true},
		{"lucas", "Lucas Silva", "lucas@example.br", []string{"contractors-2026-q4-temporary-access"}, false, false},
		{"hannah", "Hannah Schmidt", "hannah@example.de", []string{"photographers-and-videographers-collective", "family"}, false, false},
		{"mateo", "Mateo Rossi", "", []string{"guests"}, false, false},
		{"ines", "Inês Carvalho", "ines@example.pt", []string{"family"}, false, false},
		{"backup-bot", "Nightly backup robot for the office NAS", "", []string{"backup-operators"}, false, false},
	}
	adminGroup := s.peopleGroupByName("builtin_administrators")
	for _, u := range users {
		ids := []int{}
		for _, g := range u.groups {
			ids = append(ids, groupIDs[g])
		}
		if u.admin && adminGroup != nil {
			ids = append(ids, adminGroup.ID)
		}
		args := map[string]any{"username": u.user, "full_name": u.full, "password": "demo-" + u.user, "group_create": true, "groups": ids}
		if u.email != "" {
			args["email"] = u.email
		}
		r, err := s.bigCall(sess, "user.create", args)
		must(r, err)
		if usr := s.FindUser(u.user); usr != nil {
			s.peopleSetRoles(usr)
			if u.locked {
				s.peopleSetLocked(usr, true)
			}
		}
	}

	// ---- apps (25) ----
	far := now.Add(100 * 365 * 24 * time.Hour)
	appSpecs := []struct {
		name, catalog, state string
		port                 int
		old                  bool
	}{
		{"plex", "plex", "RUNNING", 32400, true},
		{"jellyfin", "jellyfin", "RUNNING", 30013, false},
		{"immich-family-photos-and-videos-library", "immich", "RUNNING", 30041, true},
		{"nextcloud", "nextcloud", "RUNNING", 30027, false},
		{"tailscale", "tailscale", "RUNNING", 0, false},
		{"syncthing", "syncthing", "STOPPED", 20910, false},
		{"pihole", "pihole", "CRASHED", 20720, false},
		{"vaultwarden", "vaultwarden", "RUNNING", 30032, true},
		{"navidrome", "navidrome", "RUNNING", 30043, false},
		{"audiobookshelf", "audiobookshelf", "DEPLOYING", 30067, false},
		{"qbittorrent", "qbittorrent", "RUNNING", 30024, false},
		{"wg-easy", "wg-easy", "STOPPED", 30058, false},
		{"paperless-ngx", "paperless-ngx", "RUNNING", 30070, true},
		{"photoprism", "photoprism", "STOPPED", 20800, false},
		{"gitea", "gitea", "RUNNING", 30008, false},
		{"grafana", "grafana", "RUNNING", 30037, false},
		{"prometheus", "prometheus", "CRASHED", 30002, false},
		{"uptime-kuma", "uptime-kuma", "RUNNING", 31050, false},
		{"adguard-home", "adguard-home", "STOPPED", 30004, false},
		{"frigate-cameras-front-door-garden-garage", "frigate", "DEPLOYING", 30059, false},
		{"sonarr", "sonarr", "RUNNING", 30113, true},
		{"radarr", "radarr", "RUNNING", 30025, false},
		{"homepage", "homepage", "RUNNING", 30060, false},
		{"actual-budget", "actual-budget", "RUNNING", 31012, false},
		{"mealie", "mealie", "RUNNING", 30111, false},
	}
	inst := s.Installed()
	for _, a := range appSpecs {
		train := "stable"
		if catalogEntry(train, a.catalog) == nil {
			train = "community"
		}
		det, err := appDetails(train, a.catalog)
		if err != nil {
			continue
		}
		latest, _ := det["latest_version"].(string)
		ver := latest
		if a.old {
			if pv := prevVersion(latest); pv != "" {
				ver = pv
			}
		}
		vd, _ := det["versions"].(map[string]any)[ver].(map[string]any)
		if vd == nil {
			vd, _ = det["versions"].(map[string]any)[latest].(map[string]any)
			ver = latest
		}
		app := &FakeApp{Name: a.name, CatalogApp: a.catalog, Train: train, Version: ver, State: a.state, Values: map[string]any{}}
		app.HumanVersion, _ = vd["human_version"].(string)
		app.Meta, _ = vd["app_metadata"].(map[string]any)
		if a.port > 0 {
			app.Values["network"] = map[string]any{"web_port": map[string]any{"port_number": a.port, "bind_mode": "published"}}
		}
		if a.state == "DEPLOYING" {
			app.DeployUntil = far
		}
		inst[a.name] = app
	}
	inst["home-automation-bridge-for-zigbee-and-z-wave"] = &FakeApp{Name: "home-automation-bridge-for-zigbee-and-z-wave", Custom: true, State: "RUNNING",
		CatalogApp: "ix-app", Train: "stable", Version: "1.0.0", HumanVersion: "1.0.0", Values: map[string]any{},
		Compose: "services:\n  zigbee2mqtt:\n    image: koenkk/zigbee2mqtt:2.6.3\n    ports:\n      - \"8099:8080\"\n  mosquitto:\n    image: eclipse-mosquitto:2.0\n",
		Meta: map[string]any{"name": "ix-app", "title": "Custom App", "train": "stable", "version": "1.0.0", "app_version": "1.0.0",
			"description": "Your own Docker Compose app", "categories": []any{"custom"}}}

	// ---- virtual machines (12) ----
	vst := s.vms()
	vmSpecs := []struct {
		name, desc, state string
		vcpus, mem        int
		disk              int64
	}{
		{"WindowsServer2025DatacenterDomainController01", "Main domain controller for the office, do not turn off during working hours", "RUNNING", 4, 16384, 256 * GB},
		{"UbuntuDesktop", "Ubuntu 26.04 LTS", "RUNNING", 2, 8192, 64 * GB},
		{"pfSense", "Router for the lab network", "RUNNING", 2, 2048, 16 * GB},
		{"Win11Gaming", "", "STOPPED", 8, 32768, 1 * TB},
		{"DebianBuildBox", "CI runner", "SUSPENDED", 4, 4096, 128 * GB},
		{"OpenWrtTest", "", "STOPPED", 1, 256, 1 * GB},
		{"macOSSequoiaXcodeBuilds", "Builds the iOS app", "RUNNING", 6, 24576, 384 * GB},
		{"FedoraWorkstation", "Fedora 43", "STOPPED", 2, 4096, 48 * GB},
		{"TrueNASNested", "Testing upgrades before the real box", "STOPPED", 2, 8192, 32 * GB},
		{"KaliLinux", "", "STOPPED", 2, 4096, 80 * GB},
		{"FreeBSD15", "", "RUNNING", 1, 1024, 20 * GB},
		{"Alpine", "Tiny", "STOPPED", 1, 128, 2 * GB},
	}
	for i, v := range vmSpecs {
		conf := vmsDefaults()
		conf["name"], conf["description"], conf["vcpus"], conf["memory"] = v.name, v.desc, v.vcpus, v.mem
		conf["uuid"] = fmt.Sprintf("9a1c%04x-1d2c-4e5f-8a9b-%012x", i+100, i+100)
		vm := &vmsVM{ID: s.NextID("vm"), Conf: conf, State: v.state}
		if v.state != "STOPPED" {
			vm.PID = 4000 + i
		}
		vst.VMs = append(vst.VMs, vm)
		zv := fast.Name + "/vms/" + strings.ToLower(v.name) + "-disk0"
		vst.Zvols[zv] = v.disk
		for _, a := range []map[string]any{
			{"dtype": "DISK", "path": "/dev/zvol/" + zv, "type": "VIRTIO"},
			{"dtype": "NIC", "type": "VIRTIO"},
			{"dtype": "DISPLAY", "type": "SPICE", "web": true, "bind": "127.0.0.1", "resolution": "1920x1080"},
		} {
			_, _ = s.vmsCreateDevice(vst, vm.ID, 0, a)
		}
	}

	// ---- undo points and backup plans (20) ----
	bst := s.backupSt()
	daily := map[string]any{"minute": "00", "hour": "0", "dom": "*", "month": "*", "dow": "*", "begin": "00:00", "end": "23:59"}
	hourly := map[string]any{"minute": "00", "hour": "*", "dom": "*", "month": "*", "dow": "*", "begin": "00:00", "end": "23:59"}
	var tankTask int
	for i, sp := range specs[:16] {
		ds := sp.pool + "/" + sp.name
		r, err := s.bigCall(sess, "pool.snapshottask.create", map[string]any{"dataset": ds, "recursive": true, "lifetime_value": 2, "lifetime_unit": "DAY",
			"naming_schema": "openhex-hourly-%Y-%m-%d_%H-%M", "allow_empty": true, "enabled": i%5 != 4, "schedule": hourly, "exclude": []any{}})
		must(r, err)
		r, err = s.bigCall(sess, "pool.snapshottask.create", map[string]any{"dataset": ds, "recursive": true, "lifetime_value": 4, "lifetime_unit": "WEEK",
			"naming_schema": "openhex-daily-%Y-%m-%d_%H-%M", "allow_empty": true, "enabled": true, "schedule": daily, "exclude": []any{}})
		must(r, err)
		if i == 0 {
			tankTask = int(r.(map[string]any)["id"].(int))
		}
	}
	key, err := s.createCred("OpenHex backup key", "SSH_KEY_PAIR", map[string]any{"private_key": "-----BEGIN OPENSSH PRIVATE KEY-----\nZmFrZQ==\n-----END OPENSSH PRIVATE KEY-----", "public_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBig openhex"})
	must(nil, err)
	var creds []*fakeCred
	for _, c := range []struct{ name, host string }{
		{"Grandma's TrueNAS in Lisbon (fibre, usually up at night)", "nas.avo-lisboa.example.net"},
		{"Office NAS", "192.168.20.5"},
		{"Friend's box", "offline-buddy.example.org"},
		{"Hetzner storage box", "u123456.your-storagebox.example"},
	} {
		cr, err := s.createCred(c.name, "SSH_CREDENTIALS", map[string]any{"host": c.host, "port": float64(22), "username": "openhex-backup",
			"private_key": float64(key.ID), "remote_host_key": "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFake", "connect_timeout": float64(10)})
		must(nil, err)
		creds = append(creds, cr)
		s.seedRemote(c.host)
	}
	planSpecs := []struct {
		name, kind, state, errText string
		folders                    []string
		cred                       int
		ago                        time.Duration
		enabled                    bool
	}{
		{"Family photos to Grandma's", "buddy", "FINISHED", "", []string{"tank/Família", "tank/写真"}, 0, 7 * time.Hour, true},
		{"Documents to the office", "buddy", "FINISHED", "", []string{"tank/Documents"}, 1, 30 * time.Hour, true},
		{"Projects to the office", "buddy", "ERROR", "[EFAULT] ssh: connect to host 192.168.20.5 port 22: Connection timed out after waiting 30 seconds; the remote NAS may be asleep or its firewall may block port 22", []string{"tank/Projects"}, 1, 3 * time.Hour, true},
		{"Everything to the friend's box", "buddy", "ERROR", "[EFAULT] ssh: Could not resolve hostname offline-buddy.example.org: Name or service not known", []string{"tank/Documents", "tank/Kids", "tank/Scans", "tank/Recipes", "tank/Downloads"}, 2, 9 * 24 * time.Hour, true},
		{"Finance reports, encrypted, to the storage box", "buddy", "RUNNING", "", []string{"tank/Quarterly financial reports and audit working papers 2019–2026 (finance team only)"}, 3, 2 * time.Minute, true},
		{"Music to Grandma's", "buddy", "FINISHED", "", []string{"tank/Musik & Hörbücher"}, 0, 26 * 24 * time.Hour, true},
		{"Фотографии в офис", "buddy", "PENDING", "", []string{"tank/Фотографии"}, 1, 0, true},
		{"Time Machine to the storage box", "buddy", "FINISHED", "", []string{"tank/Time Machine"}, 3, 20 * time.Hour, false},
		{"Surveillance to the office", "buddy", "FINISHED", "", []string{"tank/Surveillance"}, 1, 4 * time.Hour, true},
		{"Software to Grandma's", "buddy", "FINISHED", "", []string{"tank/Software"}, 0, 40 * time.Hour, true},
		{"Kids to the friend's box", "buddy", "ERROR", "[EFAULT] Target dataset does not have snapshots but has data and replication from scratch is not allowed", []string{"tank/Kids"}, 2, 3 * 24 * time.Hour, true},
		{"Public to the office", "buddy", "PENDING", "", []string{"tank/Public"}, 1, 0, false},
		{"Copy photos to the archive pool", "local", "FINISHED", "", []string{"tank/Família", "tank/写真"}, -1, 5 * time.Hour, true},
		{"Copy documents to the archive pool", "local", "FINISHED", "", []string{"tank/Documents"}, -1, 50 * time.Hour, true},
		{"Copy projects to the archive pool", "local", "ERROR", "[ENOSPC] cannot receive new filesystem stream: out of space", []string{"tank/Projects"}, -1, 12 * time.Hour, true},
		{"Copy scans to the archive pool", "local", "FINISHED", "", []string{"tank/Scans"}, -1, 2 * time.Hour, true},
		{"Copy home videos to tank", "local", "PENDING", "", []string{archiveName + "/Home videos"}, -1, 0, true},
		{"Copy VM images to the archive pool", "local", "FINISHED", "", []string{fast.Name + "/VM images"}, -1, 15 * 24 * time.Hour, true},
		{"OpenHex restore: Documents from the office", "restore", "FINISHED", "", []string{"tank/Documents"}, 1, 6 * 24 * time.Hour, true},
		{"OpenHex restore: Photos from Grandma's", "restore", "ERROR", "[EFAULT] Permission denied (publickey)", []string{"tank/Família"}, 0, 2 * 24 * time.Hour, true},
	}
	for _, p := range planSpecs {
		d := replDefaults()
		srcs := []any{}
		for _, f := range p.folders {
			srcs = append(srcs, f)
		}
		d["name"], d["recursive"], d["auto"], d["enabled"] = p.name, true, p.kind != "restore", p.enabled
		d["retention_policy"], d["source_datasets"] = "SOURCE", srcs
		d["also_include_naming_schema"] = []any{"openhex-daily-%Y-%m-%d_%H-%M", "openhex-hourly-%Y-%m-%d_%H-%M"}
		switch p.kind {
		case "buddy":
			d["direction"], d["transport"], d["ssh_credentials"] = "PUSH", "SSH", float64(creds[p.cred].ID)
			d["target_dataset"] = "backup/openhex-backups/" + s.Hostname
			d["schedule"] = map[string]any{"minute": "30", "hour": "2", "dom": "*", "month": "*", "dow": "*", "begin": "00:00", "end": "23:59"}
		case "local":
			d["direction"], d["transport"] = "PUSH", "LOCAL"
			target := archiveName + "/openhex-copies"
			if strings.HasPrefix(p.folders[0], archiveName) {
				target = "tank/openhex-copies"
			}
			d["target_dataset"] = target
			d["schedule"] = map[string]any{"minute": "0", "hour": "3", "dom": "*", "month": "*", "dow": "*", "begin": "00:00", "end": "23:59"}
		case "restore":
			d["direction"], d["transport"], d["ssh_credentials"] = "PULL", "SSH", float64(creds[p.cred].ID)
			d["source_datasets"] = []any{"backup/openhex-backups/" + s.Hostname + "/" + p.folders[0]}
			d["target_dataset"] = p.folders[0] + " (restored)"
			d["naming_schema"] = []any{"openhex-daily-%Y-%m-%d_%H-%M"}
			d["also_include_naming_schema"] = []any{}
		}
		r := &fakeRepl{ID: s.NextID("replication"), Data: d, TaskIDs: []int{}, State: map[string]any{"state": "PENDING"}}
		if p.kind == "buddy" && p.folders[0] == "tank/Família" && tankTask > 0 {
			r.TaskIDs = []int{tankTask}
		}
		bst.Repls = append(bst.Repls, r)
		if p.state != "PENDING" {
			s.BackupSetReplicationState(r.ID, p.state, now.Add(-p.ago), p.errText)
		}
		if p.state == "RUNNING" {
			j := &Job{ID: s.NextID("job"), Method: "replication.run", Arguments: []any{r.ID}, State: "RUNNING", TimeAt: now.Add(-p.ago),
				Progress: map[string]any{"percent": 37, "description": "Sending tank/Quarterly financial reports… (412 GB of 1.1 TB)"}}
			s.Jobs = append(s.Jobs, j)
			r.LastJob = j.ID
		}
	}

	// ---- network ports (8) ----
	sys := s.Sys()
	sys.Ifaces = []*SysIface{
		{Name: "eno1", MAC: "3c:ec:ef:a0:00:01", Link: true, DHCP: true, DHCPAddr: "192.168.1.50", Desc: "Onboard 1 GbE, to the main switch"},
		{Name: "eno2", MAC: "3c:ec:ef:a0:00:02", Link: false},
		{Name: "eno3", MAC: "3c:ec:ef:a0:00:03", Link: true, Aliases: []SysAlias{{Type: "INET", Address: "10.10.10.2", Netmask: 24}}, Desc: "Camera VLAN"},
		{Name: "eno4", MAC: "3c:ec:ef:a0:00:04", Link: false, Desc: "Spare"},
		{Name: "enp65s0f0", MAC: "b4:96:91:12:ab:c0", Link: true, Aliases: []SysAlias{
			{Type: "INET", Address: "192.168.20.10", Netmask: 24}, {Type: "INET", Address: "192.168.20.11", Netmask: 24},
			{Type: "INET6", Address: "fd12:3456:789a:1::10", Netmask: 64}}, Desc: "Intel X710 10 GbE port 1, direct link to the editing workstation in the studio upstairs"},
		{Name: "enp65s0f1", MAC: "b4:96:91:12:ab:c1", Link: true, DHCP: true, DHCPAddr: "172.16.0.20"},
		{Name: "enp66s0f0np0", MAC: "0c:42:a1:55:66:70", Link: false, Desc: "Mellanox 25 GbE (no cable yet)"},
		{Name: "enp66s0f1np1", MAC: "0c:42:a1:55:66:71", Link: false},
	}

	// ---- alerts and activity (150) ----
	klasses := []struct{ klass, level, text string }{
		{"PoolDegraded", "CRITICAL", "Pool fast-apps-nvme state is DEGRADED: One or more devices are faulted in response to persistent errors. Sufficient replicas exist for the pool to continue functioning in a degraded state."},
		{"PoolUSAGE", "CRITICAL", "Space usage for pool \"" + archiveName + "\" is 92%. Optimal pool performance requires used space remain below 80%."},
		{"SMART", "CRITICAL", "Device: /dev/" + tankDisks[7] + " [SAT], 19 Currently unreadable (pending) sectors."},
		{"DiskTemperatureTooHot", "WARNING", "Disk " + archiveDisks[4] + " is 58 °C, above its critical temperature of 55 °C."},
		{"ReplicationFailed", "ERROR", "Replication \"Projects to the office\" failed: ssh: connect to host 192.168.20.5 port 22: Connection timed out"},
		{"ReplicationFailed2", "ERROR", "Replication \"Everything to the friend's box\" failed: Could not resolve hostname offline-buddy.example.org"},
		{"AppCrashed", "WARNING", "Application pihole is crashed. Check its logs for details."},
		{"AppCrashed2", "WARNING", "Application prometheus is crashed. Check its logs for details."},
		{"ScrubNotRun", "WARNING", "Scrub of pool \"" + archiveName + "\" has not run for 61 days."},
		{"QuotaCritical", "WARNING", "Quota exceeded on dataset tank/Projects. Used 97.50% (7.8 TB of 8 TB)."},
	}
	for _, k := range klasses {
		s.AddAlert(k.klass, k.level, k.text)
	}
	notes := []string{
		"Snapshot task for %s took %d minutes longer than usual. No action is needed unless it keeps happening.",
		"SMB client 192.168.1.%[2]d used an old protocol version to open %[1]s.",
		"Scheduled S.M.A.R.T. test of %[1]s was skipped because the disk was busy (%[2]d).",
		"Certificate for the web interface expires in %[2]d days.",
	}
	for i := 0; i < 40; i++ {
		lvl := []string{"INFO", "WARNING", "NOTICE", "ERROR"}[i%4]
		sp := specs[i%len(specs)]
		a := &Alert{UUID: fmt.Sprintf("big-%03d", i), Klass: fmt.Sprintf("BigDemo%d", i), Level: lvl, Dismissed: i%5 != 0,
			Time: now.Add(-time.Duration(i*7+3) * time.Hour),
			Text: fmt.Sprintf(notes[i%len(notes)], sp.pool+"/"+sp.name, 3+i)}
		s.Alerts = append(s.Alerts, a)
	}
	for i, a := range s.Alerts {
		if a.Time.After(now.Add(-time.Minute)) {
			a.Time = now.Add(-time.Duration(i*37+5) * time.Minute)
		}
	}
	methods := []struct {
		m    string
		args []any
		err  string
	}{
		{"replication.run", []any{1}, ""},
		{"pool.scrub.scrub", []any{"tank", "START"}, ""},
		{"app.upgrade", []any{"jellyfin"}, ""},
		{"replication.run", []any{3}, "[EFAULT] ssh: connect to host 192.168.20.5 port 22: Connection timed out"},
		{"app.create", []any{map[string]any{"app_name": "mealie"}}, ""},
		{"disk.wipe", []any{freeDisks[2], "QUICK"}, ""},
		{"pool.dataset.create", []any{map[string]any{"name": "tank/Scans"}}, ""},
		{"app.stop", []any{"syncthing"}, ""},
		{"update.download", []any{}, ""},
		{"app.update", []any{"pihole", map[string]any{}}, "[EFAULT] Failed 'up' action for 'pihole' app: port 53 is already in use"},
	}
	for i := 0; i < 60; i++ {
		m := methods[i%len(methods)]
		s.addPastJob(m.m, m.args, now.Add(-time.Duration(i*5+1)*time.Hour), time.Duration(1+i%9)*time.Minute, m.err)
	}
	for i := 0; i < 40; i++ {
		u := users[i%len(users)]
		ok := i%6 != 5
		var data map[string]any
		if ok {
			data = map[string]any{"credentials": map[string]any{"type": "LOGIN_PASSWORD", "data": map[string]any{"username": u.user}}, "error": nil}
		} else {
			data = map[string]any{"credentials": nil, "error": "Invalid username or password"}
		}
		s.AddAudit(now.Add(-time.Duration(i*3+2)*time.Hour), u.user, fmt.Sprintf("192.168.1.%d", 20+i), "AUTHENTICATION", data, ok)
	}
}
