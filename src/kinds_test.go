package main

import (
	"fmt"
	"slices"
	"testing"
)

func TestSearchKind(t *testing.T) {
	kinds := []string{}
	for i := range 500 {
		kinds = append(kinds, fmt.Sprintf("m:kind_%d", i))
	}
	wrong, bad := map[string]bool{}, []string{"m:kind_3", "m:kind_170", "m:kind_171"}
	asked := 0
	find := func(is string) string {
		k, err := searchKind(kinds, func(k string) bool { return wrong[k] }, func(k string) { wrong[k] = true }, func(l []string) (string, error) {
			asked++
			if len(l) > 40 {
				t.Fatal("too many at once")
			}
			switch {
			case is == "":
				return "gone", nil
			case slices.ContainsFunc(l, func(k string) bool { return slices.Contains(bad, k) }):
				return "kinds", nil
			case slices.Contains(l, is):
				return "no", nil
			}
			return "yes", nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	for _, k := range []string{"m:kind_499", "m:kind_0", "m:kind_172", "m:kind_498"} {
		if got := find(k); got != k {
			t.Errorf("%s: %s", k, got)
		}
	}
	if len(wrong) != 3 || wrong["m:kind_172"] {
		t.Errorf("wrong: %v", wrong)
	}
	asked = 0
	if find("m:kind_499"); asked > 24 {
		t.Errorf("%d questions", asked)
	}
	asked = 0
	if find(""); asked != 1 {
		t.Errorf("gone: %d questions", asked)
	}
	if k := find("other:one"); k != "" {
		t.Error(k)
	}
}
