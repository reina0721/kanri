package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "library.collab"

type Settings struct {
	LocksEnabled            bool
	DefaultLockTTLMinutes   int
	MaxLockTTLMinutes       int
	CollabEnabled           bool
	ArchiveIntervalSeconds  int
	MaxRoomParticipants     int
	MaxUpdateHistoryEntries int
	CollabFlushIntervalMs   int
	CollabHeartbeatSeconds  int
	AllowedOrigins          []string
}

type rawSettings struct {
	LocksEnabled            bool     `json:"locksEnabled"`
	DefaultLockTTLMinutes   int      `json:"defaultLockTtlMinutes"`
	MaxLockTTLMinutes       int      `json:"maxLockTtlMinutes"`
	CollabEnabled           bool     `json:"collabEnabled"`
	ArchiveIntervalSeconds  int      `json:"archiveIntervalSeconds"`
	MaxRoomParticipants     int      `json:"maxRoomParticipants"`
	MaxUpdateHistoryEntries int      `json:"maxUpdateHistoryEntries"`
	CollabFlushIntervalMs   int      `json:"collabFlushIntervalMs"`
	CollabHeartbeatSeconds  int      `json:"collabHeartbeatSeconds"`
	AllowedOrigins          []string `json:"allowedOrigins"`
}

func Defaults() Settings {
	return Settings{
		LocksEnabled:            true,
		DefaultLockTTLMinutes:   30,
		MaxLockTTLMinutes:       480,
		CollabEnabled:           true,
		ArchiveIntervalSeconds:  300,
		MaxRoomParticipants:     32,
		MaxUpdateHistoryEntries: 2000,
		CollabFlushIntervalMs:   400,
		CollabHeartbeatSeconds:  25,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		LocksEnabled:            d.LocksEnabled,
		DefaultLockTTLMinutes:   d.DefaultLockTTLMinutes,
		MaxLockTTLMinutes:       d.MaxLockTTLMinutes,
		CollabEnabled:           d.CollabEnabled,
		ArchiveIntervalSeconds:  d.ArchiveIntervalSeconds,
		MaxRoomParticipants:     d.MaxRoomParticipants,
		MaxUpdateHistoryEntries: d.MaxUpdateHistoryEntries,
		CollabFlushIntervalMs:   d.CollabFlushIntervalMs,
		CollabHeartbeatSeconds:  d.CollabHeartbeatSeconds,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		LocksEnabled:            loaded.LocksEnabled,
		DefaultLockTTLMinutes:   loaded.DefaultLockTTLMinutes,
		MaxLockTTLMinutes:       loaded.MaxLockTTLMinutes,
		CollabEnabled:           loaded.CollabEnabled,
		ArchiveIntervalSeconds:  loaded.ArchiveIntervalSeconds,
		MaxRoomParticipants:     loaded.MaxRoomParticipants,
		MaxUpdateHistoryEntries: loaded.MaxUpdateHistoryEntries,
		CollabFlushIntervalMs:   loaded.CollabFlushIntervalMs,
		CollabHeartbeatSeconds:  loaded.CollabHeartbeatSeconds,
		AllowedOrigins:          loaded.AllowedOrigins,
	}
	if out.DefaultLockTTLMinutes < 1 || out.DefaultLockTTLMinutes > 1440 {
		out.DefaultLockTTLMinutes = d.DefaultLockTTLMinutes
	}
	if out.MaxLockTTLMinutes < out.DefaultLockTTLMinutes || out.MaxLockTTLMinutes > 10080 {
		out.MaxLockTTLMinutes = d.MaxLockTTLMinutes
	}
	if out.ArchiveIntervalSeconds < 30 || out.ArchiveIntervalSeconds > 86400 {
		out.ArchiveIntervalSeconds = d.ArchiveIntervalSeconds
	}
	if out.MaxRoomParticipants < 2 || out.MaxRoomParticipants > 200 {
		out.MaxRoomParticipants = d.MaxRoomParticipants
	}
	if out.MaxUpdateHistoryEntries < 100 || out.MaxUpdateHistoryEntries > 20000 {
		out.MaxUpdateHistoryEntries = d.MaxUpdateHistoryEntries
	}
	if out.CollabFlushIntervalMs < 50 || out.CollabFlushIntervalMs > 5000 {
		out.CollabFlushIntervalMs = d.CollabFlushIntervalMs
	}
	if out.CollabHeartbeatSeconds < 5 || out.CollabHeartbeatSeconds > 120 {
		out.CollabHeartbeatSeconds = d.CollabHeartbeatSeconds
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	minTTL := 1.0
	maxDefTTL := 1440.0
	maxTTL := 10080.0
	minArch := 30.0
	maxArch := 86400.0
	minPart := 2.0
	maxPart := 200.0
	minHist := 100.0
	maxHist := 20000.0
	minFlushMs := 50.0
	maxFlushMs := 5000.0
	minHeartbeat := 5.0
	maxHeartbeat := 120.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.locks",
		Fields: []runtimecfg.FieldSpec{
			{Key: "locksEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "defaultLockTtlMinutes", Type: runtimecfg.TypeInt, Default: 30, Min: &minTTL, Max: &maxDefTTL, HotReload: true},
			{Key: "maxLockTtlMinutes", Type: runtimecfg.TypeInt, Default: 480, Min: &minTTL, Max: &maxTTL, HotReload: true},
			{Key: "collabEnabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "archiveIntervalSeconds", Type: runtimecfg.TypeInt, Default: 300, Min: &minArch, Max: &maxArch, HotReload: true},
			{Key: "maxRoomParticipants", Type: runtimecfg.TypeInt, Default: 32, Min: &minPart, Max: &maxPart, HotReload: true},
			{Key: "maxUpdateHistoryEntries", Type: runtimecfg.TypeInt, Default: 2000, Min: &minHist, Max: &maxHist, HotReload: true},
			{Key: "collabFlushIntervalMs", Type: runtimecfg.TypeInt, Default: 400, Min: &minFlushMs, Max: &maxFlushMs, HotReload: true, DescriptionKey: "locks.cfg_collab_flush_interval_ms"},
			{Key: "collabHeartbeatSeconds", Type: runtimecfg.TypeInt, Default: 25, Min: &minHeartbeat, Max: &maxHeartbeat, HotReload: true, DescriptionKey: "locks.cfg_collab_heartbeat_seconds"},
			{Key: "allowedOrigins", Type: runtimecfg.TypeStringList, Default: []string{}, HotReload: true},
		},
	}
}
