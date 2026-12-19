package usage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviderRewriteResumesAndDeduplicates(t *testing.T) {
	for _, detailed := range []bool{true, false} {
		st, home, path := accountingFixture(t)
		first := accountingToken(100, 100)
		next := accountingToken(150, 50)
		if detailed {
			first = responseN("scope-test", "one", "first", 100, 100) + first
			next = responseN("scope-test", "one", "second", 50, 150) + next
		}
		original := accountingMeta + accountingTurn("one") + first
		appendAccounting(t, path, original)
		scanResponses(t, st, home)
		updated := strings.Replace(original, `"id":"scope-test"`, `"id":"scope-test","model_provider":"api"`, 1)
		if err := os.WriteFile(path, []byte(updated+next), 0600); err != nil {
			t.Fatal(err)
		}
		if r := scanResponses(t, st, home); r.EventsInserted != 1 || r.Warnings != 0 {
			t.Fatal(r)
		}
		if r := scanResponses(t, st, home); r.EventsInserted != 0 {
			t.Fatal(r)
		}
		accountingTotal(t, st, 150)
		if err := os.WriteFile(path, []byte(original+next), 0600); err != nil {
			t.Fatal(err)
		}
		if r := scanResponses(t, st, home); r.EventsInserted != 0 {
			t.Fatal(r)
		}
		accountingTotal(t, st, 150)
	}
}

func TestUnverifiedRewriteRollsBackOnlyAffectedFile(t *testing.T) {
	for _, kind := range []string{"removed", "conflict", "owner"} {
		t.Run(kind, func(t *testing.T) {
			st, home, path := accountingFixture(t)
			ctx := context.Background()
			orig := accountingMeta + accountingTurn("one") + responseN("scope-test", "one", "old", 100, 100)
			appendAccounting(t, path, orig)
			scanResponses(t, st, home)
			previous, _, _ := st.GetCursor(ctx, path)
			other := filepath.Join(filepath.Dir(path), "z.jsonl")
			appendAccounting(t, other, strings.Replace(accountingMeta, "scope-test", "other", 1)+accountingTurn("two")+responseN("other", "two", "valid", 70, 70))
			change := accountingMeta + accountingTurn("one") + responseN("scope-test", "one", "new", 20, 120)
			if kind == "conflict" {
				change += responseN("scope-test", "one", "old", 90, 90)
			}
			if kind == "owner" {
				change = strings.Replace(change, "scope-test", "different", 1)
			}
			if err := os.WriteFile(path, []byte(change), 0600); err != nil {
				t.Fatal(err)
			}
			result, err := (&Scanner{Store: st}).Scan(ctx, []string{home}, false)
			var pending *RebuildRequiredError
			if !errors.As(err, &pending) || result.EventsInserted != 1 || result.Warnings == 0 {
				t.Fatalf("%+v %v", result, err)
			}
			accountingTotal(t, st, 170)
			now, _, _ := st.GetCursor(ctx, path)
			if previous != now {
				t.Fatal("unverified cursor advanced")
			}
			if err := os.WriteFile(path, []byte(orig+responseN("scope-test", "one", "new", 20, 120)), 0600); err != nil {
				t.Fatal(err)
			}
			scanResponses(t, st, home)
			accountingTotal(t, st, 190)
			if warnings, err := st.Warnings(ctx, 10); err != nil || len(warnings) > 0 {
				t.Fatal(warnings, err)
			}
		})
	}
}
