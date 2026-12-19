package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Only the selector can substitute this hint for a live identity probe.
// Device locks and actual Bluetooth sessions always use the live reply.
type identityCache string

type identityRecord struct {
	Model    string    `json:"model"`
	Address  string    `json:"address"`
	Serial   string    `json:"serial"`
	Verified time.Time `json:"verified"`
}

const identityLifetime = 30 * 24 * time.Hour

func localIdentityCache() identityCache {
	dir, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(dir) {
		return ""
	}
	return identityCache(filepath.Join(dir, "ptoucher"))
}

func (cache identityCache) path(c candidate) string {
	return filepath.Join(string(cache), fmt.Sprintf("classic-%x.json", sha256.Sum256([]byte(c.String()))))
}

func (cache identityCache) lookup(c candidate, now time.Time) string {
	if cache == "" || c.m != p910 || c.transport() != "bluetooth" {
		return ""
	}
	path := cache.path(c)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return ""
	}
	data, err := os.ReadFile(path)
	var r identityRecord
	if err != nil || json.Unmarshal(data, &r) != nil || r.Model != c.m.String() || r.Address != c.addr || !validUnit(r.Serial) || r.Verified.After(now) || now.Sub(r.Verified) >= identityLifetime {
		return ""
	}
	return r.Serial
}

// Called under the Classic address lock. Fail closed once on a changed
// mapping, before handing a session to any caller that could submit a job.
func (cache identityCache) observe(c candidate, serial string, now time.Time) error {
	if cache == "" || c.m != p910 || c.transport() != "bluetooth" || !validUnit(serial) {
		return nil
	}
	if old := cache.lookup(c, now); old != "" && old != serial {
		if err := os.Remove(cache.path(c)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("Bluetooth identity changed, cannot invalidate cache: %w", err)
		}
		return fmt.Errorf("Bluetooth identity changed, cached mapping removed. Verify the printer before retrying")
	}
	// Cache storage is optional. A read-only home must still allow live use.
	if err := os.MkdirAll(string(cache), 0700); err != nil {
		return nil
	}
	f, err := os.CreateTemp(string(cache), ".identity-*")
	if err != nil {
		return nil
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(identityRecord{c.m.String(), c.addr, serial, now.UTC()})
	if closeErr := f.Close(); err == nil && closeErr == nil {
		_ = os.Rename(f.Name(), cache.path(c))
	}
	return nil
}
