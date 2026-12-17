package mail

import (
	"errors"
	"strings"
	"testing"

	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/proton"
	mailsvc "github.com/roman-16/proton-cli/internal/service/mail"
	"github.com/roman-16/proton-cli/internal/ui"
)

func TestAnUnconfirmedSendSaysWhereToLook(t *testing.T) {
	for _, scheduled := range []bool{false, true} {
		cause := &proton.Unconfirmed{Err: errors.New("timeout")}
		err := unsent(errs.Naming("Atelier", &mailsvc.Unconfirmed{Draft: "draft-1", Subject: "Atelier", Scheduled: scheduled, Err: cause}))
		var coder errs.ExitCoder
		if !errors.As(err, &coder) || coder.ExitCode() != errs.ExitUnconfirmed {
			t.Fatalf("err %v does not exit %d", err, errs.ExitUnconfirmed)
		}
		var hinter errs.Hinter
		if !errors.As(err, &hinter) {
			t.Fatalf("err %v carries no hints", err)
		}
		hints := strings.Join(hinter.Hints(), "\n")
		folder := "--folder sent"
		if scheduled {
			folder = "--folder scheduled"
		}
		if !strings.Contains(hints, folder) || !strings.Contains(hints, "mail drafts send draft-1") {
			t.Errorf("hints = %q, want the %s listing and the draft", hints, folder)
		}
	}
}

func TestAnyOtherFailureIsLeftAsItIs(t *testing.T) {
	cause := errors.New("refused")
	if got := unsent(cause); got != cause {
		t.Errorf("unsent(%v) = %v, want it unchanged", cause, got)
	}
}

func TestTheEnvelopeNamesEveryRecipient(t *testing.T) {
	spec := envelope(ui.ResultSpec{Action: ui.Sent, Kind: "messages", Name: "Atelier"}, mailsvc.Content{
		From: &mailsvc.Sender{},
		To:   []mailsvc.Recipient{{Address: "camille@example.org"}},
		CC:   []mailsvc.Recipient{{Address: "jean@example.org"}},
	})
	if spec.Preview == nil {
		t.Fatal("the envelope has no preview")
	}
	for key, want := range map[string]string{"to": "[camille@example.org]", "cc": "[jean@example.org]", "bcc": "[]"} {
		got, ok := spec.Extra[key].([]string)
		if !ok || "["+strings.Join(got, " ")+"]" != want {
			t.Errorf("%s = %v, want %s", key, spec.Extra[key], want)
		}
	}
}
