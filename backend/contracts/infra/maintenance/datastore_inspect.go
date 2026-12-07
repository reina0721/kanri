package maintenance

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
)

// InspectSchemas runs InspectSchema across specs on handle's active store and returns
// canonical Finding rows for missing or drifted indexes across SQLite, PostgreSQL, and MongoDB.
func InspectSchemas(ctx context.Context, handle datastore.Handle, idPrefix string, specs []datastore.SchemaSpec) ([]Finding, error) {
	if handle == nil {
		return nil, datastore.ErrUnavailable
	}
	st, err := handle.Store()
	if err != nil {
		return nil, err
	}
	var findings []Finding
	for _, spec := range specs {
		rep, err := st.InspectSchema(ctx, spec)
		if err != nil {
			return nil, err
		}
		for _, missing := range rep.Missing {
			findings = append(findings, Finding{
				ID:             idPrefix + "." + spec.Collection + "." + missing,
				Class:          "missing-index",
				Dimension:      spec.Collection,
				Representation: st.Driver(),
				Count:          1,
			})
		}
		for _, drifted := range rep.Drifted {
			findings = append(findings, Finding{
				ID:             idPrefix + "." + spec.Collection + "." + drifted,
				Class:          "drifted-index",
				Dimension:      spec.Collection,
				Representation: st.Driver(),
				Count:          1,
			})
		}
	}
	return findings, nil
}
