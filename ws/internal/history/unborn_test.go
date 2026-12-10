package history_test

import (
	"context"
	"testing"

	"herdr-tools/ws/internal/history"
	"herdr-tools/ws/internal/ops"
	"herdr-tools/ws/internal/testutil"
)

func TestLogBeforeTheFirstCommit(t *testing.T) {
	f := testutil.NewProject(t, `{}`)
	dir := f.InitRepo(t, "local")
	for _, rng := range []history.Range{history.RangeAll, history.RangeTask, history.RangeIncoming} {
		page, err := history.Log(context.Background(), []ops.Target{{Repo: "local", Dir: dir, Base: "master"}}, history.LogOptions{Range: rng, Limit: 10})
		if err != nil || len(page.Commits) != 0 || len(page.Errors) != 0 {
			t.Fatalf("%s: %+v %v", rng, page, err)
		}
	}
}
