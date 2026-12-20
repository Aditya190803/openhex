package fake

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Storage methods of the stand-in TrueNAS: integrity checks (scrubs) and
// their schedules, replacing and adding disks, spares, export and import,
// wiping disks and the boot pool. pool.query / pool.create live in pools.go.

// ScrubTask is a pool.scrub schedule.
type ScrubTask struct {
	ID          int               `json:"id"`
	Pool        int               `json:"pool"`
	PoolName    string            `json:"pool_name"`
	Threshold   int               `json:"threshold"`
	Description string            `json:"description"`
	Schedule    map[string]string `json:"schedule"`
	Enabled     bool              `json:"enabled"`
}

type exportedPool struct {
	GUID     string
	Pool     Pool
	Datasets []Dataset
}

// storageState is kept in s.Ext["storage.state"].
type storageState struct {
	Tasks    []*ScrubTask
	Seen     map[int]bool    // pools that already got their default scrub task
	Exported []*exportedPool // pools that were disconnected and can be imported again
	Dirty    map[string]bool // disks with old pool labels on them
	ScrubGen map[string]int  // bumped when a scrub is stopped
	// NotUpgraded are pools (by name) that do not use every ZFS feature
	// yet, as after a TrueNAS update; pool.upgrade clears them.
	NotUpgraded map[string]bool
}

// storage returns the storage feature's fake state. Call with Mu held.
func (s *Server) storage() *storageState {
	if st, ok := s.Ext["storage.state"].(*storageState); ok {
		return st
	}
	st := &storageState{Seen: map[int]bool{}, Dirty: map[string]bool{}, ScrubGen: map[string]int{}, NotUpgraded: map[string]bool{}}
	s.Ext["storage.state"] = st
	return st
}

// ensureScrubTasks gives every pool the default weekly-look, 35-day check
// that TrueNAS creates with a pool.
func (s *Server) ensureScrubTasks() {
	st := s.storage()
	for _, p := range s.Pools {
		if st.Seen[p.ID] {
			continue
		}
		st.Seen[p.ID] = true
		st.Tasks = append(st.Tasks, &ScrubTask{ID: s.NextID("scrubtask"), Pool: p.ID, Threshold: 35, Enabled: true,
			Schedule: map[string]string{"minute": "00", "hour": "00", "dom": "*", "month": "*", "dow": "7"}})
	}
	keep := st.Tasks[:0]
	for _, t := range st.Tasks {
		if p := s.poolByID(t.Pool); p != nil {
			t.PoolName = p.Name
			keep = append(keep, t)
		}
	}
	st.Tasks = keep
}

func (s *Server) poolByID(id int) *Pool {
	for _, p := range s.Pools {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (s *Server) is27() bool { return strings.Contains(s.Version, "-27.") }

func (s *Server) findDiskByIdent(id string) *Disk {
	for _, d := range s.Disks {
		if d.Identifier == id || d.Name == id || d.Devname == id {
			return d
		}
	}
	return nil
}

// memberRef points at one disk inside a pool's layout.
type memberRef struct {
	vdev  int // index in Data, -1 for a spare
	index int
}

func matchLabel(name, label string) bool {
	return label == name || label == name+"1" || label == fakeGUID("disk:"+name) || label == "/dev/"+name || label == "/dev/disk/by-partuuid/"+name
}

func findMemberRef(p *Pool, label string) (memberRef, string, bool) {
	for vi, v := range p.Data {
		for di, n := range v.Disks {
			if matchLabel(n, label) {
				return memberRef{vi, di}, n, true
			}
		}
	}
	for i, n := range p.Spares {
		if matchLabel(n, label) {
			return memberRef{-1, i}, n, true
		}
	}
	return memberRef{}, "", false
}

// vdevName is the name pool.query shows for a disk group (see PoolEntry).
func vdevName(v Vdev, i int) string {
	name := strings.ToLower(v.Type)
	if v.Type != "MIRROR" {
		name = "raidz" + strings.TrimPrefix(v.Type, "RAIDZ")
	}
	return name + "-" + itoa(i)
}

func (s *Server) checkFreeDisks(prefix string, names []string) error {
	seen := map[string]bool{}
	for _, n := range names {
		d := s.FindDisk(n)
		if d == nil {
			return Errorf("%s: disk %s not found", prefix, n)
		}
		if d.Pool != nil || seen[n] {
			return Errorf("%s: disk %s is already in use", prefix, n)
		}
		seen[n] = true
	}
	return nil
}

func (s *Server) startScrub(p *Pool, method string) (any, error) {
	if p.ScrubRunning {
		return nil, Errorf("%s: a scrub is already in progress on pool %s", method, p.Name)
	}
	st := s.storage()
	p.ScrubRunning = true
	gen := st.ScrubGen[p.Name]
	name := p.Name
	delay := s.JobDelay * 8
	return s.StartJob(method, func() (any, error) {
		time.Sleep(delay)
		s.Mu.Lock()
		defer s.Mu.Unlock()
		pl := s.FindPool(name)
		if pl == nil || s.storage().ScrubGen[name] != gen {
			return nil, nil
		}
		pl.ScrubRunning = false
		pl.Scrubbed = time.Now()
		return nil, nil
	}), nil
}

func (s *Server) stopScrub(p *Pool, method string) (any, error) {
	if p.ScrubRunning {
		s.storage().ScrubGen[p.Name]++
		p.ScrubRunning = false
	}
	return s.StartJob(method, func() (any, error) { return nil, nil }), nil
}

func init() {
	// ---- pool feature upgrade ----

	// After a TrueNAS update the pools may not use every feature
	// (bootEnvStarted in apifix.go marks them).
	Seed(func(s *Server) {
		// pool.query (pools.go) says every pool is upgraded; answer
		// extra.is_upgraded from the state here, as TrueNAS does.
		wrapMethod("storage.is_upgraded", "pool.query", func(base Method) Method {
			return func(s *Server, sess *Session, p []json.RawMessage) (any, error) {
				res, err := base(s, sess, p)
				var opts struct {
					Extra struct {
						IsUpgraded bool `json:"is_upgraded"`
					} `json:"extra"`
				}
				_ = Arg(p, 1, &opts)
				if err != nil || !opts.Extra.IsUpgraded {
					return res, err
				}
				mark := func(row map[string]any) {
					if n, ok := row["name"].(string); ok {
						row["is_upgraded"] = !s.storage().NotUpgraded[n]
					}
				}
				switch v := res.(type) {
				case []map[string]any:
					for _, r := range v {
						mark(r)
					}
				case map[string]any:
					mark(v)
				}
				return res, nil
			}
		})
	})
	Register("pool.upgrade", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		if err := Arg(p, 0, &id); err != nil {
			return nil, err
		}
		pl := s.poolByID(id)
		if pl == nil {
			return nil, Errorf("[ENOENT] pool.upgrade: pool with database id %d does not exist", id)
		}
		delete(s.storage().NotUpgraded, pl.Name)
		return true, nil
	})

	// ---- integrity checks ----

	Register("pool.scrub", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		action := "START"
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &action)
		pl := s.poolByID(id)
		if pl == nil {
			return nil, Errorf("pool.scrub: pool %d does not exist", id)
		}
		switch action {
		case "START":
			return s.startScrub(pl, "pool.scrub")
		case "STOP", "PAUSE":
			return s.stopScrub(pl, "pool.scrub")
		}
		return nil, Errorf("pool_scrub.action: invalid action %s", action)
	})

	// TrueNAS 27 only; 25.10 answers that the method does not exist.
	Register("zpool.scrub.run", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		if !s.is27() {
			return nil, Errorf("Method does not exist: zpool.scrub.run")
		}
		a := struct {
			PoolName  string `json:"pool_name"`
			ScanType  string `json:"scan_type"`
			Action    string `json:"action"`
			Threshold int    `json:"threshold"`
		}{ScanType: "SCRUB", Action: "START", Threshold: 35}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		pl := s.FindPool(a.PoolName)
		if pl == nil {
			return nil, Errorf("zpool.scrub.run: pool %s does not exist", a.PoolName)
		}
		switch a.Action {
		case "START":
			due := pl.Scrubbed.IsZero() || time.Since(pl.Scrubbed) > time.Duration(a.Threshold-1)*24*time.Hour
			if pl.ScrubRunning || !due {
				return s.StartJob("zpool.scrub.run", func() (any, error) { return nil, nil }), nil // silently skipped
			}
			return s.startScrub(pl, "zpool.scrub.run")
		case "PAUSE", "CANCEL":
			return s.stopScrub(pl, "zpool.scrub.run")
		}
		return nil, Errorf("zpool_scrub_run.action: invalid action %s", a.Action)
	})

	Register("pool.scrub.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		s.ensureScrubTasks()
		return Query(s.storage().Tasks, filters, opts)
	})
	Register("pool.scrub.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		s.ensureScrubTasks()
		var a map[string]any
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		id, _ := a["pool"].(float64)
		pl := s.poolByID(int(id))
		if pl == nil {
			return nil, Errorf("pool_scrub_create.pool: pool not found")
		}
		for _, t := range s.storage().Tasks {
			if t.Pool == pl.ID {
				return nil, Errorf("pool_scrub_create.pool: a scrub task for this pool already exists")
			}
		}
		t := &ScrubTask{ID: s.NextID("scrubtask"), Pool: pl.ID, PoolName: pl.Name, Threshold: 35, Enabled: true,
			Schedule: map[string]string{"minute": "00", "hour": "00", "dom": "*", "month": "*", "dow": "7"}}
		if err := applyScrubTask(t, a); err != nil {
			return nil, err
		}
		s.storage().Tasks = append(s.storage().Tasks, t)
		return t, nil
	})
	Register("pool.scrub.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		s.ensureScrubTasks()
		var id int
		var a map[string]any
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		for _, t := range s.storage().Tasks {
			if t.ID == id {
				if err := applyScrubTask(t, a); err != nil {
					return nil, err
				}
				return t, nil
			}
		}
		return nil, Errorf("pool.scrub.update: scrub task %d does not exist", id)
	})
	Register("pool.scrub.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		s.ensureScrubTasks()
		var id int
		_ = Arg(p, 0, &id)
		st := s.storage()
		for i, t := range st.Tasks {
			if t.ID == id {
				st.Tasks = append(st.Tasks[:i], st.Tasks[i+1:]...)
				return true, nil
			}
		}
		return nil, Errorf("pool.scrub.delete: scrub task %d does not exist", id)
	})

	// ---- disks in pools ----

	Register("pool.replace", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var o struct {
			Label string `json:"label"`
			Disk  string `json:"disk"`
			Force bool   `json:"force"`
		}
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &o); err != nil {
			return nil, err
		}
		pl := s.poolByID(id)
		if pl == nil {
			return nil, Errorf("pool.replace: pool %d does not exist", id)
		}
		nd := s.findDiskByIdent(o.Disk)
		if nd == nil {
			return nil, Errorf("options.disk: Disk %q not found.", o.Disk)
		}
		if nd.Pool != nil {
			return nil, Errorf("options.disk: Disk %q is in use by zpool %q.", o.Disk, *nd.Pool)
		}
		if s.storage().Dirty[nd.Name] && !o.Force {
			return nil, Errorf("options.force: Disk %q is not clean, partitions were found. Force must be specified.", o.Disk)
		}
		ref, old, ok := findMemberRef(pl, o.Label)
		if !ok {
			return nil, Errorf("options.label: Label %s not found.", o.Label)
		}
		newName, poolName := nd.Name, pl.Name
		return s.StartJob("pool.replace", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			pl := s.FindPool(poolName)
			nd := s.FindDisk(newName)
			if pl == nil || nd == nil || nd.Pool != nil {
				return nil, Errorf("The pool or the new disk changed while replacing")
			}
			if ref.vdev < 0 {
				pl.Spares[ref.index] = newName
			} else {
				pl.Data[ref.vdev].Disks[ref.index] = newName
			}
			nd.Pool = &pl.Name
			delete(s.storage().Dirty, newName)
			if od := s.FindDisk(old); od != nil {
				od.Pool = nil
				if od.Faulted {
					// Someone pulls the broken disk out of the box.
					s.removeDisk(old)
				}
			}
			if s.PoolStatus(pl) == "ONLINE" {
				s.ClearAlert("VolumeStatus")
			}
			return true, nil
		}), nil
	})

	Register("pool.attach", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var o struct {
			Target string `json:"target_vdev"`
			Disk   string `json:"new_disk"`
		}
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &o); err != nil {
			return nil, err
		}
		pl := s.poolByID(id)
		if pl == nil {
			return nil, Errorf("pool.attach: pool %d does not exist", id)
		}
		if err := s.checkFreeDisks("pool_attach.new_disk", []string{o.Disk}); err != nil {
			return nil, err
		}
		vi, di := -1, -1
		for i, v := range pl.Data {
			if v.Type == "STRIPE" {
				for j, n := range v.Disks {
					if matchLabel(n, o.Target) {
						vi, di = i, j
					}
				}
			} else if vdevName(v, i) == o.Target || fakeGUID(pl.Name+":vdev:"+itoa(i)) == o.Target {
				vi = i
			}
		}
		if vi < 0 {
			return nil, Errorf("pool_attach.target_vdev: Unable to locate VDEV")
		}
		poolName, disk := pl.Name, o.Disk
		return s.StartJob("pool.attach", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			pl := s.FindPool(poolName)
			d := s.FindDisk(disk)
			if pl == nil || d == nil || d.Pool != nil || vi >= len(pl.Data) {
				return nil, Errorf("The pool or the disk changed while attaching")
			}
			v := &pl.Data[vi]
			if v.Type == "STRIPE" {
				if di >= len(v.Disks) {
					return nil, Errorf("The pool changed while attaching")
				}
				single := v.Disks[di]
				v.Disks = append(v.Disks[:di:di], v.Disks[di+1:]...)
				pl.Data = append(pl.Data, Vdev{Type: "MIRROR", Disks: []string{single, disk}})
				if len(v.Disks) == 0 {
					pl.Data = append(pl.Data[:vi], pl.Data[vi+1:]...)
				}
			} else {
				v.Disks = append(v.Disks, disk)
			}
			d.Pool = &pl.Name
			delete(s.storage().Dirty, disk)
			return nil, nil
		}), nil
	})

	Register("pool.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var a struct {
			Topology *struct {
				Data   []Vdev   `json:"data"`
				Spares []string `json:"spares"`
			} `json:"topology"`
			Autotrim string `json:"autotrim"`
		}
		_ = Arg(p, 0, &id)
		if err := Arg(p, 1, &a); err != nil {
			return nil, err
		}
		pl := s.poolByID(id)
		if pl == nil {
			return nil, Errorf("pool.update: pool %d does not exist", id)
		}
		var all []string
		if t := a.Topology; t != nil {
			all = append(all, t.Spares...)
			for _, v := range t.Data {
				min := map[string]int{"STRIPE": 1, "MIRROR": 2, "RAIDZ1": 3, "RAIDZ2": 4, "RAIDZ3": 5}[v.Type]
				if min == 0 {
					return nil, Errorf("pool_update.topology.data: unknown vdev type %s", v.Type)
				}
				if len(v.Disks) < min {
					return nil, Errorf("pool_update.topology.data: %s needs at least %d disks", v.Type, min)
				}
				all = append(all, v.Disks...)
			}
		}
		if err := s.checkFreeDisks("pool_update.topology", all); err != nil {
			return nil, err
		}
		poolName := pl.Name
		return s.StartJob("pool.update", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			pl := s.FindPool(poolName)
			if pl == nil {
				return nil, Errorf("The pool went away")
			}
			if t := a.Topology; t != nil {
				pl.Data = append(pl.Data, t.Data...)
				pl.Spares = append(pl.Spares, t.Spares...)
			}
			for _, n := range all {
				s.FindDisk(n).Pool = &pl.Name
				delete(s.storage().Dirty, n)
			}
			return s.PoolEntry(pl), nil
		}), nil
	})

	Register("pool.remove", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var o struct {
			Label string `json:"label"`
		}
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &o)
		pl := s.poolByID(id)
		if pl == nil {
			return nil, Errorf("pool.remove: pool %d does not exist", id)
		}
		ref, name, ok := findMemberRef(pl, o.Label)
		if !ok {
			return nil, Errorf("options.label: Label %s not found on this pool.", o.Label)
		}
		if ref.vdev >= 0 {
			return nil, Errorf("options.label: The stand-in TrueNAS can only remove spares.")
		}
		poolName := pl.Name
		return s.StartJob("pool.remove", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			pl := s.FindPool(poolName)
			if pl == nil {
				return nil, Errorf("The pool went away")
			}
			keep := []string{}
			for _, n := range pl.Spares {
				if n != name {
					keep = append(keep, n)
				}
			}
			pl.Spares = keep
			if d := s.FindDisk(name); d != nil {
				d.Pool = nil
				s.storage().Dirty[name] = true
			}
			return nil, nil
		}), nil
	})

	// ---- export and import ----

	Register("pool.export", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id int
		var o struct {
			Cascade        bool `json:"cascade"`
			RestartService bool `json:"restart_services"`
			Destroy        bool `json:"destroy"`
		}
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &o)
		pl := s.poolByID(id)
		if pl == nil {
			return nil, Errorf("pool.export: pool %d does not exist", id)
		}
		poolName := pl.Name
		return s.StartJob("pool.export", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			pl := s.FindPool(poolName)
			if pl == nil {
				return nil, Errorf("The pool went away")
			}
			st := s.storage()
			ex := &exportedPool{GUID: "1234567890" + itoa(pl.ID), Pool: *pl}
			keepDS := s.Datasets[:0]
			for _, d := range s.Datasets {
				if d.Pool == poolName {
					ex.Datasets = append(ex.Datasets, *d)
				} else {
					keepDS = append(keepDS, d)
				}
			}
			s.Datasets = keepDS
			keep := s.Pools[:0]
			for _, x := range s.Pools {
				if x.Name != poolName {
					keep = append(keep, x)
				}
			}
			s.Pools = keep
			for _, d := range s.Disks {
				if d.Pool != nil && *d.Pool == poolName {
					d.Pool = nil
					st.Dirty[d.Name] = true
				}
			}
			if dp, _ := s.Ext["docker.pool"].(string); dp == poolName {
				delete(s.Ext, "docker.pool")
			}
			if !o.Destroy {
				ex.Pool.Data = append([]Vdev(nil), pl.Data...)
				st.Exported = append(st.Exported, ex)
			}
			if len(s.Pools) == 0 {
				s.AddAlert("NoPools", "INFO", "No storage pools are set up yet.")
			}
			return nil, nil
		}), nil
	})

	Register("pool.import_find", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		return s.StartJob("pool.import_find", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			out := []map[string]any{}
			for _, ex := range s.storage().Exported {
				if s.exportedIntact(ex) {
					out = append(out, map[string]any{"name": ex.Pool.Name, "guid": ex.GUID, "status": "ONLINE", "hostname": s.Hostname})
				}
			}
			return out, nil
		}), nil
	})

	Register("pool.import_pool", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			GUID string  `json:"guid"`
			Name *string `json:"name"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		var ex *exportedPool
		for _, e := range s.storage().Exported {
			if e.GUID == a.GUID && s.exportedIntact(e) {
				ex = e
			}
		}
		if ex == nil {
			return nil, Errorf("import_pool.guid: Pool with GUID %s not found", a.GUID)
		}
		name := ex.Pool.Name
		if a.Name != nil && *a.Name != "" {
			name = *a.Name
		}
		if !poolNameRE.MatchString(name) {
			return nil, Errorf("import_pool.name: Invalid pool name")
		}
		if s.FindPool(name) != nil {
			return nil, Errorf("import_pool.name: A pool with this name already exists.")
		}
		guid := a.GUID
		return s.StartJob("pool.import_pool", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			st := s.storage()
			var ex *exportedPool
			rest := st.Exported[:0]
			for _, e := range st.Exported {
				if e.GUID == guid && ex == nil {
					ex = e
				} else {
					rest = append(rest, e)
				}
			}
			st.Exported = rest
			if ex == nil || !s.exportedIntact(ex) || s.FindPool(name) != nil {
				return nil, Errorf("The pool can no longer be imported")
			}
			pl := ex.Pool
			oldName := pl.Name
			pl.ID, pl.Name, pl.ScrubRunning = s.NextID("pool"), name, false
			s.Pools = append(s.Pools, &pl)
			for _, n := range poolDisks(&pl) {
				s.FindDisk(n).Pool = &pl.Name
				delete(st.Dirty, n)
			}
			for _, d := range ex.Datasets {
				d := d
				d.ID = name + strings.TrimPrefix(d.ID, oldName)
				d.Pool = name
				s.Datasets = append(s.Datasets, &d)
			}
			s.ClearAlert("NoPools")
			return true, nil
		}), nil
	})

	Register("pool.validate_name", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var name string
		_ = Arg(p, 0, &name)
		if !poolNameRE.MatchString(name) {
			return nil, Errorf("pool_name: Invalid pool name")
		}
		return true, nil
	})

	// ---- disks ----

	Register("disk.wipe", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var dev, mode string
		_ = Arg(p, 0, &dev)
		_ = Arg(p, 1, &mode)
		switch mode {
		case "QUICK", "FULL", "FULL_RANDOM":
		default:
			return nil, Errorf("disk_wipe.mode: Invalid choice %q", mode)
		}
		name := strings.TrimPrefix(dev, "/dev/")
		d := s.FindDisk(name)
		if d == nil {
			return nil, Errorf("disk_wipe.dev: Disk %s not found", dev)
		}
		if d.Pool != nil {
			return nil, Errorf("disk_wipe.dev: Disk %s is in use by pool %s", name, *d.Pool)
		}
		return s.StartJob("disk.wipe", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			st := s.storage()
			delete(st.Dirty, name)
			// Wiping a disk of a disconnected pool means that pool can't come back.
			keep := st.Exported[:0]
			for _, e := range st.Exported {
				if !containsStr(poolDisks(&e.Pool), name) {
					keep = append(keep, e)
				}
			}
			st.Exported = keep
			return nil, nil
		}), nil
	})

	// ---- boot pool ----

	Register("boot.get_disks", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		out := []string{}
		for _, d := range s.Disks {
			if d.Pool != nil && *d.Pool == "boot-pool" {
				out = append(out, d.Name)
			}
		}
		return out, nil
	})
	Register("boot.get_state", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		data := []any{}
		var size int64
		for _, d := range s.Disks {
			if d.Pool != nil && *d.Pool == "boot-pool" {
				n := diskNode(d, d.Name)
				n["device"], n["path"], n["guid"] = d.Name+"p3", "/dev/"+d.Name+"p3", fmt.Sprintf("9%017d", len(data)+1)
				data = append(data, n)
				size = d.Size - 1<<30
			}
		}
		status := "ONLINE"
		if len(data) == 0 {
			status = "UNAVAIL"
		}
		used := int64(3200) << 20
		scrubbed := s.Started.Add(-2 * 24 * time.Hour)
		return map[string]any{
			"name": "boot-pool", "path": "/", "status": status, "healthy": status == "ONLINE", "warning": false,
			"status_code": nil, "status_detail": nil, "size": size, "allocated": used, "free": size - used,
			"scan": map[string]any{"function": "SCRUB", "state": "FINISHED", "errors": 0, "percentage": 100,
				"end_time": map[string]any{"$date": scrubbed.UnixMilli()}},
			"expand": nil, "all_sed": false,
			"topology": map[string]any{"data": data, "log": []any{}, "cache": []any{}, "spare": []any{}, "special": []any{}, "dedup": []any{}},
		}, nil
	})
}

// poolDisks lists every disk of a pool layout, spares too.
func poolDisks(p *Pool) []string {
	out := append([]string{}, p.Spares...)
	for _, v := range p.Data {
		out = append(out, v.Disks...)
	}
	return out
}

// exportedIntact reports whether all disks of a disconnected pool are still
// there and unused. Call with Mu held.
func (s *Server) exportedIntact(e *exportedPool) bool {
	for _, n := range poolDisks(&e.Pool) {
		d := s.FindDisk(n)
		if d == nil || d.Pool != nil {
			return false
		}
	}
	return true
}

func (s *Server) removeDisk(name string) {
	keep := s.Disks[:0]
	for _, d := range s.Disks {
		if d.Name != name {
			keep = append(keep, d)
		}
	}
	s.Disks = keep
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func applyScrubTask(t *ScrubTask, a map[string]any) error {
	if v, ok := a["threshold"].(float64); ok {
		if v < 0 {
			return Errorf("pool_scrub.threshold: must be 0 or more")
		}
		t.Threshold = int(v)
	}
	if v, ok := a["enabled"].(bool); ok {
		t.Enabled = v
	}
	if v, ok := a["description"].(string); ok {
		t.Description = v
	}
	if sch, ok := a["schedule"].(map[string]any); ok {
		for _, k := range []string{"minute", "hour", "dom", "month", "dow"} {
			if v, ok := sch[k].(string); ok {
				t.Schedule[k] = v
			}
		}
	}
	return nil
}

// ExportedPoolOf names the disconnected pool whose label is on disk name,
// or returns nil, for disk.details' exported_zpool. Call with Mu held.
func (s *Server) ExportedPoolOf(name string) *string {
	for _, ex := range s.storage().Exported {
		for _, v := range ex.Pool.Data {
			for _, n := range v.Disks {
				if n == name {
					pn := ex.Pool.Name
					return &pn
				}
			}
		}
		for _, n := range ex.Pool.Spares {
			if n == name {
				pn := ex.Pool.Name
				return &pn
			}
		}
	}
	return nil
}

// SetPoolUpgraded says whether a pool uses every ZFS feature (tests).
// Call with Mu held.
func (s *Server) SetPoolUpgraded(name string, upgraded bool) {
	if upgraded {
		delete(s.storage().NotUpgraded, name)
	} else {
		s.storage().NotUpgraded[name] = true
	}
}
