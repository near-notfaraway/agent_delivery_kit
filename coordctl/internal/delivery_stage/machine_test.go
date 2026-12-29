package delivery_stage

import (
	"errors"
	"reflect"
	"testing"
)

func TestTransitionRunsExitEdgeAndEntryChecks(t *testing.T) {
	const exit, edge, entry Check = 100, 101, 102
	machine := definitions{
		"a": {exit: []Check{exit}, edges: map[string]transition{"b": {checks: []Check{edge}}, "c": {}}},
		"b": {enter: []Check{entry}},
		"c": {},
	}
	stop := errors.New("edge rejected")
	for _, tc := range []struct {
		to      string
		fail    bool
		want    []Check
		wantErr error
	}{
		{"b", false, []Check{exit, edge, entry}, nil},
		{"b", true, []Check{exit, edge}, stop},
		{"c", false, []Check{exit}, nil},
		{"a", false, nil, nil},
	} {
		var seen []Check
		_, err := machine.apply(Update{From: "a", To: tc.to}, func(check Check) error {
			seen = append(seen, check)
			if tc.fail && check == edge {
				return stop
			}
			return nil
		})
		if !errors.Is(err, tc.wantErr) || !reflect.DeepEqual(seen, tc.want) {
			t.Fatalf("to %q, failing=%v: got checks %v, err %v; want %v, %v", tc.to, tc.fail, seen, err, tc.want, tc.wantErr)
		}
	}
}

func TestRetiredStagesCannotDriveDelivery(t *testing.T) {
	for _, stage := range []string{"awaiting_confirmation", "awaiting_code_review", "releasing"} {
		for _, update := range []Update{
			{From: stage, To: "verifying"},
			{From: stage, To: stage},
			{From: "blocked", PreviousResume: stage, Resume: stage, To: stage},
		} {
			if _, err := Apply(update, func(Check) error { return nil }); err == nil {
				t.Errorf("accepted retired stage: %+v", update)
			}
		}
	}
}

func TestProtectedStageDoesNotImplicitlyAllowRollback(t *testing.T) {
	machine := definitions{"future": {designProtected: true}, "designing": {}}
	if _, err := machine.apply(Update{From: "future", To: "designing"}, func(Check) error { return nil }); err == nil {
		t.Fatal("design protection alone must not authorize rollback")
	}
}

func TestRejectedTransitionDoesNotReturnRecordEffect(t *testing.T) {
	const entry Check = 100
	machine := definitions{
		"a": {edges: map[string]transition{"b": {resume: ClearResume}}},
		"b": {enter: []Check{entry}},
	}
	wantErr := errors.New("design gate rejected")
	effect, err := machine.apply(Update{From: "a", To: "b"}, func(Check) error {
		return wantErr
	})
	if effect != KeepResume || !errors.Is(err, wantErr) {
		t.Fatalf("got effect %v and error %v, want no effect and %v", effect, err, wantErr)
	}
	effect, err = machine.apply(Update{From: "a", To: "b"}, func(Check) error { return nil })
	if effect != ClearResume || err != nil {
		t.Fatalf("got effect %v and error %v, want the edge effect", effect, err)
	}
}
