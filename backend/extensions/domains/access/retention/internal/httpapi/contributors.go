package httpapi

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/reina0721/kanri/backend/contracts/infra/compliance"
)

// ComplianceContributors collects passive compliance report section contributors
// submitted via slot "compliance.report-contributors@1".
type ComplianceContributors struct {
	mu           sync.Mutex
	contributors map[string]compliance.SectionContributor
}

func NewComplianceContributors() *ComplianceContributors {
	return &ComplianceContributors{
		contributors: make(map[string]compliance.SectionContributor),
	}
}

func (*ComplianceContributors) ContributorID(c compliance.SectionContributor) string {
	return c.ID
}

func (c *ComplianceContributors) AddSectionContributor(item compliance.SectionContributor) error {
	id := strings.TrimSpace(item.ID)
	sec := strings.TrimSpace(item.Section)
	if id == "" || sec == "" || item.Collect == nil {
		return errors.New("invalid compliance section contributor")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, dup := c.contributors[id]; dup {
		return errors.New("duplicate compliance section contributor: " + id)
	}
	item.ID = id
	item.Section = sec
	c.contributors[id] = item
	return nil
}

func (c *ComplianceContributors) List() []compliance.SectionContributor {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	keys := slices.Sorted(maps.Keys(c.contributors))
	out := make([]compliance.SectionContributor, 0, len(keys))
	for _, k := range keys {
		out = append(out, c.contributors[k])
	}
	return out
}
