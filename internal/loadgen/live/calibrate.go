package live

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/nickstrad/mini-gateway/internal/loadgen"
)

// Calibration file schema tag, ID prefix, and default pause between ramp steps.
const (
	CalibrationSchema = "mini-gateway-calibration/1"
	calibIDPrefix     = "sha256:"
	DefaultCalibPause = time.Second
)

// ErrCalibrationFile is wrapped when a calibration JSON file is malformed,
// carries unexpected fields, or fails its calibration_id digest check.
var ErrCalibrationFile = errors.New("loadgen: calibration file")

// CalibrationStep is the JSON wire representation of one loadgen.StepResult.
type CalibrationStep struct {
	Rate           int64  `json:"rate"`
	Intended       int64  `json:"intended"`
	Sent           int64  `json:"sent"`
	Late           int64  `json:"late"`
	CouldNotSend   int64  `json:"could_not_send"`
	OK             int64  `json:"ok"`
	NotOK          int64  `json:"not_ok"`
	AchievedTenths int64  `json:"achieved_tenths"`
	P50Ns          int64  `json:"p50_ns"`
	P99Ns          int64  `json:"p99_ns"`
	MaxNs          int64  `json:"max_ns"`
	Valid          bool   `json:"valid"`
	Reason         string `json:"reason"`
}

// Calibration is the self-identifying calibration record written by -calibrate
// and referenced by campaign manifests via CalibrationID.
type Calibration struct {
	Schema        string            `json:"schema"`
	CalibrationID string            `json:"calibration_id,omitempty"`
	Conditions    map[string]string `json:"conditions"`
	Steps         []CalibrationStep `json:"steps"`
	Capacity      int64             `json:"capacity"`
	StoppedBy     string            `json:"stopped_by"`
}

// CalibrateOptions configures a live multi-step calibration run against a server.
type CalibrateOptions struct {
	Run          Options
	Config       loadgen.CalibrationConfig
	StepDuration time.Duration
	Pause        time.Duration
	Conditions   map[string]string
}

// Calibrate steps the target rate upward until a rate fails (after retries),
// MaxSteps is reached, or MaxRate is exceeded, pausing between steps so the
// server drains before the next measurement.
func Calibrate(ctx context.Context, o CalibrateOptions) (Calibration, error) {
	if err := o.Config.Validate(); err != nil {
		return Calibration{}, err
	}
	if o.Pause == 0 {
		o.Pause = DefaultCalibPause
	}
	o.Run.defaults()
	cal := Calibration{Schema: CalibrationSchema, Conditions: calibConditions(o)}
	var steps []loadgen.StepResult
	for {
		rate, ok := o.Config.Next(steps)
		if !ok {
			break
		}
		run := o.Run
		run.Plan.Rate = rate
		run.Plan.DurationNs = int64(o.StepDuration)
		run.RunID, run.Arm = "", "calibrate-rate-"+strconv.FormatInt(rate, 10)
		res, err := Run(ctx, run)
		if err != nil {
			return cal, err
		}
		if res.Stopped {
			return cal, context.Canceled
		}
		step := loadgen.EvaluateStep(o.Config, res.Snapshot)
		steps = append(steps, step)
		cal.Steps = append(cal.Steps, CalibrationStep(step))
		fmt.Fprintf(run.Status, "calibrate: rate %d/s achieved %s/s p99 %s late %d could-not-send %d not-ok %d: %s\n", rate,
			loadgen.FormatTenths(step.AchievedTenths), loadgen.FormatNs(step.P99Ns), step.Late, step.CouldNotSend, step.NotOK, step.Reason)
		select {
		case <-ctx.Done():
			return cal, ctx.Err()
		case <-time.After(o.Pause):
		}
	}
	cal.Capacity = loadgen.Capacity(steps)
	cal.StoppedBy = stoppedBy(steps, o.Config)
	return cal, nil
}

func stoppedBy(steps []loadgen.StepResult, c loadgen.CalibrationConfig) string {
	if len(steps) == 0 {
		return "no-step"
	}
	last := steps[len(steps)-1]
	switch {
	case !last.Valid:
		return last.Reason
	case len(steps) >= c.MaxSteps:
		return "max-steps"
	}
	return "max-rate"
}

func calibConditions(o CalibrateOptions) map[string]string {
	host, _ := os.Hostname()
	p := o.Run.Plan
	tlsMode := "off"
	if o.Run.TLS != nil {
		tlsMode = "on"
	}
	c := map[string]string{
		"host": host, "cpus": strconv.Itoa(runtime.NumCPU()), "addr": o.Run.Addr, "tls": tlsMode,
		"profile": p.Profile.String(), "read_from": p.ReadFrom, "tenants": strconv.Itoa(p.Tenants), "keys": strconv.FormatInt(p.Keys, 10),
		"conns": strconv.Itoa(o.Run.Tracker.Conns), "max_outstanding": strconv.Itoa(o.Run.Tracker.MaxOutstanding),
		"late_after_ns": strconv.FormatInt(o.Run.Tracker.LateAfterNs, 10), "step_duration_ns": strconv.FormatInt(int64(o.StepDuration), 10),
		"start_rate": strconv.FormatInt(o.Config.StartRate, 10), "factor_permille": strconv.FormatInt(o.Config.FactorPermille, 10),
		"max_rate": strconv.FormatInt(o.Config.MaxRate, 10), "p99_bound_ns": strconv.FormatInt(o.Config.P99BoundNs, 10),
		"seed": strconv.FormatInt(p.Seed, 10), "validity_permille": strconv.FormatInt(loadgen.ValidityPermille, 10),
		"retries": strconv.Itoa(o.Config.Retries),
	}
	for k, v := range o.Conditions {
		c["extra."+k] = v
	}
	return c
}

// Encode marshals c with CalibrationID set to "sha256:" of its canonical JSON
// encoding (with calibration_id omitted) so any edit invalidates the ID.
func (c Calibration) Encode() ([]byte, error) {
	c.CalibrationID = ""
	body, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	c.CalibrationID = calibIDPrefix + hex.EncodeToString(sum[:])
	return json.MarshalIndent(c, "", " ")
}

// DecodeCalibration parses a single calibration JSON document, rejecting
// unknown fields, trailing data, schema mismatches, and ID digest mismatches.
func DecodeCalibration(b []byte) (Calibration, error) {
	var c Calibration
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("%w: %v", ErrCalibrationFile, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return c, fmt.Errorf("%w: data after the calibration document", ErrCalibrationFile)
	}
	if c.Schema != CalibrationSchema {
		return c, fmt.Errorf("%w: schema %q (want %q)", ErrCalibrationFile, c.Schema, CalibrationSchema)
	}
	again, err := c.Encode()
	if err != nil {
		return c, err
	}
	var check Calibration
	if err := json.Unmarshal(again, &check); err != nil {
		return c, err
	}
	if check.CalibrationID != c.CalibrationID {
		return c, fmt.Errorf("%w: calibration_id %s does not match the content (%s)", ErrCalibrationFile, c.CalibrationID, check.CalibrationID)
	}
	return c, nil
}
