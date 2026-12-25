package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"

	"tidal-cli/internal/review"
)

// Row contains public presentation fields only. Map service and domain types
// explicitly (see TrackRow). Never pass transport bodies or session objects.
type Row map[string]any

type Page struct {
	Next     *string `json:"next"`
	Complete bool    `json:"complete"`
}
type Issue struct {
	Input  string `json:"input"`
	Reason string `json:"reason"`
}
type Result struct {
	Status string  `json:"status"`
	Kind   string  `json:"kind"`
	Data   []Row   `json:"data"`
	Page   *Page   `json:"page,omitempty"`
	Issues []Issue `json:"issues,omitempty"`
	Report any     `json:"report,omitempty"`
	// Columns overrides default text columns. A caller's --fields takes priority.
	Columns []string `json:"-"`
	// Optional sanitized diagnostic for incomplete reads or stopped applications.
	Diagnostic *Failure `json:"-"`
	preview    *review.Proposal
}

func (r Result) outcome() *Failure {
	var failure Failure
	switch r.Status {
	case "ok", "preview", "unchanged", "rejected", "verified":
		return nil
	case "incomplete":
		failure = Failure{6, "INCOMPLETE", "Read incomplete. Inspect the reported issues."}
	case "failed", "partial":
		failure = Failure{7, "STOPPED", "Application stopped. Inspect the proposal before further changes."}
	case "unverified":
		failure = Failure{8, "UNVERIFIED", "Outcome uncertain. Inspect the proposal before further changes."}
	default:
		return &Failure{1, "RESULT", "Invalid result status."}
	}
	if r.Diagnostic != nil {
		failure.Code, failure.Message = r.Diagnostic.Code, r.Diagnostic.Message
	}
	return &failure
}

// Deliver emits only usable results. For resultless failures return Fail
// directly from the handler. The caller returns Deliver's error to Status.
func (i Input) Deliver(r Result) error {
	if r.Status == "" {
		r.Status = "ok"
	}
	if len(r.Issues) > 0 || r.Page != nil && !r.Page.Complete {
		if len(r.Issues) == 0 || (r.Status != "ok" && r.Status != "incomplete") {
			return Fail(1, "RESULT", "Invalid read result.")
		}
		r.Status = "incomplete"
		if r.Page != nil {
			r.Page = &Page{Next: r.Page.Next}
		}
	} else if r.Status == "incomplete" {
		return Fail(1, "RESULT", "Missing read issues.")
	}
	outcome := r.outcome()
	if outcome != nil && outcome.Exit == 1 {
		return outcome
	}
	if r.Data == nil {
		r.Data = []Row{}
	}
	if i.Has("fields") && i.Path != "analyze coverage" {
		r.Columns = strings.Split(i.Value("fields"), ",")
		rows := make([]Row, len(r.Data))
		for n, row := range r.Data {
			rows[n] = Row{}
			for _, field := range r.Columns {
				rows[n][field] = row[field]
			}
		}
		r.Data = rows
	}
	// Preserve the known application outcome even if its report cannot
	// be delivered. In particular, never downgrade an uncertain write.
	deliveryError := func(err error) error {
		if outcome != nil && outcome.Exit >= 7 {
			return outcome
		}
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return deliveryError(Fail(1, "RESULT", "Cannot encode result."))
	}
	if i.Has("json") {
		data = append(data, '\n')
	} else {
		data, err = r.text(data, i.Path)
		if err != nil {
			return deliveryError(Fail(1, "RESULT", "Cannot format result."))
		}
	}
	if err := writeAndFlush(i.Streams.Out, data); err != nil {
		return deliveryError(err)
	}
	if outcome != nil {
		return outcome
	}
	return nil
}

func writeAndFlush(w io.Writer, data []byte) error {
	n, err := w.Write(data)
	if f, ok := w.(interface{ Flush() error }); ok && err == nil {
		err = f.Flush()
	}
	if err != nil || n != len(data) {
		return Fail(1, "OUTPUT", "Could not deliver output.")
	}
	return nil
}

func (i Input) Progress(message string) error {
	return writeAndFlush(i.Streams.Err, []byte(Quote(message)+"\n"))
}

var promptID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Preview delivers the entire preview before reading a decision. Only the
// interactive handler supplies read, after checking all three terminals.
// It owns matching the exact phrase and forwarding a decision to review.
func (i Input) Preview(r Result, read func() error) error {
	if r.Kind != "proposal" || i.Has("fields") {
		return Fail(1, "RESULT", "Expected full proposal.")
	}
	if err := i.Deliver(r); err != nil {
		return err
	}
	if read == nil || r.Status != "preview" || len(r.Data) != 1 || i.Has("stdin") || i.Has("json") || i.Has("no-prompt") {
		return nil
	}
	id, _ := r.Data[0]["id"].(string)
	if !promptID.MatchString(id) {
		return Fail(1, "RESULT", "Invalid preview ID.")
	}
	prompt := "Type " + Quote("approve "+id) + ` to apply, "reject" to discard, or Enter to leave pending: `
	if err := writeAndFlush(i.Streams.Err, []byte(prompt)); err != nil {
		return err
	}
	return read()
}

// Decide offers one exact decision only after successful text delivery.
func (i Input) Decide(ctx context.Context, p review.Proposal) (string, error) {
	var decision string
	var read func() error
	if RequireInteractive(i) == nil && p.State == "pending" {
		read = func() error {
			line, err := terminalLine(ctx, int(i.Streams.In.(*os.File).Fd()))
			if err != nil {
				return err
			}
			switch line {
			case "approve " + p.ID:
				decision = "approve"
			case "reject":
				decision = "reject"
			}
			return ctx.Err()
		}
	}
	err := i.Preview(PreviewResult(p), read)
	return decision, err
}
