package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"kanjia/internal/covcontract"
)

// Diagnostic-only reference implementation of the coverage interval contract
// (KJ-R56-003, strict protocol KJ-R57-004). It reads one bounded JSON batch
// from stdin and writes the computed results to stdout. It has no access to
// the database, recordings, configuration or network: operators pipe a
// canonical batch produced from read-only diagnostics and compare it against
// the Rust helper and the Python guard. Exit code 2 means the request or
// envelope was invalid/too large.
const (
	coverageRefProtocol         = 1
	coverageRefCoverageProtocol = 2
	coverageRefMaxWindows       = 50
	coverageRefMaxSegments      = 256
	coverageRefMaxInputBytes    = 1 << 20
	coverageRefMaxOutputBytes   = 256 << 10
)

type coverageRefWindow struct {
	EventID int64             `json:"event_id"`
	Input   covcontract.Input `json:"input"`
}

type coverageRefBatch struct {
	Protocol int                 `json:"protocol"`
	Windows  []coverageRefWindow `json:"windows"`
}

type coverageRefRow struct {
	EventID int64 `json:"event_id"`
	covcontract.Result
}

type coverageRefOut struct {
	Protocol         int              `json:"protocol"`
	CoverageProtocol int              `json:"coverage_protocol"`
	Results          []coverageRefRow `json:"results"`
}

func coverageRefFail(msg string) int {
	_, _ = os.Stderr.WriteString("coverage-reference: " + msg + "\n")
	return 2
}

// coverageRefNoDuplicateKeys walks the raw JSON tokens and rejects any object
// with a repeated key (KJ-R57-004). encoding/json silently keeps the last
// value, which would let a duplicate field change semantics unnoticed.
func coverageRefNoDuplicateKeys(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		d, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch d {
		case '{':
			seen := map[string]bool{}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return err
				}
				k, ok := kt.(string)
				if !ok {
					return fmt.Errorf("object key is not a string")
				}
				if seen[k] {
					return fmt.Errorf("duplicate key %q", k)
				}
				seen[k] = true
				if err := walk(); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
		case '[':
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("trailing data after batch")
	}
	return nil
}

// coverageRefKeys requires an exact key set on a JSON object.
func coverageRefKeys(raw []byte, want ...string) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if len(m) != len(want) {
		return nil, fmt.Errorf("field set mismatch: got %d keys want %d", len(m), len(want))
	}
	for _, k := range want {
		if _, ok := m[k]; !ok {
			return nil, fmt.Errorf("missing field %q", k)
		}
	}
	return m, nil
}

func coverageRefInt(raw json.RawMessage) (int64, error) {
	if len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '"' {
		return 0, fmt.Errorf("string where integer expected")
	}
	var v int64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, err
	}
	return v, nil
}

func coverageRefValidateInput(raw []byte) (covcontract.Input, error) {
	var in covcontract.Input
	m, err := coverageRefKeys(raw, "required_from_ms", "required_to_ms", "segments",
		"open_start_ms", "open_last_video_ms", "open_fresh", "now_ms", "pre_ms")
	if err != nil {
		return in, err
	}
	// Type validation is done by the typed decode below; first check the
	// numeric fields so that missing keys cannot silently decode as zero.
	for _, k := range []string{"required_from_ms", "required_to_ms", "open_start_ms",
		"open_last_video_ms", "now_ms", "pre_ms"} {
		if _, err := coverageRefInt(m[k]); err != nil {
			return in, fmt.Errorf("%s: %w", k, err)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return in, err
	}
	if in.RequiredToMS <= in.RequiredFromMS {
		return in, fmt.Errorf("invalid required window")
	}
	if in.PreMS < 0 || in.NowMS < 0 {
		return in, fmt.Errorf("negative time value")
	}
	if len(in.Segments) > coverageRefMaxSegments {
		return in, fmt.Errorf("too many segments in window")
	}
	var segRaw []json.RawMessage
	if err := json.Unmarshal(m["segments"], &segRaw); err != nil {
		return in, fmt.Errorf("segments: %w", err)
	}
	for _, sr := range segRaw {
		sm, err := coverageRefKeys(sr, "from", "to")
		if err != nil {
			return in, fmt.Errorf("segment: %w", err)
		}
		f, err := coverageRefInt(sm["from"])
		if err != nil {
			return in, fmt.Errorf("segment.from: %w", err)
		}
		to, err := coverageRefInt(sm["to"])
		if err != nil {
			return in, fmt.Errorf("segment.to: %w", err)
		}
		if to <= f {
			return in, fmt.Errorf("segment must satisfy from<to")
		}
	}
	return in, nil
}

func coverageReference() int {
	data, err := io.ReadAll(io.LimitReader(os.Stdin, coverageRefMaxInputBytes+1))
	if err != nil || len(data) > coverageRefMaxInputBytes {
		return coverageRefFail("input too large or unreadable")
	}
	if err := coverageRefNoDuplicateKeys(data); err != nil {
		return coverageRefFail("invalid json: " + err.Error())
	}
	env, err := coverageRefKeys(data, "protocol", "windows")
	if err != nil {
		return coverageRefFail("invalid envelope: " + err.Error())
	}
	protocol, err := coverageRefInt(env["protocol"])
	if err != nil || protocol != coverageRefProtocol {
		return coverageRefFail("protocol mismatch")
	}
	var winRaw []json.RawMessage
	if err := json.Unmarshal(env["windows"], &winRaw); err != nil {
		return coverageRefFail("windows must be a list")
	}
	if len(winRaw) > coverageRefMaxWindows {
		return coverageRefFail("too many windows")
	}
	seen := make(map[int64]bool, len(winRaw))
	results := make([]coverageRefRow, 0, len(winRaw))
	for _, wr := range winRaw {
		wm, err := coverageRefKeys(wr, "event_id", "input")
		if err != nil {
			return coverageRefFail("window: " + err.Error())
		}
		eid, err := coverageRefInt(wm["event_id"])
		if err != nil || eid <= 0 {
			return coverageRefFail(fmt.Sprintf("invalid event_id %d", eid))
		}
		if seen[eid] {
			return coverageRefFail(fmt.Sprintf("duplicate event_id %d", eid))
		}
		seen[eid] = true
		in, err := coverageRefValidateInput(wm["input"])
		if err != nil {
			return coverageRefFail(fmt.Sprintf("window %d: %s", eid, err.Error()))
		}
		results = append(results, coverageRefRow{EventID: eid, Result: covcontract.Compute(in)})
	}
	out, err := json.Marshal(coverageRefOut{
		Protocol:         coverageRefProtocol,
		CoverageProtocol: coverageRefCoverageProtocol,
		Results:          results,
	})
	if err != nil {
		return coverageRefFail("encode failed")
	}
	if len(out) > coverageRefMaxOutputBytes {
		return coverageRefFail("output too large")
	}
	if _, err := os.Stdout.Write(out); err != nil {
		return 2
	}
	return 0
}
