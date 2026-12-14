package store

import (
	"errors"
	"path/filepath"
)

// ReportInput supplies a run-local reader to the log-derived renderer.
type ReportInput struct {
	RunDir string
	Blobs  *Store
}

// ReportRenderer produces complete report bytes without publishing them.
type ReportRenderer func(ReportInput) ([]byte, error)

// PublishLogReport locks one run and supplies its run-local reader to a
// log-derived renderer. It does not read the optional legacy state or log
// caches. The renderer admits the canonical log under the lock before the
// report is atomically replaced.
func PublishLogReport(runDir string, render ReportRenderer) (string, error) {
	if render == nil {
		return "", errors.New("report renderer is required")
	}
	writer, err := OpenRunWriter(runDir)
	if err != nil {
		return "", err
	}
	defer func() { _ = writer.Close() }()
	data, err := render(ReportInput{RunDir: writer.runDir, Blobs: writer.store})
	if err != nil {
		return "", err
	}
	return publishReportData(writer, data)
}

func publishReportData(writer *RunWriter, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("report renderer produced no bytes")
	}
	if _, err := atomicWrite(writer.runDir, "report.md", data, writer.store.fault, "report", false); err != nil {
		return "", err
	}
	return filepath.Join(writer.runDir, "report.md"), nil
}
