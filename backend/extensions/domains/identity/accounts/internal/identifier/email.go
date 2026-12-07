package identifier

import (
	"regexp"
)

var (
	Email = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9._-]+\.[a-zA-Z0-9._-]{2,}$`)
)
