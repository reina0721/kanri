package host

import (
	"fmt"
	"strings"
)

type resource struct {
	record ResourceRecord
	close  StopFunc
}
type resourceScope struct {
	app    *App
	node   *node
	phase  string
	done   <-chan struct{}
	sealed bool
}

func (s *resourceScope) Defer(name string, close StopFunc) error {
	a := s.app
	a.mu.Lock()
	defer a.mu.Unlock()
	n := s.node
	if s.sealed {
		return fmt.Errorf("host: %s %s closed resource scope", n.unit.ID, s.phase)
	}
	if strings.TrimSpace(name) == "" || close == nil {
		return fmt.Errorf("host: %s %s invalid resource %q", n.unit.ID, s.phase, name)
	}
	if n.resourceNames[name] {
		return fmt.Errorf("host: %s duplicate resource %s", n.unit.ID, name)
	}
	n.resourceNames[name] = true
	record := ResourceRecord{Owner: n.owner, Node: n.unit.ID, Phase: s.phase, Name: name, Status: "held", Sequence: len(a.resources) + 1}
	a.resources = append(a.resources, &resource{record, close})
	return nil
}
