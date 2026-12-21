package server

import "testing"

func TestRolloutScope(t *testing.T) {
	v := featureRollout{Code: wikiJobs, Mode: "selected", UserIDs: []int64{5, 3}, BookIDs: []int64{8}}
	if !v.valid() || v.UserIDs[0] != 3 || !v.includes(3, 2) || !v.includes(1, 8) || v.includes(8, 3) || v.includes(0, 8) {
		t.Fatal(v)
	}
	v.Code = chatCreation
	if v.valid() || v.includes(1, 8) {
		t.Fatal("a book must never enable a different feature")
	}
	v.BookIDs = nil
	if !v.valid() || !v.includes(5, 0) || v.includes(2, 0) {
		t.Fatal(v)
	}
	v.Mode = "off"
	if v.valid() || v.includes(5, 0) {
		t.Fatal(v)
	}
	v.UserIDs = nil
	if !v.valid() {
		t.Fatal(v)
	}
	v.Mode = "all"
	if !v.valid() || !v.includes(6, 0) {
		t.Fatal(v)
	}
	v.Mode = "invalid"
	if v.valid() || v.includes(6, 0) {
		t.Fatal(v)
	}
	v.Mode = "selected"
	if v.valid() {
		t.Fatal("empty selection")
	}
	for _, ids := range [][]int64{{0}, {-1}, {2, 1, 2}, {9007199254740992}, make([]int64, 201)} {
		if validFeatureIDs(ids) {
			t.Fatal(ids)
		}
	}
}
