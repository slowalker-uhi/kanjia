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
// (KJ-R56-003). It reads one bounded JSON batch from stdin and writes the
// computed results to stdout. It has no access to the database, recordings,
// configuration or network: operators pipe a canonical batch produced from
// read-only diagnostics and compare it against the Rust helper and the Python
// guard. Exit code 2 means the request or envelope was invalid/too large.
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

func coverageReference() int {
	data, err := io.ReadAll(io.LimitReader(os.Stdin, coverageRefMaxInputBytes+1))
	if err != nil || len(data) > coverageRefMaxInputBytes {
		return coverageRefFail("input too large or unreadable")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var batch coverageRefBatch
	if err := dec.Decode(&batch); err != nil {
		return coverageRefFail("invalid json: " + err.Error())
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return coverageRefFail("trailing data after batch")
	}
	if batch.Protocol != coverageRefProtocol {
		return coverageRefFail("protocol mismatch")
	}
	if len(batch.Windows) > coverageRefMaxWindows {
		return coverageRefFail("too many windows")
	}
	seen := make(map[int64]bool, len(batch.Windows))
	results := make([]coverageRefRow, 0, len(batch.Windows))
	for _, w := range batch.Windows {
		if w.EventID <= 0 {
			return coverageRefFail(fmt.Sprintf("invalid event_id %d", w.EventID))
		}
		if seen[w.EventID] {
			return coverageRefFail(fmt.Sprintf("duplicate event_id %d", w.EventID))
		}
		seen[w.EventID] = true
		if len(w.Input.Segments) > coverageRefMaxSegments {
			return coverageRefFail("too many segments in window")
		}
		results = append(results, coverageRefRow{EventID: w.EventID, Result: covcontract.Compute(w.Input)})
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
