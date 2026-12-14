package deliberate

import (
	"encoding/json"
	"reflect"
	"testing"
)

func Test051ProblemDirectionAllocation(t *testing.T) {
	input := ProblemOptionsInputV1{
		Problem: ProblemV1{ProblemRef: "chosen-problem", Disposition: "build"},
		Guidance: []ProblemGuidanceSelection{
			{GuidanceRef: "limit", ProblemRef: "chosen-problem", Use: "restriction", Text: "Retain source requirements."},
			{GuidanceRef: "compare", ProblemRef: "chosen-problem", Use: "exploration", Text: "Compare approaches.", Qualifications: []string{"Only within the chosen boundary."}},
			{GuidanceRef: "general", ProblemRef: "chosen-problem", Use: "exploration", Text: "Explore generally."},
			{GuidanceRef: "verify", ProblemRef: "chosen-problem", Use: "exploration", Text: "Investigate a different verification approach."},
		},
	}
	t.Run("ordered-distinct-references", func(t *testing.T) {
		before, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		got, err := AllocateProblemOptionsAssignedTilts(input, 3)
		want := []ProblemDirectionRef{{"chosen-problem", "compare"}, {"chosen-problem", "general"}, {"chosen-problem", "verify"}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("allocation=%+v err=%v, want %+v", got, err, want)
		}
		got[0].GuidanceRef = "caller-change"
		again, err := AllocateProblemOptionsAssignedTilts(input, 1)
		if err != nil || !reflect.DeepEqual(again, want[:1]) {
			t.Fatalf("allocation aliases previous result: %+v %v", again, err)
		}
		after, err := json.Marshal(input)
		if err != nil || string(before) != string(after) {
			t.Fatalf("allocation rewrote submitted meaning: %s %v", after, err)
		}
		wire, err := json.Marshal(want[0])
		if err != nil || string(wire) != `{"problem_ref":"chosen-problem","guidance_ref":"compare"}` {
			t.Fatalf("direction-reference encoding=%s err=%v", wire, err)
		}
	})
	t.Run("insufficient-never-repeats-or-fills", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			guidance []ProblemGuidanceSelection
			members  int
		}{
			{"zero", nil, 1},
			{"restrictions-only", input.Guidance[:1], 1},
			{"two-for-three", input.Guidance[:3], 3},
			{"general-counts-once", input.Guidance[2:3], 2},
			{"repeated-reference-counts-once", []ProblemGuidanceSelection{input.Guidance[1], input.Guidance[1]}, 2},
		} {
			t.Run(tc.name, func(t *testing.T) {
				value := input
				value.Guidance = tc.guidance
				got, err := AllocateProblemOptionsAssignedTilts(value, tc.members)
				if err == nil || got != nil {
					t.Fatalf("insufficient input produced allocation %+v err=%v", got, err)
				}
			})
		}
	})
	t.Run("explicit-general-is-an-ordinary-reference", func(t *testing.T) {
		value := input
		value.Guidance = input.Guidance[2:3]
		got, err := AllocateProblemOptionsAssignedTilts(value, 1)
		if err != nil || !reflect.DeepEqual(got, []ProblemDirectionRef{{"chosen-problem", "general"}}) {
			t.Fatalf("explicit general allocation=%+v err=%v", got, err)
		}
	})
	t.Run("admitted-meaning-is-not-readmitted", func(t *testing.T) {
		value := input
		value.Problem.Disposition = "admitted-disposition-sentinel"
		value.Guidance = append([]ProblemGuidanceSelection(nil), input.Guidance...)
		value.Guidance[1].ProblemRef = "admitted-subject-sentinel"
		value.Guidance[1].Text = ""
		value.Guidance[1].Qualifications = nil
		got, err := AllocateProblemOptionsAssignedTilts(value, 1)
		if err != nil || !reflect.DeepEqual(got, []ProblemDirectionRef{{"chosen-problem", "compare"}}) {
			t.Fatalf("allocation re-admitted meaning/subject: %+v %v", got, err)
		}
	})
	t.Run("captured-member-count-is-required", func(t *testing.T) {
		for _, members := range []int{0, -1} {
			if got, err := AllocateProblemOptionsAssignedTilts(input, members); err == nil || got != nil {
				t.Fatalf("members=%d allocation=%+v err=%v", members, got, err)
			}
		}
	})
}
