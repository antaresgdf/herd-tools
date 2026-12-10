package refs_test

import (
	"testing"

	"herdr-tools/ws/internal/refs"
	"herdr-tools/ws/internal/testutil"
)

func TestBranchesBeforeTheFirstCommit(t *testing.T) {
	f := testutil.NewProject(t, `{}`)
	dir := f.InitRepo(t, "local")
	list, err := refs.Branches(ctx, dir)
	if err != nil || len(list) != 1 || list[0].Name != "master" || !list[0].Current || !list[0].Unborn {
		t.Fatalf("%+v %v", list, err)
	}
}
