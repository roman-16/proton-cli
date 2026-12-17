package search

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/localfile"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	key, err := pgphelper.GenerateKey("Test", "test@proton.me")
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	ring, err := pgp.NewKeyRing(key)
	if err != nil {
		t.Fatalf("key ring: %v", err)
	}
	return New(t.TempDir(), func() string { return "user-1" }, func(context.Context) (Keys, error) {
		return Keys{Seal: ring, Open: ring}, nil
	})
}

func record(t *testing.T, id, body string) Record {
	t.Helper()
	data, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return Record{ID: id, Data: data}
}

func bodyOf(t *testing.T, r Record) string {
	t.Helper()
	var held map[string]string
	if err := json.Unmarshal(r.Data, &held); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return held["body"]
}

func TestALogAnswersWithTheNewestRecordOfEachThing(t *testing.T) {
	s := testStore(t)
	log, err := s.Load(t.Context(), AppMail)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := log.Append(record(t, "a", "first"), record(t, "b", "other")); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := log.Append(record(t, "a", "second")); err != nil {
		t.Fatalf("append again: %v", err)
	}
	if err := log.Save(1000); err != nil {
		t.Fatalf("save: %v", err)
	}

	reopened, err := s.Load(t.Context(), AppMail)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := len(reopened.Records()); got != 2 {
		t.Fatalf("records = %d, want 2", got)
	}
	got, ok := reopened.Get("a")
	if !ok {
		t.Fatal(`"a" is not in the reopened log`)
	}
	if body := bodyOf(t, got); body != "second" {
		t.Errorf("body = %q, want the newest record's %q", body, "second")
	}
}

func TestATombstoneTakesAThingOutOfTheIndex(t *testing.T) {
	s := testStore(t)
	log, err := s.Load(t.Context(), AppMail)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := log.Append(record(t, "a", "first"), record(t, "b", "other")); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := log.Append(Record{ID: "a", Gone: true}); err != nil {
		t.Fatalf("tombstone: %v", err)
	}
	if err := log.Save(1000); err != nil {
		t.Fatalf("save: %v", err)
	}

	reopened, err := s.Load(t.Context(), AppMail)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reopened.Has("a") {
		t.Error(`"a" is still in the index after a tombstone`)
	}
	if !reopened.Has("b") {
		t.Error(`"b" went with it`)
	}
}

func TestATornTailIsReadAsTheEndAndWrittenOver(t *testing.T) {
	s := testStore(t)
	log, err := s.Load(t.Context(), AppMail)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := log.Append(record(t, "a", "first"), record(t, "b", "other")); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := log.Save(1000); err != nil {
		t.Fatalf("save: %v", err)
	}

	path := filepath.Join(s.Dir(), "mail.bin")
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	half := make([]byte, 8)
	binary.BigEndian.PutUint32(half, 4096)
	if err := os.WriteFile(path, append(whole, half...), 0600); err != nil {
		t.Fatalf("tear: %v", err)
	}

	torn, err := s.Load(t.Context(), AppMail)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := len(torn.Records()); got != 2 {
		t.Fatalf("records = %d, want the 2 written before the tear", got)
	}
	if torn.lost == 0 {
		t.Error("a torn tail should be reported as bytes that did not read back")
	}
	if torn.State.Stale {
		t.Error("a torn tail is an interrupted write, not a reason to read the account again")
	}
	if err := torn.Append(record(t, "c", "third")); err != nil {
		t.Fatalf("append after a tear: %v", err)
	}
	again, err := s.Load(t.Context(), AppMail)
	if err != nil {
		t.Fatalf("reload again: %v", err)
	}
	if got := len(again.Records()); got != 3 {
		t.Errorf("records = %d, want 3: a write after a tear has to be readable", got)
	}
}

func TestARecordThatWentBadIsSkippedAndOwed(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spoil func(frame []byte)
	}{
		{name: "in its contents", spoil: func(frame []byte) { frame[frameLen+len(frame)/2] ^= 0xff }},
		{name: "in its length", spoil: func(frame []byte) { frame[0] ^= 0xff }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testStore(t)
			log, err := s.Load(t.Context(), AppMail)
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if err := log.Append(record(t, "a", "first"), record(t, "b", "second"), record(t, "c", "third")); err != nil {
				t.Fatalf("append: %v", err)
			}
			if err := log.Save(1000); err != nil {
				t.Fatalf("save: %v", err)
			}

			path := filepath.Join(s.Dir(), "mail.bin")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			start, end := frameAt(data, 1)
			tc.spoil(data[start:end])
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatalf("spoil: %v", err)
			}

			spoiled, err := s.Load(t.Context(), AppMail)
			if err != nil {
				t.Fatalf("reload: %v", err)
			}
			if !spoiled.State.Stale {
				t.Error("a record that would not open should leave the index owing a reading of the account")
			}
			if spoiled.Has("b") {
				t.Error("the record that went bad still answers")
			}
			if !spoiled.Has("a") {
				t.Error("the record before the bad one went with it")
			}
			if tc.name == "in its contents" && !spoiled.Has("c") {
				t.Error("the record after the bad one was thrown away with it")
			}

			if err := spoiled.Save(1001); err != nil {
				t.Fatalf("save after a bad record: %v", err)
			}
			mended, err := s.Load(t.Context(), AppMail)
			if err != nil {
				t.Fatalf("reload after mending: %v", err)
			}
			if mended.corrupt != 0 || mended.lost != 0 {
				t.Errorf("after a write the file still holds %d bad frames and %d stray bytes", mended.corrupt, mended.lost)
			}
			if got, want := len(mended.Records()), len(spoiled.Records()); got != want {
				t.Errorf("records = %d after mending, want the %d that read back", got, want)
			}
			if !mended.State.Stale {
				t.Error("mending the file is not reading the account: the index still owes one")
			}
		})
	}
}

func frameAt(data []byte, n int) (int, int) {
	at := 0
	for range n {
		at += frameLen + int(binary.BigEndian.Uint32(data[at:at+frameLen]))
	}
	return at, at + frameLen + int(binary.BigEndian.Uint32(data[at:at+frameLen]))
}

func TestAnIndexBelongsToTheAccountThatBuiltIt(t *testing.T) {
	s := testStore(t)
	log, err := s.Load(t.Context(), AppMail)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := log.Append(record(t, "a", "first")); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := log.Save(1000); err != nil {
		t.Fatalf("save: %v", err)
	}

	somebodyElse := New(s.Dir(), func() string { return "user-2" }, s.unlock)
	if _, err := somebodyElse.Status(AppMail); err != ErrOtherAccount {
		t.Errorf("status for another account = %v, want %v", err, ErrOtherAccount)
	}
	if _, err := somebodyElse.Load(t.Context(), AppMail); err != ErrOtherAccount {
		t.Errorf("load for another account = %v, want %v", err, ErrOtherAccount)
	}
}

func TestNothingAboutAThingIsWrittenInTheClear(t *testing.T) {
	s := testStore(t)
	log, err := s.Load(t.Context(), AppMail)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := log.Append(
		record(t, "message-id-in-the-clear", "a body nobody else may read"),
		Record{ID: "deleted-message-id", Gone: true},
	); err != nil {
		t.Fatalf("append: %v", err)
	}
	log.State.Cursor = "event-cursor"
	if err := log.Save(1000); err != nil {
		t.Fatalf("save: %v", err)
	}

	for _, name := range []string{"mail.bin", "mail.json", "key"} {
		data, err := os.ReadFile(filepath.Join(s.Dir(), name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, secret := range []string{"message-id-in-the-clear", "deleted-message-id", "a body nobody else may read"} {
			if bytes.Contains(data, []byte(secret)) {
				t.Errorf("%s holds %q in the clear", name, secret)
			}
		}
	}
}

func TestDeletingTheLastIndexTakesTheKey(t *testing.T) {
	s := testStore(t)
	log, err := s.Load(t.Context(), AppMail)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := log.Append(record(t, "a", "first")); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := log.Save(1000); err != nil {
		t.Fatalf("save: %v", err)
	}
	lock, err := s.Claim()
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	defer lock.Release()
	if err := s.Delete(lock, AppMail); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir(), "lock")); err != nil {
		t.Errorf("the lock another run may hold went with it: %v", err)
	}
	for _, name := range []string{"mail.bin", "mail.json", "key"} {
		if _, err := os.Stat(filepath.Join(s.Dir(), name)); !os.IsNotExist(err) {
			t.Errorf("%s survived the removal", name)
		}
	}
	indexes, err := s.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(indexes) != 0 {
		t.Errorf("indexes = %d, want none", len(indexes))
	}
}

func TestOnlyOneRunWritesAtATime(t *testing.T) {
	s := testStore(t)
	held, err := s.Claim()
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	other := New(s.Dir(), s.account, s.unlock)
	if _, err := other.Claim(); err != localfile.ErrBusy {
		t.Errorf("second claim = %v, want %v", err, localfile.ErrBusy)
	}
	held.Release()
	again, err := other.Claim()
	if err != nil {
		t.Fatalf("claim after release: %v", err)
	}
	again.Release()
}

func TestDeletingOneIndexLeavesTheOthers(t *testing.T) {
	s := testStore(t)
	for _, app := range []App{AppCalendar, AppDrive, AppMail} {
		log, err := s.Load(t.Context(), app)
		if err != nil {
			t.Fatalf("load %s: %v", app, err)
		}
		if err := log.Append(record(t, "a", "first")); err != nil {
			t.Fatalf("append %s: %v", app, err)
		}
		if err := log.Save(1000); err != nil {
			t.Fatalf("save %s: %v", app, err)
		}
	}
	lock, err := s.Claim()
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	defer lock.Release()
	if err := s.Delete(lock, AppDrive); err != nil {
		t.Fatalf("delete: %v", err)
	}
	left, err := s.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(left) != 2 {
		t.Fatalf("indexes left = %d, want the two that were not named", len(left))
	}
	if _, err := os.Stat(filepath.Join(s.Dir(), "key")); err != nil {
		t.Errorf("the key that opens the others went with it: %v", err)
	}
	for _, name := range []string{"mail.bin", "calendar.bin"} {
		if _, err := os.Stat(filepath.Join(s.Dir(), name)); err != nil {
			t.Errorf("%s went with it: %v", name, err)
		}
	}
}
