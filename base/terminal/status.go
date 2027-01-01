package terminal

// ProgramStatusState is what a program says it is doing in an OSC 7501
// report.
type ProgramStatusState int

const (
	ProgramStatusIdle ProgramStatusState = iota
	ProgramStatusWorking
	ProgramStatusDone
	ProgramStatusBlocked
	ProgramStatusError
	// ProgramStatusClear removes a record: its id and every record below
	// it, or every record when ID is empty. A full reset also reports it.
	ProgramStatusClear
)

// ProgramStatusKind is what a blocked program needs from the user.
type ProgramStatusKind int

const (
	ProgramStatusKindNone ProgramStatusKind = iota
	ProgramStatusKindPermission
	ProgramStatusKindQuestion
	ProgramStatusKindAuth
)

// ProgramStatus is an OSC 7501 status report for the record ID, which is
// empty for the program's own record. Progress is -1 when absent, or from
// 0 to 100 for working and blocked states.
type ProgramStatus struct {
	State    ProgramStatusState
	Kind     ProgramStatusKind
	Progress int
	ID       string
	App      string
	Title    string
	Message  string
}

// ProgressState is the state in an OSC 9;4 progress report.
type ProgressState int

const (
	ProgressRemove ProgressState = iota
	ProgressSet
	ProgressError
	ProgressIndeterminate
	ProgressPaused
)
