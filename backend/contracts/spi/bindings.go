package spi

import (
	"fmt"
	"go/token"
	"strings"
)

// ValidateBindings checks the manifest's registration endpoints. The catalog
// scanner separately checks their existence and types in the selected Go build.
func (d Declaration) ValidateBindings(format int) error {
	if err := d.validateBindings(format); err != nil {
		return fmt.Errorf("unit %q: %w", d.ID, err)
	}
	return nil
}

func (d Declaration) validateBindings(format int) error {
	switch format {
	case Format:
		if d.LoadMode != "" {
			return fmt.Errorf("loadMode %q requires manifest format 2", d.LoadMode)
		}
	case NamedFormat:
		switch {
		case d.Load == "" && (d.Settings != "" || d.LoadMode != ""):
			return fmt.Errorf("settings %q and loadMode %q require a load symbol", d.Settings, d.LoadMode)
		case d.Load != "" && d.Settings == "":
			return fmt.Errorf("load %q requires a settings selector", d.Load)
		case d.Load != "" && d.LoadMode != "context" && d.LoadMode != "section":
			return fmt.Errorf("load %q requires loadMode context or section, got %q", d.Load, d.LoadMode)
		}
	default:
		return fmt.Errorf("unsupported manifest format %d", format)
	}

	inputs := newBindingEndpoints(format, len(d.Requires)+len(d.Contributes)+len(d.Accepts)+2)
	outputs := newBindingEndpoints(format, len(d.Provides))
	if d.UnitSink != "" {
		if err := inputs.add("unitSink", "", 0, d.UnitSink); err != nil {
			return err
		}
	}
	if d.Settings != "" {
		if err := inputs.add("settings", "", 0, d.Settings); err != nil {
			return err
		}
	}
	for _, cap := range d.Provides {
		if err := outputs.add("provides.from", cap.Name, cap.Version.Major, cap.From); err != nil {
			return err
		}
	}
	for _, need := range d.Requires {
		if err := inputs.add("requires.to", need.Name, need.Range.Major, need.To); err != nil {
			return err
		}
	}
	for _, slot := range d.Contributes {
		if err := inputs.add("contributes.to", slot.Slot, slot.Major, slot.To); err != nil {
			return err
		}
	}
	for _, slot := range d.Accepts {
		if err := inputs.add("accepts.to", slot.Slot, slot.Major, slot.To); err != nil {
			return err
		}
	}
	return nil
}

// One side of Register uses either one whole value or fields of one record.
type bindingEndpoints struct {
	format    int
	root      string
	short     [12]bindingEntry
	count     int
	roles     map[bindingRole]string
	selectors map[string]bindingRole
}

type bindingEntry struct {
	role     bindingRole
	selector string
}

func newBindingEndpoints(format, size int) bindingEndpoints {
	b := bindingEndpoints{format: format}
	if format == NamedFormat && size > len(b.short) {
		b.roles = make(map[bindingRole]string, size)
		b.selectors = make(map[string]bindingRole, size)
	}
	return b
}

type bindingRole struct {
	kind, key string
	major     uint16
}

// Format diagnostics only on a rejected binding. Most calls validate the
// unchanged catalog as part of preflight.
func (r bindingRole) String() string {
	if r.key == "" {
		return r.kind
	}
	return fmt.Sprintf("%s %s@%d", r.kind, r.key, r.major)
}

func (b *bindingEndpoints) add(kind, key string, major uint16, selector string) error {
	if b.format == Format && selector == "" {
		return nil
	}
	role := bindingRole{kind, key, major}
	if b.format == Format {
		return fmt.Errorf("%s selector %q requires manifest format 2", role, selector)
	}
	if selector == "" {
		return fmt.Errorf("%s requires a selector", role)
	}
	root, field, record := strings.Cut(selector, ".")
	if !token.IsIdentifier(root) || root == "_" || record && (!token.IsIdentifier(field) || !token.IsExported(field)) {
		return fmt.Errorf("%s invalid selector %q, want an identifier or identifier.ExportedField", role, selector)
	}
	if b.root == "" {
		b.root = root
	}
	priorSelector, priorRole := "", bindingRole{}
	whole := false
	if b.roles != nil {
		priorSelector = b.roles[role]
		priorRole = b.selectors[selector]
		_, whole = b.selectors[root]
	} else {
		for _, entry := range b.short[:b.count] {
			if entry.role == role {
				priorSelector = entry.selector
			}
			if entry.selector == selector {
				priorRole = entry.role
			}
			whole = whole || entry.selector == root
		}
	}
	if priorSelector != "" {
		return fmt.Errorf("%s bound more than once, to %q and %q", role, priorSelector, selector)
	}
	if priorRole.kind != "" {
		return fmt.Errorf("%s selector %q already bound by %s", role, selector, priorRole)
	}
	if root != b.root {
		return fmt.Errorf("%s selector %q uses root %q, expected %q", role, selector, root, b.root)
	}
	if (whole || !record) && b.count != 0 {
		return fmt.Errorf("%s selector %q mixes a whole value and fields of %q", role, selector, root)
	}
	if b.roles != nil {
		b.roles[role] = selector
		b.selectors[selector] = role
	} else {
		b.short[b.count] = bindingEntry{role, selector}
	}
	b.count++
	return nil
}
