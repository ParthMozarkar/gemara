// SPDX-License-Identifier: Apache-2.0

package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	cueerrors "cuelang.org/go/cue/errors"
)

// lifecycleStates lists every #Lifecycle value, and "" for a state left out,
// which the schema defaults to Active.
var lifecycleStates = []string{"", "Active", "Draft", "Deprecated", "Retired"}

// phasingOut reports whether a state is one an entry is being phased out of
// use in, which is when it may name a replacement.
func phasingOut(state string) bool {
	return state == "Deprecated" || state == "Retired"
}

// withState sets state on an entry unless it is "", which leaves it out.
func withState(entry map[string]any, state string) map[string]any {
	if state != "" {
		entry["state"] = state
	}
	return entry
}

// stateName names a state in a subtest, including the one left out.
func stateName(state string) string {
	if state == "" {
		return "omitted"
	}
	return state
}

// validate unifies doc with the named definition and returns the error
// details, or "" when the document is valid.
func validate(t *testing.T, definition string, doc map[string]any) string {
	t.Helper()
	schema := schemaValue.LookupPath(cue.ParsePath(definition))
	if err := schema.Err(); err != nil {
		t.Fatalf("lookup %s: %v", definition, err)
	}
	if err := schema.Unify(schemaCtx.Encode(doc)).Validate(cue.Concrete(true)); err != nil {
		return cueerrors.Details(err, nil)
	}
	return ""
}

// expect fails the test unless validation gave the wanted outcome: valid
// when wantError is "", otherwise an error containing wantError.
func expect(t *testing.T, details, wantError string) {
	t.Helper()
	switch {
	case wantError == "" && details != "":
		t.Fatalf("want valid, got %v", details)
	case wantError != "" && details == "":
		t.Fatalf("want an error containing %q, got none", wantError)
	case wantError != "" && !strings.Contains(details, wantError):
		t.Fatalf("want an error containing %q, got %v", wantError, details)
	}
}

func lifecycleControlCatalog(controlState, requirementState string) map[string]any {
	return map[string]any{
		"title": "Lifecycle matrix",
		"metadata": map[string]any{
			"id":             "LIFECYCLE-MATRIX",
			"type":           "ControlCatalog",
			"gemara-version": "1.1.0",
			"description":    "One control and one assessment requirement in the given states",
			"author":         map[string]any{"id": "test", "name": "Test", "type": "Human"},
			"applicability-groups": []any{
				map[string]any{"id": "production", "title": "Production", "description": "Production environments."},
			},
		},
		"groups": []any{map[string]any{"id": "dp", "title": "Data Protection", "description": "Data protection controls."}},
		"controls": []any{withState(map[string]any{
			"id":        "TC-001",
			"group":     "dp",
			"title":     "Encrypt Data at Rest",
			"objective": "Ensure all stored data is encrypted.",
			"assessment-requirements": []any{withState(map[string]any{
				"id":            "TC-001.AR01",
				"text":          "The system MUST encrypt all data at rest.",
				"applicability": []any{"production"},
			}, requirementState)},
		}, controlState)},
	}
}

// TestRequirementDoesNotOutliveControl checks every pair of control and
// assessment requirement states: a requirement under a Retired control must be
// Retired, one under a Deprecated control must be Deprecated or Retired, and
// any other pair is valid. A requirement that leaves its state out is Active.
func TestRequirementDoesNotOutliveControl(t *testing.T) {
	for _, control := range lifecycleStates {
		for _, requirement := range lifecycleStates {
			t.Run(fmt.Sprintf("control %s/requirement %s", stateName(control), stateName(requirement)), func(t *testing.T) {
				want := ""
				switch {
				case control == "Retired" && requirement != "Retired":
					want = "assessment requirement TC-001.AR01 must be Retired because its control TC-001 is Retired"
				case control == "Deprecated" && !phasingOut(requirement):
					want = "assessment requirement TC-001.AR01 must be Deprecated or Retired because its control TC-001 is Deprecated"
				}
				expect(t, validate(t, "#ControlCatalog", lifecycleControlCatalog(control, requirement)), want)
			})
		}
	}
}

// TestReplacedByOnlyWhenPhasingOut checks that each entry with a replaced-by
// field accepts it in the Deprecated and Retired states and rejects it in
// every other state, including a state left out.
func TestReplacedByOnlyWhenPhasingOut(t *testing.T) {
	replacedBy := func() map[string]any {
		return map[string]any{"reference-id": "SELF", "entry-id": "NEXT-001"}
	}
	entries := []struct {
		definition string
		kind       string
		build      func() map[string]any
	}{
		{"#Control", "control", func() map[string]any {
			return map[string]any{
				"id": "TC-001", "group": "dp", "title": "Encrypt Data at Rest",
				"objective": "Ensure all stored data is encrypted.",
				"assessment-requirements": []any{map[string]any{
					"id": "TC-001.AR01", "text": "The system MUST encrypt all data at rest.",
					"applicability": []any{"production"}, "state": "Retired",
				}},
			}
		}},
		{"#AssessmentRequirement", "assessment requirement", func() map[string]any {
			return map[string]any{
				"id": "TC-001.AR01", "text": "The system MUST encrypt all data at rest.",
				"applicability": []any{"production"},
			}
		}},
		{"#Guideline", "guideline", func() map[string]any {
			return map[string]any{
				"id": "GL-001", "group": "fam-1", "title": "Review Dependencies",
				"objective": "Keep third-party code reviewed.",
			}
		}},
	}
	for _, e := range entries {
		for _, state := range lifecycleStates {
			t.Run(e.definition+"/"+stateName(state), func(t *testing.T) {
				doc := withState(e.build(), state)
				doc["replaced-by"] = replacedBy()
				want := ""
				if !phasingOut(state) {
					want = "replaced-by is only for a Deprecated or Retired " + e.kind
				}
				expect(t, validate(t, e.definition, doc), want)
			})
			t.Run(e.definition+"/"+stateName(state)+"/without replaced-by", func(t *testing.T) {
				expect(t, validate(t, e.definition, withState(e.build(), state)), "")
			})
		}
	}
}

// TestRetiredGuidelineStatementRecommendations checks that only a Retired
// guideline's statements are barred from carrying recommendations.
func TestRetiredGuidelineStatementRecommendations(t *testing.T) {
	for _, state := range lifecycleStates {
		for _, withRecommendations := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/statement recommendations %t", stateName(state), withRecommendations), func(t *testing.T) {
				statement := map[string]any{"id": "GL-001.1", "text": "Review new dependencies before they are merged."}
				if withRecommendations {
					statement["recommendations"] = []any{"Use an automated dependency review."}
				}
				doc := withState(map[string]any{
					"id": "GL-001", "group": "fam-1", "title": "Review Dependencies",
					"objective":  "Keep third-party code reviewed.",
					"statements": []any{statement},
				}, state)
				want := ""
				if state == "Retired" && withRecommendations {
					want = "a statement of a Retired guideline must not have recommendations"
				}
				expect(t, validate(t, "#Guideline", doc), want)
			})
		}
	}
}
