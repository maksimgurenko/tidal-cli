package cli

import (
	"context"
	"strings"
	"tidal-cli/internal/session"
)

func LoginBrowser(in Input, open session.Browser) session.Browser {
	if open == nil {
		return nil
	}
	return func(ctx context.Context, target string) error {
		if err := writeAndFlush(in.Streams.Err, []byte("Complete sign-in in TIDAL.\n")); err != nil {
			return err
		}
		return open(ctx, target)
	}
}

func DeliverSession(in Input, me session.Identity) error {
	if in.Path == "auth login" {
		return writeAndFlush(in.Streams.Out, []byte("Signed in as "+Quote(me.Name)+" ("+Quote(string(me.AccountID))+") · "+me.Country+" · "+strings.Join(me.Grants, ", ")+"\n"))
	}
	if in.Path == "auth status" && me.AccountID == "" && !in.Has("json") {
		return writeAndFlush(in.Streams.Out, []byte("You're not logged in to TIDAL.\n"))
	}
	row := Row{"signedIn": false, "accountId": nil, "name": nil, "region": nil, "grants": []string{}}
	if me.AccountID != "" {
		row = Row{"signedIn": true, "accountId": me.AccountID, "name": me.Name, "region": me.Country, "grants": me.Grants}
	}
	return in.Deliver(Result{Kind: "session", Columns: []string{"signedIn", "accountId", "name", "region", "grants"}, Data: []Row{row}})
}
