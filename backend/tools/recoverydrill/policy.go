// Package recoverydrill validates objectives for the disposable backup exercise.
package recoverydrill

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

const drillScope = "fresh-loopback-replicas"

type policy struct {
	RPO, RTO, BackupInterval time.Duration
}

func (p policy) meets(rpo, rto time.Duration) (bool, bool) {
	return rpo >= 0 && rpo <= p.RPO, rto >= 0 && rto <= p.RTO
}

func readPolicy(in io.Reader) (policy, error) {
	dec := json.NewDecoder(in)
	first, err := dec.Token()
	if err != nil || first != json.Delim('{') {
		return policy{}, errors.New("drill policy must be a JSON object")
	}
	raw := map[string]string{}
	for dec.More() {
		k, err := dec.Token()
		key, ok := k.(string)
		if err != nil || !ok {
			return policy{}, errors.New("invalid drill policy key")
		}
		switch key {
		case "scope", "rpo", "rto", "backupInterval":
		default:
			return policy{}, errors.New("unknown drill policy key")
		}
		if _, dup := raw[key]; dup {
			return policy{}, fmt.Errorf("duplicate drill policy field %s", key)
		}
		var value string
		if err := dec.Decode(&value); err != nil {
			return policy{}, fmt.Errorf("invalid drill policy field %s", key)
		}
		raw[key] = value
	}
	if _, err := dec.Token(); err != nil {
		return policy{}, errors.New("incomplete drill policy")
	}
	if _, err := dec.Token(); err != io.EOF {
		return policy{}, errors.New("unexpected trailing drill policy input")
	}
	if raw["scope"] != drillScope {
		return policy{}, errors.New("scope must select fresh-loopback-replicas")
	}
	var p policy
	for _, field := range []struct {
		name string
		dest *time.Duration
	}{{"rpo", &p.RPO}, {"rto", &p.RTO}, {"backupInterval", &p.BackupInterval}} {
		value, err := time.ParseDuration(raw[field.name])
		if err != nil || value <= 0 {
			return policy{}, fmt.Errorf("missing or invalid positive duration for %s", field.name)
		}
		*field.dest = value
	}
	return p, nil
}
