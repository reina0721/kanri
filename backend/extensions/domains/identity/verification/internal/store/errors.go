package store

// MatchError guards error predicates against malformed errors returned by replaceable providers.
func MatchError(err error, match func(error) bool) (matched bool) {
	if err == nil {
		return false
	}
	defer func() {
		if recover() != nil {
			matched = false
		}
	}()
	return match(err)
}
