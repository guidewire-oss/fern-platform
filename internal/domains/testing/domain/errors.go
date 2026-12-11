package domain

import "errors"

var (
	ErrInvalidTestRun = errors.New("invalid test run")
)

// ErrInvalidSpecHistoryQuery is returned when a test history query does not
// identify a project and a test.
var ErrInvalidSpecHistoryQuery = errors.New("invalid spec history query")
