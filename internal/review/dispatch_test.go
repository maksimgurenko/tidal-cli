package review

import (
	"sync/atomic"
	"testing"
)

func TestAuthorizedStep(t *testing.T) {
	var zero AuthorizedStep
	if zero.Consume(Request{}) == nil {
		t.Fatal("zero step")
	}
	req := Request{Method: "DELETE", Key: "a"}
	s := AuthorizedStep{request: req, used: new(atomic.Bool), check: func() error { return nil }}
	copy := s
	if s.Consume(Request{}) == nil || s.Consume(req) != nil || copy.Consume(req) == nil {
		t.Fatal("request guard")
	}
}
