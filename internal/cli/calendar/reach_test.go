package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/roman-16/proton-cli/internal/account/keys"
	"github.com/roman-16/proton-cli/internal/app"
	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/internal/confirm"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/proton"
	calsvc "github.com/roman-16/proton-cli/internal/service/calendar"
	"github.com/roman-16/proton-cli/internal/ui"
)

type addressBook struct {
	key   string
	asked int
}

func (d *addressBook) Do(context.Context, proton.Request) (*proton.Response, error) {
	return nil, errors.New("addressBook only decodes")
}

func (d *addressBook) Decode(_ context.Context, r proton.Request, out any) error {
	d.asked++
	answer := map[string]any{}
	if r.Path == "/core/v4/addresses/canonical" {
		var responses []map[string]any
		for _, email := range r.Query["Emails[]"] {
			responses = append(responses, map[string]any{"Email": email, "Response": map[string]any{"CanonicalEmail": email}})
		}
		answer["Responses"] = responses
	}
	if strings.HasSuffix(r.Query.Get("Email"), "@proton.me") {
		published := []map[string]any{{"PublicKey": d.key, "Primary": 1, "Flags": 3}}
		answer["Keys"], answer["Address"] = published, map[string]any{"Keys": published}
	}
	raw, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func TestInvitingSomebodyOutsideProtonIsSendingMail(t *testing.T) {
	key, err := pgphelper.GenerateKey("carol", "carol@proton.me")
	if err != nil {
		t.Fatal(err)
	}
	armored, err := key.GetArmoredPublicKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, policy string
		guests       []string
		refused      bool
		asked        bool
	}{
		{"outside, with mail blocked", "mail:all=deny", []string{"jane@example.com", "carol@proton.me"}, true, true},
		{"at Proton, with mail blocked", "mail:all=deny", []string{"carol@proton.me"}, false, true},
		{"outside, with another app blocked", "drive:all=deny", []string{"jane@example.com"}, false, false},
	} {
		source, err := confirm.Parse(tc.policy)
		if err != nil {
			t.Fatal(err)
		}
		book := &addressBook{key: armored}
		c := &kit.Invocation{Ctx: t.Context(), App: &app.App{
			Calendar: calsvc.New(book, func(context.Context) (*keys.Unlocked, error) { return &keys.Unlocked{}, nil }),
			Confirm:  confirm.Policy{source},
			UI:       ui.New(ui.Options{NoInput: true}),
		}}
		err = mayInvite(c, tc.guests)
		var coder errs.ExitCoder
		if refused := errors.As(err, &coder) && coder.ExitCode() == kit.ExitRefused; refused != tc.refused || (err != nil) != tc.refused {
			t.Errorf("%s: %v", tc.name, err)
		}
		if tc.refused && !strings.Contains(err.Error(), "Inviting jane@example.com means sending mail, and running proton mail messages send is turned off") {
			t.Errorf("%s: %v", tc.name, err)
		}
		if (book.asked > 0) != tc.asked {
			t.Errorf("%s: asked Proton %d times", tc.name, book.asked)
		}
	}
}

func TestAChangeToAnEventsMeetingAnswersToTheMeetPolicy(t *testing.T) {
	title, yes, no := "Design sync", true, false
	for _, tc := range []struct {
		name, policy string
		meets        bool
		patch        calsvc.EventPatch
		refused      bool
		keeps        bool
	}{
		{"renamed", "meet:all=deny", true, calsvc.EventPatch{Title: &title}, false, true},
		{"renamed, keeping the link it has", "meet meetings update:all=deny", true, calsvc.EventPatch{Title: &title, Meet: &yes}, false, true},
		{"renamed, with no meeting", "meet:all=deny", false, calsvc.EventPatch{Title: &title}, false, false},
		{"renamed, with another app blocked", "drive:all=deny", true, calsvc.EventPatch{Title: &title}, false, false},
		{"link taken off", "deletions=deny", true, calsvc.EventPatch{Meet: &no}, true, false},
		{"no link to take off", "deletions=deny", false, calsvc.EventPatch{Meet: &no}, false, false},
	} {
		source, err := confirm.Parse(tc.policy)
		if err != nil {
			t.Fatal(err)
		}
		c := &kit.Invocation{Ctx: t.Context(), App: &app.App{Confirm: confirm.Policy{source}, UI: ui.New(ui.Options{NoInput: true})}}
		if err := mayMeet(c, tc.meets, &tc.patch); (err != nil) != tc.refused || tc.patch.KeepsMeetingTitle != tc.keeps {
			t.Errorf("%s: err = %v, keeps the meeting's title = %v", tc.name, err, tc.patch.KeepsMeetingTitle)
		}
	}
}
