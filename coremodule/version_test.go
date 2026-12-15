package coremodule

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// CDK N is CoreModule API N and the /vN of the module path (CraftGO-Docs D82): raising API means
// changing go.mod's module line in the same commit, and the next tag is vN.0.0.
func TestModulePathMatchesAPI(t *testing.T) {
	b, err := os.ReadFile("../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("module github.com/CraftGO-Project/CraftGO-CDK/v%d\n", API)
	if !strings.HasPrefix(string(b), want) {
		t.Fatalf("go.mod must start with %q for API %d", want, API)
	}
}
