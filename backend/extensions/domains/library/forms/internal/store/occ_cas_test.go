package store

import (
	"context"
	"errors"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/library/forms/api"
)

func TestFormsSaveFormBaseSchemaVersionCAS(t *testing.T) {
	st, _ := openTestFormsStore(t)
	ctx := context.Background()
	admin := api.Actor{AccountID: "u_admin", SuperAdmin: true}

	// Initial form starts at schemaVersion=1.
	initial, err := st.GetForm(ctx, "sp1", "n_form_cas", admin)
	if err != nil || initial.SchemaVersion != 1 {
		t.Fatalf("GetForm: %+v, %v", initial, err)
	}

	// Save with matching baseSchemaVersion=1 succeeds -> schemaVersion=2.
	v2, err := st.SaveForm(ctx, "sp1", "n_form_cas", api.FormDefinition{
		Title:             "Q1 Survey v2",
		Mode:              api.FormModeSurvey,
		BaseSchemaVersion: 1,
		Questions: []api.FormQuestion{
			{QuestionID: "q1", PageID: "page_1", Type: api.QShortText, Title: "Your name"},
		},
	}, admin, 1000)
	if err != nil || v2.SchemaVersion != 2 || len(v2.Questions) != 1 {
		t.Fatalf("SaveForm matching baseSchemaVersion=1: def=%+v err=%v", v2, err)
	}

	// Save with stale baseSchemaVersion=1 fails with VersionConflictError and does NOT wipe questions.
	_, err = st.SaveForm(ctx, "sp1", "n_form_cas", api.FormDefinition{
		Title:             "Stale overwrite",
		Mode:              api.FormModeSurvey,
		BaseSchemaVersion: 1,
		Questions:         nil,
	}, admin, 2000)
	var vce api.VersionConflictError
	if !errors.As(err, &vce) || !errors.Is(err, api.ErrConflict) {
		t.Fatalf("expected VersionConflictError, got %v", err)
	}
	if vce.ExpectedSchemaVersion != 1 || vce.CurrentSchemaVersion != 2 {
		t.Fatalf("unexpected conflict versions: %+v", vce)
	}
	if vce.CurrentDefinition.Title != "Q1 Survey v2" || len(vce.CurrentDefinition.Questions) != 1 {
		t.Fatalf("expected CurrentDefinition to preserve latest form, got %+v", vce.CurrentDefinition)
	}

	// Confirm persisted form was not modified.
	afterConflict, err := st.GetForm(ctx, "sp1", "n_form_cas", admin)
	if err != nil || afterConflict.SchemaVersion != 2 || len(afterConflict.Questions) != 1 {
		t.Fatalf("form mutated despite CAS failure: %+v, %v", afterConflict, err)
	}

	// Backward compatibility: baseSchemaVersion=0 still saves cleanly -> schemaVersion=3.
	v3, err := st.SaveForm(ctx, "sp1", "n_form_cas", api.FormDefinition{
		Title: "Legacy caller save",
		Mode:  api.FormModeSurvey,
	}, admin, 3000)
	if err != nil || v3.SchemaVersion != 3 {
		t.Fatalf("SaveForm with baseSchemaVersion=0: def=%+v err=%v", v3, err)
	}
}
