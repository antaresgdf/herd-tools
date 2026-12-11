package main

import (
	"slices"
	"testing"
)

func TestGitEnvPointsAtTheReleasesGitAndKeepsAChosenTemplateFolder(t *testing.T) {
	env := gitEnv([]string{"HOME=/h", "GIT_EXEC_PATH=/other/libexec/git-core"}, "/r/git")
	want := []string{"HOME=/h", "GIT_EXEC_PATH=/r/git/libexec/git-core", "GIT_TEMPLATE_DIR=/r/git/share/git-core/templates"}
	if !slices.Equal(env, want) {
		t.Fatalf("env %v, want %v", env, want)
	}
	env = gitEnv([]string{"GIT_TEMPLATE_DIR=/mine"}, "/r/git")
	if !slices.Equal(env, []string{"GIT_TEMPLATE_DIR=/mine", "GIT_EXEC_PATH=/r/git/libexec/git-core"}) {
		t.Fatalf("a chosen template folder must stay: %v", env)
	}
}
