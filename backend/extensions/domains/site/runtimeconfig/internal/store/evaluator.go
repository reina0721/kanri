package store

import (
	"hash/fnv"
	"slices"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
)

// RolloutBucket computes a deterministic bucket in [0, 99] using FNV-1a 64-bit hashing.
func RolloutBucket(flagKey, identity string) int {
	h := fnv.New64a()
	_, _ = h.Write([]byte(flagKey))  // hash.Hash.Write never returns an error per Go stdlib contract.
	_, _ = h.Write([]byte{':'})      // hash.Hash.Write never returns an error per Go stdlib contract.
	_, _ = h.Write([]byte(identity)) // hash.Hash.Write never returns an error per Go stdlib contract.
	return int(h.Sum64() % 100)
}

// EvaluateFlag deterministically evaluates one feature flag for subject.
// Precedence:
//  1. Emergency killSwitch -> always disabled (KillSwitched=true)
//  2. Master enabled toggle == false -> disabled
//  3. Explicit UID denylist -> disabled
//  4. Explicit role denylist -> disabled
//  5. Explicit UID allowlist -> enabled
//  6. Explicit role allowlist -> enabled
//  7. Rollout percentage: <=0 disabled, >=100 enabled, 1..99 deterministic FNV-1a bucket on AccountID/UID
func EvaluateFlag(flag api.FeatureFlag, subject runtimecfg.FlagSubject) runtimecfg.FlagResult {
	if flag.KillSwitch {
		return runtimecfg.FlagResult{
			Key:          flag.Key,
			Enabled:      false,
			Reason:       "kill_switch",
			KillSwitched: true,
		}
	}
	if !flag.Enabled {
		return runtimecfg.FlagResult{
			Key:     flag.Key,
			Enabled: false,
			Reason:  "disabled",
		}
	}
	if subject.UID > 0 && slices.Contains(flag.DenyUIDs, subject.UID) {
		return runtimecfg.FlagResult{
			Key:     flag.Key,
			Enabled: false,
			Reason:  "deny_uid",
		}
	}
	if len(flag.DenyRoles) > 0 && len(subject.Roles) > 0 {
		for _, role := range subject.Roles {
			if slices.Contains(flag.DenyRoles, role) {
				return runtimecfg.FlagResult{
					Key:     flag.Key,
					Enabled: false,
					Reason:  "deny_role",
				}
			}
		}
	}
	if subject.UID > 0 && slices.Contains(flag.AllowUIDs, subject.UID) {
		return runtimecfg.FlagResult{
			Key:     flag.Key,
			Enabled: true,
			Reason:  "allow_uid",
			Variant: flag.Variant,
		}
	}
	if len(flag.AllowRoles) > 0 && len(subject.Roles) > 0 {
		for _, role := range subject.Roles {
			if slices.Contains(flag.AllowRoles, role) {
				return runtimecfg.FlagResult{
					Key:     flag.Key,
					Enabled: true,
					Reason:  "allow_role",
					Variant: flag.Variant,
				}
			}
		}
	}
	if flag.RolloutPercent <= 0 {
		return runtimecfg.FlagResult{
			Key:     flag.Key,
			Enabled: false,
			Reason:  "rollout_zero",
		}
	}
	if flag.RolloutPercent >= 100 {
		return runtimecfg.FlagResult{
			Key:     flag.Key,
			Enabled: true,
			Reason:  "rollout_full",
			Variant: flag.Variant,
		}
	}
	identity := bucketIdentity(subject)
	if identity == "" {
		return runtimecfg.FlagResult{
			Key:     flag.Key,
			Enabled: false,
			Reason:  "anonymous_excluded",
		}
	}
	if RolloutBucket(flag.Key, identity) < flag.RolloutPercent {
		return runtimecfg.FlagResult{
			Key:     flag.Key,
			Enabled: true,
			Reason:  "rollout_hit",
			Variant: flag.Variant,
		}
	}
	return runtimecfg.FlagResult{
		Key:     flag.Key,
		Enabled: false,
		Reason:  "rollout_miss",
	}
}

func bucketIdentity(subject runtimecfg.FlagSubject) string {
	if id := strings.TrimSpace(subject.AccountID); id != "" {
		return "acc:" + id
	}
	if subject.UID > 0 {
		return "uid:" + strconv.FormatInt(subject.UID, 10)
	}
	return ""
}

func normalizeRoles(roles []string) []string {
	if len(roles) == 0 {
		return nil
	}
	out := make([]string, 0, len(roles))
	for _, r := range roles {
		r = strings.TrimSpace(r)
		if r == "" || slices.Contains(out, r) {
			continue
		}
		out = append(out, r)
	}
	slices.Sort(out)
	return out
}

func normalizeUIDs(uids []int64) []int64 {
	if len(uids) == 0 {
		return nil
	}
	out := make([]int64, 0, len(uids))
	for _, id := range uids {
		if id <= 0 || slices.Contains(out, id) {
			continue
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}
