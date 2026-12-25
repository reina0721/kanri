package config

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

const Namespace = "collab.engine"

type Settings struct {
	Enabled                 bool
	IdleCheckpointSeconds   int
	SweepIntervalSeconds    int
	MaxRoomParticipants     int
	MaxActiveMemoryRooms    int
	MaxUpdateHistoryEntries int
	MaxFrameBytes           int64
	FlushIntervalMs         int
	HeartbeatSeconds        int
	AllowOfflineIndexedDB   bool
	AllowedOrigins          []string
}

type rawSettings struct {
	Enabled                 bool     `json:"enabled"`
	IdleCheckpointSeconds   int      `json:"idleCheckpointSeconds"`
	SweepIntervalSeconds    int      `json:"sweepIntervalSeconds"`
	MaxRoomParticipants     int      `json:"maxRoomParticipants"`
	MaxActiveMemoryRooms    int      `json:"maxActiveMemoryRooms"`
	MaxUpdateHistoryEntries int      `json:"maxUpdateHistoryEntries"`
	MaxFrameBytes           int      `json:"maxFrameBytes"`
	FlushIntervalMs         int      `json:"flushIntervalMs"`
	HeartbeatSeconds        int      `json:"heartbeatSeconds"`
	AllowOfflineIndexedDB   bool     `json:"allowOfflineIndexedDb"`
	AllowedOrigins          []string `json:"allowedOrigins"`
}

func Defaults() Settings {
	return Settings{
		Enabled:                 true,
		IdleCheckpointSeconds:   15,
		SweepIntervalSeconds:    60,
		MaxRoomParticipants:     40,
		MaxActiveMemoryRooms:    128,
		MaxUpdateHistoryEntries: 2000,
		MaxFrameBytes:           2 << 20, // 2 MiB bounded frame cap
		FlushIntervalMs:         350,
		HeartbeatSeconds:        25,
		AllowOfflineIndexedDB:   true,
	}
}

func Load(ctx context.Context, reader runtimecfg.Reader) Settings {
	d := Defaults()
	raw := rawSettings{
		Enabled:                 d.Enabled,
		IdleCheckpointSeconds:   d.IdleCheckpointSeconds,
		SweepIntervalSeconds:    d.SweepIntervalSeconds,
		MaxRoomParticipants:     d.MaxRoomParticipants,
		MaxActiveMemoryRooms:    d.MaxActiveMemoryRooms,
		MaxUpdateHistoryEntries: d.MaxUpdateHistoryEntries,
		MaxFrameBytes:           int(d.MaxFrameBytes),
		FlushIntervalMs:         d.FlushIntervalMs,
		HeartbeatSeconds:        d.HeartbeatSeconds,
		AllowOfflineIndexedDB:   d.AllowOfflineIndexedDB,
	}
	loaded, _, _ := runtimecfg.Load(ctx, reader, Namespace, raw)
	out := Settings{
		Enabled:                 loaded.Enabled,
		IdleCheckpointSeconds:   loaded.IdleCheckpointSeconds,
		SweepIntervalSeconds:    loaded.SweepIntervalSeconds,
		MaxRoomParticipants:     loaded.MaxRoomParticipants,
		MaxActiveMemoryRooms:    loaded.MaxActiveMemoryRooms,
		MaxUpdateHistoryEntries: loaded.MaxUpdateHistoryEntries,
		MaxFrameBytes:           int64(loaded.MaxFrameBytes),
		FlushIntervalMs:         loaded.FlushIntervalMs,
		HeartbeatSeconds:        loaded.HeartbeatSeconds,
		AllowOfflineIndexedDB:   loaded.AllowOfflineIndexedDB,
		AllowedOrigins:          loaded.AllowedOrigins,
	}
	if out.IdleCheckpointSeconds < 5 || out.IdleCheckpointSeconds > 600 {
		out.IdleCheckpointSeconds = d.IdleCheckpointSeconds
	}
	if out.SweepIntervalSeconds < 15 || out.SweepIntervalSeconds > 3600 {
		out.SweepIntervalSeconds = d.SweepIntervalSeconds
	}
	if out.MaxRoomParticipants < 2 || out.MaxRoomParticipants > 200 {
		out.MaxRoomParticipants = d.MaxRoomParticipants
	}
	if out.MaxActiveMemoryRooms < 8 || out.MaxActiveMemoryRooms > 4096 {
		out.MaxActiveMemoryRooms = d.MaxActiveMemoryRooms
	}
	if out.MaxUpdateHistoryEntries < 100 || out.MaxUpdateHistoryEntries > 20000 {
		out.MaxUpdateHistoryEntries = d.MaxUpdateHistoryEntries
	}
	if out.MaxFrameBytes < (64<<10) || out.MaxFrameBytes > (8<<20) {
		out.MaxFrameBytes = d.MaxFrameBytes
	}
	if out.FlushIntervalMs < 50 || out.FlushIntervalMs > 5000 {
		out.FlushIntervalMs = d.FlushIntervalMs
	}
	if out.HeartbeatSeconds < 5 || out.HeartbeatSeconds > 120 {
		out.HeartbeatSeconds = d.HeartbeatSeconds
	}
	return out
}

func Schema() runtimecfg.SchemaSpec {
	minIdle, maxIdle := 5.0, 600.0
	minSweep, maxSweep := 15.0, 3600.0
	minPart, maxPart := 2.0, 200.0
	minRooms, maxRooms := 8.0, 4096.0
	minHist, maxHist := 100.0, 20000.0
	minFrame, maxFrame := float64(64<<10), float64(8<<20)
	minFlush, maxFlush := 50.0, 5000.0
	minHb, maxHb := 5.0, 120.0
	return runtimecfg.SchemaSpec{
		Namespace: Namespace,
		Owner:     "domains.collab",
		Fields: []runtimecfg.FieldSpec{
			{Key: "enabled", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "idleCheckpointSeconds", Type: runtimecfg.TypeInt, Default: 15, Min: &minIdle, Max: &maxIdle, HotReload: true},
			{Key: "sweepIntervalSeconds", Type: runtimecfg.TypeInt, Default: 60, Min: &minSweep, Max: &maxSweep, HotReload: true},
			{Key: "maxRoomParticipants", Type: runtimecfg.TypeInt, Default: 40, Min: &minPart, Max: &maxPart, HotReload: true},
			{Key: "maxActiveMemoryRooms", Type: runtimecfg.TypeInt, Default: 128, Min: &minRooms, Max: &maxRooms, HotReload: true},
			{Key: "maxUpdateHistoryEntries", Type: runtimecfg.TypeInt, Default: 2000, Min: &minHist, Max: &maxHist, HotReload: true},
			{Key: "maxFrameBytes", Type: runtimecfg.TypeInt, Default: 2 << 20, Min: &minFrame, Max: &maxFrame, HotReload: true},
			{Key: "flushIntervalMs", Type: runtimecfg.TypeInt, Default: 350, Min: &minFlush, Max: &maxFlush, HotReload: true},
			{Key: "heartbeatSeconds", Type: runtimecfg.TypeInt, Default: 25, Min: &minHb, Max: &maxHb, HotReload: true},
			{Key: "allowOfflineIndexedDb", Type: runtimecfg.TypeBool, Default: true, HotReload: true},
			{Key: "allowedOrigins", Type: runtimecfg.TypeStringList, Default: []string{}, HotReload: true},
		},
	}
}
