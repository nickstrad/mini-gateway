package live_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/loadgen/live"
)

func encodedCalibration(t *testing.T) []byte {
	t.Helper()
	c := live.Calibration{Schema: live.CalibrationSchema, Capacity: 17, StoppedBy: "max-rate", Conditions: map[string]string{"path": "bridge"},
		Steps: []live.CalibrationStep{{Rate: 10, Intended: 10, Sent: 10, OK: 10, Valid: true}}}
	b, err := c.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func withField(t *testing.T, b []byte, edit func(map[string]json.RawMessage)) []byte {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	edit(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestACalibrationFileWithContentOutsideItsIdentityIsRefused proves
// DecodeCalibration rejects unknown fields and trailing data while allowing trailing whitespace.
func TestACalibrationFileWithContentOutsideItsIdentityIsRefused(t *testing.T) {
	b := encodedCalibration(t)
	back, err := live.DecodeCalibration(b)
	if err != nil || back.Capacity != 17 || len(back.Steps) != 1 {
		t.Fatalf("the clean file: %v %+v", err, back)
	}
	cases := map[string][]byte{
		"an undeclared top-level field": withField(t, b, func(m map[string]json.RawMessage) {
			m["undeclared_condition"] = json.RawMessage(`"different server"`)
		}),
		"an undeclared step field": withField(t, b, func(m map[string]json.RawMessage) {
			var steps bytes.Buffer
			if err := json.Compact(&steps, m["steps"]); err != nil || !bytes.Contains(steps.Bytes(), []byte(`"rate":10,`)) {
				t.Fatalf("steps %s: %v", m["steps"], err)
			}
			m["steps"] = bytes.Replace(steps.Bytes(), []byte(`"rate":10,`), []byte(`"rate":10,"server":"other",`), 1)
		}),
		"a second document after the first": append(append([]byte{}, b...), []byte("\n{\"capacity\": 99}")...),
		"trailing bytes after the document": append(append([]byte{}, b...), []byte(" x")...),
	}
	for name, bad := range cases {
		if _, err := live.DecodeCalibration(bad); !errors.Is(err, live.ErrCalibrationFile) {
			t.Errorf("%s kept the accepted id: %v", name, err)
		}
	}
	if _, err := live.DecodeCalibration(append(append([]byte{}, b...), " \n\t"...)); err != nil {
		t.Fatalf("trailing white space only: %v", err)
	}
}
