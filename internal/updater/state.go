package updater

import "time"

const (
	JournalSchema = 1
	StatusSchema  = 1

	StepPrepared  = "prepared"
	StepSwap      = "swap"
	StepCommitted = "committed"
	StepRollback  = "rollback"
	StepAttention = "attention"
	StepDone      = "done"

	ResultRunning        = "running"
	ResultOK             = "ok"
	ResultFailed         = "failed"
	ResultRolledBack     = "rolled_back"
	ResultNeedsAttention = "NEEDS_ATTENTION"
)

type Journal struct {
	Schema          int       `json:"Schema"`
	RequestId       string    `json:"RequestId"`
	Reason          string    `json:"Reason"`
	Step            string    `json:"Step"`
	From            string    `json:"From"`
	To              string    `json:"To"`
	FromSha256      string    `json:"FromSha256"`
	ToSha256        string    `json:"ToSha256"`
	Backup          string    `json:"Backup"`
	BinaryPrevious  string    `json:"BinaryPrevious"`
	Staged          string    `json:"Staged"`
	RestoreDatabase bool      `json:"RestoreDatabase"`
	Quiesced        bool      `json:"Quiesced"`
	FailureCode     string    `json:"FailureCode"`
	StartedAt       time.Time `json:"StartedAt"`
	FinishedAt      time.Time `json:"FinishedAt,omitzero"`
}

type Status struct {
	Schema           int       `json:"Schema"`
	RequestId        string    `json:"RequestId"`
	Step             string    `json:"Step"`
	Result           string    `json:"Result"`
	Code             string    `json:"Code"`
	Message          string    `json:"Message"`
	From             string    `json:"From"`
	To               string    `json:"To"`
	DatabaseRestored bool      `json:"DatabaseRestored"`
	Commands         []string  `json:"Commands"`
	StartedAt        time.Time `json:"StartedAt"`
	FinishedAt       time.Time `json:"FinishedAt,omitzero"`
}

func (j Journal) status(result, code, message string) Status {
	return Status{
		Schema: StatusSchema, RequestId: j.RequestId, Step: j.Step, Result: result, Code: code, Message: message,
		From: j.From, To: j.To, StartedAt: j.StartedAt, Commands: []string{},
	}
}
