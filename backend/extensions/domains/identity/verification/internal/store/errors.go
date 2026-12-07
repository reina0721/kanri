package store

// MatchMongoError preserves the driver's timeout and duplicate-key rules while
// guarding the matcher's calls to methods on a replaceable provider's error.
func MatchMongoError(err error, match func(error) bool) (matched bool) {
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
