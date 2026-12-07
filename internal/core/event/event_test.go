package event_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/TristanBietsch/mill/internal/core"
	"github.com/TristanBietsch/mill/internal/core/event"
	"github.com/TristanBietsch/mill/internal/errs"
)

var ts = time.Date(2026, 11, 13, 12, 4, 0, 501_000_000, time.UTC)

func intp(i int) *int { return &i }

func all() []event.Event {
	return []event.Event{
		{Seq: 1, TS: ts, Payload: event.RunCreated{LogV: event.LogV, Run: "0b9e4c1a7d2f4e6b9a1c3d5e7f901234", Pipeline: "label-issues", BundleHash: "sha256:5d1c", Local: true}},
		{Seq: 2, TS: ts, Payload: event.NodeExpanded{Node: "label", Count: 2}},
		{Seq: 3, TS: ts, NR: "label[0]@1", Payload: event.NodeRunCreated{Node: "label", Attempt: 1, Item: intp(0), Mode: "each", Part: "agent"}},
		{Seq: 4, TS: ts, NR: "fetch@1", Payload: event.NodeRunCreated{Node: "fetch", Attempt: 1, Mode: "batch", Part: "sh"}},
		{Seq: 5, TS: ts, NR: "label[0]@1", Payload: event.NodeRunStarted{}},
		{Seq: 6, TS: ts, NR: "label[0]@1", Payload: event.NodeRunFinished{State: core.StateDone, DurationMS: 817, ItemsOut: map[string]int{"out": 1}}},
		{Seq: 7, TS: ts, NR: "fetch@1", Payload: event.NodeRunFinished{State: core.StateFailed, ExitCode: 2, ItemsOut: map[string]int{},
			Error: errs.ToObject(errs.New("M5201", `node "fetch": exit 2`).InNode("fetch"))}},
		{Seq: 8, TS: ts, NR: "post@1", Payload: event.NodeRunSkipped{Node: "post", Part: "sh", Reason: "upstream_failed"}},
		{Seq: 9, TS: ts, Payload: event.RunFinished{State: core.StateFailed, Reason: "M5201", DurationMS: 900}},
	}
}

func TestEncodeDecode_RoundTrip(t *testing.T) {
	for _, e := range all() {
		line, err := event.Encode(e)
		if err != nil {
			t.Fatal(err)
		}
		if strings.ContainsRune(string(line), '\n') {
			t.Errorf("%s: not one line", e.Type())
		}
		got, err := event.Decode(line)
		if err != nil {
			t.Fatalf("%s: %v", e.Type(), err)
		}
		// The error object's cause is `any`: compare by re-encoding.
		again, err := event.Encode(got)
		if err != nil || string(again) != string(line) {
			t.Errorf("%s: round trip changed the line:\n %s\n %s", e.Type(), line, again)
		}
		if got.Seq != e.Seq || !got.TS.Equal(e.TS) || got.NR != e.NR || got.Type() != e.Type() {
			t.Errorf("%s: envelope %+v", e.Type(), got)
		}
		if _, isFinished := e.Payload.(event.NodeRunFinished); !isFinished && !reflect.DeepEqual(got.Payload, e.Payload) {
			t.Errorf("%s: payload %+v, want %+v", e.Type(), got.Payload, e.Payload)
		}
	}
}

// The line format is a contract (storage.md §3): pin it.
func TestEncode_Golden(t *testing.T) {
	want := []string{
		`{"seq":1,"ts":"2026-11-13T12:04:00.501Z","type":"RunCreated","data":{"log_v":1,"run":"0b9e4c1a7d2f4e6b9a1c3d5e7f901234","pipeline":"label-issues","bundle_hash":"sha256:5d1c","local":true}}`,
		`{"seq":2,"ts":"2026-11-13T12:04:00.501Z","type":"NodeExpanded","data":{"node":"label","count":2}}`,
		`{"seq":3,"ts":"2026-11-13T12:04:00.501Z","type":"NodeRunCreated","nr":"label[0]@1","data":{"node":"label","attempt":1,"item":0,"mode":"each","part":"agent"}}`,
		`{"seq":4,"ts":"2026-11-13T12:04:00.501Z","type":"NodeRunCreated","nr":"fetch@1","data":{"node":"fetch","attempt":1,"item":null,"mode":"batch","part":"sh"}}`,
		`{"seq":5,"ts":"2026-11-13T12:04:00.501Z","type":"NodeRunStarted","nr":"label[0]@1","data":{}}`,
		`{"seq":6,"ts":"2026-11-13T12:04:00.501Z","type":"NodeRunFinished","nr":"label[0]@1","data":{"state":"done","exit_code":0,"duration_ms":817,"items_out":{"out":1}}}`,
	}
	for i, w := range want {
		got, err := event.Encode(all()[i])
		if err != nil || string(got) != w {
			t.Errorf("line %d:\n got %s\nwant %s (%v)", i+1, got, w, err)
		}
	}
}

func TestDecode_UnknownTypeKept(t *testing.T) {
	line := `{"seq":7,"ts":"2026-11-13T12:04:00.501Z","type":"BudgetWarning","data":{"limit":"max_tokens","used":1610000}}`
	e, err := event.Decode([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := e.Payload.(event.Raw)
	if !ok || e.Type() != "BudgetWarning" || !strings.Contains(string(raw.JSON), "max_tokens") {
		t.Fatalf("payload %#v", e.Payload)
	}
	again, _ := event.Encode(e)
	if string(again) != line {
		t.Errorf("an unknown event must survive a round trip:\n %s", again)
	}
}

func TestDecode_UnknownFieldsIgnored(t *testing.T) {
	e, err := event.Decode([]byte(`{"seq":2,"ts":"2026-11-13T12:04:00Z","type":"NodeExpanded","future":1,"data":{"node":"a","count":3,"later":true}}`))
	if p, ok := e.Payload.(event.NodeExpanded); err != nil || !ok || p.Count != 3 {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestDecode_Bad(t *testing.T) {
	for _, line := range []string{
		``, `{`, `{"seq":1}`, `{"type":"RunCreated","ts":"2026-11-13T12:04:00Z"}`,
		`{"seq":1,"ts":"yesterday","type":"RunCreated","data":{}}`,
		`{"seq":1,"ts":"2026-11-13T12:04:00Z","type":"NodeExpanded","data":{"count":"three"}}`,
	} {
		if _, err := event.Decode([]byte(line)); err == nil {
			t.Errorf("%q decoded", line)
		}
	}
}
