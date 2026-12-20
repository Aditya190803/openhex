package fake

import (
	"encoding/json"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Base pool, dataset and Docker methods. Other features build on these.

// UsableBytes estimates usable space of a pool layout (before ZFS overhead).
func UsableBytes(vdevs []Vdev, sizeOf func(string) int64) int64 {
	var total int64
	for _, v := range vdevs {
		if len(v.Disks) == 0 {
			continue
		}
		min := sizeOf(v.Disks[0])
		var sum int64
		for _, d := range v.Disks {
			sz := sizeOf(d)
			sum += sz
			if sz < min {
				min = sz
			}
		}
		n := int64(len(v.Disks))
		switch v.Type {
		case "STRIPE":
			total += sum
		case "MIRROR":
			total += min
		case "RAIDZ1":
			total += min * (n - 1)
		case "RAIDZ2":
			total += min * (n - 2)
		case "RAIDZ3":
			total += min * (n - 3)
		}
	}
	return total
}

func (s *Server) diskSize(name string) int64 {
	if d := s.FindDisk(name); d != nil {
		return d.Size
	}
	return 0
}

// PoolSize returns usable size of a pool. Call with Mu held.
func (s *Server) PoolSize(p *Pool) int64 { return UsableBytes(p.Data, s.diskSize) }

// PoolUsed sums dataset usage in a pool. Call with Mu held.
func (s *Server) PoolUsed(p *Pool) int64 {
	var used int64
	for _, d := range s.Datasets {
		if d.Pool == p.Name {
			used += d.Used
		}
	}
	return used + p.Used
}

func diskStatus(d *Disk) string {
	if d == nil {
		return "UNAVAIL"
	}
	if d.Faulted {
		return "FAULTED"
	}
	return "ONLINE"
}

func diskNode(d *Disk, name string) map[string]any {
	re, we, ce := 0, 0, 0
	if d != nil {
		re, we, ce = d.ReadErrs, d.WriteErrs, d.CksumErrs
	}
	return map[string]any{
		"type": "DISK", "name": name, "disk": name, "device": name + "1", "path": "/dev/disk/by-partuuid/" + name,
		"guid":   fakeGUID("disk:" + name),
		"status": diskStatus(d), "children": []any{}, "unavail_disk": nil,
		"stats": map[string]any{"read_errors": re, "write_errors": we, "checksum_errors": ce},
	}
}

// PoolStatus works out ONLINE / DEGRADED / FAULTED. Call with Mu held.
func (s *Server) PoolStatus(p *Pool) string {
	status := "ONLINE"
	for _, v := range p.Data {
		bad := 0
		for _, n := range v.Disks {
			if d := s.FindDisk(n); d == nil || d.Faulted {
				bad++
			}
		}
		tolerate := map[string]int{"STRIPE": 0, "MIRROR": len(v.Disks) - 1, "RAIDZ1": 1, "RAIDZ2": 2, "RAIDZ3": 3}[v.Type]
		if bad > tolerate {
			return "FAULTED"
		}
		if bad > 0 {
			status = "DEGRADED"
		}
	}
	return status
}

// PoolEntry renders a pool the way pool.query does. Call with Mu held.
func (s *Server) PoolEntry(p *Pool) map[string]any {
	data := []any{}
	for i, v := range p.Data {
		if v.Type == "STRIPE" {
			for _, n := range v.Disks {
				data = append(data, diskNode(s.FindDisk(n), n))
			}
			continue
		}
		kids := []any{}
		bad := 0
		for _, n := range v.Disks {
			d := s.FindDisk(n)
			if diskStatus(d) != "ONLINE" {
				bad++
			}
			kids = append(kids, diskNode(d, n))
		}
		st := "ONLINE"
		if bad > 0 {
			st = "DEGRADED"
		}
		name := strings.ToLower(v.Type)
		if v.Type != "MIRROR" {
			name = "raidz" + strings.TrimPrefix(v.Type, "RAIDZ")
		}
		data = append(data, map[string]any{"type": v.Type, "name": name + "-" + itoa(i), "status": st, "children": kids,
			"guid":  fakeGUID(p.Name + ":vdev:" + itoa(i)),
			"stats": map[string]any{"read_errors": 0, "write_errors": 0, "checksum_errors": 0}})
	}
	spares := []any{}
	for _, n := range p.Spares {
		spares = append(spares, diskNode(s.FindDisk(n), n))
	}
	size := s.PoolSize(p)
	used := s.PoolUsed(p)
	status := s.PoolStatus(p)
	scan := map[string]any{"function": nil, "state": nil, "errors": 0, "percentage": 0, "end_time": nil}
	if !p.Scrubbed.IsZero() {
		scan = map[string]any{"function": "SCRUB", "state": "FINISHED", "errors": 0, "percentage": 100,
			"end_time": map[string]any{"$date": p.Scrubbed.UnixMilli()}}
	}
	if p.ScrubRunning {
		scan = map[string]any{"function": "SCRUB", "state": "SCANNING", "errors": 0, "percentage": 42.0, "end_time": nil}
	}
	return map[string]any{
		"id": p.ID, "name": p.Name, "guid": "1234567890" + itoa(p.ID), "status": status, "path": "/mnt/" + p.Name,
		"healthy": status == "ONLINE", "warning": false, "status_code": nil, "status_detail": nil,
		"size": size, "allocated": used, "free": size - used, "size_str": nil,
		"scan": scan, "is_upgraded": true, "expand": nil, "autotrim": map[string]any{"value": "off"},
		"topology": map[string]any{"data": data, "spare": spares, "cache": []any{}, "log": []any{}, "special": []any{}, "dedup": []any{}},
	}
}

// fakeGUID makes a stable, numeric-string guid like real ZFS guids.
func fakeGUID(key string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	return strconv.FormatUint(h.Sum64()>>1, 10)
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

// DatasetEntry renders a dataset the way pool.dataset.query does. Call with Mu held.
func (s *Server) DatasetEntry(d *Dataset) map[string]any {
	p := s.FindPool(d.Pool)
	var avail int64
	if p != nil {
		avail = s.PoolSize(p) - s.PoolUsed(p)
	}
	if d.Quota > 0 && d.Quota-d.Used < avail {
		avail = d.Quota - d.Used
	}
	name := d.ID[strings.LastIndex(d.ID, "/")+1:]
	row := map[string]any{
		"id": d.ID, "name": d.ID, "pool": d.Pool, "type": "FILESYSTEM", "mountpoint": "/mnt/" + d.ID,
		"children":   []any{},
		"used":       map[string]any{"parsed": d.Used, "value": humanBytes(d.Used)},
		"available":  map[string]any{"parsed": avail, "value": humanBytes(avail)},
		"quota":      map[string]any{"parsed": d.Quota, "value": humanBytes(d.Quota)},
		"comments":   map[string]any{"value": d.Comments, "parsed": d.Comments},
		"share_type": d.ShareType, "short_name": name,
	}
	// Encryption (crypt.go): encrypted, encryption_root, key_loaded, locked, key_format.
	for k, v := range s.cryptFields(d.ID) {
		row[k] = v
	}
	return row
}

func humanBytes(n int64) string {
	units := []string{"B", "K", "M", "G", "T", "P"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	b, _ := json.Marshal(float64(int(f*100)) / 100)
	return string(b) + units[i]
}

var poolNameRE = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.:-]*$`)
var datasetPartRE = regexp.MustCompile(`^[a-zA-Z0-9_.: -]+$`)

type poolCreateArgs struct {
	Name              string       `json:"name"`
	Encryption        bool         `json:"encryption"`
	EncryptionOptions cryptOptions `json:"encryption_options"`
	Topology          struct {
		Data   []Vdev   `json:"data"`
		Spares []string `json:"spares"`
	} `json:"topology"`
}

func init() {
	Register("pool.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		rows := []map[string]any{}
		for _, pl := range s.Pools {
			rows = append(rows, s.PoolEntry(pl))
		}
		return Query(rows, filters, opts)
	})

	Register("pool.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a poolCreateArgs
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		if !poolNameRE.MatchString(a.Name) || strings.HasPrefix(a.Name, "boot") || a.Name == "mnt" {
			return nil, Errorf("pool_create.name: Invalid pool name")
		}
		if s.FindPool(a.Name) != nil {
			return nil, Errorf("pool_create.name: A pool with this name already exists.")
		}
		if len(a.Topology.Data) == 0 {
			return nil, Errorf("pool_create.topology.data: At least one data vdev is required")
		}
		var enc *CryptRoot
		if a.Encryption {
			var err error
			if enc, err = newCryptRoot("pool_create", a.EncryptionOptions); err != nil {
				return nil, err
			}
		}
		seen := map[string]bool{}
		typ := a.Topology.Data[0].Type
		all := append([]string{}, a.Topology.Spares...)
		for _, v := range a.Topology.Data {
			if v.Type != typ {
				return nil, Errorf("pool_create.topology.data: All vdevs must be of the same type")
			}
			min := map[string]int{"STRIPE": 1, "MIRROR": 2, "RAIDZ1": 3, "RAIDZ2": 4, "RAIDZ3": 5}[v.Type]
			if min == 0 {
				return nil, Errorf("pool_create.topology.data: unknown vdev type %s", v.Type)
			}
			if len(v.Disks) < min {
				return nil, Errorf("pool_create.topology.data: %s needs at least %d disks", v.Type, min)
			}
			all = append(all, v.Disks...)
		}
		for _, n := range all {
			d := s.FindDisk(n)
			if d == nil {
				return nil, Errorf("pool_create.topology: disk %s not found", n)
			}
			if d.Pool != nil || seen[n] {
				return nil, Errorf("pool_create.topology: disk %s is already in use", n)
			}
			seen[n] = true
		}
		name := a.Name
		return s.StartJob("pool.create", func() (any, error) {
			s.Mu.Lock()
			defer s.Mu.Unlock()
			pl := &Pool{ID: s.NextID("pool"), Name: name, Data: a.Topology.Data, Spares: a.Topology.Spares, Used: 2 << 20}
			s.Pools = append(s.Pools, pl)
			for _, n := range all {
				s.FindDisk(n).Pool = &pl.Name
			}
			s.Datasets = append(s.Datasets, &Dataset{ID: name, Pool: name, ShareType: "GENERIC", Used: 1 << 20})
			s.forgetCrypt(name)
			if enc != nil {
				s.crypt().Roots[name] = enc
			}
			s.ClearAlert("NoPools")
			return s.PoolEntry(pl), nil
		}), nil
	})

	Register("pool.dataset.query", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var filters []any
		var opts map[string]any
		_ = Arg(p, 0, &filters)
		_ = Arg(p, 1, &opts)
		rows := []map[string]any{}
		for _, d := range s.Datasets {
			rows = append(rows, s.DatasetEntry(d))
		}
		return Query(rows, filters, opts)
	})

	Register("pool.dataset.create", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Name      string `json:"name"`
			Type      string `json:"type"`
			ShareType string `json:"share_type"`
			Quota     int64  `json:"quota"`
			Comments  string `json:"comments"`
			// Encryption: a new encryption root, or (by default) the parent's.
			Encryption        bool         `json:"encryption"`
			InheritEncryption *bool        `json:"inherit_encryption"`
			EncryptionOptions cryptOptions `json:"encryption_options"`
		}
		if err := Arg(p, 0, &a); err != nil {
			return nil, err
		}
		i := strings.LastIndex(a.Name, "/")
		if i < 0 {
			return nil, Errorf("pool_dataset_create.name: Please specify a pool which exists for the dataset/volume to be created")
		}
		parent, leaf := a.Name[:i], a.Name[i+1:]
		if s.FindDataset(parent) == nil {
			return nil, Errorf("pool_dataset_create.name: Parent dataset %s does not exist", parent)
		}
		if !datasetPartRE.MatchString(leaf) {
			return nil, Errorf("pool_dataset_create.name: Invalid dataset name")
		}
		if s.FindDataset(a.Name) != nil {
			return nil, Errorf("pool_dataset_create.name: %s already exists", a.Name)
		}
		if s.DatasetLocked(parent) {
			return nil, Errorf("pool_dataset_create.name: %s is locked", parent)
		}
		var enc *CryptRoot
		inherit := a.InheritEncryption == nil || *a.InheritEncryption
		if a.Encryption && inherit {
			return nil, Errorf("pool_dataset_create.inherit_encryption: Must be disabled when encryption is enabled.")
		}
		if a.Encryption {
			var err error
			if enc, err = newCryptRoot("pool_dataset_create", a.EncryptionOptions); err != nil {
				return nil, err
			}
			if pr, _ := s.CryptRootOf(parent); pr != "" && enc.Format == "HEX" && s.crypt().Roots[pr].Format == "PASSPHRASE" {
				return nil, Errorf("pool_dataset_create.encryption: Passphrase encrypted datasets cannot have children encrypted with a key.")
			}
		} else if !inherit {
			if pr, _ := s.CryptRootOf(parent); pr != "" {
				return nil, Errorf("pool_dataset_create.encryption: Cannot create an unencrypted dataset within an encrypted dataset (%s).", pr)
			}
		}
		if a.ShareType == "" {
			a.ShareType = "GENERIC"
		}
		d := &Dataset{ID: a.Name, Pool: strings.SplitN(a.Name, "/", 2)[0], ShareType: a.ShareType, Quota: a.Quota,
			Comments: a.Comments, Used: 128 << 10, Props: map[string]string{}}
		s.Datasets = append(s.Datasets, d)
		s.forgetCrypt(a.Name)
		if enc != nil {
			s.crypt().Roots[a.Name] = enc
		}
		return s.DatasetEntry(d), nil
	})

	Register("pool.dataset.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		var a map[string]any
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &a)
		d := s.FindDataset(id)
		if d == nil {
			return nil, Errorf("Dataset %s does not exist", id)
		}
		if q, ok := a["quota"].(float64); ok {
			d.Quota = int64(q)
		} else if _, set := a["quota"]; set {
			d.Quota = 0
		}
		if c, ok := a["comments"].(string); ok {
			d.Comments = c
		}
		return s.DatasetEntry(d), nil
	})

	Register("pool.dataset.delete", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var id string
		var o struct {
			Recursive bool `json:"recursive"`
		}
		_ = Arg(p, 0, &id)
		_ = Arg(p, 1, &o)
		if s.FindDataset(id) == nil {
			return nil, Errorf("Dataset %s does not exist", id)
		}
		if !strings.Contains(id, "/") {
			return nil, Errorf("Use pool.export to remove a pool's root dataset")
		}
		keep := s.Datasets[:0]
		for _, d := range s.Datasets {
			child := strings.HasPrefix(d.ID, id+"/")
			if child && !o.Recursive {
				return nil, Errorf("%s has children; use recursive", id)
			}
			if d.ID != id && !child {
				keep = append(keep, d)
			}
		}
		s.Datasets = keep
		s.forgetCrypt(id)
		return true, nil
	})

	Register("docker.config", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		pool, _ := s.Ext["docker.pool"].(string)
		var pv, ds any
		if pool != "" {
			pv, ds = pool, pool+"/ix-apps"
		}
		return map[string]any{"id": 1, "pool": pv, "dataset": ds, "enable_image_updates": true,
			"address_pools": []any{}, "registry_mirrors": []any{}}, nil
	})
	Register("docker.status", func(s *Server, _ *Session, _ []json.RawMessage) (any, error) {
		if pool, _ := s.Ext["docker.pool"].(string); pool != "" {
			return map[string]any{"status": "RUNNING", "description": ""}, nil
		}
		return map[string]any{"status": "UNCONFIGURED", "description": "No pool selected for apps"}, nil
	})
	Register("docker.update", func(s *Server, _ *Session, p []json.RawMessage) (any, error) {
		var a struct {
			Pool    *string `json:"pool"`
			Migrate bool    `json:"migrate_applications"`
		}
		_ = Arg(p, 0, &a)
		if a.Pool != nil && *a.Pool != "" && s.FindPool(*a.Pool) == nil {
			return nil, Errorf("docker_update.pool: Pool not found")
		}
		old, _ := s.Ext["docker.pool"].(string)
		if a.Migrate {
			switch {
			case a.Pool == nil || *a.Pool == old:
				return nil, Errorf("docker_update.migrate_applications: Migration of applications dataset only happens when a new pool is configured.")
			case old == "":
				return nil, Errorf("docker_update.migrate_applications: A pool must have been configured previously for ix-apps dataset migration.")
			case s.FindDataset(*a.Pool+"/ix-apps") != nil:
				return nil, Errorf("docker_update.migrate_applications: Migration of '%s/ix-apps' to '%s' not possible as %s/ix-apps already exists.", old, *a.Pool, *a.Pool)
			}
		}
		return s.StartJob("docker.update", func() (any, error) {
			if a.Migrate {
				// Moving copies every app's data: it takes a while.
				time.Sleep(s.JobDelay * 3)
			}
			s.Mu.Lock()
			defer s.Mu.Unlock()
			if a.Pool == nil || *a.Pool == "" {
				s.parkApps(old)
				delete(s.Ext, "docker.pool")
				return nil, nil
			}
			to := *a.Pool
			if a.Migrate {
				// The hidden ix-apps folder moves; the installed apps come along.
				for _, d := range s.Datasets {
					if d.ID == old+"/ix-apps" || strings.HasPrefix(d.ID, old+"/ix-apps/") {
						d.ID = to + strings.TrimPrefix(d.ID, old)
						d.Pool = to
					}
				}
			} else if old != to {
				// Apps installed on the old pool stay there, out of sight.
				s.parkApps(old)
				s.unparkApps(to)
			}
			s.Ext["docker.pool"] = to
			if s.FindDataset(to+"/ix-apps") == nil {
				s.Datasets = append(s.Datasets, &Dataset{ID: to + "/ix-apps", Pool: to, ShareType: "APPS", Used: 300 << 20})
			}
			return nil, nil
		}), nil
	})
}

// parkApps keeps the apps installed on a pool aside when apps move to
// another pool without them (TrueNAS keeps them in that pool's ix-apps).
func (s *Server) parkApps(pool string) {
	if pool == "" {
		return
	}
	parked, _ := s.Ext["apps.parked"].(map[string]map[string]*FakeApp)
	if parked == nil {
		parked = map[string]map[string]*FakeApp{}
		s.Ext["apps.parked"] = parked
	}
	parked[pool] = s.Installed()
	s.Ext["apps.installed"] = map[string]*FakeApp{}
}

// unparkApps brings back the apps left on a pool, if any.
func (s *Server) unparkApps(pool string) {
	parked, _ := s.Ext["apps.parked"].(map[string]map[string]*FakeApp)
	if m, ok := parked[pool]; ok {
		s.Ext["apps.installed"] = m
		delete(parked, pool)
	}
}

var _ = time.Now
